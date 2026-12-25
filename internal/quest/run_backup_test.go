package quest

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func TestFinishedBackups(t *testing.T) {
	dir := t.TempDir()
	for path, text := range map[string]string{
		"monday/.backup":           "list",
		"monday/data/all_1_1_0":    "rows",
		"broken/.lock":             "1",
		"broken/data/all_1_1_0":    "rows",
		"weekly/52/.backup":        "list",
		"tuesday.tar.gz":           "archive",
		"last-name":                "monday",
		"monday/metadata/ev.sql":   "CREATE",
		"monday/data/all_1_1_0.md": "",
	} {
		p := filepath.Join(dir, path)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	found, size, err := finishedBackups(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := slices.Sorted(maps.Keys(found)), []string{"monday", "tuesday.tar.gz", "weekly/52"}; !slices.Equal(got, want) {
		t.Errorf("found %q, want %q", got, want)
	}
	if size != 36 {
		t.Errorf("size %d, want 36", size)
	}

	if err := emptyDir(dir); err != nil {
		t.Fatal(err)
	}
	if left, err := os.ReadDir(dir); err != nil || len(left) > 0 {
		t.Errorf("emptyDir leaves %v, %v", left, err)
	}
}

func TestNoNewBackup(t *testing.T) {
	at := time.Now()
	one := map[string]time.Time{"one": at}
	for name, c := range map[string]struct {
		had, have map[string]time.Time
		same      bool
	}{
		"nothing at all":    {nil, nil, true},
		"the first":         {nil, one, false},
		"the same":          {one, one, true},
		"another":           {one, map[string]time.Time{"one": at, "two": at}, false},
		"written once more": {one, map[string]time.Time{"one": at.Add(time.Second)}, false},
		"one was deleted":   {map[string]time.Time{"one": at, "two": at}, one, true},
	} {
		if got := noNewBackup(c.had, c.have) != ""; got != c.same {
			t.Errorf("%s: %v, want %v", name, got, c.same)
		}
	}
}

func TestMissingHours(t *testing.T) {
	for _, c := range []struct {
		tsv   string
		hours int
		says  string
	}{
		{"", 0, "nothing"},
		{"10\t20000", 1, "20,000 events, of 2026-12-01-10"},
		{"-1\t3000000\n0\t40000\n1\t5", 3, "3,040,005 events, of November to 2026-12-01-01"},
	} {
		hours, says, err := missingHours(c.tsv)
		if err != nil || hours != c.hours || says != c.says {
			t.Errorf("%q: %d, %q, %v; want %d, %q", c.tsv, hours, says, err, c.hours, c.says)
		}
	}
	if _, _, err := missingHours("x\ty"); err == nil {
		t.Error("no error for what is not a number")
	}
}
