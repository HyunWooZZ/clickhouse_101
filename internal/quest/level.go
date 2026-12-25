// Package quest loads level definitions, runs quests against the lab's
// ClickHouse server, and keeps the learner's progress.
package quest

import (
	"bytes"
	"cmp"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

type Level struct {
	ID    string `yaml:"id"`
	Title string `yaml:"title"`
	Act   int    `yaml:"act"`
	Book  string `yaml:"book"`
	Guide string `yaml:"guide"`
	Notes string `yaml:"notes"`
	// SLA is the promise Partition Studio makes to another team in the story.
	// Quest SLOs are the internal targets that keep that promise.
	SLA    string  `yaml:"sla"`
	Quests []Quest `yaml:"quests"`

	dir string
}

type Quest struct {
	ID     string `yaml:"id"`
	Type   string `yaml:"type"` // tutorial | mission | boss | quiz | exploration
	Title  string `yaml:"title"`
	Goal   string `yaml:"goal"`
	Points int    `yaml:"points"`
	// Read lists the guide's headings to read before this quest, without the
	// leading #s.
	Read []string `yaml:"read"`
	// Steps split a mission into parts a learner can finish one at a time.
	Steps []Step `yaml:"steps"`
	// Predict lists NOTES.md sections that must be written before a run.
	Predict []string `yaml:"predict"`
	// Answer lists NOTES.md sections that must be written to pass.
	Answer []string    `yaml:"answer"`
	Run    *Run        `yaml:"run"`
	SLOs   []SLO       `yaml:"slos"`
	Chaos  []ChaosStep `yaml:"chaos"`
	// Hints and Review live in spoilers/<level>.yaml, so that a learner who
	// opens level.yaml does not read them by accident.
	Hints  []string `yaml:"-"`
	Review string   `yaml:"-"`
}

// Run describes how to execute the learner's program.
//
// Kind "load" (the default): quest runs the learner's Schema in an empty
// database Database and starts Program with -url -database -table. The program
// reads the game servers' events on standard input and stores them in Table.
// The referee compares the ledger with the table. Without Program, quest loads
// the events itself. With Totals, the learner's query on totals that a
// materialized view keeps, the referee also compares those with the events.
//
// Kind "query": quest runs Schema, fills Table with a month of events
// (DatasetRows), and runs Queries on it. Graded by the rows each query reads,
// the table's size, and whether the answers are right.
//
// Kind "changes": quest runs Schema and sends changes to orders into Table,
// some of them late, and with Erase also requests to delete an order. The
// learner's query Totals must show the right revenue per day, before and after
// parts are merged.
//
// Kind "cluster": quest starts three empty servers, runs Schema on the first,
// and sends the game's events to one server after another with the learner's
// statement Insert. When a server is lost for good, a new one with an empty
// disk takes its place, and quest runs the learner's Runbook. Graded by what
// each server's table holds. With Local, the servers are three shards: Table is
// distributed over the tables Local, and while the game runs, quest keeps
// asking the learner's query Dashboard how many events there are.
//
// Kind "shards": quest runs Schema on the first of three shards, fills Table
// with ShardRows events, and runs Queries on it. Graded by how evenly the rows
// are spread over the tables Local, whether the answers are right, and how many
// servers a query asks.
//
// Kind "oncall": quest runs three servers and Prometheus with the learner's
// alerting Rules, and causes the events of Night one after another. Graded by
// the incidents nobody was paged for, the pages for nothing, and how long the
// slowest page took.
//
// The kinds that came later say what they do in their own file, run_<kind>.go.
//
// Kind "answers": the learner looks into lab.game_events and writes what they
// find into the quest's Answer section; quest asks the server for the truth.
type Run struct {
	Kind    string `yaml:"kind"`
	Program string `yaml:"program"`
	// Schema is the learner's SQL file that creates Table.
	Schema  string   `yaml:"schema"`
	Table   string   `yaml:"table"`
	Events  int64    `yaml:"events"`
	Rate    float64  `yaml:"rate"`
	Seed    int64    `yaml:"seed"`
	Timeout Duration `yaml:"timeout"`
	Totals  string   `yaml:"totals"`
	Queries []Query  `yaml:"queries"`
	Erase   bool     `yaml:"erase"`
	Insert  string   `yaml:"insert"`
	Runbook string   `yaml:"runbook"`
	// Local is the table on each shard that holds the rows.
	Local     string `yaml:"local"`
	Dashboard string `yaml:"dashboard"`

	Rules   string       `yaml:"rules"`
	Night   []NightEvent `yaml:"night"`
	Answers []Answer     `yaml:"answers"`

	// Files are the learner's files of a newer kind, by what the kind calls
	// them, and Stage is which of its situations it plays, if it has several.
	Files map[string]string `yaml:"files"`
	Stage string            `yaml:"stage"`
}

// Answer is one question of an answers run: the learner writes "Key: value",
// and SQL returns the right value.
type Answer struct {
	Key string `yaml:"key"`
	SQL string `yaml:"sql"`
}

// Query is a query of a query or shards run; SLI names the rows it reads, or
// the servers it asks. Truth is the query for the right answer, for a File that
// is the learner's to change.
type Query struct {
	File  string `yaml:"file"`
	SLI   string `yaml:"sli"`
	Truth string `yaml:"truth"`
}

// Step is one part of a quest. Its code is marked TODO(<quest ID><step ID>),
// like TODO(L3-2b), and its SLOs (names of the quest's SLIs) tell the learner
// when it is done. SLOs no step names must hold in every step.
type Step struct {
	ID    string   `yaml:"id"`
	Title string   `yaml:"title"`
	SLOs  []string `yaml:"slos"`
}

// completedSLO is graded in every run, on top of the quest's own SLOs.
var completedSLO = SLO{SLI: "completed", Op: ">=", Target: 1, Why: "exits without error within the time limit"}

// SLO is one objective on one SLI measured by the referee.
type SLO struct {
	SLI    string  `yaml:"sli"`
	Op     string  `yaml:"op"` // "<=" or ">="
	Target float64 `yaml:"target"`
	Unit   string  `yaml:"unit"`
	Why    string  `yaml:"why"`

	says string // the sentence of the quest's kind of run, if it has one
}

func (s SLO) Met(v float64) bool {
	if s.Op == ">=" {
		return v >= s.Target
	}
	return v <= s.Target
}

// ChaosStep is one failure quest causes while the learner's program runs.
//
// drop_answers: the server stores the next Count INSERTs, but the program never
// hears about it: the connection ends without an answer. The same in cluster
// runs.
//
// kill_server: the server crashes (SIGKILL) right after it acknowledged an
// INSERT, and starts again after For.
//
// restart_server (cluster runs): server 2 crashes and starts again after For.
//
// lose_server (cluster runs): server 1 crashes right after it acknowledged an
// INSERT, while the link to the others is slow, and its disk is gone. After
// For, a new server 1 with an empty disk is up.
type ChaosStep struct {
	At     Duration `yaml:"at"`
	Action string   `yaml:"action"`
	Count  int      `yaml:"count"`
	For    Duration `yaml:"for"`
}

type Duration struct{ time.Duration }

func (d *Duration) UnmarshalYAML(n *yaml.Node) error {
	v, err := time.ParseDuration(n.Value)
	d.Duration = v
	return err
}

// decodeStrict rejects fields v does not have: a misspelled one, or hints and
// reviews put back into level.yaml.
func decodeStrict(b []byte, v any) error {
	d := yaml.NewDecoder(bytes.NewReader(b))
	d.KnownFields(true)
	return d.Decode(v)
}

// loadSpoilers fills in the quests' hints and reviews from path, which holds
// them by quest ID.
func (l *Level) loadSpoilers(path string) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	spoilers := map[string]struct {
		Hints  []string `yaml:"hints"`
		Review string   `yaml:"review"`
	}{}
	if err := decodeStrict(b, &spoilers); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	for i := range l.Quests {
		q := &l.Quests[i]
		if q.Run != nil {
			for j := range q.SLOs {
				q.SLOs[j].says = kinds[q.Run.Kind].slis[q.SLOs[j].SLI]
			}
		}
		q.Hints, q.Review = spoilers[q.ID].Hints, spoilers[q.ID].Review
		delete(spoilers, q.ID)
	}
	for id := range spoilers {
		return fmt.Errorf("%s: %s has no quest %q", path, l.ID, id)
	}
	return nil
}

// LoadLevels reads every levels/*/level.yaml under root, with its hints and
// reviews from spoilers/, ordered by level number (L2 before L10).
func LoadLevels(root string) ([]*Level, error) {
	paths, err := filepath.Glob(filepath.Join(root, "levels", "*", "level.yaml"))
	if err != nil {
		return nil, err
	}
	var levels []*Level
	for _, p := range paths {
		b, err := os.ReadFile(p)
		if err != nil {
			return nil, err
		}
		var l Level
		if err := decodeStrict(b, &l); err != nil {
			return nil, fmt.Errorf("%s: %w", p, err)
		}
		l.dir = filepath.Dir(p)
		if err := l.loadSpoilers(filepath.Join(root, "spoilers", filepath.Base(l.dir)+".yaml")); err != nil {
			return nil, err
		}
		levels = append(levels, &l)
	}
	// IDs are "L<n>" without leading zeros, so a shorter ID is a smaller number.
	slices.SortFunc(levels, func(a, b *Level) int {
		return cmp.Or(cmp.Compare(len(a.ID), len(b.ID)), strings.Compare(a.ID, b.ID))
	})
	return levels, nil
}

// Find returns the quest with the given ID and its level.
func Find(levels []*Level, id string) (*Level, *Quest, error) {
	for _, l := range levels {
		for i := range l.Quests {
			if strings.EqualFold(l.Quests[i].ID, id) {
				return l, &l.Quests[i], nil
			}
		}
	}
	return nil, nil, fmt.Errorf("no quest %q (see `quest status`)", id)
}

func (l *Level) NotesPath() string { return filepath.Join(l.dir, l.Notes) }
