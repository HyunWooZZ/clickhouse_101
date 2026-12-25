package lab

import (
	"os"
	"path/filepath"
	"testing"
)

// TestSmallDiskUsed checks what counts as used: a file with two names once, and
// a directory that is left out only for the files nothing else holds.
func TestSmallDiskUsed(t *testing.T) {
	s := &Server{Dir: t.TempDir()}
	const size = 1 << 20
	write := func(name string) string {
		path := filepath.Join(s.smallPath(), name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, make([]byte, size), 0o644); err != nil {
			t.Fatal(err)
		}
		return path
	}
	write("store/new/data")
	old := write("store/old/data")
	frozen := write("store/frozen/data")
	shadow := filepath.Join(s.smallPath(), "shadow", "data")
	if err := os.MkdirAll(filepath.Dir(shadow), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(frozen, shadow); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name    string
		besides []string
		want    int64
	}{
		{"hard links once", nil, 3 * size},
		{"without an old part", []string{filepath.Dir(old) + "/"}, 2 * size},
		{"a snapshot holds the old part", []string{filepath.Dir(frozen) + "/"}, 3 * size},
	} {
		got, err := s.SmallDiskUsed(c.besides...)
		if err != nil {
			t.Fatal(err)
		}
		if got < c.want || got > c.want+size/4 {
			t.Errorf("%s: %d bytes used, want about %d", c.name, got, c.want)
		}
	}
}
