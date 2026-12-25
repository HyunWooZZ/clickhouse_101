package quest

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"text/tabwriter"
	"time"

	"clickhouse101/internal/chaos"
	"clickhouse101/internal/gen"
	"clickhouse101/internal/lab"
	"clickhouse101/internal/ledger"
	"clickhouse101/internal/referee"
	"clickhouse101/internal/sim"
)

// Database is where quests run. It is emptied before every run, so learners
// keep their own tables in "default".
const Database = "studio"

type Runner struct {
	Root   string
	Server *lab.Server
	Out    io.Writer
}

func (r *Runner) printf(format string, a ...any) { fmt.Fprintf(r.Out, format, a...) }

// Check runs one quest and reports whether it passed. prepared reports that
// the quest is waiting for the learner's prediction, which does not count as
// an attempt. Errors are reserved for problems with the environment, not with
// the learner's solution.
func (r *Runner) Check(ctx context.Context, l *Level, q *Quest) (passed, prepared bool, sli map[string]float64, err error) {
	missing, err := missingSections(l.NotesPath(), q.Predict)
	if err != nil {
		return false, false, nil, err
	}
	if len(missing) > 0 {
		r.printf("✋ Write your prediction first: section %[2]s in %[1]s\n", rel(r.Root, l.NotesPath()), quoteAll(missing))
		return false, true, nil, nil
	}
	passed = true
	if q.Run != nil && q.Run.Kind == "answers" {
		return r.runAnswers(ctx, l, q)
	}
	if q.Run != nil {
		play := r.runLoad
		switch q.Run.Kind {
		case "query":
			play = r.runQueries
		case "changes":
			play = r.runChanges
		case "cluster":
			play = r.runCluster
		case "shards":
			play = r.runShards
		case "oncall":
			play = r.runOncall
		}
		if k, ok := kinds[q.Run.Kind]; ok {
			play = func(ctx context.Context, q *Quest) (bool, map[string]float64, error) { return k.play(r, ctx, q) }
		}
		if passed, sli, err = play(ctx, q); err != nil {
			return false, false, nil, err
		}
	}
	missing, err = missingSections(l.NotesPath(), q.Answer)
	if err != nil {
		return false, false, nil, err
	}
	if len(missing) > 0 {
		r.printf("📝 Notes still empty: %s\n", quoteAll(missing))
		passed = false
	}
	return passed, false, sli, nil
}

// prepareTable starts the server and runs the learner's schema in an empty
// database. ok is false when the schema is wrong.
func (r *Runner) prepareTable(ctx context.Context, run *Run) (ok bool, err error) {
	r.printf("🧹 Starting ClickHouse and creating %s.%s from %s\n", Database, run.Table, run.Schema)
	if err := r.Server.Start(ctx); err != nil {
		return false, err
	}
	for _, sql := range []string{"DROP DATABASE IF EXISTS " + Database + " SYNC", "CREATE DATABASE " + Database} {
		if _, err := r.Server.Query(ctx, sql, nil); err != nil {
			return false, err
		}
	}
	if err := r.Server.Script(ctx, filepath.Join(r.Root, run.Schema), Database); err != nil {
		var answer *lab.Error
		if errors.As(err, &answer) {
			r.printf("❌ ClickHouse rejects %s:\n%s\n", run.Schema, err)
			return false, nil
		}
		return false, err
	}
	out, err := r.Server.Query(ctx, "EXISTS TABLE "+Database+"."+run.Table, nil)
	if err != nil {
		return false, err
	}
	if out != "1" {
		r.printf("❌ %s does not create the table %s\n", run.Schema, run.Table)
		return false, nil
	}
	return true, nil
}

// runLoad plays the game servers into the learner's program, causes the
// quest's failures, and compares the ledger with the table.
func (r *Runner) runLoad(ctx context.Context, q *Quest) (bool, map[string]float64, error) {
	run := q.Run
	runDir := filepath.Join(r.Root, ".quest", "runs", q.ID)
	if err := os.MkdirAll(runDir, 0o755); err != nil {
		return false, nil, err
	}
	var bin string
	if run.Program != "" {
		var ok bool
		if bin, ok = r.build(ctx, q); !ok {
			return false, nil, nil
		}
	}
	if ok, err := r.prepareTable(ctx, run); !ok || err != nil {
		return false, nil, err
	}
	// Whatever happens, leave a running server behind.
	defer r.Server.Start(context.WithoutCancel(ctx))
	front, err := newProxy(r.Server.URL())
	if err != nil {
		return false, nil, err
	}
	defer front.Close()

	ledgerPath := filepath.Join(runDir, "ledger.csv")
	lw, err := ledger.Open(ledgerPath)
	if err != nil {
		return false, nil, err
	}
	board, err := chaos.NewBoard(chaos.Dials{Rate: run.Rate, SchemaVersion: 2})
	if err != nil {
		return false, nil, err
	}

	if run.Totals != "" {
		// Merges would sometimes hide a query that forgets to add up.
		if _, err := r.Server.Query(ctx, "SYSTEM STOP MERGES", nil); err != nil {
			return false, nil, err
		}
		defer r.Server.Query(context.WithoutCancel(ctx), "SYSTEM START MERGES", nil)
	}

	runCtx, cancel := context.WithTimeout(ctx, run.Timeout.Duration)
	defer cancel()
	r.printf("🎮 Running: %s events at %s/s (time limit %s)\n", thousands(run.Events), thousands(int64(run.Rate)), run.Timeout.Duration)
	var in *feed
	if run.Program == "" {
		in = r.startLoader(runCtx, front.URL(), run)
	} else if in, err = r.startProgram(runCtx, bin, front.URL(), run); err != nil {
		return false, nil, err
	}

	// The clock and the chaos start with the game, not while a JVM starts.
	select {
	case <-in.ready:
	case err := <-in.done:
		in.done <- err
	case <-runCtx.Done():
	}
	start := time.Now()
	game := gen.New(sim.NewWorld(run.Seed, 10000, 8), board, in.sink, lw)
	served := make(chan error, 1)
	go func() {
		game.Run(runCtx, run.Events)
		in.close()
		served <- lw.Close()
	}()
	stale := newStaleness(r.Server, Database+"."+run.Table, game.LastEvent)
	watched := make(chan struct{})
	watchCtx, stopWatch := context.WithCancel(ctx)
	defer stopWatch()
	go func() { defer close(watched); stale.watch(watchCtx) }()
	chaosDone := make(chan error, 1)
	go func() { chaosDone <- r.chaos(runCtx, q.Chaos, start, front) }()

	waitErr := <-in.done
	elapsed := time.Since(start)
	timedOut := errors.Is(runCtx.Err(), context.DeadlineExceeded)
	cancel()
	if err := <-served; err != nil {
		return false, nil, err
	}
	if err := <-chaosDone; err != nil {
		return false, nil, err
	}
	stopWatch()
	<-watched

	completed := 0.0
	switch {
	case timedOut:
		r.printf("⏰ Stopped: did not finish within %s.\n", run.Timeout.Duration)
	case waitErr != nil:
		r.printf("⚠️  The loader ended with an error: %v\n", waitErr)
	default:
		r.printf("🏁 The loader finished (%s)\n", elapsed.Round(100*time.Millisecond))
		completed = 1
	}

	r.printf("⚖️  Grading: comparing the ledger with the table\n")
	if err := r.Server.Start(ctx); err != nil {
		return false, nil, err
	}
	// Rows the server still buffers belong to the program that sent them: if
	// it said it was done, they are in the table a moment later.
	if _, err := r.Server.Query(ctx, "SYSTEM FLUSH ASYNC INSERT QUEUE", nil); err != nil {
		return false, nil, err
	}
	rep, err := referee.CheckTable(ctx, r.Server, Database+"."+run.Table, ledgerPath)
	if err != nil {
		var answer *lab.Error
		if !errors.As(err, &answer) {
			return false, nil, err
		}
		r.printf("❌ The referee cannot read event_id from %s: %v\n", run.Table, err)
		return false, nil, nil
	}
	if rep.SLI["inserted_parts"], err = referee.InsertedParts(ctx, r.Server, Database, run.Table); err != nil {
		return false, nil, err
	}
	rep.SLI["completed"] = completed
	rep.SLI["max_staleness_seconds"] = stale.max.Seconds()
	r.printf("\n   handed over %s · rows in the table %s · lost %s · duplicates %s\n", thousands(int64(rep.Expected)),
		thousands(int64(rep.Rows)), thousands(int64(rep.SLI["lost_rows"])), thousands(int64(rep.SLI["duplicate_rows"])))
	if len(rep.LostSample) > 0 {
		r.printf("   lost, e.g.: %s\n", strings.Join(rep.LostSample, ", "))
	}
	if run.Totals != "" {
		if err := r.checkTotals(ctx, run, rep.SLI); err != nil {
			return false, nil, err
		}
	}
	return r.printSLOs(q, rep.SLI), rep.SLI, nil
}

// checkTotals runs the learner's query on the totals and compares it with
// what the events themselves say.
func (r *Runner) checkTotals(ctx context.Context, run *Run, sli map[string]float64) error {
	want, err := r.Server.Query(ctx, fmt.Sprintf(referee.TotalsSQL, Database+"."+run.Table), nil)
	if err != nil {
		return err
	}
	b, err := os.ReadFile(filepath.Join(r.Root, run.Totals))
	if err != nil {
		return err
	}
	got, cost, err := r.costOf(ctx, string(b))
	var answer *lab.Error
	if err != nil && !errors.As(err, &answer) {
		return err
	}
	if err == nil {
		var revenue, buyers int
		if revenue, buyers, err = referee.CompareTotals(got, want); err == nil {
			sli["wrong_revenue"], sli["wrong_buyers"], sli["totals_read_rows"] = float64(revenue), float64(buyers), cost.rows
			r.printf("   slots with purchases %d · with wrong revenue %d · with wrong buyers %d\n", strings.Count(want, "\n")+1, revenue, buyers)
			return nil
		}
	}
	r.printf("❌ %s: %s\n", run.Totals, firstLine(err.Error()))
	return nil
}

// chaos causes the quest's failures at their times. It returns when they are
// over, or early when the run ends; an error means the lab failed, not the
// learner.
func (r *Runner) chaos(ctx context.Context, steps []ChaosStep, start time.Time, front *proxy) error {
	for _, s := range steps {
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(time.Until(start.Add(s.At.Duration))):
		}
		at := func() time.Duration { return time.Since(start).Round(time.Second) }
		switch s.Action {
		case "drop_answers":
			front.DropAnswers(s.Count)
			r.printf("💥 t+%s the network drops the answers to the next %d INSERTs\n", at(), s.Count)
		case "kill_server":
			kill, err := r.Server.Killer()
			if err != nil {
				return fmt.Errorf("crash the server: %w", err)
			}
			crashed := make(chan error, 1)
			front.AfterNextAck(func() { crashed <- kill() })
			select {
			case <-ctx.Done():
				return nil
			case err := <-crashed:
				if err != nil {
					return fmt.Errorf("crash the server: %w", err)
				}
			}
			r.printf("💥 t+%s ClickHouse crashed (SIGKILL); it starts again in %s\n", at(), s.For.Duration)
			time.Sleep(s.For.Duration)
			if err := r.Server.Start(context.WithoutCancel(ctx)); err != nil {
				return err
			}
			r.printf("💚 t+%s ClickHouse is back\n", at())
		default:
			return fmt.Errorf("unknown chaos action %q", s.Action)
		}
	}
	return nil
}

// staleness measures how far the table is behind the game, from outside: the
// age of the newest event a reader sees while newer ones were handed over.
type staleness struct {
	server *lab.Server
	table  string
	last   func() int64 // event_time (Unix ms) of the newest event handed over
	first  atomic.Int64
	seen   int64
	max    time.Duration
}

func newStaleness(s *lab.Server, table string, last func() int64) *staleness {
	return &staleness{server: s, table: table, last: last}
}

func (s *staleness) watch(ctx context.Context) {
	for t := time.NewTicker(250 * time.Millisecond); ; {
		select {
		case <-ctx.Done():
			t.Stop()
			return
		case <-t.C:
		}
		handed := s.last()
		if handed == 0 {
			continue
		}
		s.first.CompareAndSwap(0, handed)
		qctx, cancel := context.WithTimeout(ctx, 2*time.Second)
		out, err := s.server.Query(qctx, "SELECT toUnixTimestamp64Milli(max(event_time)::DateTime64(3)) FROM "+s.table, nil)
		cancel()
		if ctx.Err() != nil {
			return
		}
		if err == nil { // while the server is down, readers see nothing new
			if v, err := strconv.ParseInt(out, 10, 64); err == nil {
				s.seen = max(s.seen, v)
			}
		}
		s.observe(time.Now(), handed)
	}
}

func (s *staleness) observe(now time.Time, handed int64) {
	if s.seen >= handed {
		return
	}
	s.max = max(s.max, now.Sub(time.UnixMilli(max(s.seen, s.first.Load()))))
}

func (r *Runner) printSLOs(q *Quest, sli map[string]float64) bool {
	all := append([]SLO{completedSLO}, q.SLOs...)
	tw := tabwriter.NewWriter(r.Out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "\n   SLI\tmeasured\tSLO\tresult")
	passed := true
	for _, s := range all {
		v, measured := sli[s.SLI]
		ok := measured && s.Met(v)
		passed = passed && ok
		mark := "✅"
		if !ok {
			mark = "❌"
		}
		fmt.Fprintf(tw, "   %s\t%s\t%s %s\t%s\n", s.SLI, fmtNum(v, s.Unit), s.Op, fmtNum(s.Target, s.Unit), mark)
	}
	tw.Flush()
	return passed
}

func fmtNum(v float64, unit string) string {
	s := strconv.FormatFloat(v, 'f', -1, 64)
	if v != float64(int64(v)) {
		s = strconv.FormatFloat(v, 'f', 1, 64)
	}
	if unit != "" {
		s += " " + unit
	}
	return s
}

func quoteAll(xs []string) string {
	q := make([]string, len(xs))
	for i, x := range xs {
		q[i] = "\"## " + x + "\""
	}
	return strings.Join(q, ", ")
}

func rel(root, p string) string {
	if r, err := filepath.Rel(root, p); err == nil {
		return r
	}
	return p
}
