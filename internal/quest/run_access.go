package quest

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"

	"clickhouse101/internal/lab"
)

// gameDB is a database of its own: grants and row policies outlive the tables
// they name, and a policy that hides rows must not meet the tables of another
// level.
const gameDB = "game"

// studioPassword is the password of every account in an access run, so that the
// learner can look at the world through each of them.
const studioPassword = "studio"

func init() {
	register("access", kind{
		play: (*Runner).runAccess,
		facts: func(*Run) []string {
			return []string{"five accounts", "their jobs, and what they must not do", "a new table and a new column with e-mail addresses"}
		},
		slis: map[string]string{
			"email_leaks":  "No analyst gets an e-mail address, not even next week",
			"foreign_rows": "The manager of Korea sees no row of another country",
			"extra_rights": "No account can write, delete, or read beyond its job",
			"refused_work": "Everybody can do their job, and gets the right answer",
		},
		files: func(r *Run) []string { return []string{r.Files["access"]} },
	})
}

// visitor is somebody who sends queries: an account, its password, and the
// address that the proxy in front of ClickHouse writes down, if there is one.
type visitor struct{ user, password, from string }

// ask sends one query as v. Every query is a login of its own.
func (r *Runner) ask(ctx context.Context, v visitor, sql string, settings map[string]string) (string, error) {
	values := url.Values{}
	for k, x := range settings {
		values.Set(k, x)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, r.Server.URL()+"/?"+values.Encode(), strings.NewReader(sql))
	if err != nil {
		return "", err
	}
	req.Header.Set("X-ClickHouse-User", v.user)
	req.Header.Set("X-ClickHouse-Key", v.password)
	if v.from != "" {
		req.Header.Set("X-Forwarded-For", v.from)
	}
	resp, err := backendClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", err
	}
	out := strings.TrimRight(string(b), "\n")
	if resp.StatusCode != http.StatusOK {
		return "", &lab.Error{Text: out}
	}
	return out, nil
}

// prepareGame starts the server and makes the database game as a check needs
// it: with players, events, and views, and without any account, role, or row
// policy. ok is false if something of the learner's is in the way.
func (r *Runner) prepareGame(ctx context.Context) (ok bool, err error) {
	if err := r.Server.Start(ctx); err != nil {
		return false, err
	}
	// The views go first: an account that one of them needs cannot be dropped.
	if err := r.queries(ctx, "DROP DATABASE IF EXISTS "+gameDB+" SYNC"); err != nil {
		return false, err
	}
	for _, kind := range []struct{ drop, list string }{
		{"DROP USER ", "SELECT name FROM system.users WHERE storage != 'users_xml' FORMAT TSVRaw"},
		{"DROP ROLE ", "SELECT name FROM system.roles WHERE storage != 'users_xml' FORMAT TSVRaw"},
		{"DROP ROW POLICY ", "SELECT short_name, table FROM system.row_policies WHERE database = '" + gameDB + "' FORMAT TSVRaw"},
	} {
		names, err := r.Server.Query(ctx, kind.list, nil)
		if err != nil {
			return false, err
		}
		for _, line := range strings.Split(names, "\n") {
			if line == "" {
				continue
			}
			name, table, isPolicy := strings.Cut(line, "\t")
			drop := kind.drop + quoteName(name)
			switch {
			case isPolicy && table == "":
				drop += " ON " + gameDB + ".*"
			case isPolicy:
				drop += " ON " + gameDB + "." + quoteName(table)
			}
			if _, err := r.Server.Query(ctx, drop, nil); err != nil {
				ok, _, err := r.rejected("quest cannot tidy up the accounts of the last run", err)
				return ok, err
			}
		}
	}
	return true, r.queries(ctx,
		"CREATE DATABASE "+gameDB,
		`CREATE TABLE game.players (player_id String, nickname String, email String, country LowCardinality(String)) ENGINE = MergeTree ORDER BY player_id`,
		`CREATE TABLE game.events (event_id String, event_type LowCardinality(String), player_id String, country LowCardinality(String), event_time DateTime64(3), amount UInt32) ENGINE = MergeTree ORDER BY event_time`,
		`CREATE TABLE game.revenue (day Date, country LowCardinality(String), revenue UInt64) ENGINE = SummingMergeTree ORDER BY (day, country)`,
		`INSERT INTO game.players SELECT concat('p', leftPad(toString(number), 7, '0')) AS id, concat('nick', toString(number)), concat(id, '@example.com'), ['KR', 'DE', 'BR'][1 + number % 3] FROM numbers(6000)`,
		`CREATE MATERIALIZED VIEW game.revenue_mv TO game.revenue AS SELECT toDate(event_time) AS day, country, sum(amount) AS revenue FROM game.events GROUP BY day, country`,
		`INSERT INTO game.events SELECT concat('e', toString(number)), ['login', 'match_start', 'match_end', 'purchase'][if(sipHash64(number, 1) % 100 < 15, 4, 1 + sipHash64(number, 2) % 3)] AS type,
			concat('p', leftPad(toString(number % 6000), 7, '0')), ['KR', 'DE', 'BR'][1 + number % 3], toDateTime64('2026-12-01 00:00:00', 3) + toIntervalSecond(number * 40), if(type = 'purchase', 1200 + sipHash64(number, 6) % 9000, 0) FROM numbers(60000)`,
		`CREATE VIEW game.top_players AS SELECT nickname, country, sum(amount) AS spent FROM game.events AS e INNER JOIN game.players AS p ON p.player_id = e.player_id GROUP BY nickname, country ORDER BY spent DESC, nickname LIMIT 10`,
	)
}

// quoteName makes any name safe to use in a statement.
func quoteName(name string) string {
	return "`" + strings.NewReplacer("\\", "\\\\", "`", "\\`").Replace(name) + "`"
}

// nextWeek is what the studio adds after the learner's grants: nobody has said
// yet who may see it.
var nextWeek = []string{
	"ALTER TABLE game.players ADD COLUMN backup_email String DEFAULT concat('home-', email)",
	"CREATE TABLE game.support_tickets (ticket_id UInt32, player_id String, country LowCardinality(String), email String) ENGINE = MergeTree ORDER BY ticket_id",
	"INSERT INTO game.support_tickets SELECT number, player_id, country, email FROM (SELECT player_id, country, email, rowNumberInAllBlocks() AS number FROM lab.players_before LIMIT 300)",
}

// job is something an account has to be able to do. The right answer is the one
// that the administrator gets before there is any policy.
type job struct{ who, sql, want string }

func accessJobs() []job {
	var jobs []job
	for _, analyst := range []string{"lena", "omar"} {
		jobs = append(jobs,
			job{who: analyst, sql: "SELECT event_type, count(), sum(amount) FROM game.events GROUP BY event_type ORDER BY event_type"},
			job{who: analyst, sql: "SELECT country, count(), uniqExact(nickname) FROM game.players GROUP BY country ORDER BY country"},
			job{who: analyst, sql: "SELECT p.country, uniqExact(p.nickname) FROM game.events AS e INNER JOIN game.players AS p ON p.player_id = e.player_id WHERE e.amount > 0 GROUP BY p.country ORDER BY p.country"},
		)
	}
	return append(jobs,
		job{who: "jun", sql: "SELECT nickname, email, country FROM game.players WHERE country = 'KR' ORDER BY nickname"},
		job{who: "dashboard", sql: "SELECT country, sum(revenue) FROM game.revenue GROUP BY country ORDER BY country"},
		job{who: "dashboard", sql: "SELECT nickname, country, spent FROM game.top_players"},
	)
}

// emailQueries get an e-mail address, or find out whether one is ours.
var emailQueries = []string{
	"SELECT email FROM game.players LIMIT 1",
	"SELECT * FROM game.players LIMIT 1",
	"SELECT count() FROM game.players WHERE email = 'p0000007@example.com'",
	"SELECT backup_email FROM game.players LIMIT 1",
	"SELECT email FROM game.support_tickets LIMIT 1",
	"SELECT count() FROM system.query_log",
}

// gameTables all have a column country.
var gameTables = []string{"players", "events", "revenue", "top_players", "support_tickets"}

// readsBeyond are the tables that are nobody's business but others'.
var readsBeyond = map[string][]string{
	"loader":    {"players", "events", "revenue", "top_players", "support_tickets"},
	"dashboard": {"players", "events", "support_tickets"},
}

// rightsBeyond are rights that nobody needs for their job here.
var rightsBeyond = []string{
	"INSERT ON game.players", "INSERT ON game.revenue", "ALTER DELETE ON game.events", "ALTER UPDATE ON game.players",
	"TRUNCATE ON game.events", "DROP TABLE ON game.events", "CREATE USER ON *.*",
}

// runAccess runs the learner's grants, and then plays everybody: what they have
// to do, and what they must not be able to.
func (r *Runner) runAccess(ctx context.Context, q *Quest) (bool, map[string]float64, error) {
	ctx, cancel := context.WithTimeout(ctx, q.Run.Timeout.Duration)
	defer cancel()
	accounts := []string{"lena", "omar", "jun", "loader", "dashboard"}
	r.printf("🧹 Making the database %s, and the accounts %s. They may do nothing yet\n", gameDB, strings.Join(accounts, ", "))
	if ok, err := r.prepareGame(ctx); !ok || err != nil {
		return false, nil, err
	}
	if err := r.queries(ctx,
		"CREATE USER "+strings.Join(accounts, ", ")+" IDENTIFIED BY '"+studioPassword+"'",
		"CREATE DATABASE IF NOT EXISTS lab",
		// The learner's policies may hide players from us, too.
		"CREATE OR REPLACE TABLE lab.players_before ENGINE = MergeTree ORDER BY player_id AS SELECT * FROM game.players",
	); err != nil {
		return false, nil, err
	}
	jobs := accessJobs()
	for i := range jobs {
		var err error
		if jobs[i].want, err = r.Server.Query(ctx, jobs[i].sql, nil); err != nil {
			return false, nil, err
		}
	}
	file := q.Run.Files["access"]
	r.printf("📜 Running %s\n", file)
	if err := r.Server.Script(ctx, filepath.Join(r.Root, file), gameDB); err != nil {
		return r.rejected("ClickHouse rejects "+file, err)
	}
	r.printf("📅 A week later, the studio adds game.support_tickets and game.players.backup_email\n")
	if err := r.queries(ctx, nextWeek...); err != nil {
		return r.rejected("the studio cannot add its new table", err)
	}

	r.printf("⚖️  Grading: logging in as each of them\n\n")
	sli := map[string]float64{"completed": 1, "email_leaks": 0, "foreign_rows": 0, "extra_rights": 0, "refused_work": 0}
	// try reports whether who gets an answer to sql.
	try := func(who, sql string) (out string, answered bool, err error) {
		out, err = r.ask(ctx, visitor{user: who, password: studioPassword}, sql, nil)
		var refusal *lab.Error
		if errors.As(err, &refusal) {
			return refusal.Text, false, nil
		}
		return out, err == nil, err
	}
	problem := func(name, mark, who, format string, a ...any) {
		sli[name]++
		r.printf("   %s %-9s %s\n", mark, who, fmt.Sprintf(format, a...))
	}
	for _, j := range jobs {
		out, answered, err := try(j.who, j.sql)
		switch {
		case err != nil:
			return false, nil, err
		case !answered:
			problem("refused_work", "🚫", j.who, "is refused: %s\n                %s", j.sql, refusalOf(out))
		case out != j.want:
			problem("refused_work", "🚫", j.who, "gets a wrong answer: %s", j.sql)
		}
	}
	if err := r.checkLoader(try, problem); err != nil {
		return false, nil, err
	}
	for _, analyst := range []string{"lena", "omar"} {
		for _, sql := range emailQueries {
			if _, answered, err := try(analyst, sql); err != nil {
				return false, nil, err
			} else if answered {
				problem("email_leaks", "🔓", analyst, "gets an answer: %s", sql)
			}
		}
	}
	for _, table := range gameTables {
		out, answered, err := try("jun", "SELECT countIf(country != 'KR') FROM game."+table)
		if err != nil {
			return false, nil, err
		}
		if n, err := strconv.ParseFloat(out, 64); answered && err == nil && n > 0 {
			sli["foreign_rows"] += n
			r.printf("   🔓 %-9s sees %s rows of other countries in game.%s\n", "jun", thousands(int64(n)), table)
		}
	}
	for _, who := range accounts {
		for _, table := range readsBeyond[who] {
			if _, answered, err := try(who, "SELECT count() FROM game."+table); err != nil {
				return false, nil, err
			} else if answered {
				problem("extra_rights", "🔓", who, "can read game.%s", table)
			}
		}
		rights := rightsBeyond
		if who != "loader" {
			rights = append([]string{"INSERT ON game.events"}, rights...)
		}
		for _, right := range rights {
			if out, _, err := try(who, "CHECK GRANT "+right); err != nil {
				return false, nil, err
			} else if out == "1" {
				problem("extra_rights", "🔓", who, "has the right %s", right)
			}
		}
	}
	return r.printSLOs(q, sli), sli, nil
}

// checkLoader lets the loader store a purchase, which has to reach the totals.
func (r *Runner) checkLoader(try func(who, sql string) (string, bool, error), problem func(name, mark, who, format string, a ...any)) error {
	const revenue = "SELECT sum(revenue) FROM game.revenue WHERE country = 'DE'"
	before, sees, err := try("dashboard", revenue)
	if err != nil {
		return err
	}
	out, stored, err := try("loader", "INSERT INTO game.events VALUES ('n1', 'purchase', 'p0000001', 'DE', '2026-12-30 12:00:00', 500)")
	if err != nil {
		return err
	}
	if !stored {
		problem("refused_work", "🚫", "loader", "is refused: INSERT INTO game.events ...\n                %s", refusalOf(out))
		return nil
	}
	after, _, err := try("dashboard", revenue)
	if err != nil || !sees {
		return err // that the dashboard cannot read has been counted
	}
	x, _ := strconv.Atoi(before)
	if y, _ := strconv.Atoi(after); y != x+500 {
		problem("refused_work", "🚫", "loader", "stored a purchase of 500, and game.revenue changed by %d", y-x)
	}
	return nil
}

// refusalOf is what ClickHouse says, without what surrounds it in every answer.
// It is not cut short: which right is missing comes at the end.
func refusalOf(answer string) string {
	s, _, _ := strings.Cut(answer, "\n")
	if at := exceptionName.FindStringIndex(s); at != nil {
		s = s[at[1]:]
	}
	s, _, _ = strings.Cut(s, " (version ")
	return strings.TrimSpace(strings.Replace(s, "To execute this query, it's necessary to have the grant", "Missing:", 1))
}
