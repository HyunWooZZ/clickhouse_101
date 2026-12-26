package quest

import (
	"errors"
	"io"
	"net/url"
	"testing"

	"clickhouse101/internal/lab"
)

func TestDifferentRows(t *testing.T) {
	const want = "2026-11-01\t10\n2026-11-02\t20"
	for _, c := range []struct {
		got     string
		n       int
		example string
	}{
		{want, 0, ""},
		{"2026-11-02\t20\n2026-11-01\t10", 0, ""}, // the order does not matter
		{"2026-11-01\t11\n2026-11-02\t20", 1, "2026-11-01 11"},
		{"2026-11-01\t10", 1, "no 2026-11-02 20"},
		{want + "\n2026-11-02\t20", 1, "2026-11-02 20"}, // a row that is there twice
		{"", 2, "no 2026-11-01 10"},
	} {
		if n, example := differentRows(c.got, want); n != c.n || example != c.example {
			t.Errorf("%q: %d rows differ (%q), want %d (%q)", c.got, n, example, c.n, c.example)
		}
	}
	if n, _ := differentRows("", ""); n != 0 {
		t.Errorf("two empty answers differ in %d rows", n)
	}
}

func TestRefusal(t *testing.T) {
	for text, want := range map[string]string{
		"Code: 241. DB::Exception: (total) memory limit exceeded: would use 1.90 GiB. OvercommitTracker decision: Query was selected to stop by OvercommitTracker. (MEMORY_LIMIT_EXCEEDED)": "the server's memory limit, and this was the largest query",
		"Code: 241. DB::Exception: (total) memory limit exceeded: would use 1.90 GiB. OvercommitTracker decision: Memory overcommit has not freed enough memory. (MEMORY_LIMIT_EXCEEDED)":   "the server's memory limit",
		"Code: 241. DB::Exception: Query memory limit exceeded: would use 193.50 MiB. (MEMORY_LIMIT_EXCEEDED)":                                                                              "the query's memory limit",
		"Code: 452. DB::Exception: Setting max_memory_usage should not be changed. (SETTING_CONSTRAINT_VIOLATION)":                                                                          "a setting that may not be changed",
		"Code: 60. DB::Exception: Unknown table expression identifier 'x'. (UNKNOWN_TABLE) (version 26.8.74.6)":                                                                             "Unknown table expression identifier 'x'. (UNKNOWN_TABLE)",
	} {
		if got := refusal(text); got != want {
			t.Errorf("%q: got %q, want %q", text, got, want)
		}
	}
}

func TestTally(t *testing.T) {
	d := &rushDay{}
	refused := func(why string) { d.note("loader", &lab.Error{Text: why}) }
	refused("QUOTA_EXCEEDED")
	refused("QUOTA_EXCEEDED")
	refused("Query memory limit exceeded")
	d.note("loader", nil)
	if got := d.count("loader"); got.done != 1 || got.refused() != 3 || got.common() != "the quota" {
		t.Errorf("%d done, %d refused, mostly %q", got.done, got.refused(), got.common())
	}
	if got := d.count("loader").stopped(); got != 1 {
		t.Errorf("%d stopped halfway, want 1: a quota refuses before it begins", got)
	}
	if got := d.count("analyst"); got.done != 0 || got.refused() != 0 || got.common() != "" {
		t.Errorf("nobody asked, but got %+v", got)
	}
	if d.broken != nil {
		t.Errorf("a refusal is not the lab's fault: %v", d.broken)
	}
	d.note("loader", &url.Error{Op: "Post", URL: "http://127.0.0.1", Err: io.EOF})
	if d.broken != nil || d.count("loader").refused() != 4 {
		t.Errorf("a server that hangs up refuses: %+v, %v", d.count("loader"), d.broken)
	}
	d.note("loader", errors.New("connection refused"))
	if d.broken == nil {
		t.Error("a broken connection went unnoticed")
	}
}
