package quest

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"

	"clickhouse101/internal/lab"
)

func init() {
	register("rolling", kind{
		play: (*Runner).runRolling,
		facts: func(*Run) []string {
			return []string{"three servers with a copy each", "a batch a second, which needs two copies", "a dashboard that asks whoever is up", "a slow link: a server that is back needs a while to catch up"}
		},
		slis: map[string]string{
			"old_setting_servers": "Every server runs with the new setting",
			"most_servers_away":   "At most {n} server is away at any time, and one that has not caught up is still away",
			"bad_answers":         "The dashboard always answers, and counts every event exactly once",
			"lost_rows":           "No event is missing from the table",
		},
		files:   func(r *Run) []string { return []string{r.Runbook} },
		trouble: true,
	})
}

const (
	// rollingHold is how long a server that comes back fetches nothing, at
	// least. By itself it catches up within milliseconds, and a runbook that
	// does not look would get away with it. If the next server goes meanwhile,
	// the hold lasts until that has been seen, however slow the machine is.
	rollingHold = 6 * time.Second
	// rollingMissed is how many batches a server misses at least while it is
	// away, and rollingGate how long it waits for them at most.
	rollingMissed = 2
	rollingGate   = 45 * time.Second
	// rollingStale is how far the dashboard may be behind. The third copy of a
	// batch waits while the servers elect a new Keeper leader.
	rollingStale = 15 * time.Second

	rollingSetting = "max_replicated_fetches_network_bandwidth_for_server"
)

// rolling watches three replicas while a runbook restarts them.
type rolling struct {
	*flight
	mu      sync.Mutex
	members [lab.Size]member
	away    awayFor
}

// member is what the outside knows of one server.
type member struct {
	down      bool
	downSince time.Time
	// behind is set from the moment a server is back until it has the first
	// missed events: all that had their OK by then.
	behind bool
	missed int64
}

// runRolling lets the learner's runbook restart three replicas while they take
// INSERTs and answer a dashboard.
func (r *Runner) runRolling(ctx context.Context, q *Quest) (bool, map[string]float64, error) {
	run := q.Run
	ctx, cancel := context.WithTimeout(ctx, run.Timeout.Duration)
	defer cancel()
	c := lab.NewCluster(r.Root)
	r.printf("🧹 Starting three servers with empty disks, and a table with a copy on each\n")
	if err := c.Reset(ctx); err != nil {
		return false, nil, err
	}
	// Whatever happens, leave three running servers behind, and none that is
	// held back.
	defer func() {
		after := context.WithoutCancel(ctx)
		for _, s := range c.Servers {
			s.Override("slow-link.xml", "")
		}
		c.Start(after)
		for _, s := range c.Servers {
			s.Query(after, "SYSTEM START FETCHES "+flightTable, nil)
		}
	}()
	for _, s := range c.Servers {
		if _, err := s.Query(ctx, "CREATE DATABASE "+Database, nil); err != nil {
			return false, nil, err
		}
	}
	if _, err := c.Servers[0].Query(ctx, "CREATE TABLE "+flightTable+" ON CLUSTER "+lab.ClusterName+` (event_id String, event_type LowCardinality(String),
		player_id String, server_id LowCardinality(String), event_time DateTime64(3), platform LowCardinality(String), amount Int64)
		ENGINE = ReplicatedMergeTree('/clickhouse/tables/{shard}/game_events', '{replica}') ORDER BY (event_type, event_time)`, nil); err != nil {
		return false, nil, err
	}

	x := &rolling{flight: newFlight(r, c)}
	gate, closeGate, err := x.gate(ctx)
	if err != nil {
		return false, nil, err
	}
	defer closeGate()
	for i, s := range c.Servers {
		if err := s.Override("fetch-limit.xml", "    <"+rollingSetting+">50000000</"+rollingSetting+">"); err != nil {
			return false, nil, err
		}
		if err := s.Override("slow-link.xml", fmt.Sprintf(`    <!-- quest: tonight the link is slow, so a server that starts is behind for a
         while. quest removes this file after the check. -->
    <startup_scripts>
        <throw_on_error>false</throw_on_error>
        <scripts><query>SYSTEM STOP FETCHES %s</query></scripts>
        <scripts><query>SELECT * FROM url('%s/start/%d', 'LineAsString')</query></scripts>
    </startup_scripts>`, flightTable, gate, i+1)); err != nil {
			return false, nil, err
		}
	}
	placed := time.Now()
	r.printf("⚙️  A new setting waits in .quest/cluster/server1/config.d/fetch-limit.xml, and the same on servers 2 and 3\n")
	r.printf("🎮 The loader sends %s events a second, to one server after another, and waits for two copies\n", thousands(flightBatch))

	var wg sync.WaitGroup
	loaded := make(chan struct{})
	go func() { defer close(loaded); x.load(ctx) }()
	watch, stopWatch := context.WithCancel(ctx)
	defer func() { stopWatch(); wg.Wait() }()
	wg.Go(func() { x.watch(watch) })

	ok, err := x.drill(ctx, run.Runbook, 150*time.Second)
	if err != nil {
		return x.outOfTime(ctx, err)
	}
	sli := map[string]float64{"completed": 0, "old_setting_servers": 0}
	if ok {
		sli["completed"] = 1
	}
	var old []int
	for i := range c.Servers {
		up, err := x.numbers(ctx, i, "SELECT uptime()", nil)
		if err != nil || time.Duration(up[0])*time.Second >= time.Since(placed) {
			old = append(old, i)
		}
	}
	if len(old) > 0 {
		sli["old_setting_servers"] = float64(len(old))
		r.printf("   🕰️  %s still with the old setting: no restart since it was put there\n", serverNames(old))
	}
	if err := c.Start(ctx); err != nil {
		return false, nil, err
	}
	x.finish()
	select {
	case <-loaded:
	case <-ctx.Done():
		return x.outOfTime(ctx, ctx.Err())
	}
	stopWatch()
	wg.Wait()
	if err := x.wasWatched(); err != nil {
		return false, nil, err
	}

	r.printf("⚖️  Grading: comparing the table with what the loader sent\n")
	sent, _ := x.counts(time.Now())
	var most int64
	for i, s := range c.Servers {
		for _, sql := range []string{"SYSTEM START FETCHES " + flightTable, "SYSTEM SYNC REPLICA " + flightTable} {
			if _, err := s.Query(ctx, sql, nil); err != nil {
				return false, nil, err
			}
		}
		stored, err := x.numbers(ctx, i, "SELECT uniqExact(event_id) FROM "+flightTable, nil)
		if err != nil {
			return false, nil, err
		}
		most = max(most, stored[0])
	}
	sli["lost_rows"] = float64(sent - most)
	sli["most_servers_away"] = float64(x.away.most)
	sli["bad_answers"] = float64(x.bad)
	r.printf("\n   sent %s · in the table %s · the longest that a batch waited for its OK: %.0f s\n   the dashboard asked %s times, and %s answers were bad\n",
		thousands(sent), thousands(most), x.longest.Seconds(), thousands(int64(x.asked)), thousands(int64(x.bad)))
	return r.printSLOs(q, sli), sli, nil
}

// outOfTime tells a runbook that broke the cluster from a lab that is broken.
func (f *flight) outOfTime(ctx context.Context, err error) (bool, map[string]float64, error) {
	if !errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return false, nil, err
	}
	f.r.printf("⏰ Stopped: the cluster did not come back to work in time\n")
	return false, nil, nil
}

// load sends a batch a second until the end.
func (x *rolling) load(ctx context.Context) {
	for due := x.start; ; {
		n, since, ok := x.begin(ctx, due)
		if !ok {
			return
		}
		rows := batchRows(n, since)
		for try := 0; ; try++ {
			i := (n + try) % lab.Size
			err := x.send(ctx, i, rows, map[string]string{"insert_quorum": "2"})
			if err == nil {
				break
			}
			if ctx.Err() != nil {
				return
			}
			if why := short(err.Error()); why != "no answer" {
				x.sayOnce(fmt.Sprint(i, why), "   loader: no OK from server %d (%s), trying the next one\n", i+1, why)
			}
			if try%lab.Size == lab.Size-1 {
				sleep(ctx, 200*time.Millisecond)
			}
		}
		x.stored(since)
		x.acknowledged(n)
		if took := time.Since(since); took > 3*time.Second {
			x.r.printf("   🐌 %s a batch waited %.0f s for its OK\n", x.at(), took.Seconds())
		}
		due = since.Add(time.Second)
	}
}

// watch asks all three servers for the number of events, as a dashboard behind
// a load balancer that knows who is up and picks the freshest. It also keeps
// the list of who is away.
func (x *rolling) watch(ctx context.Context) {
	var silent time.Time // since when every server refuses
	for ; ctx.Err() == nil; sleep(ctx, 100*time.Millisecond) {
		asked := time.Now()
		_, all := x.counts(asked)
		_, due := x.counts(asked.Add(-rollingStale))
		var looks [lab.Size]look
		var wg sync.WaitGroup
		for i := range x.c.Servers {
			missed := x.missed(i)
			wg.Go(func() {
				qctx, cancel := context.WithTimeout(ctx, 5*time.Second)
				defer cancel()
				// There is one loader, so what had its OK first has the lowest numbers.
				ns, err := x.numbers(qctx, i, fmt.Sprintf("SELECT count(), countIf(toUInt64OrZero(substring(event_id, 2)) < %d) FROM %s", missed, flightTable), nil)
				if looks[i].err = err; err == nil {
					looks[i].rows, looks[i].old = ns[0], ns[1]
				}
			})
		}
		wg.Wait()
		if ctx.Err() != nil {
			return
		}
		sent, _ := x.counts(time.Now())
		best, refusing, unsure := int64(-1), 0, false
		var away []int
		for i, l := range looks {
			switch {
			case l.err == nil:
				best = max(best, l.rows)
			case refuses(l.err):
				refusing++
			default:
				unsure = true
			}
			if x.note(ctx, i, l, all) {
				away = append(away, i)
			}
		}
		// Whoever was too slow to answer may be fine.
		if !unsure && x.sawAway(len(away)) && len(away) > 1 {
			x.r.printf("   ⚠️  %s %s are away at the same time\n", x.at(), serverNames(away))
		}
		if refusing < lab.Size {
			silent = time.Time{}
		}
		switch {
		case refusing == lab.Size:
			if silent.IsZero() {
				silent = asked
			}
			if time.Since(silent) >= flightAsk {
				x.answered("silent", "no server answers")
			}
		case best < 0 || unsure && best < due:
		case best < due:
			x.answered("missing", fmt.Sprintf("%s events at most, but %s had their OK", thousands(best), thousands(due)))
		case best > sent:
			x.answered("twice", fmt.Sprintf("%s events, but only %s were sent", thousands(best), thousands(sent)))
		default:
			x.answered("", "")
		}
	}
}

// look is what a server answers: how many events it has, and how many of those
// that it had missed when it came back.
type look struct {
	rows, old int64
	err       error
}

func (x *rolling) missed(i int) int64 {
	x.mu.Lock()
	defer x.mu.Unlock()
	return x.members[i].missed
}

func (x *rolling) sawAway(n int) (worse bool) {
	x.mu.Lock()
	defer x.mu.Unlock()
	return x.away.observe(time.Now(), n)
}

// note takes down what server i answered, and reports whether it is away. all
// is how many events had their OK before it was asked.
func (x *rolling) note(ctx context.Context, i int, l look, all int64) bool {
	x.mu.Lock()
	defer x.mu.Unlock()
	m := &x.members[i]
	switch {
	case refuses(l.err):
		if !m.down {
			m.down, m.behind, m.downSince = true, false, time.Now()
			x.r.printf("   🔻 %s server %d is gone\n", x.at(), i+1)
		}
	case l.err != nil: // slow, but there
	case m.down:
		m.down, m.behind, m.missed = false, true, all
		x.r.printf("   🔺 %s server %d answers again, %s events behind\n", x.at(), i+1, thousands(max(0, all-l.rows)))
		go x.hold(ctx, i)
	case m.behind && l.old >= m.missed:
		m.behind = false
		x.r.printf("   💚 %s server %d has caught up\n", x.at(), i+1)
	}
	return m.down || m.behind
}

// hold lets server i fetch again when it has been held back for long enough.
func (x *rolling) hold(ctx context.Context, i int) {
	for back := time.Now(); ; {
		if sleep(ctx, 100*time.Millisecond) != nil {
			return
		}
		x.mu.Lock()
		unseen := x.othersDown(i) > 0 && x.away.most < 2
		x.mu.Unlock()
		if time.Since(back) >= rollingHold && !unseen {
			x.c.Servers[i].Query(ctx, "SYSTEM START FETCHES "+flightTable, nil)
			return
		}
	}
}

// othersDown counts the servers other than i that refuse. The caller holds mu.
func (x *rolling) othersDown(i int) (n int) {
	for j, m := range x.members {
		if j != i && m.down {
			n++
		}
	}
	return n
}

// gate is what a starting server waits for before it takes connections: that
// it has missed something. Otherwise it would have nothing to catch up with
// whenever the others were busy with electing a Keeper leader, and a runbook
// that does not look would get away with it. With a second server down the
// mistake is made, and nobody may be able to take a batch.
func (x *rolling) gate(ctx context.Context) (address string, stop func(), err error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", nil, err
	}
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		n, err := strconv.Atoi(path.Base(req.URL.Path))
		if err != nil || !strings.HasPrefix(req.URL.Path, "/start/") || n < 1 || n > lab.Size {
			http.NotFound(w, req)
			return
		}
		for asked := time.Now(); time.Since(asked) < rollingGate && ctx.Err() == nil; {
			x.mu.Lock()
			since, others := x.members[n-1].downSince, x.othersDown(n-1)
			x.mu.Unlock()
			if others > 0 {
				break
			}
			_, before := x.counts(since)
			if _, now := x.counts(time.Now()); !since.IsZero() && now-before >= rollingMissed*flightBatch {
				break
			}
			if sleep(req.Context(), 50*time.Millisecond) != nil {
				return
			}
		}
		fmt.Fprintln(w, "go")
	})}
	go srv.Serve(ln)
	return "http://" + ln.Addr().String(), func() { srv.Close() }, nil
}
