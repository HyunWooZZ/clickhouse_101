package quest

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"clickhouse101/internal/lab"
)

func init() {
	register("backups", kind{
		play: (*Runner).runBackups,
		facts: func(*Run) []string {
			return []string{thousands(novemberRows) + " events of November", fmt.Sprintf("a night of %d hours, each a second long", nightHours), "then DROP DATABASE studio SYNC"}
		},
		slis: map[string]string{
			"lost_hours":      "After the restore, the events of at most {n} hour are missing",
			"backup_mb":       "All backups together take at most {n} MB",
			"duplicate_rows":  "No event is in the table twice",
			"wrong_totals":    "The revenue of every day matches its events, also after the next batch",
			"restore_seconds": "The database is back within {n} s",
		},
		files:   func(r *Run) []string { return []string{r.Files["backup"], r.Files["restore"]} },
		trouble: true,
	})
	register("recovery", kind{
		play: (*Runner).runRecovery,
		facts: func(*Run) []string {
			return []string{"three servers", "a day of events, and a backup every six hours", "the loader's journal", "one night in which everything happens"}
		},
		slis: map[string]string{
			"lost_rows":          "No event is missing from the table",
			"duplicate_rows":     "No event is in the table twice",
			"incomplete_servers": "Every server holds every event that another server has",
			"wrong_totals":       "The revenue of every day matches its events, also after the next batch",
		},
		files:   func(r *Run) []string { return []string{r.Runbook} },
		trouble: true,
	})
}

const (
	eventsTable  = Database + ".game_events"
	revenueTable = Database + ".revenue_per_day"
)

// revenueSQL creates the totals of the events and the view that keeps them.
// The arguments are what follows the names, for ON CLUSTER, and the engine.
func revenueSQL(on, engine string) []string {
	return []string{
		"CREATE TABLE " + revenueTable + on + " (day Date, revenue UInt64) ENGINE = " + engine + " ORDER BY day",
		"CREATE MATERIALIZED VIEW " + Database + ".revenue_mv" + on + " TO " + revenueTable +
			" AS SELECT toDate(event_time) AS day, sum(amount) AS revenue FROM " + eventsTable + " GROUP BY day",
	}
}

// wrongDaysSQL counts the days whose total is not the sum of their events.
const wrongDaysSQL = `SELECT count() FROM (SELECT toDate(event_time) AS day, sum(amount) AS revenue FROM ` + eventsTable + ` GROUP BY day) AS events
	FULL OUTER JOIN (SELECT day, sum(revenue) AS revenue FROM ` + revenueTable + ` GROUP BY day) AS totals USING (day) WHERE events.revenue != totals.revenue`

// insertEvents returns the INSERT of count events from the given number on,
// with the SQL expression at for their time.
func insertEvents(at string, from, count int) string {
	return "INSERT INTO " + eventsTable + " SELECT " + fmt.Sprintf(eventsColumnsSQL, at) + fmt.Sprintf(" FROM numbers(%d, %d)", from, count)
}

// notIn is the condition that event number is not in the rows of table.
func notIn(table string) string {
	return "concat('e', toString(number)) NOT IN (SELECT event_id FROM " + table + ")"
}

const (
	// novemberRows is how many events there are before the night begins.
	novemberRows = 3_000_000
	// nightHours is how often the learner's backup runs, and hourRows how many
	// events come in an hour.
	nightHours = 10
	hourRows   = 40_000
	// nightDays is on how many days there are events.
	nightDays = 31
	// nightTimeSQL is the time of event number: November, then the first night
	// of December.
	nightTimeSQL = "if(number < 3000000, toDateTime64('2026-11-01 00:00:00', 3) + toIntervalMillisecond(number * 864), toDateTime64('2026-12-01 00:00:00', 3) + toIntervalMillisecond((number - 3000000) * 90))"
)

// nightHour names hour h of the night as HOUR does.
func nightHour(h int) string {
	return time.Date(2026, 12, 1, h, 0, 0, 0, time.UTC).Format("2006-01-02-15")
}

// runBackups plays a night with the learner's backup after every hour, drops
// the database, runs the learner's way back, and looks at what came back.
func (r *Runner) runBackups(ctx context.Context, q *Quest) (bool, map[string]float64, error) {
	run := q.Run
	backup, restore := run.Files["backup"], run.Files["restore"]
	ctx, cancel := context.WithTimeout(ctx, run.Timeout.Duration)
	defer cancel()
	r.printf("🧹 Starting ClickHouse with the events of November and no backup at all\n")
	if err := r.startWithBackups(ctx); err != nil {
		return false, nil, err
	}
	if err := emptyDir(r.Server.BackupDir()); err != nil {
		return false, nil, err
	}
	if err := r.queries(ctx, append(append([]string{
		"DROP DATABASE IF EXISTS " + Database + " SYNC",
		"CREATE DATABASE " + Database,
		fmt.Sprintf(eventsTableSQL, eventsTable, "PARTITION BY toYYYYMM(event_time) ORDER BY event_time"),
	}, revenueSQL("", "SummingMergeTree")...),
		insertEvents(nightTimeSQL, 0, novemberRows),
		"OPTIMIZE TABLE "+eventsTable+" FINAL",
	)...); err != nil {
		return false, nil, err
	}

	r.printf("🌙 The night begins. After every hour of events, quest runs %s\n", backup)
	env := []string{"BACKUPS=" + r.Server.BackupDir()}
	next := novemberRows // the number of the next event
	load := func(count int) error {
		defer func() { next += count }()
		return r.queries(ctx, insertEvents(nightTimeSQL, next, count))
	}
	had := map[string]time.Time{}
	var size int64
	for h := range nightHours {
		for range 2 {
			if err := load(hourRows / 2); err != nil {
				return false, nil, err
			}
		}
		ok, err := r.runbook(ctx, backup, time.Minute, append(env, "HOUR="+nightHour(h))...)
		if err != nil {
			return false, nil, err
		}
		have, bytes, err := finishedBackups(r.Server.BackupDir())
		if err != nil {
			return false, nil, err
		}
		size = bytes
		says := "ended without an error"
		if !ok {
			says = "failed"
		}
		r.printf("   🕐 %s  the script %s · finished backups: %d%s · %d MB in all\n", nightHour(h), says, len(have), noNewBackup(had, have), size/1e6)
		had = have
	}
	if err := load(hourRows / 2); err != nil {
		return false, nil, err
	}
	r.printf("💥 %s:30 somebody runs DROP DATABASE %s SYNC, in the wrong window\n", strings.TrimPrefix(nightHour(nightHours), "2026-12-01-"), Database)
	if err := r.queries(ctx, "DROP DATABASE "+Database+" SYNC"); err != nil {
		return false, nil, err
	}

	r.printf("📖 Running %s\n", restore)
	began := time.Now()
	ok, err := r.runbook(ctx, restore, 90*time.Second, env...)
	if err != nil {
		return false, nil, err
	}
	sli := map[string]float64{"completed": 0, "backup_mb": float64(size / 1e6), "restore_seconds": time.Since(began).Seconds()}
	if ok {
		sli["completed"] = 1
	}
	given := next
	if err := load(hourRows / 4); err != nil {
		var answer *lab.Error
		if !errors.As(err, &answer) {
			return false, nil, err
		}
		r.printf("   🚫 The loader goes on, and its next batch is refused: %s\n", short(answer.Error()))
	} else {
		r.printf("🎮 The loader goes on: its next batch is in\n")
	}

	r.printf("⚖️  Grading: comparing the tables with the events of November and of the night\n\n")
	missing, err := r.Server.Query(ctx, fmt.Sprintf("SELECT if(number < %d, -1, intDiv(number - %d, %d)) AS hour, count() FROM numbers(%d) WHERE %s GROUP BY hour ORDER BY hour",
		novemberRows, novemberRows, hourRows, given, notIn(eventsTable)), nil)
	if err != nil {
		r.printf("   there are no events: %s\n", short(err.Error()))
		sli["lost_hours"], sli["duplicate_rows"], sli["wrong_totals"] = nightHours+2, 0, nightDays
		return r.printSLOs(q, sli), sli, nil
	}
	hours, says, err := missingHours(missing)
	if err != nil {
		return false, nil, err
	}
	sli["lost_hours"] = float64(hours)
	r.printf("   missing: %s\n", says)
	if sli["duplicate_rows"], err = r.number(ctx, "SELECT count() - uniqExact(event_id) FROM "+eventsTable); err != nil {
		return false, nil, err
	}
	if sli["wrong_totals"], err = r.number(ctx, wrongDaysSQL); err != nil {
		r.printf("   there are no totals: %s\n", short(err.Error()))
		sli["wrong_totals"] = nightDays
	}
	return r.printSLOs(q, sli), sli, nil
}

// startWithBackups starts the server. One that has been running since before
// the lab had a disk for backups starts again, with today's config.
func (r *Runner) startWithBackups(ctx context.Context) error {
	if err := r.Server.Start(ctx); err != nil {
		return err
	}
	disks, err := r.number(ctx, "SELECT count() FROM system.disks WHERE name = 'backups'")
	if err != nil || disks > 0 {
		return err
	}
	if err := r.Server.Stop(); err != nil {
		return err
	}
	return r.Server.Start(ctx)
}

// missingHours reads "hour, events" lines. Hour -1 is all of November, and
// counts as one.
func missingHours(tsv string) (hours int, says string, err error) {
	if tsv == "" {
		return 0, "nothing", nil
	}
	var names []string
	var events int64
	for _, line := range strings.Split(tsv, "\n") {
		hour, count, _ := strings.Cut(line, "\t")
		h, err := strconv.Atoi(hour)
		if err != nil {
			return 0, "", err
		}
		n, err := strconv.ParseInt(count, 10, 64)
		if err != nil {
			return 0, "", err
		}
		events += n
		if h < 0 {
			names = append(names, "November")
		} else {
			names = append(names, nightHour(h))
		}
	}
	says = names[0]
	if len(names) > 1 {
		says += " to " + names[len(names)-1]
	}
	return len(names), thousands(events) + " events, of " + says, nil
}

// noNewBackup says so if the finished backups are the same as before.
func noNewBackup(had, have map[string]time.Time) string {
	for name, at := range have {
		if was, ok := had[name]; !ok || !was.Equal(at) {
			return ""
		}
	}
	return ", and none is new"
}

// finishedBackups lists what can be restored in dir, with the time it was
// finished, and returns the size of everything there. ClickHouse writes the
// file .backup last, and an archive under its name.
func finishedBackups(dir string) (found map[string]time.Time, size int64, err error) {
	found = map[string]time.Time{}
	err = filepath.WalkDir(dir, func(path string, e fs.DirEntry, err error) error {
		if err != nil || e.IsDir() {
			return err
		}
		info, err := e.Info()
		if err != nil {
			return err
		}
		size += info.Size()
		name, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		switch {
		case e.Name() == ".backup":
			found[filepath.Dir(name)] = info.ModTime()
		case isArchive(e.Name()):
			found[name] = info.ModTime()
		}
		return nil
	})
	return found, size, err
}

// isArchive reports whether BACKUP writes one file with this name instead of a
// directory.
func isArchive(name string) bool {
	for _, end := range []string{".zip", ".zipx", ".tar", ".tgz", ".tar.gz", ".tbz2", ".tar.bz2", ".tzst", ".tar.zst", ".txz", ".tar.xz", ".tar.lz4"} {
		if strings.HasSuffix(name, end) {
			return true
		}
	}
	return false
}

// emptyDir deletes what is in dir, and keeps dir: it is a server's disk.
func emptyDir(dir string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if err := os.RemoveAll(filepath.Join(dir, e.Name())); err != nil {
			return err
		}
	}
	return nil
}
