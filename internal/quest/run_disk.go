package quest

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// eventsColumnsSQL makes the columns of a month's events from hashes of the row
// number. %[1]s is the time of an event.
const eventsColumnsSQL = `concat('e', toString(number)) AS event_id,
	['login', 'match_start', 'match_end', 'purchase'][if(sipHash64(number, 1) %% 100 < 15, 4, 1 + sipHash64(number, 2) %% 3)] AS event_type,
	concat('p', leftPad(toString(sipHash64(number, 3) %% 100000), 7, '0')) AS player_id,
	concat('s', toString(sipHash64(number, 4) %% 8)) AS server_id,
	%[1]s AS event_time,
	['pc', 'ios', 'android'][1 + sipHash64(number, 5) %% 3] AS platform,
	if(event_type = 'purchase', 1200 + sipHash64(number, 6) %% 9000, 0) AS amount`

const eventsTableSQL = `CREATE TABLE %s (event_id String, event_type LowCardinality(String), player_id String, server_id LowCardinality(String),
	event_time DateTime64(3), platform LowCardinality(String), amount UInt32) ENGINE = MergeTree %s`

func init() {
	register("retention", kind{
		play:  (*Runner).runRetention,
		facts: func(*Run) []string { return []string{thousands(retentionRows) + " events of the last 60 days"} },
		slis: map[string]string{
			"table_mb":          "The table takes at most {n} MB on disk",
			"missing_purchases": "Every purchase is still there, however old",
			"overdue_events":    "No other event is older than its 30 days",
		},
		files: func(r *Run) []string { return []string{r.Schema} },
	})
	register("diskfull", kind{
		play: (*Runner).runDiskFull,
		facts: func(*Run) []string {
			return []string{"four months of events, " + thousands(diskMonthRows) + " each", "a disk of its own, full", "an INSERT three times a second"}
		},
		slis: map[string]string{
			"wrong_purchases": "Every purchase is there exactly once, in one table or the other",
			"missing_events":  "No event of November or December is missing",
			"blocked_seconds": "INSERTs work again within {n} s",
			"free_mb":         "At least {n} MB of the disk are free afterwards",
		},
		files:   func(r *Run) []string { return []string{r.Runbook} },
		trouble: true,
	})
}

// retentionRows is how many events a retention run has.
const retentionRows = 3_000_000

// runRetention fills the learner's table with the events of the last 60 days
// and measures its size before anything expires, and what is left after.
func (r *Runner) runRetention(ctx context.Context, q *Quest) (bool, map[string]float64, error) {
	run := q.Run
	ctx, cancel := context.WithTimeout(ctx, run.Timeout.Duration)
	defer cancel()
	if ok, err := r.prepareTable(ctx, run); !ok || err != nil {
		return false, nil, err
	}
	table := Database + "." + run.Table
	if err := r.queries(ctx,
		"CREATE DATABASE IF NOT EXISTS lab",
		"DROP TABLE IF EXISTS lab.recent_events SYNC",
		fmt.Sprintf(eventsTableSQL, "lab.recent_events", "ORDER BY event_time"),
		"INSERT INTO lab.recent_events SELECT "+fmt.Sprintf(eventsColumnsSQL, fmt.Sprintf("now64(3) - toIntervalSecond(intDiv((%d - number) * 5184, %d))", retentionRows, retentionRows/1000))+
			fmt.Sprintf(" FROM numbers(%d)", retentionRows),
	); err != nil {
		return false, nil, err
	}
	r.printf("📥 Inserting %s events of the last 60 days\n", thousands(retentionRows))
	for _, sql := range []string{
		"SYSTEM STOP TTL MERGES " + table,
		fmt.Sprintf("INSERT INTO %s (%s) SELECT %s FROM lab.recent_events", table, datasetColumns, datasetColumns),
		"OPTIMIZE TABLE " + table + " FINAL",
	} {
		if _, err := r.Server.Query(ctx, sql, nil); err != nil {
			return r.rejected("ClickHouse cannot fill your table", err)
		}
	}
	sli := map[string]float64{"completed": 1}
	var err error
	if sli["table_mb"], err = r.number(ctx, fmt.Sprintf("SELECT sum(bytes_on_disk) / 1e6 FROM system.parts WHERE active AND database = '%s' AND table = '%s'", Database, run.Table)); err != nil {
		return false, nil, err
	}
	columns, err := r.Server.Query(ctx, fmt.Sprintf(`SELECT column, round(sum(column_data_compressed_bytes) / 1e6, 1) AS mb FROM system.parts_columns
		WHERE active AND database = '%s' AND table = '%s' GROUP BY column ORDER BY mb DESC, column`, Database, run.Table), nil)
	if err != nil {
		return false, nil, err
	}
	r.printf("\n   MB per column: %s\n", strings.ReplaceAll(strings.ReplaceAll(columns, "\t", " "), "\n", " · "))

	r.printf("🗓️  Letting ClickHouse delete what has expired\n")
	for _, sql := range []string{"SYSTEM START TTL MERGES " + table, "OPTIMIZE TABLE " + table + " FINAL"} {
		if _, err := r.Server.Query(ctx, sql, nil); err != nil {
			return r.rejected("ClickHouse cannot apply your rules", err)
		}
	}
	const purchase = "event_type = 'purchase'"
	if sli["missing_purchases"], err = r.number(ctx, "SELECT count() FROM lab.recent_events WHERE "+purchase+" AND event_id NOT IN (SELECT event_id FROM "+table+" WHERE "+purchase+")"); err != nil {
		return r.rejected("the referee cannot look for purchases", err)
	}
	// Events keep expiring while we look, so give them an hour.
	if sli["overdue_events"], err = r.number(ctx, "SELECT count() FROM "+table+" WHERE NOT ("+purchase+") AND event_time < now() - INTERVAL 30 DAY - INTERVAL 1 HOUR"); err != nil {
		return r.rejected("the referee cannot look for old events", err)
	}
	young, err := r.number(ctx, "SELECT count() FROM lab.recent_events WHERE event_time > now() - INTERVAL 29 DAY AND event_id NOT IN (SELECT event_id FROM "+table+")")
	if err != nil {
		return r.rejected("the referee cannot look for new events", err)
	}
	if young > 0 {
		r.printf("❌ %s events are gone that are not even 29 days old\n", thousands(int64(young)))
		sli["completed"] = 0
	}
	return r.printSLOs(q, sli), sli, nil
}

const (
	// diskMonthRows is how many events a month of a diskfull run has.
	diskMonthRows = 1_500_000
	// diskBatch is how many rows its loader sends at once.
	diskBatch = 10_000
	// diskSpare is how much space is left when the loader starts.
	diskSpare = 3_000_000
	// diskProof is how many batches must fit after the runbook.
	diskProof = 15
)

// runDiskFull fills a disk of a fixed size until INSERTs fail, runs the
// learner's runbook, and looks at what it kept and how much room it made.
func (r *Runner) runDiskFull(ctx context.Context, q *Quest) (bool, map[string]float64, error) {
	run := q.Run
	ctx, cancel := context.WithTimeout(ctx, run.Timeout.Duration)
	defer cancel()
	r.printf("🧹 Starting ClickHouse and filling its small disk with four months of events\n")
	if err := r.Server.Start(ctx); err != nil {
		return false, nil, err
	}
	if err := r.Server.FreeSmallDisk(ctx); err != nil {
		return false, nil, err
	}
	const events, purchases = Database + ".game_events", Database + ".purchases"
	if err := r.queries(ctx, "DROP DATABASE IF EXISTS "+Database+" SYNC", "CREATE DATABASE IF NOT EXISTS lab"); err != nil {
		return false, nil, err
	}
	// What an earlier run froze belongs to no table any more.
	if err := os.RemoveAll(filepath.Join(r.Server.Dir, "small", "shadow")); err != nil {
		return false, nil, err
	}
	truth, err := r.Server.Query(ctx, "SELECT sum(total_rows) FROM system.tables WHERE database = 'lab' AND name = 'four_months'", nil)
	if err != nil {
		return false, nil, err
	}
	if truth != strconv.Itoa(4*diskMonthRows) {
		if err := r.queries(ctx,
			"DROP TABLE IF EXISTS lab.four_months SYNC",
			fmt.Sprintf(eventsTableSQL, "lab.four_months", "PARTITION BY toYYYYMM(event_time) ORDER BY event_time"),
			"INSERT INTO lab.four_months SELECT "+fmt.Sprintf(eventsColumnsSQL, fmt.Sprintf(
				"toDateTime64('2026-09-01 00:00:00', 3) + toIntervalMonth(intDiv(number, %d)) + toIntervalMillisecond((number %% %d) * 1700)", diskMonthRows, diskMonthRows))+
				fmt.Sprintf(" FROM numbers(%d)", 4*diskMonthRows),
			"OPTIMIZE TABLE lab.four_months FINAL",
		); err != nil {
			return false, nil, err
		}
	}
	if err := r.queries(ctx,
		"CREATE DATABASE "+Database,
		fmt.Sprintf(eventsTableSQL, events, "PARTITION BY toYYYYMM(event_time) ORDER BY event_time SETTINGS storage_policy = 'small'"),
		fmt.Sprintf(eventsTableSQL, purchases, "PARTITION BY toYear(event_time) ORDER BY event_time SETTINGS storage_policy = 'small'"),
		"ALTER TABLE "+purchases+" MODIFY COMMENT 'Purchases that are no longer in game_events. Finance reads both.'",
		"CREATE TABLE "+Database+".debug_log (at DateTime, line String CODEC(NONE)) ENGINE = MergeTree ORDER BY at SETTINGS storage_policy = 'small' COMMENT 'Trace of the August client crash. The bug is fixed: safe to delete.'",
		"INSERT INTO "+events+" SELECT * FROM lab.four_months",
		"INSERT INTO "+Database+".debug_log SELECT toDateTime('2026-08-01 00:00:00') + number, randomPrintableASCII(100) FROM numbers(300000)",
		"ALTER TABLE "+events+" FREEZE WITH NAME 'before_upgrade'",
	); err != nil {
		return false, nil, err
	}

	used, err := r.Server.SmallDiskUsed()
	if err != nil {
		return false, nil, err
	}
	disk, err := r.Server.LimitSmallDisk(ctx, used+diskSpare)
	if err != nil {
		return false, nil, err
	}
	defer disk.Release()
	r.printf("🎮 The loader sends %s events three times a second. The disk of %d MB has %d MB left\n", thousands(diskBatch), (used+diskSpare)/1e6, int64(diskSpare/1e6))
	in := &fullDiskLoader{r: r, table: events}
	loadCtx, stopLoader := context.WithCancel(ctx)
	defer stopLoader()
	done := make(chan struct{})
	go func() { defer close(done); in.run(loadCtx) }()
	for in.lastError() == "" {
		if err := sleep(ctx, 50*time.Millisecond); err != nil {
			return false, nil, fmt.Errorf("the disk never got full: %w", err)
		}
	}
	r.printf("💥 %s\n", in.lastError())
	// Merging the few small parts there are must not make room by itself: all
	// they hold is less than what was spare.
	if err := disk.Fill(ctx, diskSpare); err != nil {
		return false, nil, err
	}
	r.printf("📖 Running %s\n", run.Runbook)
	ok, err := r.runbook(ctx, run.Runbook, 45*time.Second)
	if err != nil {
		return false, nil, err
	}
	stopLoader()
	<-done
	sli := map[string]float64{"completed": 0, "blocked_seconds": in.blocked().Seconds()}
	if ok {
		sli["completed"] = 1
	}
	// One INSERT that happens to fit does not mean that there is room.
	if in.goesOn(ctx) {
		r.printf("💚 INSERTs work again. They were refused for %.0f s\n", sli["blocked_seconds"])
	} else {
		r.printf("   🚫 INSERTs are still refused: %s\n", in.lastError())
		// It would go on, so what we saw of it says little.
		sli["blocked_seconds"] = max(sli["blocked_seconds"], 60)
	}
	if err := ctx.Err(); err != nil {
		return false, nil, err
	}
	// ClickHouse deletes replaced parts some time later. That space is as good
	// as free, unless a snapshot holds the files as well.
	old, err := r.Server.Query(ctx, "SELECT path FROM system.parts WHERE NOT active AND database = '"+Database+"'", nil)
	if err != nil {
		return false, nil, err
	}
	free, err := disk.Free(strings.Fields(old)...)
	if err != nil {
		return false, nil, err
	}
	sli["free_mb"] = float64(free / 1e6)

	r.printf("⚖️  Grading: comparing both tables with the events we had\n")
	if sli["wrong_purchases"], err = r.number(ctx, fmt.Sprintf(`SELECT count() FROM (SELECT event_id, count() AS n FROM lab.four_months WHERE event_type = 'purchase' GROUP BY event_id) AS had
		LEFT JOIN (SELECT event_id, count() AS n FROM (SELECT event_id FROM %s WHERE event_type = 'purchase' UNION ALL SELECT event_id FROM %s) GROUP BY event_id) AS kept USING (event_id)
		WHERE had.n != kept.n`, events, purchases)); err != nil {
		return r.rejected("the referee cannot count the purchases", err)
	}
	gone, err := r.number(ctx, "SELECT count() FROM lab.four_months WHERE event_type != 'purchase' AND event_time >= '2026-11-01' AND event_id NOT IN (SELECT event_id FROM "+events+")")
	if err != nil {
		return r.rejected("the referee cannot count the events", err)
	}
	stored, err := r.number(ctx, "SELECT uniqExact(event_id) FROM "+events+" WHERE event_id LIKE 'n%'")
	if err != nil {
		return r.rejected("the referee cannot count the new events", err)
	}
	sli["missing_events"] = gone + max(0, float64(in.accepted*diskBatch)-stored)
	left, err := r.Server.Query(ctx, `SELECT arrayStringConcat(groupArray(concat(table, ' ', toString(mb), ' MB')), ' · ') FROM
		(SELECT table, round(sum(bytes_on_disk) / 1e6) AS mb FROM system.parts WHERE active AND database = '`+Database+`' GROUP BY table ORDER BY mb DESC)`, nil)
	if err != nil {
		return false, nil, err
	}
	if used, err = r.Server.SmallDiskUsed(); err != nil {
		return false, nil, err
	}
	r.printf("\n   in the tables: %s\n   on the disk: %d MB\n", left, used/1e6)
	if err := disk.Release(); err != nil {
		return false, nil, err
	}
	return r.printSLOs(q, sli), sli, nil
}

// fullDiskLoader keeps inserting, as a loader with retries would: a batch that
// was refused is sent again until it is stored.
type fullDiskLoader struct {
	r     *Runner
	table string

	mu       sync.Mutex
	accepted int
	// The first and the newest time an INSERT was refused, and what it said.
	first, newest time.Time
	last          string
}

func (l *fullDiskLoader) run(ctx context.Context) {
	for ctx.Err() == nil {
		l.send(ctx)
		sleep(ctx, 330*time.Millisecond)
	}
}

// goesOn sends some more batches, and reports whether each was stored in the
// end. A few tries are allowed: other programs use the real disk, too.
func (l *fullDiskLoader) goesOn(ctx context.Context) bool {
	for range diskProof {
		stored := false
		for try := 0; try < 4 && !stored; try++ {
			if stored = l.send(ctx); !stored {
				sleep(ctx, 300*time.Millisecond)
			}
		}
		if !stored {
			return false
		}
	}
	return true
}

// send inserts the next batch and reports whether it was stored.
func (l *fullDiskLoader) send(ctx context.Context) bool {
	l.mu.Lock()
	n := l.accepted
	l.mu.Unlock()
	sql := "INSERT INTO " + l.table + " SELECT concat('n', event_id), event_type, player_id, server_id, event_time, platform, amount FROM (SELECT " +
		fmt.Sprintf(eventsColumnsSQL, "toDateTime64('2026-12-28 00:00:00', 3) + toIntervalMillisecond(number)") + fmt.Sprintf(" FROM numbers(%d, %d))", n*diskBatch, diskBatch)
	// The run may end while a batch is on its way. Let it arrive, or the referee
	// would not know whether to look for it.
	_, err := l.r.Server.Query(context.WithoutCancel(ctx), sql, map[string]string{"async_insert": "0"})
	l.note(err, time.Now())
	return err == nil
}

func (l *fullDiskLoader) note(err error, now time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if err == nil {
		l.accepted++
		return
	}
	if l.first.IsZero() {
		l.first = now
	}
	l.newest, l.last = now, short(err.Error())
}

// blocked returns how long it was from the first refused INSERT to the last.
func (l *fullDiskLoader) blocked() time.Duration {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.newest.Sub(l.first)
}

func (l *fullDiskLoader) lastError() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.last
}

// queries runs statements that belong to the lab, so an error is the lab's.
func (r *Runner) queries(ctx context.Context, sqls ...string) error {
	for _, sql := range sqls {
		if _, err := r.Server.Query(ctx, sql, nil); err != nil {
			return fmt.Errorf("%s: %w", firstLine(sql), err)
		}
	}
	return nil
}

// number runs a query that returns one number.
func (r *Runner) number(ctx context.Context, sql string) (float64, error) {
	out, err := r.Server.Query(ctx, sql, nil)
	if err != nil {
		return 0, err
	}
	n, err := strconv.ParseFloat(out, 64)
	if err != nil {
		return 0, errors.New("not a number: " + firstLine(out))
	}
	return n, nil
}
