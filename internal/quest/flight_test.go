package quest

import (
	"context"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"clickhouse101/internal/lab"
)

func TestAwayFor(t *testing.T) {
	start := time.Unix(0, 0)
	for name, c := range map[string]struct {
		away []int // every 500 ms
		most int
	}{
		"nobody":                        {[]int{0, 0, 0, 0, 0, 0}, 0},
		"one after the other":           {[]int{1, 1, 1, 1, 0, 1, 1, 1, 1, 1}, 1},
		"seen late":                     {[]int{1, 1, 1, 1, 1, 2, 2, 1, 1, 1}, 1},
		"two for a while":               {[]int{1, 1, 1, 2, 2, 2, 2, 2, 1}, 2},
		"two, then all, then two":       {[]int{0, 2, 2, 3, 2, 2, 0}, 2},
		"two twice, but never for long": {[]int{1, 1, 1, 2, 2, 1, 2, 2, 1, 1}, 1},
	} {
		var a awayFor
		for i, n := range c.away {
			a.observe(start.Add(time.Duration(i)*500*time.Millisecond), n)
		}
		if a.most != c.most {
			t.Errorf("%s: %d away, want %d", name, a.most, c.most)
		}
	}
}

func TestServerNames(t *testing.T) {
	for want, is := range map[string][]int{"server 2": {1}, "servers 1 and 3": {2, 0}, "servers 1, 2 and 3": {0, 1, 2}} {
		if got := serverNames(is); got != want {
			t.Errorf("%v: got %q, want %q", is, got, want)
		}
	}
}

func TestBatchRows(t *testing.T) {
	made := time.Date(2026, 12, 24, 23, 59, 59, 500e6, time.UTC)
	a, b := batchRows(3, made), batchRows(3, made)
	if a != b {
		t.Error("the same batch has other rows when it is sent again")
	}
	lines := strings.Split(strings.TrimSpace(a), "\n")
	if len(lines) != flightBatch {
		t.Errorf("%d rows, want %d", len(lines), flightBatch)
	}
	for _, l := range lines {
		if n := len(strings.Split(l, "\t")); n != 7 {
			t.Fatalf("%d columns in %q, want 7", n, l)
		}
	}
	if !strings.HasPrefix(lines[0], "n3000\t") || !strings.Contains(lines[501], "2026-12-25 00:00:00.001") {
		t.Errorf("rows %q and %q", lines[0], lines[501])
	}
}

// The pause button may only answer when nothing is open any more, and must
// keep new batches back until resume.
func TestLoaderButtons(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	f := newFlight(&Runner{Out: io.Discard}, nil)
	address, stop, err := f.buttons(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	press := func(button string) chan string {
		answer := make(chan string, 1)
		go func() {
			resp, err := http.Get(address + button)
			if err != nil {
				answer <- err.Error()
				return
			}
			defer resp.Body.Close()
			b, _ := io.ReadAll(resp.Body)
			answer <- string(b)
		}()
		return answer
	}

	n, since, ok := f.begin(ctx, time.Now())
	if !ok || n != 0 {
		t.Fatalf("the first batch is %d, %v", n, ok)
	}
	paused := press("/pause")
	select {
	case got := <-paused:
		t.Fatalf("paused with an open batch: %q", got)
	case <-time.After(200 * time.Millisecond):
	}
	rested := time.Now()
	f.rest(ctx, 5*time.Second)
	if took := time.Since(rested); took > time.Second {
		t.Errorf("the open batch waited %s although somebody wants to pause", took)
	}
	f.stored(since)
	f.acknowledged(n)
	if got := <-paused; !strings.HasPrefix(got, "paused") {
		t.Fatalf("pause says %q", got)
	}

	begun := make(chan int, 1)
	go func() {
		n, since, _ := f.begin(ctx, time.Now())
		f.stored(since)
		f.acknowledged(n)
		begun <- n
	}()
	select {
	case <-begun:
		t.Fatal("a batch went out during the pause")
	case <-time.After(200 * time.Millisecond):
	}
	if got := <-press("/resume"); !strings.HasPrefix(got, "resumed") {
		t.Fatalf("resume says %q", got)
	}
	if n := <-begun; n != 1 {
		t.Errorf("the next batch is %d, want 1", n)
	}
	if f.longest < 200*time.Millisecond {
		t.Errorf("the pause does not count as waiting: %s", f.longest)
	}
	if sent, acked := f.counts(time.Now()); sent != 2*flightBatch || acked != 2*flightBatch {
		t.Errorf("sent %d, acknowledged %d", sent, acked)
	}
	f.finish()
	if _, _, ok := f.begin(ctx, time.Now()); ok {
		t.Error("a batch began after the end")
	}
}

func TestGrowJudge(t *testing.T) {
	x := &grow{oldRows: 100, oldAmount: 5000}
	for name, c := range map[string]struct {
		ns   []int64
		sort string
	}{
		"right":                          {[]int64{100, 5000, 20}, ""},
		"a batch that has no OK yet":     {[]int64{100, 5000, 30}, ""},
		"some of November is in twice":   {[]int64{133, 6600, 20}, "old twice"},
		"some of November is gone":       {[]int64{67, 3400, 20}, "old missing"},
		"as many, but others":            {[]int64{100, 5001, 20}, "amount"},
		"a batch counts twice":           {[]int64{100, 5000, 40}, "new twice"},
		"a batch with its OK is missing": {[]int64{100, 5000, 10}, "new missing"},
	} {
		if sort, wrong := x.judge(0, c.ns, 20, 30); sort != c.sort || (wrong == "") != (sort == "") {
			t.Errorf("%s: %q %q, want %q", name, sort, wrong, c.sort)
		}
	}
}

func TestGrowClusters(t *testing.T) {
	xml := growClusters(lab.NewCluster(t.TempDir()))
	two, three, ok := strings.Cut(xml, "<three>")
	if !ok || strings.Count(two, "<shard>") != 2 || strings.Count(three, "<shard>") != 3 {
		t.Errorf("want two shards, then three:\n%s", xml)
	}
}

func TestOverride(t *testing.T) {
	s := &lab.Server{Dir: t.TempDir()}
	path := filepath.Join(s.Dir, "config.d", "x.xml")
	if err := s.Override("x.xml", "<a>1</a>"); err != nil {
		t.Fatal(err)
	}
	if ok, _ := filepath.Glob(path); len(ok) != 1 {
		t.Fatal("no file")
	}
	for range 2 { // taking away what is not there is fine
		if err := s.Override("x.xml", ""); err != nil {
			t.Fatal(err)
		}
	}
	if ok, _ := filepath.Glob(path); len(ok) != 0 {
		t.Error("the file is still there")
	}
}
