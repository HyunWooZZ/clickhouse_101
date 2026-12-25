package quest

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"clickhouse101/internal/lab"
)

// Kind "shop": the web shop keeps its orders in MySQL. quest runs the learner's
// Schema and first-load, and then sync again and again while orders change. A
// reader sees the view Table, which must say what MySQL says. In the stage
// "boss", orders change during the first load, others are deleted, and two syncs
// break; the learner's nightly runs once.
func init() {
	register("shop", kind{
		play: (*Runner).runShop,
		facts: func(r *Run) []string {
			facts := []string{thousands(shopOrders) + " orders in MySQL", "12 syncs while they change"}
			if r.Stage == "boss" {
				facts = []string{thousands(shopOrders) + " orders in MySQL", "they change from the first statement on", "two of the syncs break"}
			}
			return facts
		},
		slis: map[string]string{
			"differing_orders": "Every order is there, with the status it has in MySQL",
			"double_orders":    "Nobody sees an order twice",
			"mysql_rows_read":  "After the first load, MySQL reads at most {n} rows for us",
			"ghost_orders":     "No order is left that the shop has deleted",
			"wrong_columns":    "The other columns say what MySQL says, to the cent and the second",
		},
		files: func(r *Run) []string {
			files := []string{r.Schema, r.Files["first_load"], r.Files["sync"]}
			if r.Stage == "boss" {
				files = append(files, r.Files["nightly"])
			}
			return files
		},
		trouble: true,
	})
}

// shopRun is one run of the kind "shop".
type shopRun struct {
	*Runner
	*shop
	run   *Run
	mysql *lab.MySQL
	syncs int
	// held is whether quest holds merges back, and told whether it has said so.
	held, told bool
	// read is what to add to MySQL's own count, which includes earlier runs and
	// starts from 0 when MySQL does.
	read int64
}

// errRefused ends a run early: ClickHouse rejected a file, and the learner has
// been told.
var errRefused = errors.New("refused")

func (r *Runner) runShop(ctx context.Context, q *Quest) (bool, map[string]float64, error) {
	ctx, cancel := context.WithTimeout(ctx, q.Run.Timeout.Duration)
	defer cancel()
	m := r.Server.MySQL()
	r.printf("🧹 Starting MySQL and filling the shop with %s orders\n", thousands(shopOrders))
	s, err := openShop(ctx, m, true)
	if err != nil {
		return false, nil, err
	}
	defer s.db.Close()
	if err := r.Server.Start(ctx); err != nil {
		return false, nil, err
	}
	if err := connectShop(ctx, r.Server); err != nil {
		return false, nil, err
	}
	if ok, err := r.prepareTable(ctx, q.Run); !ok || err != nil {
		return false, nil, err
	}
	p := &shopRun{Runner: r, shop: s, run: q.Run, mysql: m}
	defer r.Server.Query(context.WithoutCancel(ctx), "SYSTEM START MERGES", nil)
	night := p.calmNight
	if q.Run.Stage == "boss" {
		night = p.roughNight
	}
	if err := night(ctx); err != nil {
		if errors.Is(err, errRefused) {
			return false, nil, nil
		}
		return false, nil, err
	}
	sli := map[string]float64{"completed": 1}
	read, err := p.rowsRead(ctx)
	if err != nil {
		return false, nil, err
	}
	sli["mysql_rows_read"] = float64(p.read + read)
	r.printf("🔁 After the first load, MySQL read %s rows for ClickHouse\n", thousands(p.read+read))

	r.printf("⚖️  Grading: comparing %s with MySQL\n\n", q.Run.Table)
	truth, err := p.orders(ctx)
	if err != nil {
		return false, nil, err
	}
	if err := p.compareOrders(ctx, truth, sli); err != nil {
		return r.rejected("the referee cannot read "+q.Run.Table, err)
	}
	if q.Run.Stage == "boss" {
		if err := p.compareColumns(ctx, truth, sli); err != nil {
			return r.rejected("the referee cannot read "+q.Run.Table, err)
		}
	}
	return r.printSLOs(q, sli), sli, nil
}

// must runs several things for the lab, one after the other.
func must(steps ...func() error) error {
	for _, step := range steps {
		if err := step(); err != nil {
			return err
		}
	}
	return nil
}

// calmNight: the shop is closed for the first load, and then opens. Every 10 s
// orders change and sync runs. Right after each sync, a few orders change in the
// same second. The last things a checkout does take 50 s to be committed.
func (p *shopRun) calmNight(ctx context.Context) error {
	if err := p.holdMerges(ctx); err != nil {
		return err
	}
	if err := p.firstLoad(ctx, nil); err != nil {
		return err
	}
	p.printf("🎮 The shop opens. Its clock says %s UTC, and an hour there takes seconds here\n", p.now.Format(time.DateTime))
	if err := p.rounds(ctx, 0, 11, nil); err != nil {
		return err
	}
	return p.sync(ctx, nil)
}

// rounds plays the rounds from to to, with an open checkout in the first five.
func (p *shopRun) rounds(ctx context.Context, from, to int, also func(round int) error) error {
	commit := func() error { return nil }
	for i := from; i < to; i++ {
		if i == 0 {
			if err := p.pass(ctx, 10*time.Second); err != nil {
				return err
			}
			var err error
			if commit, err = p.checkout(ctx, some(300, 5)); err != nil {
				return err
			}
		}
		if err := must(
			func() error { return p.pass(ctx, 10*time.Second) },
			func() error { return p.moveOn(ctx, some(100+i, 200)) },
			func() error { return p.place(ctx, 50) },
			func() error {
				if also == nil {
					return nil
				}
				return also(i)
			},
			func() error { return p.sync(ctx, nil) },
			func() error { return p.moveOn(ctx, some(200+i, 20)) },
		); err != nil {
			return err
		}
		if i == 4 {
			if err := commit(); err != nil {
				return err
			}
		}
	}
	return p.pass(ctx, 10*time.Second)
}

// roughNight: orders change while the first load runs, some are deleted, and
// after two hours without a sync, one is stopped after its first statement and
// the next one finds no MySQL.
func (p *shopRun) roughNight(ctx context.Context) error {
	hours := func(n int) error {
		return must(
			func() error { return p.pass(ctx, 10*time.Minute) },
			func() error { return p.moveOn(ctx, some(500+n, 200)) },
			func() error { return p.pass(ctx, 100*time.Minute) },
			func() error { return p.moveOn(ctx, some(550+n, 200)) },
			func() error { return p.place(ctx, 50) },
			func() error { return p.pass(ctx, 10*time.Minute) },
		)
	}
	p.printf("🎮 The shop is open. Its clock says %s UTC, and an hour there takes seconds here\n", p.now.Format(time.DateTime))
	if err := p.firstLoad(ctx, func(n int) (bool, error) {
		if n > 20 { // enough of it, whatever the file does
			return true, nil
		}
		return true, must(func() error { return hours(n) }, func() error { return p.remove(ctx, some(600+n, 20)) })
	}); err != nil {
		return err
	}
	deletes := func(round int) error { return p.remove(ctx, some(400+round, 100)) }
	if err := p.rounds(ctx, 0, 6, deletes); err != nil {
		return err
	}

	p.printf("😴 Nobody ran a sync for two hours. The next one is stopped after its first statement\n")
	if err := hours(0); err != nil {
		return err
	}
	if err := p.sync(ctx, func(int) (bool, error) { return false, nil }); err != nil {
		return err
	}
	read, err := p.rowsRead(ctx)
	if err != nil {
		return err
	}
	p.read += read // MySQL forgets when it stops
	if err := must(func() error { return p.pass(ctx, 10*time.Second) }, p.mysql.Stop); err != nil {
		return err
	}
	refusal, err := p.play(ctx, p.run.Files["sync"], nil)
	if err != nil {
		return err
	}
	says := "and does not mind"
	if refusal != nil {
		says = "and fails: " + short(refusal.Error())
	}
	p.printf("💥 MySQL restarts. The next sync finds nobody there, %s\n", says)
	if err := must(func() error { return p.mysql.Start(ctx) }, func() error { return p.pass(ctx, 10*time.Second) }); err != nil {
		return err
	}
	if err := p.rounds(ctx, 6, 9, deletes); err != nil {
		return err
	}
	if err := p.sync(ctx, nil); err != nil {
		return err
	}
	if err := p.nightly(ctx); err != nil {
		return err
	}
	if err := p.holdMerges(ctx); err != nil {
		return err
	}
	if err := p.rounds(ctx, 9, 11, nil); err != nil {
		return err
	}
	return p.sync(ctx, nil)
}

// holdMerges stops them: with luck, a merge would hide a view that shows old rows,
// and nothing promises that one comes before the next reader does.
func (p *shopRun) holdMerges(ctx context.Context) error {
	p.held = true
	_, err := p.Server.Query(ctx, "SYSTEM STOP MERGES", nil)
	return err
}

func (p *shopRun) nightly(ctx context.Context) error {
	file := p.run.Files["nightly"]
	p.printf("🌙 Running %s\n", file)
	before, err := p.rowsRead(ctx)
	if err != nil {
		return err
	}
	if refusal, err := p.play(ctx, file, nil); err != nil || refusal != nil {
		return p.refused(file, refusal, err)
	}
	if err := p.finishMutations(ctx); err != nil {
		return err
	}
	read, err := p.rowsRead(ctx)
	if err != nil {
		return err
	}
	p.printf("   MySQL read %s rows for it\n", thousands(read-before))
	return nil
}

// finishMutations gives ALTER TABLE ... DELETE the night it would have: it says OK
// before it has deleted anything. One that cannot finish is the learner's.
func (p *shopRun) finishMutations(ctx context.Context) error {
	for end := time.Now().Add(2 * time.Minute); time.Now().Before(end); {
		n, err := p.number(ctx, "SELECT count() FROM system.mutations WHERE database = '"+Database+"' AND NOT is_done AND latest_fail_reason = ''")
		if err != nil || n == 0 {
			return err
		}
		if err := sleep(ctx, 200*time.Millisecond); err != nil {
			return err
		}
	}
	return nil
}

func (p *shopRun) firstLoad(ctx context.Context, after func(int) (bool, error)) error {
	before, err := p.rowsRead(ctx)
	if err != nil {
		return err
	}
	file := p.run.Files["first_load"]
	p.printf("📥 Running %s\n", file)
	if refusal, err := p.play(ctx, file, after); err != nil || refusal != nil {
		return p.refused(file, refusal, err)
	}
	read, err := p.rowsRead(ctx)
	if err != nil {
		return err
	}
	rows, err := p.number(ctx, "SELECT count() FROM "+Database+"."+p.run.Table)
	if err != nil {
		var answer *lab.Error
		if errors.As(err, &answer) {
			return p.refused(p.run.Table, answer, nil)
		}
		return err
	}
	p.printf("   MySQL read %s rows, and %s has %s\n", thousands(read-before), p.run.Table, thousands(int64(rows)))
	p.read = -read
	return nil
}

func (p *shopRun) sync(ctx context.Context, after func(int) (bool, error)) error {
	file := p.run.Files["sync"]
	if p.syncs == 0 {
		p.printf("🔁 Running %s every 10 s of the shop's time\n", file)
	}
	p.syncs++
	refusal, err := p.play(ctx, file, after)
	if refusal != nil && p.held && strings.Contains(refusal.Text, "Cancelled merging parts") {
		if !p.told {
			p.printf("   ✋ quest holds merges back while it looks, so OPTIMIZE does nothing. A reader does not wait for one either\n")
		}
		p.told = true
		return nil
	}
	if err != nil || refusal != nil {
		return p.refused(file, refusal, err)
	}
	return nil
}

// refused tells the learner that ClickHouse rejects their file.
func (p *shopRun) refused(file string, refusal *lab.Error, err error) error {
	if err != nil {
		return err
	}
	p.printf("❌ ClickHouse rejects %s:\n%s\n", file, refusal)
	return errRefused
}

// compareOrders counts the orders that are missing or have another status than
// in MySQL, those a reader sees twice, and those that MySQL has no more.
func (p *shopRun) compareOrders(ctx context.Context, truth map[string]shopOrder, sli map[string]float64) error {
	out, err := p.Server.Query(ctx, fmt.Sprintf("SELECT toString(id), toString(status) FROM %s.%s", Database, p.run.Table), nil)
	if err != nil {
		return err
	}
	c := compareShop(truth, out)
	sli["differing_orders"], sli["double_orders"], sli["ghost_orders"] = float64(c.missing+c.old), float64(c.doubles), float64(c.ghosts)
	p.printf("   MySQL has %s orders, and %s shows %s: %s missing, %s with an old status, %s twice, %s that MySQL deleted\n",
		thousands(int64(len(truth))), p.run.Table, thousands(int64(c.shown)), thousands(int64(c.missing)), thousands(int64(c.old)), thousands(int64(c.doubles)), thousands(int64(c.ghosts)))
	for _, e := range c.examples {
		p.printf("      %s\n", e)
	}
	return nil
}

// shopDifference is how a reader's orders differ from the shop's.
type shopDifference struct {
	shown, missing, old, doubles, ghosts int
	examples                             []string
}

// compareShop compares the shop with what a reader sees: an order a line, its ID
// and its status. An order that is there twice, once with the right status,
// counts only as double.
func compareShop(truth map[string]shopOrder, tsv string) shopDifference {
	var d shopDifference
	right, seen := map[string]bool{}, map[string]string{}
	for line := range strings.Lines(tsv) {
		id, status, _ := strings.Cut(strings.TrimSuffix(line, "\n"), "\t")
		d.shown++
		if _, twice := seen[id]; twice {
			d.doubles++
		}
		seen[id] = status
		if truth[id].status == status {
			right[id] = true
		}
	}
	var wrong []string
	for id := range truth {
		switch _, there := seen[id]; {
		case !there:
			d.missing++
		case !right[id]:
			d.old++
		default:
			continue
		}
		wrong = append(wrong, id)
	}
	for id := range seen {
		if _, there := truth[id]; !there {
			d.ghosts++
		}
	}
	// The same examples every time, and the oldest changes first.
	slices.SortFunc(wrong, func(a, b string) int {
		if c := truth[a].changed.Compare(truth[b].changed); c != 0 {
			return c
		}
		return byNumber(a, b)
	})
	for i, id := range wrong {
		if i == 3 {
			break
		}
		says := "is missing"
		if was, there := seen[id]; there {
			says = "is still " + was
		}
		d.examples = append(d.examples, fmt.Sprintf("order %s %s. In MySQL it is %s, updated_at %s", id, says, truth[id].status, truth[id].changed.Format(time.DateTime)))
	}
	return d
}

// byNumber sorts numbers without leading zeros that are written as text.
func byNumber(a, b string) int {
	if len(a) != len(b) {
		return len(a) - len(b)
	}
	return strings.Compare(a, b)
}

// shopColumns are the columns that the boss fight compares as well.
var shopColumns = []struct {
	name, sql string
	of        func(shopOrder) string
	show      func(string) string
}{
	{"player_id", "toString(player_id)", func(o shopOrder) string { return o.player }, nil},
	{"amount", "toString(amount)", func(o shopOrder) string { return o.amount }, nil},
	{"created_at", "toString(toUnixTimestamp(created_at))", func(o shopOrder) string { return o.created }, moment},
	{"paid_at", "toString(toUnixTimestamp(paid_at))", func(o shopOrder) string { return o.paid }, moment},
}

func moment(unix string) string {
	if n, err := strconv.ParseInt(unix, 10, 64); err == nil {
		return time.Unix(n, 0).UTC().Format(time.DateTime) + " UTC"
	}
	return "NULL"
}

// compareColumns counts the columns that say something else than MySQL. It looks
// only at orders whose status is right, so that an old row does not count again,
// and also adds the amounts up: single amounts can look right in a type that
// cannot hold them.
func (p *shopRun) compareColumns(ctx context.Context, truth map[string]shopOrder, sli map[string]float64) error {
	columns := "toString(id), toString(status)"
	for _, c := range shopColumns {
		columns += ", " + c.sql
	}
	out, err := p.Server.Query(ctx, fmt.Sprintf("SELECT %s FROM %s.%s", columns, Database, p.run.Table), nil)
	if err != nil {
		return err
	}
	wrong, example := differentColumns(truth, out)
	sums, err := p.Server.Query(ctx, fmt.Sprintf(`SELECT toString(sum(amount)), toString(sum(toDecimal128(toString(amount), 2))) FROM %s.%s
		GROUP BY id %% 100 HAVING toString(sum(amount)) != toString(sum(toDecimal128(toString(amount), 2))) ORDER BY id %% 100`, Database, p.run.Table), nil)
	if err != nil {
		return err
	}
	if says, is, bad := strings.Cut(firstLine(sums), "\t"); bad && wrong["amount"] == 0 {
		wrong["amount"], example["amount"] = 1, fmt.Sprintf("every one is right, but sum(amount) of some orders says %s, and right is %s", says, is)
	}
	sli["wrong_columns"] = float64(len(wrong))
	for _, name := range slices.Sorted(maps.Keys(wrong)) {
		p.printf("   %s is wrong: %s\n", name, example[name])
	}
	return nil
}

// differentColumns counts, by column, the orders with another value than in
// MySQL, and describes the first. A line of tsv has the ID, the status, and
// shopColumns.
func differentColumns(truth map[string]shopOrder, tsv string) (wrong map[string]int, example map[string]string) {
	wrong, example = map[string]int{}, map[string]string{}
	first := map[string]string{}
	for line := range strings.Lines(tsv) {
		f := strings.Split(strings.TrimSuffix(line, "\n"), "\t")
		o, there := truth[f[0]]
		if !there || o.status != f[1] || len(f) != 2+len(shopColumns) {
			continue
		}
		for i, c := range shopColumns {
			got, want := f[2+i], c.of(o)
			if got == want || (c.name == "amount" && sameNumber(got, want)) {
				continue
			}
			wrong[c.name]++
			if first[c.name] == "" || byNumber(f[0], first[c.name]) < 0 {
				first[c.name] = f[0]
				if c.show != nil {
					got, want = c.show(got), c.show(want)
				}
				example[c.name] = fmt.Sprintf("order %s says %s, and MySQL %s", f[0], got, want)
			}
		}
	}
	for name, n := range wrong {
		example[name] = fmt.Sprintf("in %s orders, e.g. %s", thousands(int64(n)), example[name])
	}
	return wrong, example
}

// sameNumber says whether two decimal numbers are equal, such as 12.5 and 12.50.
func sameNumber(a, b string) bool {
	trim := func(s string) string {
		if strings.Contains(s, ".") {
			s = strings.TrimSuffix(strings.TrimRight(s, "0"), ".")
		}
		return s
	}
	return trim(a) == trim(b)
}
