package quest

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"clickhouse101/internal/lab"
)

// The day of a recovery run, by the number of the event that was the first
// after each backup.
const (
	backupFull    = 400_000 // the full backup at midnight
	journalBegins = 410_000 // the oldest line of the loader's journal
	backupGood    = 420_000 // the newest one that can still be restored
	backupBase    = 440_000 // a full one, which somebody deletes
	backupOrphan  = 460_000 // built on the deleted one
	backupBroken  = 480_000 // the server crashes in the middle of it
	dayRows       = 488_000 // the DROP
	// afterRows is how many events the loader sends to each server afterwards.
	afterRows = 1_000
	// dayDays is on how many days there are events, counting the day of those
	// that came late.
	dayDays = 4
)

// dayTimeSQL is the time of event number: a day before the first backup, then
// six hours between two backups. One event in a hundred comes eight hours late,
// from a phone that was offline.
const dayTimeSQL = `if(number < 400000, toDateTime64('2026-12-24 00:00:00', 3) + toIntervalMillisecond(number * 216),
	toDateTime64('2026-12-25 00:00:00', 3) + toIntervalMillisecond((number - 400000) * 1080)) - toIntervalHour(if(number % 100 = 7, 8, 0))`

// journalSQL returns every line of the journal: the loader writes one for each
// event it sends, and it sent one batch in ten twice.
var journalSQL = "SELECT " + fmt.Sprintf(eventsColumnsSQL, dayTimeSQL) + fmt.Sprintf(` FROM (SELECT number, intDiv(number, 1000) AS batch,
	arrayJoin(if(batch %% 10 = 3, [1, 2], [1])) AS try FROM numbers(%d, %d)) ORDER BY batch, try, number FORMAT JSONEachRow`, journalBegins, dayRows-journalBegins)

// runRecovery plays a day with backups on three servers, spoils the newest two
// backups, drops the database everywhere, and runs the learner's runbook.
func (r *Runner) runRecovery(ctx context.Context, q *Quest) (bool, map[string]float64, error) {
	run := q.Run
	ctx, cancel := context.WithTimeout(ctx, run.Timeout.Duration)
	defer cancel()
	c := lab.NewCluster(r.Root)
	r.printf("🧹 Starting three servers with empty disks, and playing a day: events, and a backup every six hours\n")
	if err := c.Reset(ctx); err != nil {
		return false, nil, err
	}
	// Whatever happens, leave three running servers behind.
	defer c.Start(context.WithoutCancel(ctx))
	one := &Runner{Root: r.Root, Server: c.Servers[0], Out: r.Out}
	journal := filepath.Join(r.Root, ".quest", "cluster", "journal.jsonl")
	if err := one.playDay(ctx, c, journal); err != nil {
		return false, nil, err
	}
	backups := one.Server.BackupDir()
	entries, err := os.ReadDir(backups)
	if err != nil {
		return false, nil, err
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	r.printf("   the backups that are left: %s\n", strings.Join(names, " · "))

	r.printf("📖 Running %s\n", run.Runbook)
	ok, err := r.runbook(ctx, run.Runbook, 2*time.Minute, "BACKUPS="+backups, "JOURNAL="+journal)
	if err != nil {
		return false, nil, err
	}
	sli := map[string]float64{"completed": 0}
	if ok {
		sli["completed"] = 1
	}
	if err := r.goOn(ctx, c); err != nil {
		return false, nil, err
	}
	r.printf("⚖️  Grading: comparing the tables of every server with the events the loader sent\n\n")
	if err := r.gradeRecovery(ctx, c, sli); err != nil {
		return false, nil, err
	}
	return r.printSLOs(q, sli), sli, nil
}

// playDay fills the cluster, makes the backups, and has the bad night. r's
// server is the one that makes the backups.
func (r *Runner) playDay(ctx context.Context, c *lab.Cluster, journal string) error {
	if err := emptyDir(r.Server.BackupDir()); err != nil {
		return err
	}
	const on = " ON CLUSTER " + lab.ClusterName
	replicated := func(engine, table string) string {
		return fmt.Sprintf("Replicated%s('/clickhouse/tables/{shard}/%s', '{replica}')", engine, table)
	}
	events := fmt.Sprintf(eventsTableSQL, eventsTable+on, "PARTITION BY toYYYYMM(event_time) ORDER BY event_time")
	if err := r.queries(ctx, append([]string{
		"CREATE DATABASE " + Database + on,
		strings.Replace(events, "ENGINE = MergeTree", "ENGINE = "+replicated("MergeTree", "game_events"), 1),
	}, revenueSQL(on, replicated("SummingMergeTree", "revenue_per_day"))...)...); err != nil {
		return err
	}
	next := 0
	// load sends the events up to number to to one server after another.
	load := func(to int) error {
		for i, s := range c.Servers {
			count := (to - next) / (len(c.Servers) - i)
			if _, err := s.Query(ctx, insertEvents(dayTimeSQL, next, count), nil); err != nil {
				return fmt.Errorf("load the day: %w", err)
			}
			next += count
		}
		return nil
	}
	for _, b := range []struct {
		upTo       int
		name, base string
	}{
		{backupFull, "2026-12-25-00", ""},
		{backupGood, "2026-12-25-06", "2026-12-25-00"},
		{backupBase, "2026-12-25-12", ""},
		{backupOrphan, "2026-12-25-18", "2026-12-25-12"},
		{backupBroken, "2026-12-26-00", "2026-12-25-18"},
	} {
		if err := load(b.upTo); err != nil {
			return err
		}
		if err := r.queries(ctx, "SYSTEM SYNC REPLICA "+eventsTable, "SYSTEM SYNC REPLICA "+revenueTable); err != nil {
			return err
		}
		sql := "BACKUP DATABASE " + Database + " TO Disk('backups', '" + b.name + "')"
		if b.base != "" {
			sql += " SETTINGS base_backup = Disk('backups', '" + b.base + "')"
		}
		if b.upTo == backupBroken {
			if err := r.crashInBackup(ctx, sql, b.name); err != nil {
				return err
			}
			if err := waitWritable(ctx, c); err != nil {
				return err
			}
			r.printf("💥 2026-12-26 00:00  server 1 crashes in the middle of its backup, and starts again\n")
			break
		}
		if err := r.queries(ctx, sql); err != nil {
			return err
		}
	}
	if err := os.RemoveAll(filepath.Join(r.Server.BackupDir(), "2026-12-25-12")); err != nil {
		return err
	}
	r.printf("💥 2026-12-26 01:10  the disk for backups is nearly full: somebody deletes a large directory\n")
	// The events since the crash are in no backup, and the tables are about to
	// go, so the journal is the only place that needs them.
	lines, err := r.Server.Query(ctx, journalSQL, nil)
	if err != nil {
		return err
	}
	if err := os.WriteFile(journal, []byte(lines+"\n"), 0o644); err != nil {
		return err
	}
	if err := r.queries(ctx, "DROP DATABASE "+Database+on+" SYNC"); err != nil {
		return err
	}
	r.printf("💥 2026-12-26 02:24  somebody runs DROP DATABASE %s ON CLUSTER %s SYNC\n", Database, lab.ClusterName)
	return nil
}

// crashInBackup starts the backup sql, so slowly that it takes minutes, kills
// the server while it copies, and starts the server again. What is left has no
// list of its files, which ClickHouse writes last.
func (r *Runner) crashInBackup(ctx context.Context, sql, name string) error {
	kill, err := r.Server.Killer()
	if err != nil {
		return err
	}
	done := make(chan error, 1)
	go func() {
		_, err := r.Server.Query(ctx, sql, map[string]string{"max_backup_bandwidth": "2000"})
		done <- err
	}()
	dir := filepath.Join(r.Server.BackupDir(), name)
	for !exists(filepath.Join(dir, "data")) {
		select {
		case err := <-done:
			return fmt.Errorf("the backup %s ended before the crash: %v", name, err)
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(10 * time.Millisecond):
		}
	}
	if err := kill(); err != nil {
		return fmt.Errorf("crash server 1: %w", err)
	}
	<-done
	if exists(filepath.Join(dir, ".backup")) {
		return fmt.Errorf("the backup %s was finished before the crash", name)
	}
	if err := r.Server.Start(ctx); err != nil {
		return err
	}
	return r.Server.WaitKeeper(ctx)
}

// waitWritable returns once every server can write its replicated tables. The
// crash may have cost the others their Keeper session, and without one a table
// cannot even be dropped.
func waitWritable(ctx context.Context, c *lab.Cluster) error {
	for i, s := range c.Servers {
		on := &Runner{Server: s}
		for {
			stuck, err := on.number(ctx, "SELECT count() FROM system.replicas WHERE database = '"+Database+"' AND (is_readonly OR is_session_expired)")
			if err == nil && stuck == 0 {
				break
			}
			if err := sleep(ctx, 100*time.Millisecond); err != nil {
				return fmt.Errorf("server %d cannot write its tables: %w", i+1, err)
			}
		}
	}
	return nil
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// goOn sends the loader's next batches, one for each server. A batch that a
// server refuses goes to the next one.
func (r *Runner) goOn(ctx context.Context, c *lab.Cluster) error {
	refused := map[int]string{}
	for i := range c.Servers {
		sql := insertEvents(dayTimeSQL, dayRows+i*afterRows, afterRows)
		for try := range c.Servers {
			n := (i + try) % len(c.Servers)
			_, err := c.Servers[n].Query(ctx, sql, nil)
			if err == nil {
				break
			}
			var answer *lab.Error
			if !errors.As(err, &answer) {
				return err
			}
			refused[n] = short(answer.Error())
		}
	}
	if len(refused) == 0 {
		r.printf("🎮 The loader goes on: every server takes its next batch\n")
	}
	for i := range c.Servers {
		if why, ok := refused[i]; ok {
			r.printf("   🚫 The loader goes on, and server %d refuses its next batch: %s\n", i+1, why)
		}
	}
	return nil
}

// gradeRecovery compares each server's events with what the loader sent, and
// its totals with its events.
func (r *Runner) gradeRecovery(ctx context.Context, c *lab.Cluster, sli map[string]float64) error {
	const sent = dayRows + lab.Size*afterRows
	const countSQL = "SELECT count() FROM numbers(%d) WHERE %s"
	var with []string // the addresses of the servers that have the events
	missing := make([]float64, len(c.Servers))
	sli["duplicate_rows"], sli["wrong_totals"] = 0, 0
	for i, s := range c.Servers {
		on := &Runner{Server: s}
		for _, t := range []string{eventsTable, revenueTable} {
			// Give it time to fetch what it knows it lacks. A table that is not
			// there or not replicated refuses.
			sctx, cancel := context.WithTimeout(ctx, time.Minute)
			s.Query(sctx, "SYSTEM SYNC REPLICA "+t, nil)
			cancel()
		}
		var err error
		if missing[i], err = on.number(ctx, fmt.Sprintf(countSQL, sent, notIn(eventsTable))); err != nil {
			var answer *lab.Error
			if !errors.As(err, &answer) {
				return err
			}
			missing[i] = sent
			sli["wrong_totals"] = dayDays
			r.printf("   server %d: no events (%s)\n", i+1, short(err.Error()))
			continue
		}
		with = append(with, fmt.Sprintf("127.0.0.1:%d", s.TCPPort))
		twice, err := on.number(ctx, "SELECT count() - uniqExact(event_id) FROM "+eventsTable)
		if err != nil {
			return err
		}
		sli["duplicate_rows"] = max(sli["duplicate_rows"], twice)
		days, err := on.number(ctx, wrongDaysSQL)
		if err != nil {
			days = dayDays
			r.printf("   server %d: no totals (%s)\n", i+1, short(err.Error()))
		}
		sli["wrong_totals"] = max(sli["wrong_totals"], days)
		r.printf("   server %d: %s events missing · %s rows too many · %.0f days with wrong revenue\n", i+1, thousands(int64(missing[i])), thousands(int64(twice)), days)
	}
	sli["lost_rows"] = sent
	if len(with) > 0 {
		s := &Runner{Server: c.Servers[0]}
		// Addresses with a comma between them are shards: all their rows together.
		all := notIn(fmt.Sprintf("remote('%s', %s, game_events)", strings.Join(with, ","), Database))
		var err error
		if sli["lost_rows"], err = s.number(ctx, fmt.Sprintf(countSQL, sent, all)); err != nil {
			return err
		}
		if sli["lost_rows"] > 0 {
			first, err := s.Server.Query(ctx, fmt.Sprintf("SELECT min(number), max(number) FROM numbers(%d) WHERE %s", sent, all), nil)
			if err != nil {
				return err
			}
			from, to, _ := strings.Cut(first, "\t")
			sample, err := s.Server.Query(ctx, "SELECT concat('e', toString(number), ' of ', formatDateTime("+dayTimeSQL+", '%F %H:%i')) FROM numbers("+from+", 1)", nil)
			if err != nil {
				return err
			}
			r.printf("   on no server: %s, and others up to e%s\n", sample, to)
		}
	}
	sli["incomplete_servers"] = 0
	for _, n := range missing {
		if n > sli["lost_rows"] || n == sent {
			sli["incomplete_servers"]++
		}
	}
	return nil
}
