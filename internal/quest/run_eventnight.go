package quest

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"clickhouse101/internal/lab"
)

func init() {
	register("eventnight", kind{
		play: (*Runner).runEventNight,
		facts: func(*Run) []string {
			return []string{"your design, with " + thousands(raidSeason-nightFirst) + " events in it",
				fmt.Sprintf("%s events a second", thousands(int64(nightBatch*time.Second/nightEvery))),
				"the wall asks one server after another, whoever lets it in",
				"three things go wrong, in the same order every time"}
		},
		slis: map[string]string{
			"lost_rows":        "No event is missing from the table",
			"duplicate_rows":   "No event is in the table twice",
			"wrong_answers":    "The wall never shows a wrong number",
			"dark_seconds":     "The wall is never without news for more than {n} s",
			"unusable_servers": "In the end, every server has every event, and answers everybody",
		},
		files: func(r *Run) []string {
			var out []string
			for _, name := range []string{"design", "schema", "insert", "people", "undo", "replace"} {
				out = append(out, r.Files[name])
			}
			return out
		},
		trouble: true,
	})
}

const (
	// nightFirst is the first event that is in the table when the night begins.
	nightFirst = raidSeason / 2
	// The loader has a batch of nightBatch events every nightEvery.
	nightBatch = 500
	nightEvery = 500 * time.Millisecond
	// nightBatches is how many there are: enough for the slowest runbooks.
	nightBatches = 400

	// nightLoss is when server 1 dies, and nightSpare how long it takes until
	// there is another one.
	nightLoss  = 4 * time.Second
	nightSpare = 26 * time.Second
	// nightSlip is how long after the loss somebody drops the table, at the
	// earliest and at the latest. In between it is when the loader has caught up.
	nightSlip     = 5 * time.Second
	nightSlipLast = 15 * time.Second
	// nightPage is how long it takes until somebody is paged and there.
	nightPage = 2 * time.Second
	// nightCopy is how long the new server needs to copy the table, at least.
	// With this little data it would be done before anybody looked.
	nightCopy = 8 * time.Second
	// nightCalm is how long the night goes on after the last runbook.
	nightCalm = 5 * time.Second
	// nightUndo and nightReplace are how long the runbooks may take.
	nightUndo    = 45 * time.Second
	nightReplace = time.Minute
	// nightBehind is how far a server's answer may be behind what had its OK: a
	// copy that waits for a new Keeper leader is no mistake of the learner's.
	nightBehind = 15 * time.Second
	// nightGiveUp is how long the loader tries to get rid of its last batches.
	nightGiveUp = 10 * time.Second
	// nightAsk is the pause between two questions of the wall.
	nightAsk = 100 * time.Millisecond
	// nightPassword is what people.sql gives everybody.
	nightPassword = "studio"
)

// eventNight is one Event Night.
type eventNight struct {
	*stage
	start time.Time
	todo  []raidBatch
	// sum[n] is how many purchases the wall counts when it has all batches before n.
	sum []int64

	mu   sync.Mutex
	sent int         // batches the loader has begun
	ok   []time.Time // when each batch had its OK
	over time.Time   // when the loader gets no new batches any more
	// lose and slip are set when the next batch is to be the one that server 1
	// dies with, or the one during which somebody drops the table. They get the
	// result.
	lose, slip chan error
	says       map[string]bool

	// What the wall saw.
	seen        int // batches in the freshest right answer
	asked, bad  int
	dark        time.Duration
	darkAt      time.Duration
	isDark      bool
	whyNoAnswer string
}

// runEventNight plays Event Night on the learner's own design.
func (r *Runner) runEventNight(ctx context.Context, q *Quest) (bool, map[string]float64, error) {
	files := q.Run.Files
	ctx, cancel := context.WithTimeout(ctx, q.Run.Timeout.Duration)
	defer cancel()
	t, err := r.raise(ctx, files)
	if t == nil || err != nil {
		return false, nil, err
	}
	n := &eventNight{stage: t, says: map[string]bool{}}
	// Whatever happens, leave three running servers behind.
	defer func() {
		t.c.Servers[0].Override("slow-link.xml", "")
		t.c.Start(context.WithoutCancel(ctx))
	}()
	for i := range t.c.Servers {
		if ok, err := t.script(ctx, i, files["people"]); !ok || err != nil {
			return false, nil, err
		}
	}
	size, ok, err := n.evening(ctx)
	if !ok || err != nil {
		return false, nil, err
	}

	r.printf("🌙 The night begins: %s events a second, to one server after another\n", thousands(int64(nightBatch*time.Second/nightEvery)))
	n.start = time.Now()
	play, stop := context.WithCancel(ctx)
	defer stop()
	loaded, watched := make(chan struct{}), make(chan struct{})
	go func() { defer close(loaded); n.load(play) }()
	go func() { defer close(watched); n.watch(play) }()
	defer func() { stop(); <-loaded; <-watched }()

	ok, err = n.play(ctx, files, size)
	if err != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			r.printf("⏰ Stopped: the night did not end within %s\n", q.Run.Timeout.Duration)
			return false, nil, nil
		}
		return false, nil, err
	}
	due := n.finish()
	<-loaded
	if err := sleep(ctx, time.Second); err != nil {
		return false, nil, err
	}
	stop()
	<-watched
	if err := ctx.Err(); err != nil {
		return false, nil, err
	}
	r.printf("🌅 %s The night is over\n", n.at())
	sli := map[string]float64{
		"completed":     0,
		"wrong_answers": float64(n.bad),
		"dark_seconds":  n.dark.Round(100 * time.Millisecond).Seconds(),
	}
	if ok {
		sli["completed"] = 1
	}
	if err := n.grade(ctx, due, sli); err != nil {
		return false, nil, err
	}
	return r.printSLOs(q, sli), sli, nil
}

// evening fills the tables with what happened before the night, makes a backup,
// and prepares the loader's batches. size is how many bytes a copy takes.
func (n *eventNight) evening(ctx context.Context) (size float64, ok bool, err error) {
	n.r.printf("🌆 The evening: %s events since December 26, and a backup called evening\n", thousands(raidSeason-nightFirst))
	if ok, err := n.fill(ctx, nightFirst, raidSeason-nightFirst); !ok || err != nil {
		return 0, false, err
	}
	one := &Runner{Server: n.c.Servers[0]}
	if err := emptyDir(one.Server.BackupDir()); err != nil {
		return 0, false, err
	}
	if err := one.queries(ctx, "BACKUP DATABASE "+Database+" ON CLUSTER "+raidLayout+" TO Disk('backups', 'evening')"); err != nil {
		return 0, false, err
	}
	if size, err = one.number(ctx, "SELECT sum(bytes_on_disk) FROM system.parts WHERE active AND database = '"+Database+"'"); err != nil {
		return 0, false, err
	}
	if n.todo, err = n.batches(ctx, raidSeason, nightBatches, nightBatch); err != nil {
		return 0, false, err
	}
	before, err := one.number(ctx, fmt.Sprintf("SELECT countIf(event_type = 'purchase' AND event_time >= '%s') FROM (%s)", raidDayBegins, raidEvents(nightFirst, raidSeason-nightFirst)))
	if err != nil {
		return 0, false, err
	}
	n.ok = make([]time.Time, len(n.todo))
	n.sum = []int64{int64(before)}
	for i, b := range n.todo {
		n.sum = append(n.sum, n.sum[i]+b.purchases)
	}
	return size, true, nil
}

// play causes the failures of the night and runs the learner's runbooks. ok is
// false if one of them did not end well.
func (n *eventNight) play(ctx context.Context, files map[string]string, size float64) (ok bool, err error) {
	if err := sleep(ctx, nightLoss); err != nil {
		return false, err
	}
	if err := n.order(ctx, &n.lose, time.Minute); err != nil {
		return false, fmt.Errorf("lose server 1: %w", err)
	}
	lost := time.Now()
	n.r.printf("💥 %s server 1 said OK to a batch, and died. Its disk is gone, too\n", n.at())

	for time.Since(lost) < nightSlipLast && (time.Since(lost) < nightSlip || !n.caughtUp()) {
		if err := sleep(ctx, 100*time.Millisecond); err != nil {
			return false, err
		}
	}
	err = n.order(ctx, &n.slip, 3*time.Second)
	if errors.Is(err, errNobody) { // no INSERT works, so there is none to answer
		err = n.dropTable(ctx)
	}
	if err != nil {
		return false, fmt.Errorf("drop the table: %w", err)
	}
	n.r.printf("💥 %s a colleague prepares the new server, reads \"Replica server1 already exists\", and wants a clean start:\n"+
		"      server 2> DROP TABLE %s ON CLUSTER %s\n", n.at(), raidTable, raidLayout)
	if err := sleep(ctx, nightPage); err != nil {
		return false, err
	}
	ok = true
	run := func(file string, limit time.Duration) error {
		through, err := n.r.runbook(ctx, file, limit)
		if through {
			n.r.printf("🏁 %s the runbook is through\n", n.at())
		}
		ok = ok && through
		return err
	}
	n.r.printf("📟 %s the page says: the wall gets no answer. Running %s\n", n.at(), files["undo"])
	if err := run(files["undo"], nightUndo); err != nil {
		return false, err
	}

	if late := time.Since(lost.Add(nightSpare)); late > time.Second {
		n.r.printf("   ⏳ %s the new server has been waiting for %.0f s, because whoever is on call was busy\n", n.at(), late.Seconds())
	}
	if err := sleep(ctx, time.Until(lost.Add(nightSpare))); err != nil {
		return false, err
	}
	if err := n.moveIn(ctx, size); err != nil {
		return false, fmt.Errorf("start a new server 1: %w", err)
	}
	n.r.printf("🆕 %s a new server 1 is up, with our config files and an empty database %s. Running %s\n", n.at(), Database, files["replace"])
	if err := run(files["replace"], nightReplace); err != nil {
		return false, err
	}
	return ok, sleep(ctx, nightCalm)
}

// moveIn starts a server 1 that has never seen the others. Its link is slow, so
// that copying size bytes takes a while.
func (n *eventNight) moveIn(ctx context.Context, size float64) error {
	s := n.c.Servers[0]
	speed := max(1_000_000, size/nightCopy.Seconds())
	if err := errors.Join(
		s.Override("design.xml", n.d.config(n.c, 0)),
		s.Override("slow-link.xml", fmt.Sprintf("    <!-- quest: tonight the link is slow. quest removes this file after the check. -->\n"+
			"    <max_replicated_fetches_network_bandwidth_for_server>%.0f</max_replicated_fetches_network_bandwidth_for_server>", speed)),
		s.Start(ctx), s.WaitKeeper(ctx)); err != nil {
		return err
	}
	// It finds what others told the whole cluster while there was no server 1.
	// Without a database, all of that fails, and it must not come later and hit
	// the tables that the runbook makes.
	on := &Runner{Server: s}
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); {
		waiting, err := on.number(ctx, fmt.Sprintf("SELECT count() FROM system.distributed_ddl_queue WHERE port = %d AND status != 'Finished'", s.TCPPort))
		if err == nil && waiting == 0 {
			break
		}
		if err := sleep(ctx, 200*time.Millisecond); err != nil {
			return err
		}
	}
	return on.queries(ctx, "CREATE DATABASE "+Database)
}

// dropTable is the colleague's mistake. It returns when no server that is up
// has the table any more.
func (n *eventNight) dropTable(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	if _, err := n.c.Servers[1].Query(ctx, "DROP TABLE "+raidTable+" ON CLUSTER "+raidLayout, map[string]string{"distributed_ddl_task_timeout": "0"}); err != nil {
		return err
	}
	for i, s := range n.c.Servers[:n.d.members()] {
		for i > 0 {
			out, err := s.Query(ctx, "EXISTS TABLE "+raidTable, nil)
			if err != nil {
				return err
			}
			if out == "0" {
				break
			}
			if err := sleep(ctx, 20*time.Millisecond); err != nil {
				return err
			}
		}
	}
	return nil
}

var errNobody = errors.New("no batch came along")

// order asks the loader to cause a failure with its next batch, and returns
// when that is done, or errNobody if no batch had its OK within limit.
func (n *eventNight) order(ctx context.Context, what *chan error, limit time.Duration) error {
	done := make(chan error, 1)
	n.mu.Lock()
	*what = done
	n.mu.Unlock()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case err := <-done:
		return err
	case <-time.After(limit):
	}
	n.mu.Lock()
	taken := *what == nil
	*what = nil
	n.mu.Unlock()
	if taken { // it has begun meanwhile
		return <-done
	}
	return errNobody
}

// take returns the failure that is due, once.
func (n *eventNight) take(what *chan error) chan error {
	n.mu.Lock()
	defer n.mu.Unlock()
	c := *what
	*what = nil
	return c
}

// caughtUp reports whether every batch that is due has its OK, but for the
// newest.
func (n *eventNight) caughtUp() bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	return time.Since(n.start.Add(time.Duration(n.sent)*nightEvery)) < nightEvery && n.sent >= 2 && !n.ok[n.sent-2].IsZero()
}

// finish lets the loader end with what is due by now, and returns how many
// batches that is.
func (n *eventNight) finish() (due int) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.over = time.Now()
	return min(len(n.todo), int(n.over.Sub(n.start)/nightEvery)+1)
}

// isOver reports whether there is no batch any more at t.
func (n *eventNight) isOver(t time.Time) bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	return !n.over.IsZero() && t.After(n.over)
}

// load is the loader. It has a batch every nightEvery, and sends each, unchanged,
// to one server after another until one says OK.
func (n *eventNight) load(ctx context.Context) {
	refused := map[int]string{}
	for j := range n.todo {
		due := n.start.Add(time.Duration(j) * nightEvery)
		for time.Now().Before(due) && !n.isOver(due) {
			if sleep(ctx, min(50*time.Millisecond, time.Until(due))) != nil {
				return
			}
		}
		if n.isOver(due) {
			return
		}
		n.mu.Lock()
		n.sent = j + 1
		n.mu.Unlock()
		for try := 0; ; try++ {
			i := (j + try) % n.d.members()
			err := n.send(ctx, i, n.todo[j].rows)
			if err == nil {
				delete(refused, i)
				break
			}
			if ctx.Err() != nil {
				return
			}
			if why := plainly(err); refused[i] != why { // once per outage
				refused[i] = why
				n.r.printf("   loader: no OK from server %d (%s)\n", i+1, why)
			}
			if n.isOver(time.Now().Add(-nightGiveUp)) {
				n.r.printf("   loader: nobody takes the last batches\n")
				return
			}
			if try%n.d.members() == n.d.members()-1 && sleep(ctx, 200*time.Millisecond) != nil { // everybody refused
				return
			}
		}
		n.mu.Lock()
		n.ok[j] = time.Now()
		n.mu.Unlock()
	}
}

// send inserts a batch on server i, and causes the failure that is due with it.
func (n *eventNight) send(ctx context.Context, i int, rows string) error {
	s := n.c.Servers[i]
	tryCtx, cancel := context.WithTimeout(ctx, insertTry)
	defer cancel()
	target := n.insertURL(i, "loader", nightPassword)
	if i == 0 {
		if lose := n.take(&n.lose); lose != nil {
			return n.sendAndDie(tryCtx, s, target, rows, lose)
		}
	}
	if err := post(tryCtx, target, rows); err != nil {
		return err
	}
	if slip := n.take(&n.slip); slip != nil {
		n.r.printf("💥 %s the network loses the OK to a batch, so the loader will send it again\n", n.at())
		slip <- n.dropTable(ctx)
		return errors.New("no answer")
	}
	return nil
}

// sendAndDie sends server s its last batch. It dies right after its OK, before
// the loader hears it. While the batch is on its way, the server sends the
// others nothing, so that an OK that did not wait for a second copy is one for
// rows that nobody else has.
func (n *eventNight) sendAndDie(ctx context.Context, s *lab.Server, target, rows string, lose chan error) error {
	kill, err := s.Killer()
	if err != nil {
		lose <- err
		return err
	}
	s.Query(ctx, "SYSTEM STOP REPLICATED SENDS "+n.local, nil)
	answer := make(chan error, 1)
	go func() { answer <- post(ctx, target, rows) }()
	select {
	case err = <-answer:
	case <-time.After(slowLink):
		s.Query(ctx, "SYSTEM START REPLICATED SENDS "+n.local, nil)
		err = <-answer
	}
	lose <- errors.Join(kill(), s.Destroy())
	return err
}

// watch is the wall: it asks one server after another how many purchases there
// are today, and shows every answer it gets.
func (n *eventNight) watch(ctx context.Context) {
	for k := 0; ctx.Err() == nil; k++ {
		i := k % n.d.members()
		atLeast := n.stored(time.Now().Add(-nightBehind))
		qctx, cancel := context.WithTimeout(ctx, 3*time.Second)
		out, err := n.c.Servers[i].Query(qctx, raidWallSQL, map[string]string{"user": "wall", "password": nightPassword})
		cancel()
		if ctx.Err() != nil {
			return
		}
		var count int64
		if err == nil {
			_, err = fmt.Sscan(out, &count)
		}
		n.note(i, count, atLeast, err)
		sleep(ctx, nightAsk)
	}
}

// stored returns how many batches had their OK by t.
func (n *eventNight) stored(t time.Time) int {
	n.mu.Lock()
	defer n.mu.Unlock()
	return sort.Search(n.sent, func(j int) bool { return n.ok[j].IsZero() || n.ok[j].After(t) })
}

// note takes down what server i answered: count purchases, or an error. The
// first atLeast batches have to be in it.
func (n *eventNight) note(i int, count int64, atLeast int, err error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	now := time.Now()
	if err != nil {
		if why := plainly(err); why != "no answer" {
			n.whyNoAnswer = fmt.Sprintf(" (server %d: %s)", i+1, why)
		}
	} else {
		n.asked++
		if low, high := n.sum[atLeast], n.sum[n.sent]; count < low || count > high {
			n.bad++
			if key := fmt.Sprint("wrong", i, count > high); !n.says[key] {
				n.says[key] = true
				right := "at least " + thousands(low)
				if count > high {
					right = "at most " + thousands(high)
				}
				n.r.printf("   📉 %s server %d tells the wall %s purchases, and %s is right\n", n.atLocked(now), i+1, thousands(count), right)
			}
		} else {
			n.seen = max(n.seen, sort.Search(n.sent+1, func(j int) bool { return n.sum[j] > count })-1)
		}
	}
	// The wall is dark since the first batch was due that it has not seen.
	since := n.start.Add(time.Duration(n.seen) * nightEvery)
	dark := now.Sub(since)
	if dark > n.dark {
		n.dark, n.darkAt = dark, since.Sub(n.start)
	}
	switch {
	case dark >= 3*time.Second && !n.isDark:
		n.isDark = true
		n.r.printf("   🌑 %s the wall has had no news for %.0f s%s\n", n.atLocked(now), dark.Seconds(), n.whyNoAnswer)
	case dark < 2*time.Second && n.isDark:
		n.isDark = false
		n.r.printf("   💡 %s the wall has news again\n", n.atLocked(now))
	}
}

// plainly says in a few words why a server did not do what the loader or the
// wall asked for.
func plainly(err error) string {
	text := err.Error()
	var answer *lab.Error
	switch {
	case strings.Contains(text, "(AUTHENTICATION_FAILED)"):
		return "no such account"
	case strings.Contains(text, "(UNKNOWN_TABLE)"), strings.Contains(text, "(UNKNOWN_DATABASE)"):
		return "no such table"
	case strings.Contains(text, "DB::Exception"), errors.As(err, &answer):
		return short(text)
	}
	return "no answer"
}

func (n *eventNight) at() string { return n.atLocked(time.Now()) }

func (n *eventNight) atLocked(t time.Time) string {
	return "t+" + t.Sub(n.start).Round(time.Second).String()
}

// grade compares every server with what the loader had to store: the evening's
// events, and due batches of the night.
func (n *eventNight) grade(ctx context.Context, due int, sli map[string]float64) error {
	n.r.printf("⚖️  Grading: asking every server as the wall and as the analyst, and counting its events\n")
	n.sync(ctx)
	want := float64(raidSeason - nightFirst + due*nightBatch)
	var have [lab.Size]float64
	var most float64
	for i, s := range n.c.Servers[:n.d.members()] {
		out, err := s.Query(ctx, "SELECT count(), uniqExact(event_id) FROM "+raidTable, nil)
		var answer *lab.Error
		if err != nil && !errors.As(err, &answer) {
			return err
		}
		var rows float64
		if err == nil {
			if _, err := fmt.Sscan(out, &rows, &have[i]); err != nil {
				return err
			}
		}
		most = max(most, have[i])
		sli["duplicate_rows"] = max(sli["duplicate_rows"], rows-have[i])
	}
	sli["lost_rows"] = max(0, want-most)
	sli["unusable_servers"] = 0
	n.r.printf("\n   the loader had %s events for the table, those of the evening included\n", thousands(int64(want)))
	for i, s := range n.c.Servers[:n.d.members()] {
		wrong := ""
		for _, user := range []string{"wall", "analyst"} {
			if _, err := s.Query(ctx, raidWallSQL, map[string]string{"user": user, "password": nightPassword}); err != nil {
				wrong += fmt.Sprintf(" · the %s gets no answer: %s", user, plainly(err))
			}
		}
		if have[i] < most || have[i] == 0 {
			wrong += " · not every event"
		}
		if wrong != "" {
			sli["unusable_servers"]++
		} else {
			wrong = " · the wall and the analyst get their answers"
		}
		n.r.printf("   server %d: %s events%s\n", i+1, thousands(int64(have[i])), wrong)
	}
	n.r.printf("   the wall got %s answers, and %s were wrong. Its longest time without news was %.1f s, from t+%s on\n",
		thousands(int64(n.asked)), thousands(int64(n.bad)), n.dark.Seconds(), n.darkAt.Round(time.Second))
	return nil
}
