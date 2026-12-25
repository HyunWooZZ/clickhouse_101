package quest

import (
	"maps"
	"slices"
	"testing"
)

func TestGradeStuck(t *testing.T) {
	missing := func(ids ...string) map[string]string {
		m := map[string]string{}
		for _, id := range ids {
			m[id] = "7"
		}
		return m
	}
	healthy := stuckServer{exists: true, missing: missing()}
	cases := []struct {
		name    string
		servers []stuckServer
		want    map[string]float64 // the others are 0
	}{
		{"healthy", []stuckServer{healthy, healthy, healthy}, nil},
		{"one lacks a purchase", []stuckServer{healthy, {exists: true, missing: missing("a")}, healthy}, map[string]float64{"stuck_servers": 1}},
		{"nobody has it", []stuckServer{{exists: true, missing: missing("a")}, {exists: true, missing: missing("a")}}, map[string]float64{"lost_purchases": 1}},
		{"each lacks another one", []stuckServer{{exists: true, missing: missing("a", "b")}, {exists: true, missing: missing("b", "c")}}, map[string]float64{"lost_purchases": 1, "stuck_servers": 2}},
		{"read-only", []stuckServer{healthy, {exists: true, readonly: true, missing: missing()}}, map[string]float64{"stuck_servers": 1}},
		{"no table", []stuckServer{healthy, {}}, map[string]float64{"stuck_servers": 1}},
		{"the worst server counts", []stuckServer{{exists: true, doubled: 1, wrong: 5}, {exists: true, doubled: 3, erased: 2, unfinished: 1}},
			map[string]float64{"doubled_purchases": 3, "wrong_amounts": 5, "erased_player_rows": 2, "unfinished_mutations": 1}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			for sli, got := range gradeStuck(c.servers) {
				if got != c.want[sli] {
					t.Errorf("%s is %v, want %v", sli, got, c.want[sli])
				}
			}
		})
	}
	if got := gradeStuck([]stuckServer{healthy}); !maps.Equal(got, gradeStuck([]stuckServer{healthy, healthy})) {
		t.Errorf("one healthy server gives %v", got)
	}
}

func TestBatchesOf(t *testing.T) {
	got := batchesOf(map[string]string{"a": "21", "b": "3", "c": "21", "d": ""})
	if want := []string{"3", "21"}; !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}
