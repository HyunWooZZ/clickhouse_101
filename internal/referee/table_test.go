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
