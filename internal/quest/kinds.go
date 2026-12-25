package quest

import "context"

// kind is one way to run and grade a quest. Each lives in a file of its own,
// run_<name>.go, which registers it in init: a new level touches no shared list.
type kind struct {
	play func(*Runner, context.Context, *Quest) (passed bool, sli map[string]float64, err error)
	// facts describe the run in a line each, for quest show.
	facts func(*Run) []string
	// slis are what this kind measures, each with what its target means in
	// plain words, as in plainSLOs.
	slis map[string]string
	// files are the learner's files the run cannot do without.
	files func(*Run) []string
	// trouble says that the run has failures of its own, so that a boss fight
	// needs no chaos.
	trouble bool
}

// kinds are the runs that came after Act 2, by the name in level.yaml. The
// older ones are in Check, runFacts, and TestLevelFiles.
var kinds = map[string]kind{}

// register adds a kind, and the sentences of its SLIs to plainSLOs.
func register(name string, k kind) {
	if _, taken := kinds[name]; taken {
		panic("two kinds of run are called " + name)
	}
	kinds[name] = k
	for sli, says := range k.slis {
		if was, ok := plainSLOs[sli]; ok && was != says {
			panic("two sentences for the SLI " + sli)
		}
		plainSLOs[sli] = says
	}
}
