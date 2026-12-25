package quest

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"clickhouse101/internal/lab"
)

// OncallSLINames lists what on-call runs measure.
var OncallSLINames = []string{"missed_incidents", "false_pages", "slowest_page_seconds"}

const (
	// pageLimit is how long an incident lasts if nobody is paged.
	pageLimit = 30 * time.Second
	// settle is how long after a harmless event a page still belongs to it.
	settle = 8 * time.Second
	// resolve is how long a page may go on after its incident is over.
	resolve = 20 * time.Second
	// plannedRestart is how long a restart may take before it is no longer
	// harmless. On a busy machine one takes longer, and then a page is right.
	plannedRestart = 6 * time.Second
)

// NightEvent is something that happens during an on-call run. A harmless one
// must not page anybody.
type NightEvent struct {
	Event    string `yaml:"event"`
	Harmless bool   `yaml:"harmless"`
}

// nightEvents are the events quest can cause. cause returns once it is
// caused, or, if it is harmless, once it is over.
var nightEvents = map[string]struct {
	says   string
	server string // the one in trouble, which the page has to name; "" is any
	cause  func(*oncall, context.Context) error
	heal   func(*oncall, context.Context) error
	// planned is how long a harmless event may last and stay harmless, if that
	// depends on the machine.
	planned time.Duration
}{
	"server_gone": {"server 3 is gone", "3",
		func(o *oncall, ctx context.Context) error { return o.c.Servers[2].Kill() },
		func(o *oncall, ctx context.Context) error { return o.c.Start(ctx) }, 0},
	"falls_behind": {"server 2 no longer gets the other servers' rows", "2",
		func(o *oncall, ctx context.Context) error { return o.on(ctx, 1, "SYSTEM STOP FETCHES "+oncallTable) },
		func(o *oncall, ctx context.Context) error { return o.on(ctx, 1, "SYSTEM START FETCHES "+oncallTable) }, 0},
	"cannot_write": {"servers 2 and 3 are gone, and server 1 takes no INSERTs without them", "1",
		func(o *oncall, ctx context.Context) error {
			return errors.Join(o.c.Servers[1].Kill(), o.c.Servers[2].Kill())
		},
		func(o *oncall, ctx context.Context) error { return o.c.Start(ctx) }, 0},
	"parts_pile_up": {"somebody inserts row by row, and merges do not keep up", "",
		func(o *oncall, ctx context.Context) error {
			if err := o.everywhere(ctx, "SYSTEM STOP MERGES "+oncallTable); err != nil {
				return err
			}
			o.startDrip(ctx)
			return nil
		},
		func(o *oncall, ctx context.Context) error {
			o.stopDrip()
			return o.everywhere(ctx, "SYSTEM START MERGES "+oncallTable)
		}, 0},

	"broken_queries": {"an analyst runs 30 queries with a typo", "",
		func(o *oncall, ctx context.Context) error {
			for i := range 30 {
				o.c.Servers[i%lab.Size].Query(ctx, "SELECT amuont FROM "+oncallTable, nil)
			}
			return nil
		}, nil, 0},
	"quick_restart": {"server 2 restarts for a new setting", "",
		func(o *oncall, ctx context.Context) error {
			if err := o.c.Servers[1].Stop(); err != nil {
				return err
			}
			return o.c.Start(ctx)
		}, nil, plannedRestart},
	"short_lag": {"the link to server 2 is slow for four seconds", "",
		func(o *oncall, ctx context.Context) error {
			if err := o.on(ctx, 1, "SYSTEM STOP FETCHES "+oncallTable); err != nil {
				return err
			}
			time.Sleep(4 * time.Second)
			return o.on(ctx, 1, "SYSTEM START FETCHES "+oncallTable)
		}, nil, 0},
	"small_inserts": {"a script inserts 100 single rows", "",
		func(o *oncall, ctx context.Context) error {
			for i := range 100 {
				if _, err := o.c.Servers[0].Query(ctx, fmt.Sprintf("INSERT INTO %s VALUES (%d, now())", oncallTable, i), map[string]string{"async_insert": "0"}); err != nil {
					return err
				}
			}
			return nil
		}, nil, 0},
}

const oncallTable = Database + ".game_events"

// oncall is one night: a cluster that takes INSERTs, Prometheus with the
// learner's rules, and what paged when.
type oncall struct {
	r     *Runner
	c     *lab.Cluster
	prom  *lab.Prometheus
	start time.Time

	stopDrip context.CancelFunc

	mu     sync.Mutex
	firing map[string]time.Time // pages that fire now, by name and server, since when
	begun  []page               // every page of the night, in order
}

type page struct {
	name, server string
	at           time.Time
}

func (p page) String() string {
	if p.server == "" {
		return p.name + " (names no server)"
	}
	return p.name + " (server " + p.server + ")"
}

// runOncall plays a night of incidents and harmless noise to the learner's
// alerting rules.
func (r *Runner) runOncall(ctx context.Context, q *Quest) (bool, map[string]float64, error) {
	run := q.Run
	ctx, cancel := context.WithTimeout(ctx, run.Timeout.Duration)
	defer cancel()
	o := &oncall{r: r, c: lab.NewCluster(r.Root), firing: map[string]time.Time{}, stopDrip: func() {}}
	o.prom = o.c.Prometheus()
	r.printf("🧹 Starting three servers with empty disks, and Prometheus with %s\n", run.Rules)
	if err := o.c.Reset(ctx); err != nil {
		return false, nil, err
	}
	defer o.c.Start(context.WithoutCancel(ctx))
	for _, s := range o.c.Servers {
		if _, err := s.Query(ctx, "CREATE DATABASE "+Database, nil); err != nil {
			return false, nil, err
		}
	}
	if err := o.on(ctx, 0, "CREATE TABLE "+oncallTable+" ON CLUSTER "+lab.ClusterName+
		" (id UInt64, at DateTime) ENGINE = ReplicatedMergeTree('/clickhouse/tables/{shard}/game_events', '{replica}') ORDER BY id"); err != nil {
		return false, nil, err
	}
	if err := o.prom.Start(ctx, filepath.Join(r.Root, run.Rules)); err != nil {
		var wrong *lab.RulesError
		if !errors.As(err, &wrong) {
			return false, nil, err
		}
		r.printf("❌ Prometheus rejects %s:\n%s\n", run.Rules, wrong.Text)
		return false, nil, nil
	}

	background, stop := context.WithCancel(ctx)
	var wg sync.WaitGroup
	defer func() { stop(); wg.Wait() }()
	wg.Go(func() { o.traffic(background) })
	wg.Go(func() { o.watch(background) })
	o.start = time.Now()
	r.printf("🌙 The night begins. Look over its shoulder: %s/alerts\n", o.prom.URL())

	sli := map[string]float64{"completed": 1, "missed_incidents": 0, "false_pages": 0, "slowest_page_seconds": 0}
	blamed := map[string]bool{} // a page that never ends is one false page, not one per event
	blame := func(p page, why string) {
		if key := p.name + "/" + p.server; !blamed[key] {
			blamed[key] = true
			sli["false_pages"]++
			r.printf("   🥱 t+%s %s pages, %s\n", o.at(p.at), p, why)
		}
	}
	if err := sleep(ctx, 6*time.Second); err != nil {
		return o.outOfTime(ctx, err)
	}
	for _, p := range o.since(o.start) {
		blame(p, "and nothing has happened yet")
	}
	for _, night := range run.Night {
		ev := nightEvents[night.Event]
		began := time.Now()
		if night.Harmless {
			r.printf("🍃 t+%s %s\n", o.at(began), ev.says)
			if err := ev.cause(o, ctx); err != nil {
				return false, nil, fmt.Errorf("%s: %w", night.Event, err)
			}
			lasted := time.Since(began)
			if err := sleep(ctx, settle); err != nil {
				return o.outOfTime(ctx, err)
			}
			for _, p := range o.since(began) {
				if deserved(p.at.Sub(began), lasted, ev.planned) {
					r.printf("   ⏳ t+%s %s pages. That took %.0f s and was planned for %s, so the page is right\n", o.at(p.at), p, lasted.Seconds(), ev.planned)
					continue
				}
				blame(p, "for nothing")
			}
			continue
		}

		r.printf("💥 t+%s %s\n", o.at(began), ev.says)
		if err := ev.cause(o, ctx); err != nil {
			return false, nil, fmt.Errorf("%s: %w", night.Event, err)
		}
		took, err := o.waitForPage(ctx, began, ev.server)
		if err != nil {
			return o.outOfTime(ctx, err)
		}
		sli["slowest_page_seconds"] = max(sli["slowest_page_seconds"], took.Seconds())
		if took >= pageLimit {
			sli["missed_incidents"]++
			about := ""
			if ev.server != "" {
				about = " about server " + ev.server
			}
			r.printf("   😴 nobody was paged%s within %s\n", about, pageLimit)
		}
		if err := ev.heal(o, ctx); err != nil {
			return false, nil, fmt.Errorf("heal %s: %w", night.Event, err)
		}
		healed := time.Now()
		r.printf("💚 t+%s repaired\n", o.at(healed))
		for len(o.current()) > 0 && time.Since(healed) < resolve {
			if err := sleep(ctx, 250*time.Millisecond); err != nil {
				return o.outOfTime(ctx, err)
			}
		}
		for _, p := range o.current() {
			blame(p, fmt.Sprintf("and still does %s after the repair", resolve))
		}
	}
	r.printf("🌅 t+%s The night is over\n", o.at(time.Now()))
	return r.printSLOs(q, sli), sli, nil
}

// deserved reports whether a page that came after some time was right although
// the event is a harmless one: it lasted longer than planned, and the page
// waited for that.
func deserved(after, lasted, planned time.Duration) bool {
	return planned > 0 && lasted > planned && after >= planned
}

func (o *oncall) outOfTime(ctx context.Context, err error) (bool, map[string]float64, error) {
	if !errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return false, nil, err
	}
	return false, nil, errors.New("the night took longer than its time limit: is this machine very busy?")
}

func (o *oncall) at(t time.Time) time.Duration { return t.Sub(o.start).Round(time.Second) }

// waitForPage returns how long it took until a page that names server began, or
// pageLimit if none did.
func (o *oncall) waitForPage(ctx context.Context, began time.Time, server string) (time.Duration, error) {
	for time.Since(began) < pageLimit {
		for _, p := range o.since(began) {
			if p.server == server || server == "" && p.server != "" {
				took := p.at.Sub(began)
				o.r.printf("   📟 t+%s %s pages, after %.0f s\n", o.at(p.at), p, took.Seconds())
				return took, nil
			}
		}
		if err := sleep(ctx, 100*time.Millisecond); err != nil {
			return 0, err
		}
	}
	return pageLimit, nil
}

// watch keeps the list of pages up to date. An alert pages if it fires and has
// the label severity: page.
func (o *oncall) watch(ctx context.Context) {
	for ctx.Err() == nil {
		alerts, err := o.prom.Alerts(ctx)
		if err == nil {
			o.update(alerts, time.Now())
		}
		sleep(ctx, 250*time.Millisecond)
	}
}

func (o *oncall) update(alerts []lab.Alert, now time.Time) {
	o.mu.Lock()
	defer o.mu.Unlock()
	firing := map[string]time.Time{}
	for _, a := range alerts {
		if a.State != "firing" || a.Labels["severity"] != "page" {
			continue
		}
		p := page{a.Labels["alertname"], a.Labels["server"], now}
		key := p.name + "/" + p.server
		since, already := o.firing[key]
		if _, seen := firing[key]; !already && !seen {
			since = now
			o.begun = append(o.begun, p)
		}
		firing[key] = since
	}
	o.firing = firing
}

// since returns the pages that began at t or later.
func (o *oncall) since(t time.Time) []page {
	o.mu.Lock()
	defer o.mu.Unlock()
	i := slices.IndexFunc(o.begun, func(p page) bool { return !p.at.Before(t) })
	if i < 0 {
		return nil
	}
	return slices.Clone(o.begun[i:])
}

// current returns the pages that fire now.
func (o *oncall) current() []page {
	o.mu.Lock()
	defer o.mu.Unlock()
	var out []page
	for _, key := range slices.Sorted(maps.Keys(o.firing)) {
		name, server, _ := strings.Cut(key, "/")
		out = append(out, page{name, server, o.firing[key]})
	}
	return out
}

// traffic inserts a small batch three times a second, to one server after
// another, whether it works or not: the night is about noticing.
func (o *oncall) traffic(ctx context.Context) {
	for i := 0; ctx.Err() == nil; i++ {
		qctx, cancel := context.WithTimeout(ctx, 3*time.Second)
		o.c.Servers[i%lab.Size].Query(qctx, fmt.Sprintf("INSERT INTO %s SELECT 1000000 + %d * 1000 + number, now() FROM numbers(1000)", oncallTable, i), nil)
		cancel()
		sleep(ctx, 330*time.Millisecond)
	}
}

// startDrip inserts about 50 single rows a second until stopDrip.
func (o *oncall) startDrip(ctx context.Context) {
	ctx, cancel := context.WithCancel(ctx)
	var wg sync.WaitGroup
	for w := range 4 {
		wg.Go(func() {
			for i := 0; ctx.Err() == nil; i++ {
				o.c.Servers[0].Query(ctx, fmt.Sprintf("INSERT INTO %s VALUES (%d, now())", oncallTable, 10_000_000*(w+1)+i), map[string]string{"async_insert": "0"})
				sleep(ctx, 70*time.Millisecond)
			}
		})
	}
	o.stopDrip = func() { cancel(); wg.Wait() }
}

func (o *oncall) on(ctx context.Context, i int, sql string) error {
	_, err := o.c.Servers[i].Query(ctx, sql, nil)
	return err
}

func (o *oncall) everywhere(ctx context.Context, sql string) error {
	for i := range o.c.Servers {
		if err := o.on(ctx, i, sql); err != nil {
			return err
		}
	}
	return nil
}

func sleep(ctx context.Context, d time.Duration) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(d):
		return nil
	}
}
