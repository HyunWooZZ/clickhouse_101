package quest

import (
	"slices"
	"strings"
	"testing"
	"time"
)

func testShop() map[string]shopOrder {
	at := func(s int64) time.Time { return time.Unix(1_796_094_000+s, 0).UTC() }
	return map[string]shopOrder{
		"1":  {status: "paid", player: "3000000001", amount: "12.50", created: "100", paid: "160", changed: at(9)},
		"2":  {status: "placed", player: "2", amount: "0.10", created: "200", paid: `\N`, changed: at(5)},
		"10": {status: "shipped", player: "3", amount: "7.00", created: "300", paid: "360", changed: at(5)},
	}
}

func TestCompareShop(t *testing.T) {
	for name, c := range map[string]struct {
		tsv  string
		want shopDifference
	}{
		"the same":              {"1\tpaid\n2\tplaced\n10\tshipped\n", shopDifference{shown: 3}},
		"nothing":               {"", shopDifference{missing: 3}},
		"one is old":            {"1\tplaced\n2\tplaced\n10\tshipped", shopDifference{shown: 3, old: 1}},
		"old and new":           {"1\tplaced\n1\tpaid\n2\tplaced\n10\tshipped\n", shopDifference{shown: 4, doubles: 1}},
		"twice the old one":     {"1\tplaced\n1\tplaced\n2\tplaced\n10\tshipped\n", shopDifference{shown: 4, old: 1, doubles: 1}},
		"deleted, and missing":  {"1\tpaid\n2\tplaced\n11\tpaid\n", shopDifference{shown: 3, missing: 1, ghosts: 1}},
		"deleted, and in twice": {"1\tpaid\n2\tplaced\n10\tshipped\n11\tpaid\n11\tplaced\n", shopDifference{shown: 5, doubles: 1, ghosts: 1}},
	} {
		got := compareShop(testShop(), c.tsv)
		got.examples = nil
		if got.shown != c.want.shown || got.missing != c.want.missing || got.old != c.want.old || got.doubles != c.want.doubles || got.ghosts != c.want.ghosts {
			t.Errorf("%s: %+v, want %+v", name, got, c.want)
		}
	}
	// The oldest change first, and then by number, not by letter.
	examples := compareShop(testShop(), "1\tplaced\n").examples
	want := []string{"order 2 is missing. In MySQL it is placed", "order 10 is missing", "order 1 is still placed. In MySQL it is paid"}
	if len(examples) != len(want) {
		t.Fatalf("examples %q", examples)
	}
	for i, w := range want {
		if !strings.HasPrefix(examples[i], w) {
			t.Errorf("example %d is %q, want %q", i, examples[i], w)
		}
	}
}

func TestDifferentColumns(t *testing.T) {
	for name, c := range map[string]struct {
		tsv  string
		want string // the wrong columns
		says string // in one of the examples
	}{
		"the same":                   {"1\tpaid\t3000000001\t12.5\t100\t160\n2\tplaced\t2\t0.1\t200\t\\N\n10\tshipped\t3\t7\t300\t360\n", "", ""},
		"a number that turned":       {"1\tpaid\t-1294967295\t12.5\t100\t160\n", "player_id", "in 1 orders, e.g. order 1 says -1294967295, and MySQL 3000000001"},
		"NULL became 1970":           {"2\tplaced\t2\t0.1\t200\t0\n", "paid_at", "order 2 says 1970-01-01 00:00:00 UTC, and MySQL NULL"},
		"nine hours":                 {"1\tpaid\t3000000001\t12.5\t32500\t160\n", "created_at", "order 1 says 1970-01-01 09:01:40 UTC, and MySQL 1970-01-01 00:01:40 UTC"},
		"cents":                      {"1\tpaid\t3000000001\t12.49\t100\t160\n", "amount", "order 1 says 12.49, and MySQL 12.50"},
		"an old order counts as old": {"1\tplaced\t-5\t1\t1\t1\n", "", ""},
		"the first one by number":    {"10\tshipped\t9\t7\t300\t360\n2\tplaced\t9\t0.1\t200\t\\N\n", "player_id", "in 2 orders, e.g. order 2 says"},
	} {
		wrong, example := differentColumns(testShop(), c.tsv)
		var names, all []string
		for n := range wrong {
			names, all = append(names, n), append(all, example[n])
		}
		if strings.Join(names, " ") != c.want || !strings.Contains(strings.Join(all, "\n"), c.says) {
			t.Errorf("%s: %q wrong, %q", name, names, all)
		}
	}
}

func TestSome(t *testing.T) {
	if got := some(300, 5); !slices.Equal(got, []int{300, 40300, 80300, 120300, 160300}) {
		t.Errorf("got %d", got)
	}
	// Two groups share no order, whatever their size.
	seen := map[int]int{}
	for _, g := range []struct{ group, n int }{{100, 200}, {200, 20}, {300, 5}, {500, 200}} {
		for _, id := range some(g.group, g.n) {
			if was, twice := seen[id]; twice {
				t.Fatalf("order %d is in the groups %d and %d", id, was, g.group)
			}
			seen[id] = g.group
		}
	}
}
