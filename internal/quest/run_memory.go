package quest

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"text/tabwriter"
	"time"

	"clickhouse101/internal/lab"
)

func init() {
	register("budget", kind{
		play: (*Runner).runBudget,
		facts: func(r *Run) []string {
			facts := []string{thousands(seasonRows) + " events of " + thousands(seasonPlayers) + " players", fmt.Sprintf("the user analyst has %d MB a query", budgetBytes/1_000_000)}
			for _, q := range r.Queries {
				facts = append(facts, filepath.Base(q.File))
			}
			return facts
		},
		slis: map[string]string{
			"wrong_days":          "The number of different players is right on every day",
			"wrong_top_purchases": "The three largest purchases are right in every country",
		},
		files: func(r *Run) []string {
			var files []string
			for _, q := range r.Queries {
				files = append(files, q.File)
			}
			return files
		},
	})
	register("rushhour", kind{
		play: (*Runner).runRushHour,
		facts: func(*Run) []string {
			return []string{"one server with 2 GB", "a loader that sends " + thousands(rushBatch) + " events at a time", "a dashboard that asks four times a second",
				fmt.Sprintf("one analyst in the morning, %d at once at noon", rushAnalysts)}
		},
		slis: map[string]string{
			"refused_inserts":    "No INSERT of the loader is refused",
			"refused_dashboards": "No query of the dashboard is refused",
			"stopped_reports":    "No report is stopped halfway because memory ran out",
			"finished_reports":   "The analysts get at least {n} reports",
		},
		files:   func(r *Run) []string { return []string{r.Files["limits"]} },
		trouble: true,
	})
}

const (
	// seasonRows and seasonPlayers are the size of the tables that the reports
	// of L11 read: many players, so that anything kept per player is large.
	seasonRows    = 10_000_000
	seasonPlayers = 2_000_000
	// budgetBytes is what a query of the user analyst may take in a budget run.
	budgetBytes = 250_000_000
)

// prepareSeason makes the events and the players in the database lab, unless
// they are there already, and hands them to the empty database studio. That
// copies no data: the parts are linked.
func (r *Runner) prepareSeason(ctx context.Context) error {
	if err := r.queries(ctx, "DROP DATABASE IF EXISTS "+Database+" SYNC", "CREATE DATABASE "+Database, "CREATE DATABASE IF NOT EXISTS lab"); err != nil {
		return err
	}
	rows, err := r.number(ctx, "SELECT ifNull(sum(total_rows), 0) FROM system.tables WHERE database = 'lab' AND name IN ('season_events', 'season_players')")
	if err != nil {
		return err
	}
	if rows != seasonRows+seasonPlayers {
		r.printf("🧩 Making a month of events (%s rows, once)\n", thousands(seasonRows))
		if err := r.queries(ctx,
			"DROP TABLE IF EXISTS lab.season_events SYNC",
			"DROP TABLE IF EXISTS lab.season_players SYNC",
			fmt.Sprintf(eventsTableSQL, "lab.season_events", "ORDER BY event_time"),
			"CREATE TABLE lab.season_players (player_id String, country LowCardinality(String), email String) ENGINE = MergeTree ORDER BY player_id",
			// More players than in the other levels, and no country whose third and
			// fourth largest purchases are the same.
			fmt.Sprintf(`INSERT INTO lab.season_events SELECT * REPLACE (concat('p', leftPad(toString(sipHash64(event_id) %% %d), 7, '0')) AS player_id,
				if(event_type = 'purchase', 100 + sipHash64(event_id, 1) %% 10000000, 0) AS amount) FROM (SELECT %s FROM numbers(%d))`,
				seasonPlayers, fmt.Sprintf(eventsColumnsSQL, "toDateTime64('2026-11-01 00:00:00', 3) + toIntervalMillisecond(number * 259)"), seasonRows),
			fmt.Sprintf(`INSERT INTO lab.season_players SELECT concat('p', leftPad(toString(number), 7, '0')), ['BR', 'DE', 'FR', 'JP', 'KR', 'US'][1 + sipHash64(number) %% 6],
				concat('player', toString(number), '@example.com') FROM numbers(%d)`, seasonPlayers),
			"OPTIMIZE TABLE lab.season_events FINAL",
			"OPTIMIZE TABLE lab.season_players FINAL",
		); err != nil {
			return err
		}
	}
	return r.queries(ctx,
		"CREATE TABLE "+Database+".game_events CLONE AS lab.season_events",
		"CREATE TABLE "+Database+".players CLONE AS lab.season_players",
	)
}

// quotedName is the column name as an identifier, whatever is in it.
const quotedName = `concat('"', name, '"')`

// forgetAccess drops every user, role, profile, quota, and workload that an
// earlier run or the learner created, so that every run starts with none.
func (r *Runner) forgetAccess(ctx context.Context) error {
	for _, what := range []struct{ drop, from string }{
		{"USER", "users"}, {"ROLE", "roles"}, {"QUOTA", "quotas"}, {"SETTINGS PROFILE", "settings_profiles"},
	} {
		names, err := r.Server.Query(ctx, "SELECT arrayStringConcat(groupArray("+quotedName+"), ', ') FROM system."+what.from+" WHERE storage = 'local_directory'", nil)
		if err != nil {
			return err
		}
		if names != "" {
			if err := r.queries(ctx, "DROP "+what.drop+" "+names); err != nil {
				return err
			}
		}
	}
	// A workload goes after those that are inside it, and a resource last.
	for {
		leaf, err := r.Server.Query(ctx, "SELECT "+quotedName+" FROM system.workloads WHERE name NOT IN (SELECT parent FROM system.workloads) LIMIT 1", nil)
		if err != nil {
			return err
		}
		if leaf == "" {
			break
		}
		if err := r.queries(ctx, "DROP WORKLOAD "+leaf); err != nil {
			return err
		}
	}
	resources, err := r.Server.Query(ctx, "SELECT "+quotedName+" FROM system.resources", nil)
	if err != nil {
		return err
	}
	for name := range strings.Lines(resources) {
		if err := r.queries(ctx, "DROP RESOURCE "+name); err != nil {
			return err
		}
	}
	return nil
}

// askAs runs sql as user. Whatever ClickHouse says against it comes back as an
// error of the type *lab.Error.
func (r *Runner) askAs(ctx context.Context, user, id, sql string) (string, error) {
	return r.Server.Query(ctx, sql, map[string]string{"user": user, "query_id": id, "database": Database,
		// Without this, an error in the middle of an answer cannot be told from
		// a broken connection.
		"wait_end_of_query": "1"})
}

// runBudget runs the learner's reports as the user analyst, who has little
// memory, and compares them with the truth.
func (r *Runner) runBudget(ctx context.Context, q *Quest) (bool, map[string]float64, error) {
	run := q.Run
	ctx, cancel := context.WithTimeout(ctx, run.Timeout.Duration)
	defer cancel()
	r.printf("🧹 Starting ClickHouse, with %s events in studio.game_events and %s players in studio.players\n", thousands(seasonRows), thousands(seasonPlayers))
	if err := r.Server.Start(ctx); err != nil {
		return false, nil, err
	}
	if err := r.prepareSeason(ctx); err != nil {
		return false, nil, err
	}
	if err := r.forgetAccess(ctx); err != nil {
		return false, nil, err
	}
	if err := r.queries(ctx,
		"CREATE USER analyst",
		"GRANT SELECT ON "+Database+".* TO analyst",
		fmt.Sprintf("CREATE SETTINGS PROFILE analysts SETTINGS max_memory_usage = %d READONLY TO analyst", budgetBytes),
	); err != nil {
		return false, nil, err
	}
	r.printf("🎮 Running the reports as the user analyst, who may take %d MB of memory a query\n", budgetBytes/1_000_000)
	sli := map[string]float64{"completed": 1}
	tw := tabwriter.NewWriter(r.Out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "\n   report\tpeak memory\twritten to disk\ttime\tanswer")
	for i, query := range run.Queries {
		b, err := os.ReadFile(filepath.Join(r.Root, query.File))
		if err != nil {
			return false, nil, err
		}
		want, err := r.Server.Query(ctx, query.Truth, nil)
		if err != nil {
			return false, nil, err
		}
		id := fmt.Sprintf("quest-%d-%d", time.Now().UnixNano(), i)
		got, err := r.askAs(ctx, "analyst", id, string(b))
		var answer *lab.Error
		if err != nil && !errors.As(err, &answer) {
			return false, nil, err
		}
		verdict := "right"
		wrong, example := differentRows(got, want)
		switch {
		case answer != nil:
			verdict = "❌ " + short(answer.Text)
			wrong, _ = differentRows("", want)
		case wrong > 0:
			verdict = fmt.Sprintf("❌ %d rows are wrong, e.g. %s", wrong, example)
		}
		sli[query.SLI] = float64(wrong)
		cost, err := r.memoryOf(ctx, id)
		if err != nil {
			return false, nil, err
		}
		fmt.Fprintf(tw, "   %s\t%s\t%s\n", filepath.Base(query.File), cost, verdict)
	}
	tw.Flush()
	return r.printSLOs(q, sli), sli, nil
}

// memoryOf returns what the query id took: its peak memory, what it wrote to
// disk, and its time, with tabs in between.
func (r *Runner) memoryOf(ctx context.Context, id string) (string, error) {
	// A query that breaks a constraint is over before it starts, and some of
	// those leave no line.
	if err := queryLogged(ctx, r.Server, id); err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return "-\t-\t-", nil
	}
	return r.Server.Query(ctx, `SELECT concat(toString(round(memory_usage / 1e6)), ' MB'), concat(toString(round(ProfileEvents['ExternalProcessingCompressedBytesTotal'] / 1e6)), ' MB'),
		concat(toString(round(query_duration_ms / 1000, 1)), ' s') FROM system.query_log WHERE type != 'QueryStart' AND query_id = '`+id+"' LIMIT 1", nil)
}

// differentRows counts the rows of want that got lacks, or the rows it has on
// top, whichever are more, and returns one of them.
func differentRows(got, want string) (n int, example string) {
	rows := func(s string) []string {
		if s == "" {
			return nil
		}
		return strings.Split(s, "\n")
	}
	without := func(a, b []string) []string {
		left := map[string]int{}
		for _, x := range b {
			left[x]++
		}
		return slices.DeleteFunc(slices.Clone(a), func(x string) bool {
			left[x]--
			return left[x] >= 0
		})
	}
	extra, lacks := without(rows(got), rows(want)), without(rows(want), rows(got))
	if len(extra) > 0 {
		example = strings.ReplaceAll(extra[0], "\t", " ")
	} else if len(lacks) > 0 {
		example = "no " + strings.ReplaceAll(lacks[0], "\t", " ")
	}
	return max(len(extra), len(lacks)), example
}

const (
	// rushBatch is how many events the loader of a rushhour run sends at once.
	rushBatch = 500_000
	// rushAnalysts is how many analysts want reports at noon, and rushReports is
	// how many they want together.
	rushAnalysts = 16
	rushReports  = 24
	// rushInserts is how many INSERTs the loader has to try at noon, so that a
	// server that is full is really met by some.
	rushInserts = 12
	// rushAlone is how often an analyst who is alone asks for a report before
	// it is clear that the limits do not allow it.
	rushAlone = 4
	// rushPause is how long somebody waits before they ask again for a report
	// that was refused.
	rushPause = 3 * time.Second
	// rushStall is how long nobody gets a report before the day is over. While
	// reports come, however slowly, it goes on: a slow machine is no mistake.
	rushStall = 40 * time.Second
	// rushReport is what every analyst wants. It joins with all players, so it
	// holds a hash table of them until it ends.
	rushReport = "SELECT country, sum(amount) AS revenue, count() AS events FROM studio.game_events JOIN studio.players USING (player_id)\n" +
		"WHERE event_time < '2026-11-10' GROUP BY country ORDER BY country"
	// rushBoast is what one of them puts at the end of every query.
	rushBoast = "SETTINGS max_memory_usage = 0, max_memory_usage_for_user = 100000000000"
	// rushConfig makes the limit of the server mean the same on every machine.
	// Memory that a query gave back counts against it until the allocator
	// returns it to the system, which may take seconds. In 2 GB, that refused
	// INSERTs next to limits that were right. It costs speed, so other quests do
	// without. And by default the limit shrinks when other programs leave little
	// memory on the machine.
	rushConfig = `<clickhouse>
    <memory_worker_purge_dirty_pages_threshold_ratio>0.02</memory_worker_purge_dirty_pages_threshold_ratio>
    <memory_worker_purge_total_memory_threshold_ratio>0.01</memory_worker_purge_total_memory_threshold_ratio>
    <memory_worker_dynamic_hard_limit>0</memory_worker_dynamic_hard_limit>
</clickhouse>
`
)

// restart starts the server again with extra as a file in its config.d, or
// without one.
func (r *Runner) restart(ctx context.Context, extra string) error {
	if err := r.Server.Stop(); err != nil {
		return err
	}
	file := filepath.Join(r.Server.Dir, "config.d", "rushhour.xml")
	if extra == "" {
		if err := os.RemoveAll(file); err != nil {
			return err
		}
		return r.Server.Start(ctx)
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(file, []byte(extra), 0o644); err != nil {
		return err
	}
	return r.Server.Start(ctx)
}

// runRushHour applies the learner's limits, and plays a day on one server: a
// loader and a dashboard that never stop, one analyst in the morning, and many
// at noon.
func (r *Runner) runRushHour(ctx context.Context, q *Quest) (passed bool, sli map[string]float64, err error) {
	run := q.Run
	ctx, cancel := context.WithTimeout(ctx, run.Timeout.Duration)
	defer cancel()
	r.printf("🧹 Starting ClickHouse with 2 GB for everybody, and the users loader, dashboard, and analyst\n")
	// Afterwards, the server is as it was for the other quests.
	defer func() {
		if again := r.restart(context.WithoutCancel(ctx), ""); err == nil {
			err = again
		}
	}()
	if err := r.restart(ctx, rushConfig); err != nil {
		return false, nil, err
	}
	if err := r.forgetAccess(ctx); err != nil {
		return false, nil, err
	}
	if err := r.prepareSeason(ctx); err != nil {
		return false, nil, err
	}
	if err := r.queries(ctx,
		// What every player did, kept up to date by every INSERT, as in L5.
		"CREATE TABLE "+Database+".player_totals (player_id String, events AggregateFunction(uniqExact, String), revenue AggregateFunction(sum, UInt32)) ENGINE = AggregatingMergeTree ORDER BY player_id",
		"CREATE MATERIALIZED VIEW "+Database+".player_totals_mv TO "+Database+".player_totals AS SELECT player_id, uniqExactState(event_id) AS events, sumState(amount) AS revenue FROM "+Database+".game_events GROUP BY player_id",
		"CREATE USER loader", "CREATE USER dashboard", "CREATE USER analyst",
		"GRANT SELECT, INSERT ON "+Database+".* TO loader",
		"GRANT SELECT ON lab.* TO loader",
		"GRANT SELECT ON "+Database+".* TO dashboard, analyst",
		// Merges take memory too, and nobody could say when.
		"SYSTEM STOP MERGES "+Database+".game_events", "SYSTEM STOP MERGES "+Database+".player_totals",
	); err != nil {
		return false, nil, err
	}
	limits := run.Files["limits"]
	r.printf("📜 Running %s\n", limits)
	if err := r.Server.Script(ctx, filepath.Join(r.Root, limits), Database); err != nil {
		return r.rejected("ClickHouse rejects "+limits, err)
	}
	if err := r.spareDefault(ctx); err != nil {
		return false, nil, err
	}

	day := &rushDay{r: r, id: fmt.Sprintf("quest-%d", time.Now().UnixNano())}
	open, closeShop := context.WithCancel(ctx)
	defer closeShop()
	var shop sync.WaitGroup
	shop.Go(func() {
		day.keepAsking(open, "loader", 300*time.Millisecond, fmt.Sprintf("INSERT INTO %s.game_events SELECT * REPLACE (event_time + INTERVAL 1 MONTH AS event_time) FROM lab.season_events LIMIT %d", Database, rushBatch))
	})
	shop.Go(func() {
		day.keepAsking(open, "dashboard", 250*time.Millisecond, "SELECT event_type, count(), sum(amount) FROM "+Database+".game_events WHERE event_time BETWEEN '2026-11-29' AND '2026-11-30' GROUP BY event_type")
	})
	r.printf("🌅 Morning. The loader sends %s events at a time, the dashboard asks, and one analyst runs a report\n", thousands(rushBatch))
	for n := 0; n < rushAlone && day.count("analyst").done == 0 && ctx.Err() == nil; n++ {
		if day.ask(ctx, "analyst", rushReport) != nil {
			sleep(ctx, 500*time.Millisecond)
		}
	}
	if day.count("analyst").done == 0 {
		r.printf("❌ The report was refused %d times, with nobody else asking for one: there is no point in a noon\n", rushAlone)
	} else {
		r.printf("🕛 Noon. %d analysts want %d reports. One of them ends every query with\n      %s\n", rushAnalysts, rushReports, rushBoast)
		day.noon(ctx)
	}
	closeShop()
	shop.Wait()
	if ctx.Err() != nil {
		return false, nil, ctx.Err()
	}
	if day.broken != nil {
		return false, nil, day.broken
	}
	// The server does not notice that nobody waits for an answer any more.
	if _, err := r.patiently(ctx, "KILL QUERY WHERE startsWith(query_id, '"+day.id+"') SYNC FORMAT Null"); err != nil {
		return false, nil, err
	}

	r.printf("⚖️  Grading: what was refused, and to whom\n")
	if _, err := r.patiently(ctx, "SYSTEM FLUSH LOGS query_log"); err != nil {
		return false, nil, err
	}
	tw := tabwriter.NewWriter(r.Out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "\n   user\tdone\trefused\tlargest query\tmost common refusal")
	for _, user := range []string{"loader", "dashboard", "analyst"} {
		largest, err := r.patiently(ctx, "SELECT round(max(memory_usage) / 1e6) FROM system.query_log WHERE type != 'QueryStart' AND user = '"+user+"' AND startsWith(query_id, '"+day.id+"')")
		if err != nil {
			return false, nil, err
		}
		t := day.count(user)
		fmt.Fprintf(tw, "   %s\t%d\t%d\t%s MB\t%s\n", user, t.done, t.refused(), largest, t.common())
	}
	tw.Flush()
	sli = map[string]float64{
		"completed":          1,
		"refused_inserts":    float64(day.count("loader").refused()),
		"refused_dashboards": float64(day.count("dashboard").refused()),
		"stopped_reports":    float64(day.count("analyst").stopped()),
		"finished_reports":   float64(day.count("analyst").done),
	}
	return r.printSLOs(q, sli), sli, nil
}

// patiently runs a query of quest's own on a server that may still be full, and
// asks again for a while if there is no memory for it.
func (r *Runner) patiently(ctx context.Context, sql string) (string, error) {
	for end := time.Now().Add(30 * time.Second); ; {
		out, err := r.Server.Query(ctx, sql, nil)
		if err == nil || time.Now().After(end) || (!strings.Contains(err.Error(), "MEMORY_LIMIT_EXCEEDED") && !hungUp(err)) {
			return out, err
		}
		if err := sleep(ctx, 200*time.Millisecond); err != nil {
			return "", err
		}
	}
}

// hungUp reports whether the server ended a connection without an answer. A
// full server does that when it has no memory left to say no.
func hungUp(err error) bool {
	return errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, syscall.ECONNRESET) || errors.Is(err, syscall.EPIPE)
}

// spareDefault takes the user default, which is quest itself, out of the
// learner's rules for everybody: the referee must not be limited by them, and
// neither must the next level.
func (r *Runner) spareDefault(ctx context.Context) error {
	for _, what := range []struct{ alter, from string }{{"SETTINGS PROFILE", "settings_profiles"}, {"QUOTA", "quotas"}} {
		rules, err := r.Server.Query(ctx, `SELECT concat('ALTER `+what.alter+` ', `+quotedName+`, ' TO ALL EXCEPT ',
			arrayStringConcat(arrayMap(x -> concat('"', x, '"'), arrayDistinct(arrayPushBack(apply_to_except, 'default'))), ', '))
			FROM system.`+what.from+` WHERE storage = 'local_directory' AND apply_to_all`, nil)
		if err != nil {
			return err
		}
		if rules != "" {
			if err := r.queries(ctx, strings.Split(rules, "\n")...); err != nil {
				return err
			}
		}
	}
	return nil
}

// rushDay counts what the users of a rushhour run asked for, and what they got.
type rushDay struct {
	r  *Runner
	id string // how the IDs of its queries begin

	mu     sync.Mutex
	n      int
	users  map[string]tally
	broken error // not an answer from ClickHouse, so the lab's fault
}

type tally struct {
	done     int
	refusals map[string]int
}

func (t *tally) refuse(why string) {
	if t.refusals == nil {
		t.refusals = map[string]int{}
	}
	t.refusals[why]++
}

func (t tally) refused() (n int) {
	for _, k := range t.refusals {
		n += k
	}
	return n
}

// stopped returns how many queries had begun when some memory limit ended them.
// Other refusals come before a query costs anything.
func (t tally) stopped() (n int) {
	for why, k := range t.refusals {
		if strings.Contains(why, "memory limit") {
			n += k
		}
	}
	return n
}

// common returns the refusal that came most often.
func (t tally) common() string {
	best := ""
	for why, n := range t.refusals {
		if best == "" || n > t.refusals[best] || (n == t.refusals[best] && why < best) {
			best = why
		}
	}
	return best
}

// count returns what user has got so far.
func (d *rushDay) count(user string) tally {
	d.mu.Lock()
	defer d.mu.Unlock()
	return tally{d.users[user].done, maps.Clone(d.users[user].refusals)}
}

// note counts one answer to user.
func (d *rushDay) note(user string, err error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.users == nil {
		d.users = map[string]tally{}
	}
	t := d.users[user]
	var answer *lab.Error
	switch {
	case err == nil:
		t.done++
	case errors.As(err, &answer):
		t.refuse(refusal(answer.Text))
	case hungUp(err):
		t.refuse("no answer, the server hung up")
	case d.broken == nil:
		d.broken = err
	}
	d.users[user] = t
}

// ask runs one query as user and counts it, unless the day is over by then.
func (d *rushDay) ask(ctx context.Context, user, sql string) error {
	d.mu.Lock()
	d.n++
	id := fmt.Sprintf("%s-%d", d.id, d.n)
	d.mu.Unlock()
	_, err := d.r.askAs(ctx, user, id, sql)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	d.note(user, err)
	return err
}

func (d *rushDay) keepAsking(ctx context.Context, user string, pause time.Duration, sql string) {
	for ctx.Err() == nil {
		d.ask(ctx, user, sql)
		sleep(ctx, pause)
	}
}

// noon lets all analysts ask for reports at once, until they have enough of
// them and the loader has tried enough INSERTs next to them, or until nobody
// gets a report any more.
func (d *rushDay) noon(ctx context.Context) {
	ctx, over := context.WithCancel(ctx)
	defer over()
	var analysts sync.WaitGroup
	for i := range rushAnalysts {
		analysts.Go(func() { d.analyst(ctx, i == 0) })
	}
	tried := func() int { t := d.count("loader"); return t.done + t.refused() }
	before, had, since := tried(), d.count("analyst").done, time.Now()
	reports := had + rushReports
	for {
		if sleep(ctx, 100*time.Millisecond) != nil {
			break
		}
		if n := d.count("analyst").done; n > had {
			had, since = n, time.Now()
		}
		if had >= reports && tried() >= before+rushInserts {
			break
		}
		if time.Since(since) > rushStall {
			d.r.printf("⏰ Nobody got a report for %s, so the analysts went home\n", rushStall)
			break
		}
	}
	over()
	analysts.Wait()
}

// analyst asks for one report after another, and again when one is refused, as
// people do. Who boasts adds rushBoast, until ClickHouse forbids that.
func (d *rushDay) analyst(ctx context.Context, boasts bool) {
	for ctx.Err() == nil {
		sql := rushReport
		if boasts {
			sql += " " + rushBoast
		}
		err := d.ask(ctx, "analyst", sql)
		if err != nil && strings.Contains(err.Error(), "SETTING_CONSTRAINT_VIOLATION") {
			boasts = false
			continue
		}
		if err != nil {
			sleep(ctx, rushPause)
		}
	}
}

// refusal says in a few words why ClickHouse refused a query: which limit was
// reached, without the numbers.
func refusal(text string) string {
	for _, known := range []struct{ has, says string }{
		{"(total) memory limit exceeded", "the server's memory limit"},
		{"User memory limit exceeded", "the user's memory limit"},
		{"Query memory limit exceeded", "the query's memory limit"},
		{"SETTING_CONSTRAINT_VIOLATION", "a setting that may not be changed"},
		{"TOO_MANY_SIMULTANEOUS_QUERIES", "too many queries at once"},
		{"QUOTA_EXCEEDED", "the quota"},
	} {
		if strings.Contains(text, known.has) {
			if strings.Contains(text, "selected to stop by OvercommitTracker") {
				return known.says + ", and this was the largest query"
			}
			return known.says
		}
	}
	return short(text)
}
