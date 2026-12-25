package referee

import "testing"

func TestCompareTotals(t *testing.T) {
	const want = "10:00\tpc\t5\t500\t4\n10:00\tios\t2\t90\t2"
	for name, c := range map[string]struct {
		got             string
		revenue, buyers int
	}{
		"right, in another order": {"10:00\tios\t2\t90\t2\n10:00\tpc\t5\t500\t4", 0, 0},
		"buyers added up":         {"10:00\tios\t2\t90\t2\n10:00\tpc\t5\t500\t5", 0, 1},
		"counted twice":           {"10:00\tios\t2\t90\t2\n10:00\tpc\t10\t1000\t4", 1, 0},
		"a slot in two rows":      {"10:00\tios\t2\t90\t2\n10:00\tpc\t3\t300\t2\n10:00\tpc\t2\t200\t2", 1, 1},
		"nothing":                 {"", 2, 2},
		"an extra slot":           {want + "\n10:10\tpc\t1\t1\t1", 1, 1},
	} {
		revenue, buyers, err := CompareTotals(c.got, want)
		if err != nil || revenue != c.revenue || buyers != c.buyers {
			t.Errorf("%s: %d, %d, %v; want %d, %d", name, revenue, buyers, err, c.revenue, c.buyers)
		}
	}
	if _, _, err := CompareTotals("a\tb", want); err == nil {
		t.Error("accepted a result with two columns")
	}
}
