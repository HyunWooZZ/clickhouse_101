package quest

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"sync"
	"time"

	"clickhouse101/internal/lab"
)

func init() {
	register("grow", kind{
		play: (*Runner).runGrow,
		facts: func(*Run) []string {
			return []string{thousands(growRows) + " events of November on two shards, and a new empty server",
				"a batch a second, and nearly every one is sent twice", "the dashboard asks servers 1 and 2 all the time",
				"each query of the runbook may read " + thousands(growSpeed) + " rows a second"}
		},
		slis: map[string]string{
			"largest_shard_pct":    "No shard holds more than {n}% of the rows",
			"bad_answers":          "The dashboard always answers, and counts every event exactly once",
			"longest_wait_seconds": "No batch waits longer than {n} s until it is stored",
			"lost_rows":            "No event is missing from the table",
			"duplicate_rows":       "No event is in the table twice",
		},
		files:   func(r *Run) []string { return []string{r.Runbook} },
		trouble: true,
	})
}

const (
	// growRows is how many old events there are to move.
	growRows = 3_000_000
	// growSpeed is how many rows a second a query of the runbook may read on a
	// server: copying everything takes much longer than INSERTs may wait, on
	// every machine. A limit on the network does not do it, because ClickHouse
	// does not apply it to what an INSERT sends to the other shards.
	growSpeed = 100_000
	// growQueue is how long rows wait on a server for another shard after an
	// INSERT in the background. By itself they are gone within milliseconds, and
	// a runbook that forgets them would get away with it.
	growQueue = time.Minute
	// growLanes loaders send at the same time. Each has a batch open for nearly
	// all of growLane, and they take turns, so that somebody who changes the
	// tables without pausing the loader is certain to hit an open one.
	growLanes = 6
	growLane  = 6 * time.Second

	// growApp is the user of the loader and the dashboard, who has no limit.
	growApp = "app"

	growOld = "event_time < '2026-12-01'"
)

// growLocalSQL is the table on each shard, and growTableSQL the one over them.
const (
	growLocalSQL = "CREATE TABLE " + flightTable + `_local ON CLUSTER two
(
    event_id   String,
    event_type LowCardinality(String),
    player_id  String,
    server_id  LowCardinality(String),
    event_time DateTime64(3),
    platform   LowCardinality(String),
    amount     Int64
)
ENGINE = MergeTree
ORDER BY (event_type, event_time)
SETTINGS non_replicated_deduplication_window = 1000`
	growTableSQL = "CREATE TABLE " + flightTable + " ON CLUSTER two AS " + flightTable + "_local ENGINE = Distributed(two, " + Database + ", game_events_local, cityHash64(player_id))"
)

// grow is a cluster that gets a third shard while it works.
type grow struct {
	*flight
	oldRows, oldAmount int64
}

// runGrow lets the learner's runbook spread the events of two shards over
// three, while the loader and the dashboard go on.
func (r *Runner) runGrow(ctx context.Context, q *Quest) (bool, map[string]float64, error) {
	run := q.Run
	ctx, cancel := context.WithTimeout(ctx, run.Timeout.Duration)
	defer cancel()
	c := lab.NewCluster(r.Root)
	r.printf("🧹 Starting three servers with empty disks\n")
	if err := c.Destroy(); err != nil {
		return false, nil, err
	}
	for _, s := range c.Servers {
		if err := errors.Join(s.Override("clusters.xml", growClusters(c)), s.Override("copy-limit.xml", growLimits(growSpeed))); err != nil {
			return false, nil, err
		}
	}
	if err := c.Start(ctx); err != nil {
		return false, nil, err
	}
	// Leave three servers behind that a learner can look around on without the
	// limit. It has to be set to 0: a profile that no longer names a setting
	// goes on with the value the server started with.
	defer func() {
		after := context.WithoutCancel(ctx)
		for _, s := range c.Servers {
			s.Override("copy-limit.xml", growLimits(0))
		}
		c.Start(after)
		for _, s := range c.Servers {
			s.Query(after, "SYSTEM RELOAD CONFIG", nil)
		}
	}()
	for _, s := range c.Servers {
		if _, err := s.Query(ctx, "CREATE DATABASE "+Database, nil); err != nil {
			return false, nil, err
		}
	}
	x := &grow{flight: newFlight(r, c)}
	app := map[string]string{"user": growApp}
	r.printf("📥 Filling two shards with %s events of November\n", thousands(growRows))
	for _, sql := range []string{
		growLocalSQL,
		growTableSQL,
		"INSERT INTO " + flightTable + " SELECT " + fmt.Sprintf(eventsColumnsSQL, "toDateTime64('2026-11-01 00:00:00', 3) + toIntervalMillisecond(number * 860)") +
			fmt.Sprintf(" FROM numbers(%d) SETTINGS distributed_foreground_insert = 1", growRows),
	} {
		if _, err := c.Servers[0].Query(ctx, sql, app); err != nil {
			return false, nil, err
		}
	}
	// One part per shard: looking for the new rows should not cost more or less
	// with the merges that happen to be done.
	for _, s := range c.Servers[:2] {
		if _, err := s.Query(ctx, "OPTIMIZE TABLE "+flightTable+"_local FINAL", app); err != nil {
			return false, nil, err
		}
	}
	filled, err := x.numbers(ctx, 0, "SELECT count(), sum(amount) FROM "+flightTable, app)
	if err != nil {
		return false, nil, err
	}
	if x.oldRows, x.oldAmount = filled[0], filled[1]; x.oldRows != growRows {
		return false, nil, fmt.Errorf("the two shards have %d rows, want %d", x.oldRows, growRows)
	}

	buttons, closeButtons, err := x.buttons(ctx)
	if err != nil {
		return false, nil, err
	}
	defer closeButtons()
	x.start = time.Now()
	r.printf("🎮 The loader sends %s events a second. The network loses the first answer to every batch, so each is sent again\n", thousands(flightBatch))
	var wg, lanes sync.WaitGroup
	for lane := range growLanes {
		lanes.Go(func() { x.load(ctx, lane) })
	}
	watch, stopWatch := context.WithCancel(ctx)
	defer func() { stopWatch(); wg.Wait() }()
	for i := range 2 {
		wg.Go(func() { x.watch(watch, i) })
	}

	ok, err := x.drill(ctx, run.Runbook, 150*time.Second, "LOADER="+buttons)
	if err != nil {
		return x.outOfTime(ctx, err)
	}
	if x.press(false) {
		r.printf("   ⚠️  %s left the loader paused; quest lets it go on\n", run.Runbook)
		if err := sleep(ctx, flightCalm); err != nil {
			return x.outOfTime(ctx, err)
		}
	}
	sli := map[string]float64{"completed": 0}
	if ok {
		sli["completed"] = 1
	}
	x.finish()
	lanes.Wait()
	// Every batch has its OK now, so each server has to count all of them.
	if err := sleep(ctx, time.Second); err != nil {
		return x.outOfTime(ctx, err)
	}
	stopWatch()
	wg.Wait()
	if err := x.wasWatched(); err != nil {
		return false, nil, err
	}
	sli["bad_answers"] = float64(x.bad)
	sli["longest_wait_seconds"] = x.longest.Seconds()

	r.printf("⚖️  Grading: comparing %s with what the loader sent, on servers 1 and 2\n", flightTable)
	sent, _ := x.counts(time.Now())
	for i := range 2 {
		ns, err := x.numbers(ctx, i, fmt.Sprintf("SELECT countIf(%[1]s), uniqExactIf(event_id, %[1]s), countIf(NOT (%[1]s)), uniqExactIf(event_id, NOT (%[1]s)) FROM %[2]s", growOld, flightTable), app)
		if err != nil {
			return r.rejected(fmt.Sprintf("the referee cannot read %s on server %d", flightTable, i+1), err)
		}
		lost, twice := x.oldRows-ns[1]+sent-ns[3], ns[0]-ns[1]+ns[2]-ns[3]
		sli["lost_rows"] = max(sli["lost_rows"], float64(lost))
		sli["duplicate_rows"] = max(sli["duplicate_rows"], float64(twice))
		r.printf("\n   server %d says: %s of November (%s are right) and %s new ones (%s) · lost %s · twice %s",
			i+1, thousands(ns[0]), thousands(x.oldRows), thousands(ns[2]), thousands(sent), thousands(lost), thousands(twice))
	}
	share, err := x.share(ctx)
	if err != nil {
		return r.rejected("the referee cannot see which server reads what", err)
	}
	var total, most int64
	var each []string
	for i, n := range share {
		total, most = total+n, max(most, n)
		each = append(each, fmt.Sprintf("server %d: %s", i+1, thousands(n)))
	}
	sli["largest_shard_pct"] = math.Round(1000*float64(most)/float64(max(1, total))) / 10
	r.printf("\n   rows the dashboard reads on %s\n   the dashboard asked %s times, and %s answers were bad\n",
		strings.Join(each, " · "), thousands(int64(x.asked)), thousands(int64(x.bad)))
	return r.printSLOs(q, sli), sli, nil
}

// growLimits is a config that keeps the runbook from working faster than a big
// table would let it: a query may read so many rows a second, or any if 0. The servers talk to each other as the user app, and the limit of the user
// who asks goes along with the query.
func growLimits(speed int) string {
	return fmt.Sprintf(`    <profiles>
        <default>
            <!-- A runbook must not take the servers away from the game: rows a second per query. -->
            <max_execution_speed>%d</max_execution_speed>
            <timeout_before_checking_execution_speed>0</timeout_before_checking_execution_speed>
            <distributed_background_insert_sleep_time_ms>%d</distributed_background_insert_sleep_time_ms>
            <constraints>
                <max_execution_speed><readonly/></max_execution_speed>
                <timeout_before_checking_execution_speed><readonly/></timeout_before_checking_execution_speed>
            </constraints>
        </default>
        <!-- Every profile begins with the values of the default one. -->
        <app>
            <max_threads>2</max_threads>
            <max_execution_speed>0</max_execution_speed>
        </app>
    </profiles>
    <!-- The loader and the dashboard. -->
    <users><app>
        <password></password>
        <networks><ip>127.0.0.1</ip></networks>
        <profile>app</profile>
        <quota>default</quota>
    </app></users>`, speed, growQueue.Milliseconds())
}

// growClusters names both layouts: two, which is in use, and three.
func growClusters(c *lab.Cluster) string {
	var b strings.Builder
	b.WriteString("    <remote_servers>\n")
	for _, layout := range []struct {
		name   string
		shards int
	}{{"two", 2}, {"three", 3}} {
		fmt.Fprintf(&b, "        <%s>\n", layout.name)
		for _, s := range c.Servers[:layout.shards] {
			fmt.Fprintf(&b, "            <shard><replica><host>127.0.0.1</host><port>%d</port><user>%s</user></replica></shard>\n", s.TCPPort, growApp)
		}
		fmt.Fprintf(&b, "        </%s>\n", layout.name)
	}
	b.WriteString("    </remote_servers>")
	return b.String()
}

// load is one of the loaders. It sends a batch every growLane, and every batch
// at least twice, because the first OK never arrives. It goes to another server
// only after an error, so that each of the two has batches of its own.
func (x *grow) load(ctx context.Context, lane int) {
	due := x.start.Add(time.Duration(lane) * growLane / growLanes)
	for ; ; due = due.Add(growLane) {
		n, since, ok := x.begin(ctx, due)
		if !ok {
			return
		}
		rows := batchRows(n, since)
		stored := false
		for i := n % 2; ; {
			err := x.send(ctx, i, rows, map[string]string{"user": growApp, "distributed_foreground_insert": "1"})
			if ctx.Err() != nil {
				return
			}
			if err == nil && !stored {
				x.stored(since)
			}
			if err == nil && stored {
				break
			}
			stored = stored || err == nil
			if err != nil {
				why := short(err.Error())
				x.sayOnce(fmt.Sprint(i, why), "   loader: no OK from server %d (%s)\n", i+1, why)
				x.rest(ctx, 300*time.Millisecond)
				i = 1 - i
				continue
			}
			x.rest(ctx, time.Until(since.Add(growLane-100*time.Millisecond)))
		}
		x.acknowledged(n)
	}
}

// watch asks server i the dashboard's question all the time. What it says about
// November never changes, whatever moves where. The number of new events is
// between those that had their OK before the question and those that were sent
// before the answer.
func (x *grow) watch(ctx context.Context, i int) {
	sql := fmt.Sprintf("SELECT countIf(%[1]s), sumIf(amount, %[1]s), countIf(NOT (%[1]s)) FROM %[2]s", growOld, flightTable)
	var silent time.Time
	for ; ctx.Err() == nil; sleep(ctx, 50*time.Millisecond) {
		asked := time.Now()
		_, acked := x.counts(asked)
		qctx, cancel := context.WithTimeout(ctx, 20*time.Second)
		ns, err := x.numbers(qctx, i, sql, map[string]string{"user": growApp})
		cancel()
		if ctx.Err() != nil {
			return
		}
		var answer *lab.Error
		if err != nil && !errors.As(err, &answer) && !refuses(err) {
			continue // too slow, which may be the machine's fault
		}
		if err != nil {
			if silent.IsZero() {
				silent = asked
			}
			if time.Since(silent) >= flightAsk {
				x.answered("error", fmt.Sprintf("server %d has had no answer for %s: %s", i+1, flightAsk, short(err.Error())))
			}
			continue
		}
		silent = time.Time{}
		sent, _ := x.counts(time.Now())
		x.answered(x.judge(i, ns, acked, sent))
	}
}

// judge says what is wrong with an answer of server i, and which sort of wrong
// it is.
func (x *grow) judge(i int, ns []int64, acked, sent int64) (sort, wrong string) {
	switch old, amount, fresh := ns[0], ns[1], ns[2]; {
	case old > x.oldRows:
		return "old twice", fmt.Sprintf("server %d counts %s events in November, and %s are right", i+1, thousands(old), thousands(x.oldRows))
	case old < x.oldRows:
		return "old missing", fmt.Sprintf("server %d counts only %s events in November, and %s are right", i+1, thousands(old), thousands(x.oldRows))
	case amount != x.oldAmount:
		return "amount", fmt.Sprintf("server %d has a revenue of %s in November, and %s is right", i+1, thousands(amount), thousands(x.oldAmount))
	case fresh > sent:
		return "new twice", fmt.Sprintf("server %d counts %s new events, but only %s were ever sent", i+1, thousands(fresh), thousands(sent))
	case fresh < acked:
		return "new missing", fmt.Sprintf("server %d counts %s new events, but %s had their OK before it was asked", i+1, thousands(fresh), thousands(acked))
	}
	return "", ""
}

// share returns how many rows each server reads when the dashboard asks for
// everything. That shows where the rows are, whatever the tables are called and
// however many of them there are.
func (x *grow) share(ctx context.Context) ([lab.Size]int64, error) {
	var rows [lab.Size]int64
	id := "quest-" + strconv.FormatInt(time.Now().UnixNano(), 10)
	if _, err := x.c.Servers[0].Query(ctx, "SELECT sum(amount) FROM "+flightTable, map[string]string{"user": growApp, "query_id": id}); err != nil {
		return rows, err
	}
	if err := queryLogged(ctx, x.c.Servers[0], id); err != nil {
		return rows, err
	}
	var all int64
	for i, s := range x.c.Servers {
		for end := time.Now().Add(10 * time.Second); ; {
			if _, err := s.Query(ctx, "SYSTEM FLUSH LOGS query_log", nil); err != nil {
				return rows, err
			}
			// Servers write down the end of a query after they have answered it.
			ns, err := x.numbers(ctx, i, `SELECT countIf(type = 'QueryStart'), countIf(type = 'QueryFinish'), sumIf(read_rows, NOT is_initial_query), sumIf(read_rows, is_initial_query)
				FROM system.query_log WHERE initial_query_id = '`+id+"'", nil)
			if err != nil {
				return rows, err
			}
			if ns[0] == ns[1] {
				rows[i] = ns[2]
				all += ns[3]
				break
			}
			if time.Now().After(end) {
				return rows, errors.New("query_log has no line for the end of " + id)
			}
			if err := sleep(ctx, 50*time.Millisecond); err != nil {
				return rows, err
			}
		}
	}
	// The server that was asked counts what the others read as well as its own.
	for _, n := range rows {
		all -= n
	}
	rows[0] += all
	return rows, nil
}
