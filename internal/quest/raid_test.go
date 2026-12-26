package quest

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"clickhouse101/internal/lab"
)

func TestReadDesign(t *testing.T) {
	const good = "shards: 1\ncopies: 3\nwhy: because\nbytes_per_event: 23\ndisk_gb_per_server: 1035\nparts_per_hour: 7200\n"
	for name, c := range map[string]struct{ text, err string }{
		"good":               {good, ""},
		"no reason":          {strings.Replace(good, "because", `" "`, 1), "why is empty"},
		"too many servers":   {strings.Replace(good, "shards: 1", "shards: 2", 1), "need 6 servers"},
		"no copies":          {strings.Replace(good, "copies: 3", "copies: 0", 1), "whole numbers"},
		"a missing estimate": {strings.Replace(good, "parts_per_hour: 7200\n", "", 1), "every estimate"},
		"a misspelled key":   {good + "part_per_hour: 3\n", "part_per_hour"},
	} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "design.yaml")
			if err := os.WriteFile(path, []byte(c.text), 0o644); err != nil {
				t.Fatal(err)
			}
			_, err := readDesign(path)
			if (err == nil) != (c.err == "") || err != nil && !strings.Contains(err.Error(), c.err) {
				t.Errorf("got %v, want an error with %q", err, c.err)
			}
		})
	}
}

func TestLayout(t *testing.T) {
	c := lab.NewCluster(t.TempDir())
	for _, l := range []struct {
		design design
		shards [lab.Size]int
		says   string
	}{
		{design{Shards: 1, Copies: 3}, [lab.Size]int{0, 0, 0}, "1 shard, 3 copies"},
		{design{Shards: 3, Copies: 1}, [lab.Size]int{0, 1, 2}, "3 shards, 1 copy each"},
		{design{Shards: 1, Copies: 2}, [lab.Size]int{0, 0, -1}, "1 shard, 2 copies"},
	} {
		if got := l.design.says(); got != l.says {
			t.Errorf("%+v is %q, want %q", l.design, got, l.says)
		}
		for i, want := range l.shards {
			if got := l.design.shard(i); got != want {
				t.Errorf("%s: server %d has shard %d, want %d", l.says, i+1, got, want)
			}
		}
		xml := l.design.config(c, 0)
		if got := strings.Count(xml, "<shard><internal_replication>"); got != l.design.Shards {
			t.Errorf("%s: %d shards in\n%s", l.says, got, xml)
		}
		if got := strings.Count(xml, "<replica><host>"); got != l.design.members() {
			t.Errorf("%s: %d replicas in\n%s", l.says, got, xml)
		}
	}
}

func TestLocalOf(t *testing.T) {
	for engine, want := range map[string]string{
		"ReplicatedMergeTree('/clickhouse/tables/{shard}/game_events', '{replica}') ORDER BY event_time": raidTable,
		"Distributed('night', 'studio', 'game_events_local', cityHash64(player_id))":                     "studio.game_events_local",
		"Distributed('night', 'studio', 'events')":                                                       "studio.events",
	} {
		if got := localOf(engine); got != want {
			t.Errorf("%s: %s, want %s", engine, got, want)
		}
	}
}

func TestOff(t *testing.T) {
	for _, c := range []struct{ estimate, measured, want float64 }{{100, 100, 0}, {130, 100, 30}, {50, 100, 50}, {300, 100, 200}} {
		if got := off(c.estimate, c.measured); got != c.want {
			t.Errorf("off(%v, %v) = %v, want %v", c.estimate, c.measured, got, c.want)
		}
	}
}

// TestSampleIsTheGame checks that the learner's sample has the events that quest
// plays.
func TestSampleIsTheGame(t *testing.T) {
	b, err := os.ReadFile("../../levels/L17-event-night/sample.sql")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), raidEventSQL) {
		t.Error("sample.sql makes other events than raidEventSQL")
	}
}

// TestWall checks what counts as wrong, and as dark. The night has a base of 100
// purchases and 10 in each batch.
func TestWall(t *testing.T) {
	const batches = 100
	begin := func(ago time.Duration, sent, stored int) *eventNight {
		n := &eventNight{stage: &stage{r: &Runner{Out: &strings.Builder{}}}, start: time.Now().Add(-ago), says: map[string]bool{}, sent: sent}
		n.sum = []int64{100}
		n.ok = make([]time.Time, batches)
		for i := range batches {
			n.sum = append(n.sum, n.sum[i]+10)
			if i < stored {
				n.ok[i] = n.start.Add(time.Duration(i) * nightEvery)
			}
		}
		return n
	}
	n := begin(30*time.Second, 60, 60)
	if got := n.stored(n.start.Add(5*time.Second + time.Millisecond)); got != 11 {
		t.Errorf("%d batches had their OK after 5 s, want 11", got)
	}
	n.note(0, 700, 30, nil) // everything
	if n.bad != 0 || n.seen != 60 || n.dark > time.Second {
		t.Errorf("a right answer: bad %d, seen %d, dark %s", n.bad, n.seen, n.dark)
	}
	n.note(1, 650, 30, nil) // a little behind
	if n.bad != 0 || n.seen != 60 {
		t.Errorf("an answer that is a little behind: bad %d, seen %d", n.bad, n.seen)
	}
	n.note(1, 390, 30, nil) // lacks what had its OK long ago
	n.note(1, 710, 30, nil) // more than there is
	if n.bad != 2 {
		t.Errorf("%d wrong answers, want 2", n.bad)
	}
	n = begin(30*time.Second, 40, 20)
	n.note(0, 300, 20, nil)
	n.note(0, 0, 20, errors.New("Connection refused"))
	if n.bad != 0 || n.dark < 19*time.Second || n.dark > 21*time.Second {
		t.Errorf("no news for 20 s: bad %d, dark %s", n.bad, n.dark)
	}
}

func TestPlainly(t *testing.T) {
	for text, want := range map[string]string{
		"no answer": "no answer",
		"Post \"http://127.0.0.1:1/\": connection reset by peer":                                                              "no answer",
		"Code: 516. DB::Exception: wall: Authentication failed: ... (AUTHENTICATION_FAILED) (version 26.8.74.6)":              "no such account",
		"Code: 60. DB::Exception: Table studio.game_events does not exist. (UNKNOWN_TABLE) (version 26.8.74.6)":               "no such table",
		"Code: 285. DB::Exception: Number of alive replicas (1) is less than requested quorum (2/3). (TOO_FEW_LIVE_REPLICAS)": "Number of alive replicas (1) is less than requested quorum (2/3). (TOO_FEW_LIVE_REPLICAS)",
	} {
		if got := plainly(errors.New(text)); got != want {
			t.Errorf("%s: %q, want %q", text, got, want)
		}
	}
}
