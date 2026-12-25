package quest

import (
	"bytes"
	"testing"
	"time"
)

func TestStaleness(t *testing.T) {
	at := func(ms int64) time.Time { return time.UnixMilli(ms) }
	s := &staleness{}
	s.first.Store(1000)

	// Nothing stored yet: the first event has been waiting since it happened.
	s.observe(at(1800), 1700)
	if s.max != 800*time.Millisecond {
		t.Fatalf("max %s before the first row, want 800ms", s.max)
	}
	// Readers see everything that was handed over: not stale, however old it is.
	s.seen = 2000
	s.observe(at(60_000), 2000)
	if s.max != 800*time.Millisecond {
		t.Fatalf("max %s for a table that is up to date, want 800ms still", s.max)
	}
	// An outage counts from the newest event readers see, to now.
	s.observe(at(9000), 8900)
	if s.max != 7*time.Second {
		t.Fatalf("max %s in an outage, want 7s", s.max)
	}
}

func TestReadyWatcher(t *testing.T) {
	var out bytes.Buffer
	w := &readyWatcher{out: &out, ready: make(chan struct{})}
	w.Write([]byte("hello\nclickhouse-quest: re"))
	select {
	case <-w.ready:
		t.Fatal("ready too early")
	default:
	}
	w.Write([]byte("ady for events\nbye\n"))
	select {
	case <-w.ready:
	default:
		t.Fatal("not ready")
	}
	if out.String() != "hello\nbye\n" {
		t.Errorf("passed through %q", out.String())
	}
}

func TestSameRows(t *testing.T) {
	if !sameRows("a\t1\nb\t2", "b\t2\na\t1") {
		t.Error("the order of rows must not matter")
	}
	if sameRows("a\t1\na\t1", "a\t1") || sameRows("", "a\t1") {
		t.Error("missing and repeated rows must matter")
	}
}

func TestDifferentDays(t *testing.T) {
	const want = "2026-11-01\t2\t10\n2026-11-02\t1\t5"
	for got, n := range map[string]int{
		"2026-11-02\t1\t5\n2026-11-01\t2\t10":                  0,
		"2026-11-01\t3\t10\n2026-11-02\t1\t5":                  1,
		"2026-11-01\t2\t10":                                    1,
		want + "\n2026-11-03\t1\t1":                            1,
		"2026-11-01\t1\t5\n2026-11-01\t1\t5\n2026-11-02\t1\t5": 1,
		"": 2,
	} {
		if d, example := differentDays(got, want); d != n || (example == "") != (n == 0) {
			t.Errorf("%q: %d days differ (%s), want %d", got, d, example, n)
		}
	}
	_, example := differentDays("2026-11-01\t3\t10\n2026-11-02\t1\t5", want)
	if example != "2026-11-01: you have 3 orders, revenue 10; right is 2 orders, revenue 10" {
		t.Errorf("example: %s", example)
	}
}

func TestParseAnswers(t *testing.T) {
	got := parseAnswers("filled in: by me\n- granules: 1,221\n`column`: `event_id`\nempty:\n")
	if len(got) != 2 || got["granules"] != "1221" || got["column"] != "event_id" {
		t.Errorf("parsed %v", got)
	}
}
