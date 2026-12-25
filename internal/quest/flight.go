package quest

import (
	"context"
	"errors"
	"fmt"
	"hash/fnv"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"clickhouse101/internal/lab"
)

// The runs in which a runbook changes a cluster while it works: a loader that
// sends one batch after another, and a dashboard that asks all the time.
// run_rolling.go and run_grow.go say what each of them changes.

const (
	flightTable = Database + ".game_events"
	// flightBatch is how many events the loader sends at once.
	flightBatch = 1000
	// flightAsk is how long the dashboard goes on asking when it gets an error.
	// A statement that switches two tables may leave a moment without either.
	flightAsk = 2 * time.Second
	// flightAnswers is how many answers the dashboard needs for a verdict. On a
	// quiet machine it gets hundreds.
	flightAnswers = 20
	// flightCalm is how long the traffic goes on after the runbook.
	flightCalm = 4 * time.Second
)

// flight is the traffic of one run, and what became of it.
type flight struct {
	r     *Runner
	c     *lab.Cluster
	start time.Time

	mu sync.Mutex
	// batches holds one entry per batch that was begun.
	batches []flightBatchState
	// paused is closed and replaced whenever the loader is paused or resumed.
	paused  bool
	over    bool // no new batches any more
	changed chan struct{}
	open    int           // batches that were sent and have no OK yet
	longest time.Duration // that a batch was not stored anywhere after it was due
	says    map[string]bool

	asked, bad int
}

type flightBatchState struct{ ok time.Time }

func newFlight(r *Runner, c *lab.Cluster) *flight {
	return &flight{r: r, c: c, start: time.Now(), changed: make(chan struct{}), says: map[string]bool{}}
}

// at is the time since the traffic began, for the lines of the log.
func (f *flight) at() string { return "t+" + time.Since(f.start).Round(time.Second).String() }

// sayOnce prints a line, but not the same one again.
func (f *flight) sayOnce(key, format string, a ...any) {
	f.mu.Lock()
	said := f.says[key]
	f.says[key] = true
	f.mu.Unlock()
	if !said {
		f.r.printf(format, a...)
	}
}

// begin waits until a batch is due and gives it its number. While the loader is
// paused, it waits longer, and that time counts as the batch's own.
func (f *flight) begin(ctx context.Context, due time.Time) (n int, since time.Time, ok bool) {
	for {
		f.mu.Lock()
		early := time.Until(due)
		if f.over {
			f.mu.Unlock()
			return 0, since, false
		}
		if early > 0 {
			changed := f.changed
			f.mu.Unlock()
			select {
			case <-ctx.Done():
				return 0, since, false
			case <-changed:
			case <-time.After(early):
			}
			continue
		}
		if since.IsZero() {
			since = time.Now()
		}
		if !f.paused {
			n = len(f.batches)
			f.batches = append(f.batches, flightBatchState{})
			f.open++
			f.mu.Unlock()
			return n, since, true
		}
		changed := f.changed
		f.mu.Unlock()
		select {
		case <-ctx.Done():
			return 0, since, false
		case <-changed:
		}
	}
}

// stored notes that a batch that was due since then is stored for the first
// time, whether the loader hears about it or not.
func (f *flight) stored(since time.Time) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.longest = max(f.longest, time.Since(since))
}

// acknowledged notes that batch n has its OK.
func (f *flight) acknowledged(n int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.batches[n].ok = time.Now()
	f.open--
}

// counts returns how many events were sent so far, and how many of them had
// their OK by the given time.
func (f *flight) counts(by time.Time) (sent, acked int64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, b := range f.batches {
		sent += flightBatch
		if !b.ok.IsZero() && !b.ok.After(by) {
			acked += flightBatch
		}
	}
	return sent, acked
}

// press pauses the loader, or lets it go on. It reports whether that changed
// anything.
func (f *flight) press(paused bool) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.paused == paused {
		return false
	}
	f.paused = paused
	f.wake()
	return true
}

// finish lets the loader end the batches it has begun, and begin no more.
func (f *flight) finish() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.over = true
	f.wake()
}

func (f *flight) wake() {
	close(f.changed)
	f.changed = make(chan struct{})
}

// rest waits before a batch is sent again: d, or less if somebody wants to
// pause the loader and waits for its open batches.
func (f *flight) rest(ctx context.Context, d time.Duration) {
	f.mu.Lock()
	hurry, changed := f.paused || f.over, f.changed
	f.mu.Unlock()
	if hurry {
		d = min(d, 100*time.Millisecond)
		changed = nil
	}
	select {
	case <-ctx.Done():
	case <-changed:
	case <-time.After(d):
	}
}

// buttons serves /pause and /resume. Pause answers once every batch that was
// sent has its OK, so that nothing is sent again later.
func (f *flight) buttons(ctx context.Context) (address string, stop func(), err error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", nil, err
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/pause", func(w http.ResponseWriter, req *http.Request) {
		if f.press(true) {
			f.r.printf("   ⏸️  %s the loader is paused\n", f.at())
		}
		for {
			f.mu.Lock()
			open := f.open
			f.mu.Unlock()
			if open == 0 {
				fmt.Fprintln(w, "paused: every batch has its OK")
				return
			}
			if sleep(req.Context(), 20*time.Millisecond) != nil || ctx.Err() != nil {
				return
			}
		}
	})
	mux.HandleFunc("/resume", func(w http.ResponseWriter, _ *http.Request) {
		if f.press(false) {
			f.r.printf("   ▶️  %s the loader goes on\n", f.at())
		}
		fmt.Fprintln(w, "resumed")
	})
	srv := &http.Server{Handler: mux}
	go srv.Serve(ln)
	return "http://" + ln.Addr().String(), func() { srv.Close() }, nil
}

// batchRows returns the rows of batch n, which are the same every time but for the
// time they were made at.
func batchRows(n int, made time.Time) string {
	var b strings.Builder
	for i := n * flightBatch; i < (n+1)*flightBatch; i++ {
		h := fnv.New32a()
		fmt.Fprint(h, i)
		x := int(h.Sum32() >> 4)
		kind, amount := []string{"login", "match_start", "match_end"}[x%3], 0
		if x%100 < 15 {
			kind, amount = "purchase", 1200+x%9000
		}
		fmt.Fprintf(&b, "n%d\t%s\tp%07d\ts%d\t%s\t%s\t%d\n", i, kind, x%100000, x%8,
			made.Add(time.Duration(i%flightBatch)*time.Millisecond).UTC().Format("2006-01-02 15:04:05.000"),
			[]string{"pc", "ios", "android"}[x%7%3], amount)
	}
	return b.String()
}

// send inserts a batch on server i.
func (f *flight) send(ctx context.Context, i int, rows string, settings map[string]string) error {
	v := url.Values{"query": {"INSERT INTO " + flightTable + " (" + datasetColumns + ") FORMAT TSV"}, "async_insert": {"0"}}
	for name, value := range settings {
		v.Set(name, value)
	}
	ctx, cancel := context.WithTimeout(ctx, insertTry)
	defer cancel()
	return post(ctx, f.c.Servers[i].URL()+"/?"+v.Encode(), rows)
}

// refuses reports whether err says that nobody listens at the server's port. A
// server that is only slow does not: that may be the machine's fault.
func refuses(err error) bool { return errors.Is(err, syscall.ECONNREFUSED) }

// numbers runs a query that returns one row of whole numbers.
func (f *flight) numbers(ctx context.Context, i int, sql string, settings map[string]string) ([]int64, error) {
	out, err := f.c.Servers[i].Query(ctx, sql, settings)
	if err != nil {
		return nil, err
	}
	var ns []int64
	for _, field := range strings.Fields(out) {
		n, err := strconv.ParseInt(field, 10, 64)
		if err != nil {
			return nil, fmt.Errorf("not a number: %q", firstLine(out))
		}
		ns = append(ns, n)
	}
	return ns, nil
}

// answered counts one answer of the dashboard, and says what was wrong with
// the first bad one of each sort.
func (f *flight) answered(sort, wrong string) {
	f.mu.Lock()
	f.asked++
	if wrong != "" {
		f.bad++
	}
	f.mu.Unlock()
	if wrong != "" {
		f.sayOnce("dashboard: "+sort, "   📉 %s dashboard: %s\n", f.at(), wrong)
	}
}

// wasWatched returns an error if the dashboard got next to no answers, right or
// wrong. Then it proves nothing that none was bad.
func (f *flight) wasWatched() error {
	if f.asked < flightAnswers {
		return fmt.Errorf("the dashboard got only %d answers during the run: is this machine very busy?", f.asked)
	}
	return nil
}

// drill runs the runbook in the middle of the traffic and lets that go on for a
// moment afterwards.
func (f *flight) drill(ctx context.Context, file string, limit time.Duration, env ...string) (bool, error) {
	if err := sleep(ctx, 3*time.Second); err != nil {
		return false, err
	}
	f.r.printf("📖 %s running %s\n", f.at(), file)
	ok, err := f.r.runbook(ctx, file, limit, env...)
	if err != nil {
		return false, err
	}
	f.r.printf("🏁 %s the runbook is over\n", f.at())
	return ok, sleep(ctx, flightCalm)
}

// awayFor remembers since when at least so many servers have been away, and
// what the most were that lasted for a while and were seen several times. One
// look proves nothing: the machine may be busy, and the servers are not asked at
// exactly the same moment.
type awayFor struct {
	since [lab.Size + 1]time.Time
	looks [lab.Size + 1]int
	most  int
}

const (
	awayAtLeast = 1500 * time.Millisecond
	awayLooks   = 5
)

func (a *awayFor) observe(now time.Time, away int) (worse bool) {
	for n := 1; n <= lab.Size; n++ {
		if n > away {
			a.since[n], a.looks[n] = time.Time{}, 0
			continue
		}
		if a.looks[n]++; a.looks[n] == 1 {
			a.since[n] = now
		}
		if n > a.most && a.looks[n] >= awayLooks && now.Sub(a.since[n]) >= awayAtLeast {
			a.most, worse = n, true
		}
	}
	return worse
}

// serverNames lists servers, counted from 1: "server 1", "servers 1 and 2".
func serverNames(is []int) string {
	slices.Sort(is)
	var ns []string
	for _, i := range is {
		ns = append(ns, strconv.Itoa(i+1))
	}
	switch len(ns) {
	case 1:
		return "server " + ns[0]
	case 2:
		return "servers " + ns[0] + " and " + ns[1]
	}
	return "servers " + strings.Join(ns[:len(ns)-1], ", ") + " and " + ns[len(ns)-1]
}
