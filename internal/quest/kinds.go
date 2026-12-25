package quest

import "context"

// kind is one way to run and grade a quest.
type kind struct {
	play func(*Runner, context.Context, *Quest) (passed bool, sli map[string]float64, err error)
	// facts describe the run in a line each, for quest show.
	facts func(*Run) []string
	// slis are what only this kind measures.
	slis []string
	// files are the learner's files the run cannot do without.
	files func(*Run) []string
	// trouble says that the run has failures of its own, so that a boss fight
	// needs no chaos.
	trouble bool
}

// kinds are the runs that came after Act 2, by the name in level.yaml. The
// older ones are in Check, runFacts, and TestLevelFiles.
var kinds = map[string]kind{
	"retention": {
		play:  (*Runner).runRetention,
		facts: func(*Run) []string { return []string{thousands(retentionRows) + " events of the last 60 days"} },
		slis:  []string{"missing_purchases", "overdue_events"},
		files: func(r *Run) []string { return []string{r.Schema} },
	},
	"diskfull": {
		play: (*Runner).runDiskFull,
		facts: func(*Run) []string {
			return []string{"four months of events, " + thousands(diskMonthRows) + " each", "a disk of its own, full", "an INSERT three times a second"}
		},
		slis:    []string{"wrong_purchases", "missing_events", "blocked_seconds", "free_mb"},
		files:   func(r *Run) []string { return []string{r.Runbook} },
		trouble: true,
	},
}
