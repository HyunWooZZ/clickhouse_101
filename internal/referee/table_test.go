package referee

import (
	"testing"

	"clickhouse101/internal/ledger"
)

func TestCompare(t *testing.T) {
	given := []ledger.Row{{EventID: "a"}, {EventID: "b"}, {EventID: "b", Kind: ledger.Dup}, {EventID: "c"}, {EventID: "d"}}
	stored, err := parseCounts("a\t1\nb\t3\nc\t1\nx\t2")
	if err != nil {
		t.Fatal(err)
	}
	rep := compare(given, stored)
	for sli, want := range map[string]float64{"lost_rows": 1, "duplicate_rows": 2, "unexpected_rows": 2} {
		if rep.SLI[sli] != want {
			t.Errorf("%s = %v, want %v", sli, rep.SLI[sli], want)
		}
	}
	if rep.Expected != 4 || rep.Rows != 7 || len(rep.LostSample) != 1 || rep.LostSample[0] != "d" {
		t.Errorf("report %+v", rep)
	}
	if rep := compare(given, map[string]int{}); rep.SLI["lost_rows"] != 4 {
		t.Errorf("an empty table loses everything: %+v", rep.SLI)
	}
	if _, err := parseCounts("Code: 60. DB::Exception"); err == nil {
		t.Error("an error message passed for data")
	}
}

func TestCompareShards(t *testing.T) {
	given := []ledger.Row{{EventID: "a"}, {EventID: "b"}, {EventID: "c"}}
	got := CompareShards(given, map[string]int{"a": 1, "b": 2}).SLI // b on two shards
	if got["lost_rows"] != 1 || got["duplicate_rows"] != 1 {
		t.Errorf("got %v, want one lost and one duplicate", got)
	}
}

func TestCompareServers(t *testing.T) {
	given := []ledger.Row{{EventID: "a"}, {EventID: "b"}, {EventID: "c"}}
	for _, c := range []struct {
		name                        string
		tables                      []map[string]int
		lost, duplicate, incomplete float64
	}{
		{"three copies", []map[string]int{{"a": 1, "b": 1, "c": 1}, {"a": 1, "b": 1, "c": 1}, {"a": 1, "b": 1, "c": 1}}, 0, 0, 0},
		{"three thirds", []map[string]int{{"a": 1}, {"b": 1}, {"c": 1}}, 0, 0, 3},
		{"lost everywhere", []map[string]int{{"a": 1, "b": 1}, {"a": 1, "b": 1}, {"a": 1, "b": 1}}, 1, 0, 0},
		{"an empty new server", []map[string]int{{}, {"a": 1, "b": 1, "c": 1}, {"a": 1, "b": 1, "c": 1}}, 0, 0, 1},
		{"twice on one server", []map[string]int{{"a": 2, "b": 1, "c": 1}, {"a": 1, "b": 1, "c": 1}, {"a": 1, "b": 1, "c": 1}}, 0, 1, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := CompareServers(given, c.tables).SLI
			if got["lost_rows"] != c.lost || got["duplicate_rows"] != c.duplicate || got["incomplete_servers"] != c.incomplete {
				t.Errorf("got %v, want lost %v, duplicate %v, incomplete %v", got, c.lost, c.duplicate, c.incomplete)
			}
		})
	}
}
