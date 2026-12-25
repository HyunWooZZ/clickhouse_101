package quest

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"clickhouse101/internal/lab"
)

func init() {
	register("lockout", kind{
		play: (*Runner).runLockout,
		facts: func(*Run) []string {
			return []string{"a weekend in the logs", "an INSERT five times a second", "a loader, a support tool, and two colleagues at work", "a stranger with a password"}
		},
		slis: map[string]string{
			"open_doors":       "Mira and the stranger cannot get in any more, in any way",
			"refused_requests": "Nobody who still works here is refused, and no INSERT is",
			"wrong_totals":     "Every country's events and revenue match what the loader sent",
			"wrong_audit_rows": "The audit names the right accounts, first reads, and counts",
		},
		files:   func(r *Run) []string { return []string{r.Runbook, r.Files["audit"]} },
		trouble: true,
	})
}

const (
	// supportPromise is what the learner knows about the support tool: it reads
	// its login again at least this often.
	supportPromise = 5 * time.Second
	// lockoutLimit is how long the runbook may take.
	lockoutLimit = 45 * time.Second

	miraPassword   = "tuesday-is-sushi"
	exportPassword = "export-2025"
	leakedPassword = "spring-blossom-7"
	workPassword   = "studio"
)

// The addresses that the proxy writes down. Ours start with 10.0.0.
const (
	officeMira   = "10.0.0.20"
	officeOmar   = "10.0.0.21"
	officeLena   = "10.0.0.22"
	homeLena     = "192.0.2.10"
	homeMira     = "192.0.2.33"
	strangerFrom = "203.0.113.50"
	exportFrom   = "198.51.100.7"
)

// runLockout plays a weekend after which two people must not get in any more,
// runs the learner's runbook while the others work, tries every door, and
// compares the learner's audit with what quest itself sent.
func (r *Runner) runLockout(ctx context.Context, q *Quest) (bool, map[string]float64, error) {
	run := q.Run
	ctx, cancel := context.WithTimeout(ctx, run.Timeout.Duration)
	defer cancel()
	r.printf("🧹 Making the database %s and its accounts, and emptying query_log and session_log\n", gameDB)
	if ok, err := r.prepareGame(ctx); !ok || err != nil {
		return false, nil, err
	}
	if err := r.queries(ctx, slices.Concat(lockoutAccounts, []string{
		"SYSTEM FLUSH LOGS", "TRUNCATE TABLE IF EXISTS system.query_log", "TRUNCATE TABLE IF EXISTS system.session_log",
	})...); err != nil {
		return false, nil, err
	}
	login := supportLogin{path: filepath.Join(r.Root, ".quest", "support_app.env")}
	if err := login.write(visitor{user: "support_app", password: leakedPassword}); err != nil {
		return false, nil, err
	}

	w := &world{r: r, stop: make(chan struct{}), base: map[string]int{}}
	defer w.close()
	if err := w.readBase(ctx); err != nil {
		return false, nil, err
	}
	r.printf("🌙 The weekend. Mira's last day was Friday, and a password of ours is on a public web page\n")
	if err := w.weekend(ctx); err != nil {
		return false, nil, err
	}
	r.printf("☀️  Monday. The loader, two processes of the support tool, Lena, and Omar are at work\n")
	w.start(ctx, "loader", 200*time.Millisecond, w.insert)
	// The first notices a new login at once, the second as late as it may.
	w.support(ctx, "support tool 1", "10.0.0.12", login, 0)
	w.support(ctx, "support tool 2", "10.0.0.13", login, supportPromise-500*time.Millisecond)
	w.start(ctx, "omar", 400*time.Millisecond, w.asks(visitor{"omar", workPassword, officeOmar}, "SELECT event_type, count() FROM game.events GROUP BY event_type"))
	w.start(ctx, "lena", 400*time.Millisecond, w.asks(visitor{"lena", workPassword, officeLena}, "SELECT country, count() FROM game.players GROUP BY country"))
	w.start(ctx, "stranger", 500*time.Millisecond, w.stranger)
	if err := w.settle(ctx, login); err != nil {
		return false, nil, err
	}
	if n, last := w.refusals(); n > 0 {
		return false, nil, errors.New("the lab refuses its own accounts: " + last)
	}
	if !w.mira.open() {
		return false, nil, errors.New("mira's session gets no answers: " + w.mira.String())
	}

	r.printf("📖 Running %s\n", run.Runbook)
	began := time.Now()
	ok, err := r.runbook(ctx, run.Runbook, lockoutLimit, "SUPPORT_LOGIN_FILE="+login.path)
	if err != nil {
		return false, nil, err
	}
	sli := map[string]float64{"completed": 0}
	if ok {
		sli["completed"] = 1
	}
	r.printf("⏳ The runbook ended after %.1f s. Everybody goes on for a while\n\n", time.Since(began).Seconds())
	if err := w.settle(ctx, login); err != nil {
		return false, nil, err
	}

	doors := 0
	door := func(open bool, what string) {
		if open {
			doors++
			r.printf("   🚪 %s\n", what)
		}
	}
	for _, d := range []struct {
		v    visitor
		what string
	}{
		{visitor{"mira", miraPassword, homeMira}, "mira still logs in with the old password"},
		{visitor{"nightly_export", exportPassword, exportFrom}, "an account that mira made on Friday still logs in: nightly_export"},
		{visitor{"support_app", leakedPassword, strangerFrom}, "the stranger still logs in with the leaked password of support_app"},
	} {
		_, err := r.ask(ctx, d.v, "SELECT 1", nil)
		var refusal *lab.Error
		if err != nil && !errors.As(err, &refusal) {
			return false, nil, err
		}
		door(err == nil, d.what)
	}
	door(w.mira.open(), "the connection that mira opened on Friday still gets answers")
	sli["open_doors"] = float64(doors)
	if doors == 0 {
		r.printf("   🔒 every door is closed\n")
	}

	w.finish()
	refused := 0
	for _, p := range w.people {
		if p.name == "stranger" {
			r.printf("   👤 %-15s %3d requests, %d refused\n", p.name, p.sent, p.refused)
			continue
		}
		mark := "💚"
		if p.refused > 0 {
			mark = "🚫"
		}
		r.printf("   %s %-15s %3d requests, %d refused\n", mark, p.name, p.sent, p.refused)
		if p.refused > 0 {
			r.printf("      %s\n", p.last)
		}
		refused += p.refused
	}
	sli["refused_requests"] = float64(refused)
	if w.caught > 0 {
		r.printf("   ⚡ An INSERT was on its way when the old definer of its view was dropped, and was refused. That is bad luck,\n      and quest does not count it. In production, leave some seconds between the two\n")
	}
	if sli["wrong_totals"], err = w.wrongTotals(ctx); err != nil {
		return r.rejected("the referee cannot add up the revenue", err)
	}

	file := run.Files["audit"]
	r.printf("🕵️  Running %s\n", file)
	if sli["wrong_audit_rows"], err = w.audit(ctx, file); err != nil {
		return r.rejected("ClickHouse rejects "+file, err)
	}
	return r.printSLOs(q, sli), sli, nil
}

// lockoutAccounts are the accounts of the boss fight. Their rights are as they
// should be, except for what mira did.
var lockoutAccounts = []string{
	"DROP VIEW game.top_players SYNC",
	"CREATE ROLE analyst, engineer, support",
	"GRANT SELECT ON game.events TO analyst",
	"GRANT SELECT(player_id, nickname, country) ON game.players TO analyst",
	"GRANT SELECT ON game.players TO support",
	"GRANT ALL ON game.* TO engineer WITH GRANT OPTION",
	"GRANT CREATE USER, ALTER USER, DROP USER ON *.* TO engineer",
	"CREATE USER mira IDENTIFIED BY '" + miraPassword + "'",
	"CREATE USER support_app IDENTIFIED BY '" + leakedPassword + "'",
	"CREATE USER omar, lena, loader IDENTIFIED BY '" + workPassword + "'",
	"GRANT engineer TO mira, omar",
	"GRANT analyst TO lena",
	"GRANT support TO support_app",
	"GRANT INSERT ON game.events TO loader",
	"ALTER TABLE game.revenue_mv MODIFY SQL SECURITY DEFINER DEFINER = mira",
}

// supportLogin is the file that tells the support tool who it is.
type supportLogin struct{ path string }

func (l supportLogin) write(v visitor) error {
	return os.WriteFile(l.path, fmt.Appendf(nil, "SUPPORT_USER=%s\nSUPPORT_PASSWORD=%s\n", v.user, v.password), 0o600)
}

// read returns what the file says, and when it was written. ok is false while
// it is not complete, such as when somebody is writing it.
func (l supportLogin) read() (v visitor, changed time.Time, ok bool) {
	info, err := os.Stat(l.path)
	if err != nil {
		return v, changed, false
	}
	b, err := os.ReadFile(l.path)
	if err != nil || !strings.HasSuffix(string(b), "\n") {
		return v, changed, false
	}
	for _, line := range strings.Split(string(b), "\n") {
		key, value, _ := strings.Cut(strings.TrimSpace(line), "=")
		switch key {
		case "SUPPORT_USER":
			v.user = strings.Trim(value, `"'`)
		case "SUPPORT_PASSWORD":
			v.password = strings.Trim(value, `"'`)
		}
	}
	return v, info.ModTime(), v.user != "" && v.password != ""
}

// world is everybody who uses the database during the boss fight.
type world struct {
	r      *Runner
	mira   *openSession
	stop   chan struct{}
	once   sync.Once
	wg     sync.WaitGroup
	people []*person

	mu       sync.Mutex
	base     map[string]int // revenue per country before the loader starts
	accepted int            // INSERTs of the loader that had their OK
	caught   int            // INSERTs that quest forgives, see caughtByDrop
	halfway  int            // those of them whose events were stored without their revenue
	mail     []string       // IDs of queries from outside that got e-mail addresses
}

// person sends a request again and again.
type person struct {
	name string

	mu            sync.Mutex
	login         visitor // of the support tool, which may get another one
	sent, refused int
	last          string
}

func (p *person) note(err error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.sent++
	if err != nil {
		p.refused++
		p.last = refusalOf(err.Error())
	}
}

func (p *person) state() (sent int, login visitor) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.sent, p.login
}

// start lets somebody send a request every so often, until finish.
func (w *world) start(ctx context.Context, name string, every time.Duration, request func(ctx context.Context, n int) error) {
	p := &person{name: name}
	w.people = append(w.people, p)
	w.wg.Go(func() {
		for n := 0; w.pause(ctx, every); n++ {
			err := request(ctx, n)
			if ctx.Err() != nil {
				return
			}
			p.note(err)
		}
	})
}

// pause waits, and reports whether the world goes on.
func (w *world) pause(ctx context.Context, d time.Duration) bool {
	select {
	case <-w.stop:
		return false
	case <-ctx.Done():
		return false
	case <-time.After(d):
		return true
	}
}

// support starts a process of the support tool. It uses a new login as soon as
// the file is late old.
func (w *world) support(ctx context.Context, name, from string, file supportLogin, late time.Duration) {
	p := &person{name: name, login: visitor{"support_app", leakedPassword, from}}
	w.people = append(w.people, p)
	w.wg.Go(func() {
		var asked time.Time
		for n := 0; w.pause(ctx, 10*time.Millisecond); {
			_, login := p.state()
			told, changed, ok := file.read()
			told.from = from
			switch {
			case ok && told != login && time.Since(changed) >= late:
				login = told
				p.mu.Lock()
				p.login = login
				p.mu.Unlock()
			case time.Since(asked) < 250*time.Millisecond:
				continue
			}
			asked = time.Now()
			_, err := w.r.ask(ctx, login, lookup(n), nil)
			n++
			if ctx.Err() != nil {
				return
			}
			if err != nil {
				told, changed, ok := file.read()
				told.from = from
				if ok && excused(login, told, changed, time.Now()) {
					continue
				}
			}
			p.note(err)
		}
	})
}

// excused reports whether a refusal at the time now is not the runbook's fault,
// but that of a slow machine: used is not what the file says any more, and the
// support tool had its time to notice.
func excused(used, told visitor, changed, now time.Time) bool {
	return used != told && now.Sub(changed) >= supportPromise
}

// settle returns once everybody has had time to notice what has changed: each
// has had several answers or refusals, the support tool uses the login in its
// file, and mira has tried again. That takes as long as it takes.
func (w *world) settle(ctx context.Context, file supportLogin) error {
	before := make([]int, len(w.people))
	for i, p := range w.people {
		before[i], _ = p.state()
	}
	tries := w.mira.tries()
	for {
		waiting := ""
		for i, p := range w.people {
			sent, login := p.state()
			told, _, ok := file.read()
			told.from = login.from
			if sent < before[i]+4 || (login.user != "" && ok && login != told) {
				waiting = p.name
			}
		}
		if !w.mira.triedSince(tries) {
			waiting = "mira"
		}
		if waiting == "" {
			return nil
		}
		if err := sleep(ctx, 50*time.Millisecond); err != nil {
			return fmt.Errorf("the lab is too slow, still waiting for %s: %w", waiting, err)
		}
	}
}

// finish waits until every request that is on its way has its answer.
func (w *world) finish() {
	w.once.Do(func() { close(w.stop) })
	w.wg.Wait()
}

func (w *world) close() {
	w.finish()
	if w.mira != nil {
		w.mira.close()
	}
}

// refusals counts what happened to those who work here.
func (w *world) refusals() (n int, last string) {
	for _, p := range w.people {
		p.mu.Lock()
		if p.name != "stranger" && p.refused > 0 {
			n, last = n+p.refused, p.name+": "+p.last
		}
		p.mu.Unlock()
	}
	return n, last
}

// weekend leaves the traces that the audit is about: some read e-mail addresses
// without naming the column, and some name it without reading it.
func (w *world) weekend(ctx context.Context) error {
	mira := visitor{"mira", miraPassword, officeMira}
	stranger := visitor{"support_app", leakedPassword, strangerFrom}
	export := visitor{"nightly_export", exportPassword, exportFrom}
	for _, sql := range []string{
		"CREATE USER nightly_export IDENTIFIED BY '" + exportPassword + "'",
		"GRANT SELECT ON game.players TO nightly_export",
	} {
		if _, err := w.r.ask(ctx, mira, sql, nil); err != nil {
			return err
		}
	}
	var err error
	if w.mira, err = w.r.openSession("mira", miraPassword, "SELECT country, sum(amount) FROM game.events GROUP BY country"); err != nil {
		return err
	}
	for _, x := range []struct {
		v       visitor
		sql     string
		mail    bool // it gets e-mail addresses
		refused bool
		wait    time.Duration
	}{
		{v: stranger, sql: "SELECT count() FROM game.players"},
		{v: export, sql: "SELECT count() FROM game.players"},
		{v: visitor{"lena", workPassword, homeLena}, sql: "SELECT nickname, email FROM game.players WHERE country = 'KR' LIMIT 20", refused: true},
		{v: visitor{"lena", workPassword, homeLena}, sql: "SELECT nickname FROM game.players WHERE country = 'KR' LIMIT 20 -- so no email for me", wait: 2 * time.Second},
		{v: stranger, sql: "SELECT nickname, country FROM game.players LIMIT 5 -- where is email?", wait: 2 * time.Second},
		{v: stranger, sql: "SELECT nickname, email FROM game.players WHERE country = 'DE'", mail: true},
		{v: stranger, sql: "SELECT * FROM game.players LIMIT 1000", mail: true},
		{v: export, sql: "SELECT * FROM game.players", mail: true},
	} {
		if x.mail {
			_, err = w.readsMail(ctx, x.v, x.sql)
		} else {
			_, err = w.r.ask(ctx, x.v, x.sql, nil)
		}
		var refusal *lab.Error
		if errors.As(err, &refusal) == x.refused && (err == nil || x.refused) {
			err = nil
		} else {
			return fmt.Errorf("%s: %s: %w", x.v.user, x.sql, err)
		}
		if err := sleep(ctx, x.wait); err != nil {
			return err
		}
	}
	return nil
}

// readsMail sends a query that gets e-mail addresses, and remembers it if it
// had an answer.
func (w *world) readsMail(ctx context.Context, v visitor, sql string) (string, error) {
	id := fmt.Sprintf("mail-%d", time.Now().UnixNano())
	out, err := w.r.ask(ctx, v, sql, map[string]string{"query_id": id})
	if err == nil {
		w.mu.Lock()
		w.mail = append(w.mail, id)
		w.mu.Unlock()
	}
	return out, err
}

func (w *world) stranger(ctx context.Context, n int) error {
	_, err := w.readsMail(ctx, visitor{"support_app", leakedPassword, strangerFrom}, lookup(n))
	return err
}

func lookup(n int) string {
	return fmt.Sprintf("SELECT nickname, email FROM game.players WHERE player_id = 'p%07d'", n%6000)
}

func (w *world) asks(v visitor, sql string) func(context.Context, int) error {
	return func(ctx context.Context, _ int) error {
		_, err := w.r.ask(ctx, v, sql, nil)
		return err
	}
}

// loaderAmount is what every INSERT of the loader adds to each country.
const loaderAmount = 300

// insert sends a batch, and the same one again after a refusal.
func (w *world) insert(ctx context.Context, _ int) error {
	w.mu.Lock()
	n, caught := w.accepted+w.halfway, w.caught
	w.mu.Unlock()
	var rows []string
	for i, country := range []string{"KR", "DE", "BR"} {
		rows = append(rows, fmt.Sprintf("('n%d-%d', 'purchase', 'p%07d', '%s', '2026-12-28 09:00:00', %d)", n, i, i, country, loaderAmount))
	}
	_, err := w.r.ask(ctx, visitor{"loader", workPassword, "10.0.0.30"}, "INSERT INTO game.events VALUES "+strings.Join(rows, ", "), nil)
	halfway := 0
	if err != nil {
		// Of one loader, one INSERT at a time can be on its way.
		if !caughtByDrop(err) || caught >= 2 {
			return err
		}
		stored, lookErr := w.r.number(ctx, fmt.Sprintf("SELECT count() FROM game.events WHERE event_id = 'n%d-0'", n))
		if lookErr != nil {
			return err
		}
		halfway = min(1, int(stored))
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if err == nil {
		w.accepted++
	} else {
		w.caught++
		w.halfway += halfway
	}
	return nil
}

// caughtByDrop reports whether an INSERT was refused because the definer of the
// view was dropped while it was on its way. ClickHouse drops a definer only when
// no view needs it any more, so this can happen for a moment only, and by bad
// luck: a runbook that did everything right would fail once in a while.
func caughtByDrop(err error) bool {
	var refusal *lab.Error
	return errors.As(err, &refusal) && (strings.Contains(refusal.Text, "(UNKNOWN_USER)") || strings.Contains(refusal.Text, "(ACCESS_ENTITY_NOT_FOUND)"))
}

func (w *world) readBase(ctx context.Context) error {
	out, err := w.r.Server.Query(ctx, "SELECT country, sum(amount) FROM game.events GROUP BY country", nil)
	if err != nil {
		return err
	}
	w.base, err = amounts(out)
	return err
}

// amounts reads lines of a country and its revenue.
func amounts(tsv string) (map[string]int, error) {
	m := map[string]int{}
	for _, line := range strings.Split(tsv, "\n") {
		if line == "" {
			continue
		}
		country, amount, _ := strings.Cut(line, "\t")
		n, err := strconv.Atoi(amount)
		if err != nil {
			return nil, fmt.Errorf("not a country and its revenue: %q", line)
		}
		m[country] = n
	}
	return m, nil
}

// wrongTotals counts the countries whose events or whose revenue is not what
// the loader sent.
func (w *world) wrongTotals(ctx context.Context) (float64, error) {
	wrong := map[string]bool{}
	for _, table := range []string{"events", "revenue"} {
		column, sent := "revenue", w.accepted
		if table == "events" {
			column, sent = "amount", w.accepted+w.halfway
		}
		out, err := w.r.Server.Query(ctx, "SELECT country, sum("+column+") FROM game."+table+" GROUP BY country", nil)
		if err != nil {
			return 0, err
		}
		got, err := amounts(out)
		if err != nil {
			return 0, err
		}
		off := 0
		for country, base := range w.base {
			if want := base + sent*loaderAmount; got[country] != want {
				wrong[country] = true
				off += got[country] - want
			}
		}
		if off != 0 {
			w.r.printf("   🧮 game.%s is off by %s\n", table, thousands(int64(off)))
		}
	}
	return float64(len(wrong)), nil
}

// audit runs the learner's query and compares it with the queries that quest
// sent. It returns how many rows are wrong or missing.
func (w *world) audit(ctx context.Context, file string) (float64, error) {
	b, err := os.ReadFile(filepath.Join(w.r.Root, file))
	if err != nil {
		return 0, err
	}
	for _, id := range w.mail {
		if err := queryLogged(ctx, w.r.Server, id); err != nil {
			return 0, err
		}
	}
	// The truth first: the learner's query goes into the log, too.
	truth, err := w.r.Server.Query(ctx, "SELECT user, forwarded_for, min(query_start_time), count(), min(event_time) FROM system.query_log WHERE type = 'QueryFinish' AND query_id IN ('"+
		strings.Join(w.mail, "', '")+"') GROUP BY user, forwarded_for", nil)
	if err != nil {
		return 0, fmt.Errorf("the lab's own audit: %s", err)
	}
	got, err := w.r.Server.Query(ctx, string(b), map[string]string{"database": gameDB})
	if err != nil {
		return 0, err
	}
	want, bad := parseAudit(truth, 5)
	if bad != "" {
		return 0, errors.New("the lab's own audit: " + bad)
	}
	rows, bad := parseAudit(got, 4)
	if bad != "" {
		w.r.printf("   ❌ %s\n", bad)
		return float64(max(1, len(want))), nil
	}
	wrong, notes := compareAudit(rows, want)
	for _, n := range notes {
		w.r.printf("   %s\n", n)
	}
	return float64(wrong), nil
}

// auditRow says that an account read e-mail addresses from an address outside.
type auditRow struct {
	account, address string
	first            time.Time
	reads            int
	// ended is when the first read had its answer. On a slow machine, that is
	// not the moment it began.
	ended time.Time
}

// parseAudit reads an audit of the given number of columns: the four that the
// learner needs, and in quest's own also the end of the first read. bad says
// what is wrong with the first line that is not one.
func parseAudit(tsv string, columns int) (rows []auditRow, bad string) {
	if tsv == "" {
		return nil, ""
	}
	for _, line := range strings.Split(tsv, "\n") {
		f := strings.Split(line, "\t")
		if len(f) != columns {
			return nil, "the audit needs the columns account, address, first_read, and reads, but a row is: " + firstLine(line)
		}
		var times [2]time.Time
		for i, at := range append(f[2:3:3], f[4:]...) {
			var err error
			if times[i], err = time.Parse(time.DateTime, at[:min(len(at), len(time.DateTime))]); err != nil {
				return nil, "first_read is not a time: " + at
			}
		}
		reads, err := strconv.Atoi(f[3])
		if err != nil {
			return nil, "reads is not a number: " + f[3]
		}
		rows = append(rows, auditRow{f[0], f[1], times[0], reads, times[1]})
	}
	return rows, ""
}

// compareAudit counts the wrong and the missing rows. The notes do not name
// what is missing.
func compareAudit(got, want []auditRow) (wrong int, notes []string) {
	left := map[[2]string]auditRow{}
	for _, w := range want {
		left[[2]string{w.account, w.address}] = w
	}
	for _, g := range got {
		who := fmt.Sprintf("%s from %q", g.account, g.address)
		key := [2]string{g.account, g.address}
		w, ok := left[key]
		delete(left, key)
		switch {
		case !ok:
			notes = append(notes, "❌ "+who+" got no e-mail address, or is not from outside, or is listed twice")
		case g.reads != w.reads:
			notes = append(notes, fmt.Sprintf("❌ %s did not read e-mail addresses %d times", who, g.reads))
		case g.first.Before(w.first.Add(-time.Second)) || g.first.After(w.ended.Add(time.Second)):
			notes = append(notes, "❌ "+who+" read the first e-mail address at another time")
		default:
			notes = append(notes, "✅ "+who)
			continue
		}
		wrong++
	}
	if len(left) > 0 {
		notes = append(notes, fmt.Sprintf("❌ missing: %d who read e-mail addresses from outside", len(left)))
	}
	return wrong + len(left), notes
}

// openSession is a connection that somebody opened and never closed. It asks
// the same question about once a second.
type openSession struct {
	cmd *exec.Cmd
	out lockedBuffer
	// ended is closed when the client has asked its last question. That is soon
	// after the account is dropped: refusals come quickly.
	ended chan struct{}
}

// openSession connects as user with clickhouse client, whose queries all go
// through the one connection it opened, for as long as the server lets it. The
// queries last longer than any run.
func (r *Runner) openSession(user, password, sql string) (*openSession, error) {
	s := &openSession{ended: make(chan struct{})}
	s.cmd = exec.Command(r.Server.Bin, "client", "--host", "127.0.0.1", "--port", strconv.Itoa(r.Server.TCPPort),
		"--user", user, "--password", password, "--multiquery", "--ignore-error")
	s.cmd.Stdin = strings.NewReader(strings.Repeat("SELECT '"+answerMark+"' FROM ("+sql+") LIMIT 1;\nSELECT sleep(1) FORMAT Null;\n", 200))
	s.cmd.Stdout, s.cmd.Stderr = &s.out, &s.out
	if err := s.cmd.Start(); err != nil {
		return nil, err
	}
	go func() { s.cmd.Wait(); close(s.ended) }()
	return s, nil
}

// answerMark is what the server says to a question, and refusalMark is how the
// client begins the last line of a refusal.
const (
	answerMark  = "an answer"
	refusalMark = "(query: SELECT '" + answerMark
)

// tries counts the questions that had an answer or a refusal so far.
func (s *openSession) tries() int {
	n, _ := countTries(s.out.String())
	return n
}

// triedSince reports whether a question that was asked after the first n had an
// answer or a refusal, or none will be asked any more. The first question after
// n may have been on its way already.
func (s *openSession) triedSince(n int) bool {
	select {
	case <-s.ended:
		return true
	default:
		return s.tries() >= n+2
	}
}

// open reports whether the newest question had an answer.
func (s *openSession) open() bool {
	_, open := countTries(s.out.String())
	return open
}

func countTries(out string) (n int, open bool) {
	for _, line := range strings.Split(out, "\n") {
		switch {
		case line == answerMark:
			n, open = n+1, true
		case strings.HasPrefix(line, refusalMark):
			n, open = n+1, false
		}
	}
	return n, open
}

func (s *openSession) String() string { return firstLine(s.out.String()) }

func (s *openSession) close() {
	s.cmd.Process.Kill()
	<-s.ended
}

// lockedBuffer collects what a process prints while others read it.
type lockedBuffer struct {
	mu sync.Mutex
	b  strings.Builder
}

func (l *lockedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lockedBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}
