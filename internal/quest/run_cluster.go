package quest

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"clickhouse101/internal/chaos"
	"clickhouse101/internal/gen"
	"clickhouse101/internal/lab"
	"clickhouse101/internal/ledger"
	"clickhouse101/internal/referee"
	"clickhouse101/internal/sim"
)

// ClusterSLINames lists what only cluster runs measure.
var ClusterSLINames = []string{"incomplete_servers", "undercounts", "largest_shard_pct", "player_page_servers"}

const (
	// insertTry is how long the loader waits for one server's answer before it
	// takes the batch to the next.
	insertTry = 8 * time.Second
	// slowLink is how long the link between the servers stalls before a server
	// is lost: an INSERT that waits for a second copy is not answered in it,
	// one that does not is.
	slowLink = time.Second
)

// clusterRun is the state of one cluster run.
type clusterRun struct {
	r     *Runner
	c     *lab.Cluster
	run   *Run
	table string // with its database

	refusals map[int]string // by server, why it gave no OK; only the loader uses it

	mu sync.Mutex
	// lose is set once the next batch for server 1 is to be its last. It gets
	// the result.
	lose chan error
	// drop is how many answers to INSERTs the loader will not hear.
	drop int

	// Only with shards: what the loader heard OK for, and what the dashboard
	// made of it.
	acked                          atomic.Int64
	answers, refused, undercounted atomic.Int64
	worst                          sync.Once
}

// sharded reports whether each server holds a part of the rows, not a copy.
func (x *clusterRun) sharded() bool { return x.run.Local != "" }

// runCluster plays the game into three servers that start empty, breaks them,
// and compares each server's table with the ledger and with the others'.
func (r *Runner) runCluster(ctx context.Context, q *Quest) (bool, map[string]float64, error) {
	run := q.Run
	runDir := filepath.Join(r.Root, ".quest", "runs", q.ID)
	if err := os.MkdirAll(runDir, 0o755); err != nil {
		return false, nil, err
	}
	insert, err := insertStatement(filepath.Join(r.Root, run.Insert))
	if err != nil {
		r.printf("❌ %s: %v\n", run.Insert, err)
		return false, nil, nil
	}
	x := &clusterRun{r: r, c: lab.NewCluster(r.Root), run: run, table: Database + "." + run.Table, refusals: map[int]string{}}
	r.printf("🧹 Starting three servers with empty disks and running %s on server 1\n", run.Schema)
	if err := x.c.Reset(ctx); err != nil {
		return false, nil, err
	}
	// Whatever happens, leave three running servers behind.
	defer x.c.Start(context.WithoutCancel(ctx))
	if ok, err := x.prepare(ctx); !ok || err != nil {
		return false, nil, err
	}

	ledgerPath := filepath.Join(runDir, "ledger.csv")
	lw, err := ledger.Open(ledgerPath)
	if err != nil {
		return false, nil, err
	}
	board, err := chaos.NewBoard(chaos.Dials{Rate: run.Rate, SchemaVersion: 2})
	if err != nil {
		return false, nil, err
	}
	runCtx, cancel := context.WithTimeout(ctx, run.Timeout.Duration)
	defer cancel()
	r.printf("🎮 Running: %s events at %s/s, a batch a second to one server after another (time limit %s)\n",
		thousands(run.Events), thousands(int64(run.Rate)), run.Timeout.Duration)
	events := make(chan []byte, 1000)
	loaded := make(chan error, 1)
	turn := 0
	go func() {
		loaded <- batches(runCtx, events, func(batch string) error {
			turn++
			return x.store(runCtx, insert, batch, turn-1)
		})
	}()
	start := time.Now()
	game := gen.New(sim.NewWorld(run.Seed, 10000, 8), board, chanSink(events), lw)
	served := make(chan error, 1)
	go func() {
		game.Run(runCtx, run.Events)
		close(events)
		served <- lw.Close()
	}()
	// Server 3 is never broken: what its readers see is the table's fault.
	reader := x.c.Servers[2]
	if x.sharded() {
		reader = x.c.Servers[0] // it asks the others
	}
	stale := newStaleness(reader, x.table, game.LastEvent)
	watched := make(chan struct{})
	watchCtx, stopWatch := context.WithCancel(ctx)
	defer stopWatch()
	go func() { defer close(watched); stale.watch(watchCtx) }()
	chaosDone := make(chan error, 1)
	go func() { chaosDone <- x.chaos(runCtx, q.Chaos, start) }()
	looked := make(chan struct{})
	go func() { defer close(looked); x.watchDashboard(watchCtx) }()

	loadErr := <-loaded
	elapsed := time.Since(start)
	timedOut := errors.Is(runCtx.Err(), context.DeadlineExceeded)
	// A new server may still be moving in; its time counts, too.
	if err := <-chaosDone; err != nil {
		return false, nil, err
	}
	cancel()
	if err := <-served; err != nil {
		return false, nil, err
	}
	stopWatch()
	<-watched
	<-looked
	if err := ctx.Err(); err != nil {
		return false, nil, err
	}

	sli := map[string]float64{"max_staleness_seconds": stale.max.Seconds()}
	switch {
	case timedOut:
		r.printf("⏰ Stopped: did not finish within %s.\n", run.Timeout.Duration)
	case loadErr != nil:
		return false, nil, loadErr
	default:
		r.printf("🏁 Every batch was acknowledged (%s)\n", elapsed.Round(100*time.Millisecond))
		sli["completed"] = 1
	}
	if err := x.c.Start(ctx); err != nil {
		return false, nil, err
	}
	if err := x.grade(ctx, ledgerPath, sli); err != nil {
		var answer *lab.Error
		if !errors.As(err, &answer) {
			return false, nil, err
		}
		r.printf("❌ The referee cannot read event_id from %s: %v\n", run.Table, firstLine(err.Error()))
		return false, nil, nil
	}
	return r.printSLOs(q, sli), sli, nil
}

// insertStatement reads the learner's INSERT, which the loader sends with
// every batch.
func insertStatement(path string) (string, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	sql := strings.TrimRight(string(b), " \t\r\n;")
	bare := strings.ToUpper(strings.Join(strings.Fields(regexp.MustCompile(`(?m)--.*$`).ReplaceAllString(sql, "")), " "))
	if !strings.HasPrefix(bare, "INSERT INTO ") || !strings.HasSuffix(bare, " FORMAT JSONEACHROW") {
		return "", errors.New("want one INSERT INTO ... FORMAT JSONEachRow, with any SETTINGS before FORMAT")
	}
	return sql, nil
}

// prepare runs the learner's schema on server 1. ok is false when it does not
// give every server the table.
func (x *clusterRun) prepare(ctx context.Context) (ok bool, err error) {
	for _, s := range x.c.Servers {
		if _, err := s.Query(ctx, "CREATE DATABASE IF NOT EXISTS "+Database, nil); err != nil {
			return false, err
		}
	}
	if err := x.c.Servers[0].Script(ctx, filepath.Join(x.r.Root, x.run.Schema), Database); err != nil {
		var answer *lab.Error
		if !errors.As(err, &answer) {
			return false, err
		}
		x.r.printf("❌ ClickHouse rejects %s:\n%s\n", x.run.Schema, err)
		return false, nil
	}
	for i, s := range x.c.Servers {
		for _, table := range []string{x.run.Table, x.run.Local} {
			if table == "" {
				continue
			}
			out, err := s.Query(ctx, "EXISTS TABLE "+Database+"."+table, nil)
			if err != nil {
				return false, err
			}
			if out != "1" {
				x.r.printf("❌ Server %d has no table %s. %s runs on server 1 only: what tells the others?\n", i+1, table, x.run.Schema)
				return false, nil
			}
		}
	}
	return true, nil
}

// store sends one batch, unchanged, to one server after another until one
// acknowledges it, starting with the turn's.
func (x *clusterRun) store(ctx context.Context, insert, batch string, turn int) error {
	for try := 0; ; try++ {
		i := (turn + try) % lab.Size
		err := x.insert(ctx, i, insert, batch)
		if err == nil {
			delete(x.refusals, i)
			x.acked.Add(int64(strings.Count(batch, "\n")))
			x.askDashboard(ctx)
			return nil
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		// Say it once per outage, not with every batch.
		if why := short(err.Error()); x.refusals[i] != why {
			x.refusals[i] = why
			x.r.printf("   loader: no OK from server %d (%s), trying the next one\n", i+1, why)
		}
		if try%lab.Size == lab.Size-1 { // every server refused
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(300 * time.Millisecond):
			}
		}
	}
}

// insert sends a batch to server i. If that server is to be lost, this is the
// last batch it takes, and the crash comes before the loader hears the answer
// that it already has.
func (x *clusterRun) insert(ctx context.Context, i int, insert, batch string) error {
	s := x.c.Servers[i]
	ctx, cancel := context.WithTimeout(ctx, insertTry)
	defer cancel()
	target := s.URL() + "/?" + url.Values{
		"database":                         {Database},
		"query":                            {insert},
		"async_insert":                     {"0"},
		"date_time_input_format":           {"best_effort"},
		"input_format_skip_unknown_fields": {"1"},
	}.Encode()
	x.mu.Lock()
	lose := x.lose
	if i == 0 {
		x.lose = nil
	}
	x.mu.Unlock()
	if i != 0 || lose == nil {
		err := post(ctx, target, batch)
		x.mu.Lock()
		defer x.mu.Unlock()
		if err == nil && x.drop > 0 {
			x.drop--
			return errors.New("no answer")
		}
		return err
	}

	kill, err := s.Killer()
	if err != nil {
		lose <- err
		return err
	}
	// Without this the other servers fetch a part within milliseconds, and an
	// INSERT that does not wait for them would survive by luck. A table that
	// is not replicated has nothing to stop, and refuses.
	s.Query(ctx, "SYSTEM STOP REPLICATED SENDS "+x.table, nil)
	answer := make(chan error, 1)
	go func() { answer <- post(ctx, target, batch) }()
	select {
	case err = <-answer:
	case <-time.After(slowLink):
		s.Query(ctx, "SYSTEM START REPLICATED SENDS "+x.table, nil)
		err = <-answer
	}
	if dead := kill(); dead != nil {
		lose <- dead
		return dead
	}
	lose <- s.Destroy()
	return err
}

// chaos causes the quest's failures. Unlike in a load run it always ends what
// it began, so that the run ends with three servers.
func (x *clusterRun) chaos(ctx context.Context, steps []ChaosStep, start time.Time) error {
	at := func() time.Duration { return time.Since(start).Round(time.Second) }
	for _, step := range steps {
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(time.Until(start.Add(step.At.Duration))):
		}
		switch step.Action {
		case "drop_answers":
			x.mu.Lock()
			x.drop += step.Count
			x.mu.Unlock()
			x.r.printf("💥 t+%s the network drops the answers to the next %d INSERTs\n", at(), step.Count)
		case "restart_server":
			s := x.c.Servers[1]
			if err := s.Kill(); err != nil {
				return fmt.Errorf("crash server 2: %w", err)
			}
			x.r.printf("💥 t+%s server 2 crashed (SIGKILL); it starts again in %s, with its disk\n", at(), step.For.Duration)
			time.Sleep(step.For.Duration)
			if err := s.Start(context.WithoutCancel(ctx)); err != nil {
				return err
			}
			x.r.printf("💚 t+%s server 2 is back\n", at())
		case "lose_server":
			lost := make(chan error, 1)
			x.mu.Lock()
			x.lose = lost
			x.mu.Unlock()
			select {
			case <-ctx.Done():
				return nil
			case err := <-lost:
				if err != nil {
					return fmt.Errorf("lose server 1: %w", err)
				}
			}
			x.r.printf("💥 t+%s server 1 is gone for good, and its disk with it; a new one comes in %s\n", at(), step.For.Duration)
			time.Sleep(step.For.Duration)
			if err := x.waitForgotten(ctx); err != nil {
				return err
			}
			if err := x.moveIn(context.WithoutCancel(ctx), at); err != nil {
				return err
			}
		default:
			return fmt.Errorf("unknown chaos action %q in a cluster run", step.Action)
		}
	}
	return nil
}

// waitForgotten returns once the lost server's Keeper session is over. Until
// then its replica counts as active, and even the right runbook is refused.
func (x *clusterRun) waitForgotten(ctx context.Context) error {
	for end := time.Now().Add(30 * time.Second); time.Now().Before(end) && ctx.Err() == nil; time.Sleep(200 * time.Millisecond) {
		out, err := x.c.Servers[1].Query(ctx, "SELECT max(active_replicas) < "+strconv.Itoa(lab.Size)+
			" FROM system.replicas WHERE database = '"+Database+"' AND NOT is_session_expired", nil)
		if err == nil && out == "1" {
			return nil
		}
	}
	if ctx.Err() != nil {
		return nil // the run is over
	}
	return errors.New("the lost server's Keeper session does not end")
}

// moveIn starts a new server 1 with an empty disk and runs the learner's
// runbook.
func (x *clusterRun) moveIn(ctx context.Context, at func() time.Duration) error {
	s := x.c.Servers[0]
	if err := s.Start(ctx); err != nil {
		return err
	}
	if err := s.WaitKeeper(ctx); err != nil {
		return err
	}
	if _, err := s.Query(ctx, "CREATE DATABASE "+Database, nil); err != nil {
		return err
	}
	x.r.printf("🆕 t+%s a new server 1 is up, with an empty database %s; running %s\n", at(), Database, x.run.Runbook)
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "bash", filepath.Join(x.r.Root, x.run.Runbook))
	cmd.Dir = x.r.Root
	cmd.Env = append(os.Environ(), "PATH="+filepath.Join(x.r.Root, "bin")+string(os.PathListSeparator)+os.Getenv("PATH"))
	cmd.WaitDelay = 2 * time.Second
	out, err := cmd.CombinedOutput()
	if out = bytes.TrimSpace(out); len(out) > 0 {
		x.r.printf("      %s\n", strings.ReplaceAll(string(out), "\n", "\n      "))
	}
	if err != nil {
		x.r.printf("⚠️  t+%s the runbook ended with an error: %v\n", at(), err)
		return nil // the learner's, not the lab's
	}
	x.r.printf("💚 t+%s the runbook is through\n", at())
	return nil
}

// grade compares every server's table with the ledger, and with the others'.
func (x *clusterRun) grade(ctx context.Context, ledgerPath string, sli map[string]float64) error {
	x.r.printf("⚖️  Grading: comparing the ledger with the table on every server\n")
	given, err := ledger.Read(ledgerPath)
	if err != nil {
		return err
	}
	if x.sharded() {
		return x.gradeShards(ctx, given, sli)
	}
	var tables []map[string]int
	for i, s := range x.c.Servers {
		stored := map[string]int{}
		exists, err := s.Query(ctx, "EXISTS TABLE "+x.table, nil)
		if err != nil {
			return err
		}
		if exists == "1" {
			// Give it time to fetch what it knows it lacks. A table that is not
			// replicated refuses, and one that cannot catch up is incomplete.
			sctx, cancel := context.WithTimeout(ctx, 30*time.Second)
			s.Query(sctx, "SYSTEM SYNC REPLICA "+x.table, nil)
			cancel()
			if stored, err = referee.StoredEvents(ctx, s, x.table); err != nil {
				return err
			}
		} else {
			x.r.printf("   server %d has no table %s\n", i+1, x.run.Table)
		}
		tables = append(tables, stored)
	}
	rep := referee.CompareServers(given, tables)
	for name, v := range rep.SLI {
		sli[name] = v
	}
	x.r.printf("\n   handed over %s", thousands(int64(rep.Expected)))
	for i, t := range tables {
		x.r.printf(" · on server %d: %s", i+1, thousands(int64(len(t))))
	}
	x.r.printf("\n")
	if len(rep.LostSample) > 0 {
		x.r.printf("   on no server, e.g.: %s\n", strings.Join(rep.LostSample, ", "))
	}
	return nil
}

// gradeShards compares what the three shards hold together with the ledger,
// and the dashboard's last answer with what they hold.
func (x *clusterRun) gradeShards(ctx context.Context, given []ledger.Row, sli map[string]float64) error {
	// Blocks that wait on a server for another shard belong to an INSERT that
	// got its OK.
	for _, s := range x.c.Servers {
		s.Query(ctx, "SYSTEM FLUSH DISTRIBUTED "+x.table, nil)
	}
	all := map[string]int{}
	var sizes []string
	for i, s := range x.c.Servers {
		stored, err := referee.StoredEvents(ctx, s, Database+"."+x.run.Local)
		if err != nil {
			return err
		}
		n := 0
		for id, c := range stored {
			all[id] += c
			n += c
		}
		sizes = append(sizes, fmt.Sprintf("shard %d: %s", i+1, thousands(int64(n))))
	}
	rep := referee.CompareShards(given, all)
	for name, v := range rep.SLI {
		sli[name] = v
	}
	x.r.printf("\n   handed over %s · on %s · lost %s · duplicates %s\n", thousands(int64(rep.Expected)), strings.Join(sizes, " · "),
		thousands(int64(rep.SLI["lost_rows"])), thousands(int64(rep.SLI["duplicate_rows"])))
	if x.run.Dashboard == "" {
		return nil
	}
	x.r.printf("   the dashboard answered %d times, %d times without events that had their OK, and refused %d times\n",
		x.answers.Load(), x.undercounted.Load(), x.refused.Load())
	sli["undercounts"] = float64(x.undercounted.Load())
	sql, err := os.ReadFile(filepath.Join(x.r.Root, x.run.Dashboard))
	if err != nil {
		return err
	}
	want, err := x.c.Servers[0].Query(ctx, fmt.Sprintf("SELECT count(), sum(amount) FROM (SELECT DISTINCT event_id, amount FROM cluster('%s', %s, %s))",
		lab.ShardsName, Database, x.run.Local), nil)
	if err != nil {
		return err
	}
	got, err := x.c.Servers[0].Query(ctx, string(sql), map[string]string{"database": Database})
	if err != nil {
		got = short(err.Error())
	}
	sli["wrong_results"] = 0
	if got != want {
		sli["wrong_results"] = 1
		columns := strings.NewReplacer("\t", " | ", "\n", " / ")
		x.r.printf("   in the end the dashboard says %s, and right is %s\n", columns.Replace(got), columns.Replace(want))
	}
	return nil
}

// watchDashboard asks the dashboard's question all the time, as its readers do.
func (x *clusterRun) watchDashboard(ctx context.Context) {
	for ctx.Err() == nil && x.run.Dashboard != "" {
		x.askDashboard(ctx)
		select {
		case <-ctx.Done():
		case <-time.After(300 * time.Millisecond):
		}
	}
}

// askDashboard runs the learner's query on a server that is up. Its first
// column has to count every event that had its OK before the query began. An
// error is no wrong answer: whoever reads it knows that something is missing.
func (x *clusterRun) askDashboard(ctx context.Context) {
	if x.run.Dashboard == "" {
		return
	}
	sql, err := os.ReadFile(filepath.Join(x.r.Root, x.run.Dashboard))
	if err != nil {
		return // the end of the run says so
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	atLeast := x.acked.Load()
	out, err := x.c.Servers[0].Query(ctx, string(sql), map[string]string{"database": Database})
	if err != nil {
		if !errors.Is(ctx.Err(), context.Canceled) {
			x.refused.Add(1)
		}
		return
	}
	x.answers.Add(1)
	first, _, _ := strings.Cut(firstLine(out), "\t")
	if n, err := strconv.ParseInt(first, 10, 64); err != nil || n < atLeast {
		x.undercounted.Add(1)
		x.worst.Do(func() {
			x.r.printf("   dashboard: %s events, but %s had their OK before it was asked\n", first, thousands(atLeast))
		})
	}
}

var exceptionName = regexp.MustCompile(`DB::\w*Exception: `)

// short keeps a server's error readable in one line: its first sentence.
func short(s string) string {
	s = firstLine(s)
	if at := exceptionName.FindStringIndex(s); at != nil {
		s = s[at[1]:]
	}
	s, _, _ = strings.Cut(s, " (version ")
	if r := []rune(s); len(r) > 100 {
		s = string(r[:100]) + "…"
	}
	return s
}
