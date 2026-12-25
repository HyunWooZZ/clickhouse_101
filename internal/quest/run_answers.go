package quest

import (
	"context"
	"fmt"
	"strings"
	"text/tabwriter"
)

// runAnswers grades what the learner found out about lab.game_events and wrote
// into NOTES.md as "key: value" lines. The right values come from the server
// itself, so they hold for whatever version runs.
func (r *Runner) runAnswers(ctx context.Context, l *Level, q *Quest) (passed, prepared bool, sli map[string]float64, err error) {
	ctx, cancel := context.WithTimeout(ctx, q.Run.Timeout.Duration)
	defer cancel()
	if err := r.Server.Start(ctx); err != nil {
		return false, false, nil, err
	}
	if err := r.prepareDataset(ctx); err != nil {
		return false, false, nil, err
	}
	sections, err := readNotes(l.NotesPath())
	if err != nil {
		return false, false, nil, err
	}
	given := parseAnswers(sections[q.Answer[0]])
	if len(given) == 0 {
		r.printf("🧩 The table lab.game_events is ready. Write what you find under \"## %s\" in %s, then check again.\n", q.Answer[0], rel(r.Root, l.NotesPath()))
		return false, true, nil, nil
	}
	sli = map[string]float64{"completed": 1, "wrong_answers": 0}
	tw := tabwriter.NewWriter(r.Out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "\n   question\tyour answer\t")
	for _, a := range q.Run.Answers {
		want, err := r.Server.Query(ctx, a.SQL, nil)
		if err != nil {
			return false, false, nil, err
		}
		mark := "✅"
		if given[a.Key] != want {
			mark = "❌"
			sli["wrong_answers"]++
		}
		shown := given[a.Key]
		if shown == "" {
			shown = "(missing)"
		}
		fmt.Fprintf(tw, "   %s\t%s\t%s\n", a.Key, shown, mark)
	}
	tw.Flush()
	return r.printSLOs(q, sli), false, sli, nil
}

// parseAnswers reads "key: value" lines, with or without a list marker,
// backticks, and thousands separators.
func parseAnswers(section string) map[string]string {
	out := map[string]string{}
	for _, line := range strings.Split(section, "\n") {
		key, value, ok := strings.Cut(strings.TrimLeft(strings.TrimSpace(line), "-* "), ":")
		value = strings.NewReplacer(",", "", "`", "").Replace(strings.TrimSpace(value))
		if ok && value != "" && !strings.ContainsAny(key, " \t") {
			out[strings.Trim(key, "`")] = value
		}
	}
	return out
}
