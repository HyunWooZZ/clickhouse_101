package quest

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"clickhouse101/internal/referee"
)

// TestLevelFiles checks every real level definition for mistakes that would
// otherwise only show up when a learner (or CI) plays the level.
func TestLevelFiles(t *testing.T) {
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	levels, err := LoadLevels(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(levels) == 0 {
		t.Fatal("no levels found")
	}
	exists := func(t *testing.T, id, what, path string) {
		t.Helper()
		if _, err := os.Stat(filepath.Join(root, path)); path == "" || err != nil {
			t.Errorf("%s: %s %q: %v", id, what, path, err)
		}
	}
	knownTypes := []string{"tutorial", "mission", "boss", "quiz", "exploration"}
	seen := map[string]bool{}
	for _, l := range levels {
		t.Run(l.ID, func(t *testing.T) {
			if l.ID == "" || l.Title == "" || l.Book == "" || l.SLA == "" {
				t.Errorf("level needs id, title, book, and sla")
			}
			exists(t, l.ID, "guide", l.Guide)
			sections, err := readNotes(l.NotesPath())
			if err != nil {
				t.Fatalf("notes: %v", err)
			}
			for _, q := range l.Quests {
				if seen[q.ID] || !strings.HasPrefix(q.ID, l.ID+"-") {
					t.Errorf("quest id %s is taken or not of %s", q.ID, l.ID)
				}
				seen[q.ID] = true
				if !slices.Contains(knownTypes, q.Type) {
					t.Errorf("%s: unknown type %q", q.ID, q.Type)
				}
				if q.Points <= 0 || q.Title == "" || q.Goal == "" {
					t.Errorf("%s: needs points, title, and goal", q.ID)
				}
				for _, h := range slices.Concat(q.Predict, q.Answer) {
					if _, ok := sections[h]; !ok {
						t.Errorf("%s: NOTES.md has no section %q", q.ID, h)
					}
				}
				if (q.Type == "mission" || q.Type == "boss") && (len(q.Hints) == 0 || q.Run == nil) {
					t.Errorf("%s: missions and boss fights need hints and a run", q.ID)
				}
				// In a query run, the trouble is a second team with other questions.
				if q.Type == "boss" && len(q.Chaos) == 0 && (q.Run == nil || (len(q.Run.Queries) < 2 && !q.Run.Erase && len(q.Run.Night) == 0 && !kinds[q.Run.Kind].trouble)) {
					t.Errorf("%s: a boss fight needs chaos, or queries that pull in two directions", q.ID)
				}
				for _, s := range q.SLOs {
					known := slices.Concat(referee.SLINames, ChangesSLINames, ClusterSLINames, OncallSLINames)
					if q.Run != nil {
						if k, ok := kinds[q.Run.Kind]; ok {
							known = slices.Collect(maps.Keys(k.slis))
						}
					}
					if !slices.Contains(known, s.SLI) {
						t.Errorf("%s: unknown SLI %q", q.ID, s.SLI)
					}
					if (s.Op != "<=" && s.Op != ">=") || s.Why == "" {
						t.Errorf("%s: SLO %s needs op <= or >= and a why", q.ID, s.SLI)
					}
				}
				if q.Run == nil {
					if len(q.Chaos) > 0 || len(q.SLOs) > 0 {
						t.Errorf("%s: chaos and SLOs need a run", q.ID)
					}
					continue
				}
				r := q.Run
				if k, ok := kinds[r.Kind]; ok {
					for _, f := range k.files(r) {
						exists(t, q.ID, "file", f)
					}
					if r.Timeout.Duration <= 0 || len(q.SLOs) == 0 || len(q.Chaos) > 0 {
						t.Errorf("%s: a %s run needs a timeout and SLOs, and has no chaos", q.ID, r.Kind)
					}
					continue
				}
				if r.Kind != "answers" && r.Kind != "oncall" {
					exists(t, q.ID, "schema", r.Schema)
				}
				switch r.Kind {
				case "load":
					if r.Program != "" {
						exists(t, q.ID, "program", r.Program)
					}
					if r.Totals != "" {
						exists(t, q.ID, "totals", r.Totals)
					}
				case "cluster":
					exists(t, q.ID, "insert", r.Insert)
					loses := slices.ContainsFunc(q.Chaos, func(c ChaosStep) bool { return c.Action == "lose_server" })
					if loses != (r.Runbook != "") {
						t.Errorf("%s: a cluster run needs a runbook if it loses a server, and only then", q.ID)
					}
					if loses {
						exists(t, q.ID, "runbook", r.Runbook)
					}
					if (r.Local == "") != (r.Dashboard == "") {
						t.Errorf("%s: a run on shards needs local and dashboard, others have neither", q.ID)
					}
					if r.Dashboard != "" {
						exists(t, q.ID, "dashboard", r.Dashboard)
					}
				case "oncall":
					exists(t, q.ID, "rules", r.Rules)
					if r.Timeout.Duration <= 0 || len(q.SLOs) == 0 || len(q.Chaos) > 0 {
						t.Errorf("%s: an on-call run needs a timeout and SLOs, and has its own events instead of chaos", q.ID)
					}
					for _, e := range r.Night {
						if ev, ok := nightEvents[e.Event]; !ok || (ev.heal == nil) != e.Harmless {
							t.Errorf("%s: %+v is no event, or not of this kind", q.ID, e)
						}
					}
					continue
				case "shards":
					if len(r.Queries) == 0 || r.Timeout.Duration <= 0 || r.Table == "" || r.Local == "" || len(q.SLOs) == 0 || len(q.Chaos) > 0 {
						t.Errorf("%s: a shards run needs queries, table, local, timeout, and SLOs, and has no chaos", q.ID)
					}
					for _, query := range r.Queries {
						exists(t, q.ID, "query", query.File)
						if query.Truth == "" {
							t.Errorf("%s: %s needs a truth", q.ID, query.File)
						}
					}
					continue
				case "query":
					if len(r.Queries) == 0 || r.Timeout.Duration <= 0 || r.Table == "" || len(q.SLOs) == 0 || len(q.Chaos) > 0 {
						t.Errorf("%s: a query run needs queries, table, timeout, and SLOs, and has no chaos", q.ID)
					}
					for _, query := range r.Queries {
						exists(t, q.ID, "query", query.File)
						if !slices.ContainsFunc(q.SLOs, func(s SLO) bool { return s.SLI == query.SLI }) {
							t.Errorf("%s: no SLO on %s, which %s measures", q.ID, query.SLI, query.File)
						}
					}
					continue
				case "answers":
					if len(r.Answers) == 0 || len(q.Answer) != 1 || r.Timeout.Duration <= 0 {
						t.Errorf("%s: an answers run needs answers, one answer section, and a timeout", q.ID)
					}
					for _, a := range r.Answers {
						if n, _ := noteHeadings(l.NotesPath()); !strings.Contains(n[q.Answer[0]].prompt, a.Key) {
							t.Errorf("%s: NOTES.md does not ask for %q", q.ID, a.Key)
						}
					}
					continue
				case "changes":
					exists(t, q.ID, "totals", r.Totals)
					if r.Timeout.Duration <= 0 || r.Table == "" || len(q.SLOs) == 0 || len(q.Chaos) > 0 {
						t.Errorf("%s: a changes run needs table, timeout, and SLOs, and has no chaos", q.ID)
					}
					continue
				default:
					t.Errorf("%s: unknown run kind %q", q.ID, r.Kind)
				}
				if r.Table == "" || r.Events <= 0 || r.Rate <= 0 || r.Timeout.Duration <= 0 || len(q.SLOs) == 0 {
					t.Errorf("%s: a run needs table, events, rate, timeout, and SLOs", q.ID)
				}
				// Chaos that starts after the last event proves nothing.
				lasts := float64(r.Events) / r.Rate
				for _, c := range q.Chaos {
					if at := c.At.Seconds(); at <= 0 || at+c.For.Seconds() >= lasts {
						t.Errorf("%s: %s at %s does not fit into %.0f s of traffic", q.ID, c.Action, c.At.Duration, lasts)
					}
					switch {
					case (r.Kind == "load" || r.Kind == "cluster") && c.Action == "drop_answers" && c.Count > 0 && c.For.Duration == 0:
					case r.Kind == "load" && c.Action == "kill_server" && c.For.Duration > 0 && c.Count == 0:
					case r.Kind == "cluster" && c.Action == "restart_server" && c.For.Duration > 0 && c.Count == 0:
					// The dead server's session must be over before the new one moves in.
					case r.Kind == "cluster" && c.Action == "lose_server" && c.For.Seconds() >= 7 && c.Count == 0:
					default:
						t.Errorf("%s: a %s run cannot play %+v", q.ID, r.Kind, c)
					}
				}
			}
		})
	}
}

// TestSpoilersStayOut checks that hints and reviews load from spoilers/, and
// that they cannot slip back into level.yaml or name a quest that is gone.
func TestSpoilersStayOut(t *testing.T) {
	const level = "id: L9\nquests:\n  - id: L9-1\n    goal: Do it.\n"
	cases := []struct{ name, level, spoilers, err string }{
		{"in spoilers", level, "L9-1:\n  hints: [First.]\n  review: Done.\n", ""},
		{"hints in level.yaml", level + "    hints: [First.]\n", "{}\n", "hints"},
		{"unknown quest", level, "L9-7:\n  review: Done.\n", "L9-7"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			root := t.TempDir()
			for path, text := range map[string]string{"levels/L9-x/level.yaml": c.level, "spoilers/L9-x.yaml": c.spoilers} {
				p := filepath.Join(root, path)
				if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			levels, err := LoadLevels(root)
			if c.err != "" {
				if err == nil || !strings.Contains(err.Error(), c.err) {
					t.Fatalf("got error %v, want one about %q", err, c.err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if q := levels[0].Quests[0]; len(q.Hints) != 1 || q.Review != "Done." {
				t.Errorf("hints %q and review %q did not load", q.Hints, q.Review)
			}
		})
	}
}

func TestSLOMet(t *testing.T) {
	cases := []struct {
		op     string
		target float64
		v      float64
		want   bool
	}{
		{"<=", 0, 0, true},
		{"<=", 0, 1, false},
		{"<=", 1000, 999.5, true},
		{">=", 1, 1, true},
		{">=", 0.999, 0.998, false},
	}
	for _, c := range cases {
		if got := (SLO{Op: c.op, Target: c.target}).Met(c.v); got != c.want {
			t.Errorf("%v %s %v: got %v, want %v", c.v, c.op, c.target, got, c.want)
		}
	}
}
