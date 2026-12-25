package quest

import (
	"os"
	"path/filepath"
	"testing"
)

func TestInsertStatement(t *testing.T) {
	for _, c := range []struct{ name, file, want string }{
		{"starter", "-- a note\nINSERT INTO game_events FORMAT JSONEachRow\n", "-- a note\nINSERT INTO game_events FORMAT JSONEachRow"},
		{"settings and semicolon", "insert into game_events\nsettings insert_quorum = 2 -- two\nformat JSONEachRow;\n", "insert into game_events\nsettings insert_quorum = 2 -- two\nformat JSONEachRow"},
		{"settings after the format", "INSERT INTO game_events FORMAT JSONEachRow SETTINGS insert_quorum = 2", ""},
		{"no format", "INSERT INTO game_events SETTINGS insert_quorum = 2", ""},
		{"only a comment", "-- INSERT INTO game_events FORMAT JSONEachRow", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := filepath.Join(t.TempDir(), "insert.sql")
			if err := os.WriteFile(p, []byte(c.file), 0o644); err != nil {
				t.Fatal(err)
			}
			got, err := insertStatement(p)
			if got != c.want || (err != nil) != (c.want == "") {
				t.Errorf("got %q, %v, want %q", got, err, c.want)
			}
		})
	}
}

func TestShort(t *testing.T) {
	got := short("Code: 285. DB::Exception: Number of alive replicas (2) is less than requested quorum (3/3). (TOO_FEW_LIVE_REPLICAS) (version 26.8.74.6 (official build))\nmore")
	if want := "Number of alive replicas (2) is less than requested quorum (3/3). (TOO_FEW_LIVE_REPLICAS)"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	if got := short("Code: 210. DB::NetException: Connection refused (127.0.0.1:18612)"); got != "Connection refused (127.0.0.1:18612)" {
		t.Errorf("got %q", got)
	}
	if got := short("no answer"); got != "no answer" {
		t.Errorf("got %q", got)
	}
}
