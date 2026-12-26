package quest

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"clickhouse101/internal/sim"

	"github.com/twmb/franz-go/pkg/kadm"
)

// TestEventVersions checks both formats of a purchase: version 3 has a price,
// and no field amount that a table could still read.
func TestEventVersions(t *testing.T) {
	ev := sim.Event{EventID: "10-1", Type: sim.Purchase, PlayerID: "p1", Amount: 1200, SchemaVersion: 2, Platform: "pc"}
	for version, want := range map[int]map[string]any{
		2: {"schema_version": 2.0, "amount": 1200.0, "price": nil},
		3: {"schema_version": 3.0, "amount": nil, "price": map[string]any{"amount_micros": 12000000.0, "currency": "USD"}},
	} {
		got := map[string]any{}
		if err := json.Unmarshal(eventJSON(ev, version), &got); err != nil {
			t.Fatal(err)
		}
		if got["event_id"] != "10-1" || got["player_id"] != "p1" {
			t.Errorf("version %d is not the same event: %v", version, got)
		}
		for field, v := range want {
			a, _ := json.Marshal(got[field])
			b, _ := json.Marshal(v)
			if string(a) != string(b) {
				t.Errorf("version %d has %s = %s, want %s", version, field, a, b)
			}
		}
	}
	ev.Type, ev.Amount = sim.Login, 0
	if s := string(eventJSON(ev, 3)); strings.Contains(s, "price") {
		t.Errorf("a login has a price: %s", s)
	}
}

// TestNightIsInTheGuide checks that the guide shows the pipeline that the run of
// L16-3 starts with.
func TestNightIsInTheGuide(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "docs", "levels", "L16-straight-from-kafka.md"))
	if err != nil {
		t.Fatal(err)
	}
	flat := func(s string) string { return strings.Join(strings.Fields(s), " ") }
	for _, statement := range strings.Split(nightSQL, ";\n") {
		if strings.HasPrefix(strings.TrimSpace(statement), "CREATE TABLE studio.game_events") {
			continue // the guide shortens its columns
		}
		if !strings.Contains(flat(string(b)), flat(statement)) {
			t.Errorf("the guide does not show %s", firstLine(strings.TrimSpace(statement)))
		}
	}
}

// TestAllRead checks that the referee does not take "I do not know" for "all is
// read": then it would grade before the last block.
func TestAllRead(t *testing.T) {
	member := []kadm.DescribedGroupMember{{}}
	lag := func(n int64, err error) kadm.GroupLag {
		return kadm.GroupLag{kafkaTopic: {0: {Topic: kafkaTopic, Lag: 0}, 1: {Topic: kafkaTopic, Partition: 1, Lag: n, Err: err}}}
	}
	broken := errors.New("no answer")
	for name, c := range map[string]struct {
		groups  kadm.DescribedGroupLags
		reading bool
		want    bool
	}{
		"at the end":                   {kadm.DescribedGroupLags{"a": {State: "Stable", Members: member, Lag: lag(0, nil)}}, true, true},
		"behind":                       {kadm.DescribedGroupLags{"a": {State: "Stable", Members: member, Lag: lag(7, nil)}}, true, false},
		"a partition does not answer":  {kadm.DescribedGroupLags{"a": {State: "Stable", Members: member, Lag: lag(-1, broken)}}, true, false},
		"offsets do not answer":        {kadm.DescribedGroupLags{"a": {State: "Stable", Members: member, FetchErr: broken}}, true, false},
		"members are changing":         {kadm.DescribedGroupLags{"a": {State: "PreparingRebalance", Members: member, Lag: lag(0, nil)}}, true, false},
		"the reader is not in a group": {kadm.DescribedGroupLags{"a": {State: "Empty", Lag: lag(0, nil)}}, true, false},
		"an old group, left behind": {kadm.DescribedGroupLags{"old": {State: "Empty", Lag: lag(7, nil)},
			"new": {State: "Stable", Members: member, Lag: lag(0, nil)}}, true, true},
		"nobody reads": {kadm.DescribedGroupLags{"old": {State: "Empty", Lag: lag(7, nil)}}, false, true},
	} {
		if got := allRead(c.groups, c.reading); got != c.want {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}
}
