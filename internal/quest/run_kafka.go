package quest

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	"clickhouse101/internal/lab"
	"clickhouse101/internal/sim"

	"github.com/twmb/franz-go/pkg/kadm"
	"github.com/twmb/franz-go/pkg/kgo"
)

const (
	// kafkaTopic is the topic of Kafka Quest, the sister course, with the same
	// events in it.
	kafkaTopic      = "game.events"
	kafkaPartitions = 3
	kafkaRate       = 2000

	// daytimeEvents is how many events a run of stage "daytime" has, and
	// badBuildAt and badBuildEvents are where one server has nothing but broken
	// ones.
	daytimeEvents  = 40_000
	badBuildAt     = 20_000
	badBuildEvents = 300

	// nightEventCount is how many events wait in the topic in stage "morning",
	// the last nightNewEvents of them in version 3 of the format.
	nightEventCount = 40_000
	nightNewEvents  = 16_000
	// repairLimit is several times what a repair takes, for a slow machine.
	repairLimit = 90 * time.Second
	// lateAfter is how far readers may be behind the game.
	lateAfter = 5 * time.Second
	// microsPerCent converts version 3's price.amount_micros to the amount of
	// version 2.
	microsPerCent = 10_000
)

// nightSQL is the pipeline that ran while the format changed. It is the lab's,
// so that nobody can repair the night before it happens.
const nightSQL = `CREATE TABLE studio.events_queue
(
    event_id String, event_type LowCardinality(String), player_id String, server_id LowCardinality(String),
    event_time DateTime64(3), platform LowCardinality(String), amount UInt32
)
ENGINE = Kafka(studio_kafka)
SETTINGS kafka_topic_list = 'game.events', kafka_group_name = 'clickhouse', kafka_format = 'JSONEachRow', kafka_flush_interval_ms = 500;

CREATE TABLE studio.game_events
(
    event_id String, event_type LowCardinality(String), player_id String, server_id LowCardinality(String),
    event_time DateTime64(3), platform LowCardinality(String), amount UInt32
)
ENGINE = MergeTree ORDER BY event_time;

CREATE MATERIALIZED VIEW studio.events_mv TO studio.game_events AS SELECT * FROM studio.events_queue;

CREATE VIEW studio.events AS SELECT * FROM studio.game_events`

func init() {
	register("kafka", kind{
		play: func(r *Runner, ctx context.Context, q *Quest) (bool, map[string]float64, error) {
			ctx, cancel := context.WithTimeout(ctx, q.Run.Timeout.Duration)
			defer cancel()
			if q.Run.Stage == "morning" {
				return r.runKafkaMorning(ctx, q)
			}
			return r.runKafkaDaytime(ctx, q)
		},
		facts: func(run *Run) []string {
			if run.Stage == "morning" {
				return []string{thousands(nightEventCount) + " events of the night in the topic", "new ones all the time", "one crash of ClickHouse"}
			}
			return []string{fmt.Sprintf("%s events at %s/s, through Kafka", thousands(daytimeEvents), thousands(kafkaRate)), "a few broken messages", "one bad build"}
		},
		slis: map[string]string{
			"lost_rows":         plainSLOs["lost_rows"],
			"duplicate_rows":    plainSLOs["duplicate_rows"],
			"unexpected_rows":   plainSLOs["unexpected_rows"],
			"late_pct":          "Readers are more than 5 s behind the game for at most {n}% of the time",
			"unreported_broken": "Every broken message is kept, together with its error",
			"wrong_amounts":     "Every purchase shows what the player paid",
			"hidden_events":     "While you repair, readers still see every event they saw before",
		},
		files: func(run *Run) []string {
			if run.Stage == "morning" {
				return []string{run.Runbook}
			}
			return []string{run.Schema}
		},
		trouble: true,
	})
}

// runKafkaDaytime sends events through Kafka to the learner's pipeline, some of
// them broken, and looks at what readers find in studio.events.
func (r *Runner) runKafkaDaytime(ctx context.Context, q *Quest) (bool, map[string]float64, error) {
	run := q.Run
	k, err := r.startKafka(ctx)
	if err != nil {
		return false, nil, err
	}
	defer k.close()
	r.printf("🧹 ClickHouse and Kafka are up, the topic %s is empty. Running %s\n", kafkaTopic, run.Schema)
	if err := r.Server.Script(ctx, filepath.Join(r.Root, run.Schema), Database); err != nil {
		return r.rejected("ClickHouse does not take "+run.Schema, err)
	}
	for _, name := range []string{"events", "broken_messages"} {
		if out, err := r.Server.Query(ctx, "EXISTS TABLE "+Database+"."+name, nil); err != nil {
			return false, nil, err
		} else if out != "1" {
			r.printf("❌ %s creates no %s.%s, which others read\n", run.Schema, Database, name)
			return false, nil, nil
		}
	}
	// A Kafka table begins to read with its first view, and a block goes only to
	// the views that were there when it began. Whether one began between two
	// views of the file is luck, so end it here, while the topic is empty.
	if err := r.queries(ctx, "SYSTEM CANCEL ALL BACKGROUND"); err != nil {
		return false, nil, err
	}
	if ok, err := k.waitReading(ctx); !ok || err != nil {
		return false, nil, err
	}

	r.printf("🎮 The game servers send %s events at %s/s. Now and then a message is broken\n", thousands(daytimeEvents), thousands(kafkaRate))
	late := k.watchLate(ctx)
	err = k.play(ctx, daytimeEvents, kafkaRate, func(i int, ev sim.Event) ([]byte, bool) {
		if i == badBuildAt {
			r.printf("💥 One game server runs a bad build: %d messages end in the middle\n", badBuildEvents)
		}
		b := eventJSON(ev, 2)
		switch {
		case i >= badBuildAt && i < badBuildAt+badBuildEvents:
			return b[:len(b)/2], true
		case i%2000 == 1234:
			return fmt.Appendf(nil, "<html><body>502 Bad Gateway: %s</body></html>", ev.EventID), true
		}
		return b, false
	})
	latePct, worst := late()
	if err != nil {
		return false, nil, err
	}

	r.printf("⚖️  Grading: comparing what was sent with %s.events and %s.broken_messages\n", Database, Database)
	sli, err := k.settle(ctx, q, map[string]string{
		"lost_rows":         kafkaLostSQL,
		"unexpected_rows":   "SELECT count() FROM studio.events WHERE event_id NOT IN (SELECT event_id FROM lab.sent WHERE NOT broken)",
		"unreported_broken": "SELECT count() FROM lab.sent WHERE broken AND raw NOT IN (SELECT raw FROM studio.broken_messages WHERE error != '')",
	})
	if err != nil {
		return r.rejected("the referee cannot read your tables", err)
	}
	sli["late_pct"], sli["completed"] = latePct, 1

	r.printf("\n   good events %s · missing %s · broken messages %d · not in broken_messages %s · at worst %.1f s behind\n", thousands(int64(k.good)),
		thousands(int64(sli["lost_rows"])), k.broken, thousands(int64(sli["unreported_broken"])), worst.Seconds())
	if sli["lost_rows"] > 0 {
		types, err := r.Server.Query(ctx, `SELECT arrayStringConcat(groupArray(concat(event_type, ' ', toString(n))), ' · ') FROM
			(SELECT event_type, count() AS n FROM lab.sent WHERE NOT broken AND event_id NOT IN (SELECT event_id FROM studio.events) GROUP BY event_type ORDER BY event_type)`, nil)
		if err != nil {
			return false, nil, err
		}
		r.printf("   missing by type: %s\n", types)
	}
	if err := k.say(ctx); err != nil {
		return false, nil, err
	}
	return r.printSLOs(q, sli), sli, nil
}

const (
	kafkaLostSQL   = "SELECT count() FROM lab.sent WHERE NOT broken AND event_id NOT IN (SELECT event_id FROM studio.events)"
	kafkaDoubleSQL = "SELECT count() - uniqExact(event_id) FROM studio.events"
	kafkaWrongSQL  = `SELECT count() FROM lab.sent AS s INNER JOIN (SELECT event_id, groupUniqArray(amount) AS amounts FROM studio.events GROUP BY event_id) AS e
		ON s.event_id = e.event_id WHERE s.event_type = 'purchase' AND NOT s.broken AND e.amounts != [s.amount]`
)

// runKafkaMorning lets the format of the events change behind the back of a
// pipeline, runs the learner's repair, and crashes ClickHouse between writing a
// block and telling Kafka about it.
func (r *Runner) runKafkaMorning(ctx context.Context, q *Quest) (bool, map[string]float64, error) {
	run := q.Run
	k, err := r.startKafka(ctx)
	if err != nil {
		return false, nil, err
	}
	defer k.close()
	for _, sql := range strings.Split(nightSQL, ";\n") {
		if err := r.queries(ctx, sql); err != nil {
			return false, nil, err
		}
	}
	r.printf("🌙 The night: %s events, and the pipeline stores them. The last %s are in version 3, which nobody told us about\n",
		thousands(nightEventCount), thousands(nightNewEvents))
	version := 2
	if err := k.play(ctx, nightEventCount, 0, func(i int, ev sim.Event) ([]byte, bool) {
		if i == nightEventCount-nightNewEvents {
			version = 3
		}
		return eventJSON(ev, version), false
	}); err != nil {
		return false, nil, err
	}
	const seenSQL = "SELECT uniqExact(event_id) FROM studio.events"
	for start := time.Now(); ; {
		seen, err := r.number(ctx, seenSQL)
		if err != nil {
			return false, nil, err
		}
		done, err := k.readAll(ctx)
		if err != nil {
			return false, nil, err
		}
		if seen == nightEventCount && done {
			break
		}
		if time.Since(start) > 90*time.Second {
			return false, nil, fmt.Errorf("the pipeline of the night stored %.0f of %d events", seen, nightEventCount)
		}
		if err := sleep(ctx, 200*time.Millisecond); err != nil {
			return false, nil, err
		}
	}
	zero, err := r.number(ctx, "SELECT count() FROM studio.events WHERE event_type = 'purchase' AND amount = 0")
	if err != nil {
		return false, nil, err
	}
	r.printf("☕ The morning: %s purchases have the amount 0. The game goes on\n", thousands(int64(zero)))

	// From here on the game servers never stop, until the last check.
	liveCtx, stopLive := context.WithCancel(ctx)
	defer stopLive()
	live := make(chan error, 1)
	go func() {
		err := k.play(liveCtx, 1_000_000, kafkaRate/2, func(_ int, ev sim.Event) ([]byte, bool) { return eventJSON(ev, 3), false })
		if liveCtx.Err() != nil && ctx.Err() == nil {
			err = nil
		}
		live <- err
	}()

	readers := r.watchReaders(ctx, seenSQL)
	r.printf("📖 Running %s\n", run.Runbook)
	ok, err := r.runbook(ctx, run.Runbook, repairLimit,
		"KAFKA="+k.kafka.Addr(), "PATH="+strings.Join([]string{filepath.Join(r.Root, "bin"), k.kafka.Tools(), os.Getenv("PATH")}, string(os.PathListSeparator)))
	if err != nil {
		return false, nil, err
	}
	sli := map[string]float64{"completed": 0}
	if ok {
		sli["completed"] = 1
	}
	// Whoever switched the readers over too early is seen now.
	if err := sleep(ctx, 3*time.Second); err != nil {
		return false, nil, err
	}
	fewest := readers()
	sli["hidden_events"] = max(0, nightEventCount-fewest)

	// A merge would sometimes hide what a reader should have asked for.
	if err := r.queries(ctx, "SYSTEM STOP MERGES"); err != nil {
		return false, nil, err
	}
	defer r.Server.Query(context.WithoutCancel(ctx), "SYSTEM START MERGES", nil)
	if err := k.crashBeforeCommit(ctx); err != nil {
		return false, nil, err
	}
	if err := r.queries(ctx, "SYSTEM STOP MERGES"); err != nil {
		return false, nil, err
	}
	// The dead consumer still holds its partitions for a while. The game goes on
	// until the new one has them, so that it finds more than the old one had.
	if _, err := k.waitReading(ctx); err != nil {
		return false, nil, err
	}
	stopLive()
	if err := <-live; err != nil {
		return false, nil, err
	}

	r.printf("⚖️  Grading: comparing what was sent with %s.events\n", Database)
	found, err := k.settle(ctx, q, map[string]string{"lost_rows": kafkaLostSQL, "duplicate_rows": kafkaDoubleSQL, "wrong_amounts": kafkaWrongSQL})
	if err != nil {
		return r.rejected("the referee cannot read studio.events", err)
	}
	for name, v := range found {
		sli[name] = v
	}
	r.printf("\n   sent %s · missing %s · too many %s · purchases with a wrong amount %s · fewest events a reader saw %s\n", thousands(int64(k.good)),
		thousands(int64(sli["lost_rows"])), thousands(int64(sli["duplicate_rows"])), thousands(int64(sli["wrong_amounts"])), thousands(int64(fewest)))
	if err := k.say(ctx); err != nil {
		return false, nil, err
	}
	return r.printSLOs(q, sli), sli, nil
}

// watchLate asks studio.events for its newest event again and again, while the
// game runs. The function it returns ends that, and returns for how much of the
// time, in percent, readers were more than lateAfter behind, and the worst
// moment. The share is what counts: a busy machine can cause a bad moment on its
// own.
func (k *kafkaRun) watchLate(ctx context.Context) func() (pct float64, worst time.Duration) {
	ctx, stop := context.WithCancel(ctx)
	done := make(chan struct{})
	var late, all, worst time.Duration
	go func() {
		defer close(done)
		var seen int64
		for was := time.Now(); ctx.Err() == nil; sleep(ctx, 100*time.Millisecond) {
			handed := k.last.Load()
			if handed == 0 {
				was = time.Now()
				continue
			}
			if seen == 0 {
				seen = handed - 1
			}
			// While nothing can be read, readers see nothing new.
			if v, err := k.r.number(ctx, "SELECT toUnixTimestamp64Milli(max(event_time)::DateTime64(3)) FROM studio.events"); err == nil {
				seen = max(seen, int64(v))
			}
			now := time.Now()
			if behind := now.Sub(time.UnixMilli(seen)); seen < handed {
				worst = max(worst, behind)
				if behind > lateAfter {
					late += now.Sub(was)
				}
			}
			all += now.Sub(was)
			was = now
		}
	}()
	return func() (float64, time.Duration) {
		stop()
		<-done
		return math.Round(100 * late.Seconds() / max(all.Seconds(), 1)), worst
	}
}

// watchReaders keeps asking sql, which returns a number, as a dashboard would.
// The function it returns ends that, and returns the smallest answer. An answer
// that is an error does not count: a view may be gone for a moment while it is
// replaced, and whether we ask just then is luck.
func (r *Runner) watchReaders(ctx context.Context, sql string) (fewest func() float64) {
	ctx, stop := context.WithCancel(ctx)
	least := make(chan float64)
	go func() {
		low := -1.0
		for ctx.Err() == nil {
			if n, err := r.number(ctx, sql); err == nil && (low < 0 || n < low) {
				low = n
			}
			sleep(ctx, 100*time.Millisecond)
		}
		least <- max(0, low)
	}()
	return func() float64 { stop(); return <-least }
}

// eventJSON writes an event as the game servers do. Version 3 is the one of
// Kafka Quest: a price with a currency replaces the amount in cents.
func eventJSON(ev sim.Event, version int) []byte {
	type price struct {
		AmountMicros int64  `json:"amount_micros"`
		Currency     string `json:"currency"`
	}
	out := struct {
		sim.Event
		Price *price `json:"price,omitempty"`
	}{Event: ev}
	out.SchemaVersion = version
	if version >= 3 {
		if ev.Amount > 0 {
			out.Price = &price{AmountMicros: ev.Amount * microsPerCent, Currency: "USD"}
		}
		out.Amount = 0
	}
	b, err := json.Marshal(out)
	if err != nil {
		panic(err) // plain strings and numbers
	}
	return b
}

// kafkaRun is Kafka, the game servers that write to it, and what they sent.
type kafkaRun struct {
	r     *Runner
	kafka *lab.Kafka
	cl    *kgo.Client
	adm   *kadm.Client
	world *sim.World
	rng   *rand.Rand

	sent         strings.Builder // rows of lab.sent
	stored       int             // how much of sent is in lab.sent
	good, broken int
	// last is the event_time (Unix ms) of the newest good event.
	last atomic.Int64
}

// startKafka starts both servers with an empty topic and an empty database.
func (r *Runner) startKafka(ctx context.Context) (*kafkaRun, error) {
	k := &kafkaRun{r: r, kafka: lab.NewKafka(r.Root), world: sim.NewWorld(16, 10_000, 8)}
	k.rng = k.world.Rand()
	if err := k.kafka.Installed(); err != nil {
		return nil, err
	}
	if err := r.Server.Start(ctx); err != nil {
		return nil, err
	}
	// First the tables that read from Kafka, then Kafka.
	if err := r.queries(ctx, "DROP DATABASE IF EXISTS "+Database+" SYNC", "CREATE DATABASE "+Database, "CREATE DATABASE IF NOT EXISTS lab", "DROP TABLE IF EXISTS lab.sent SYNC",
		"CREATE TABLE lab.sent (event_id String, event_type LowCardinality(String), amount UInt32, broken Bool, raw String) ENGINE = MergeTree ORDER BY event_id"); err != nil {
		return nil, err
	}
	if err := k.kafka.Reset(ctx); err != nil {
		return nil, err
	}
	var err error
	if k.cl, err = k.kafka.Client(); err != nil {
		return nil, err
	}
	k.adm = kadm.NewClient(k.cl)
	created, err := k.adm.CreateTopic(ctx, kafkaPartitions, 1, nil, kafkaTopic)
	if err = errors.Join(err, created.Err); err != nil {
		k.close()
		return nil, fmt.Errorf("create the topic %s: %w", kafkaTopic, err)
	}
	return k, nil
}

func (k *kafkaRun) close() { k.cl.Close() }

// play sends n events, rate of them a second, or all at once if rate is 0.
// shape turns each into a message, and says whether that is a broken one.
func (k *kafkaRun) play(ctx context.Context, n int, rate float64, shape func(i int, ev sim.Event) (value []byte, broken bool)) error {
	var failed atomic.Pointer[error]
	start := time.Now()
	for i := range n {
		if rate > 0 {
			if wait := time.Until(start.Add(time.Duration(float64(i) / rate * float64(time.Second)))); wait > time.Millisecond {
				if err := sleep(ctx, wait); err != nil {
					break
				}
			}
		}
		if ctx.Err() != nil || failed.Load() != nil {
			break
		}
		ev := k.world.Step(k.rng.Intn(k.world.NumPlayers()), time.Now().UTC(), 2)
		value, broken := shape(i, ev)
		row := struct {
			EventID string `json:"event_id"`
			Type    string `json:"event_type"`
			Amount  int64  `json:"amount"`
			Broken  bool   `json:"broken"`
			Raw     string `json:"raw"`
		}{EventID: ev.EventID, Type: string(ev.Type), Amount: ev.Amount, Broken: broken}
		if broken {
			row.Raw = string(value)
			k.broken++
		} else {
			k.good++
		}
		b, err := json.Marshal(row)
		if err != nil {
			return err
		}
		k.sent.Write(append(b, '\n'))
		// Whatever is in lab.sent must be in the topic, too, so this one is sent
		// even if the run is over.
		k.cl.Produce(context.WithoutCancel(ctx), &kgo.Record{Topic: kafkaTopic, Key: []byte(ev.PlayerID), Value: value}, func(_ *kgo.Record, err error) {
			if err != nil {
				failed.Store(&err)
			} else if !broken {
				k.last.Store(ev.EventTime.UnixMilli())
			}
		})
	}
	flushed := k.cl.Flush(context.WithoutCancel(ctx))
	if err := failed.Load(); err != nil {
		return fmt.Errorf("Kafka does not take an event: %w", *err)
	}
	return errors.Join(flushed, ctx.Err())
}

// waitReading waits until ClickHouse has the topic's partitions. ok is false if
// no table of the learner's asks for them.
func (k *kafkaRun) waitReading(ctx context.Context) (ok bool, err error) {
	for start := time.Now(); time.Since(start) < 45*time.Second; {
		n, err := k.r.number(ctx, "SELECT sum(length(assignments.topic)) FROM system.kafka_consumers WHERE database = '"+Database+"'")
		if err != nil {
			return false, err
		}
		if n >= kafkaPartitions {
			return true, nil
		}
		if err := sleep(ctx, 100*time.Millisecond); err != nil {
			return false, err
		}
	}
	k.r.printf("❌ After 45 s, no table in %s reads the %d partitions of %s\n", Database, kafkaPartitions, kafkaTopic)
	return false, k.say(ctx)
}

// readAll reports whether ClickHouse has read the whole topic, stored it, and told
// Kafka. What the tables say after that is their last word. If Kafka cannot say,
// or a group is just changing its members, the answer is no.
func (k *kafkaRun) readAll(ctx context.Context) (bool, error) {
	tables, err := k.r.number(ctx, "SELECT uniqExact(table) FROM system.kafka_consumers WHERE database = '"+Database+"' AND notEmpty(dependencies)")
	if err != nil {
		return false, err
	}
	groups, err := k.adm.Lag(ctx)
	if err != nil {
		return false, err
	}
	return allRead(groups, tables > 0), nil
}

// allRead reports whether every group that somebody reads with is at the end of
// the topic. reading says that there should be such a group.
func allRead(groups kadm.DescribedGroupLags, reading bool) bool {
	active := 0
	for _, g := range groups {
		// A group nobody reads with any more stays behind for ever.
		if len(g.Members) == 0 {
			continue
		}
		if g.Error() != nil || g.State != "Stable" {
			return false
		}
		for _, p := range g.Lag.Sorted() {
			if p.Err != nil || p.Lag > 0 {
				return false
			}
		}
		active++
	}
	return active > 0 || !reading
}

// settle asks for the numbers in queries until ClickHouse has read everything and
// they are what the quest wants, or do not change any more. As long as messages
// wait in the topic, it is patient: that is a slow machine, or a table that is
// stuck, and only time tells which.
func (k *kafkaRun) settle(ctx context.Context, q *Quest, queries map[string]string) (map[string]float64, error) {
	if err := post(ctx, k.r.Server.URL()+"/?query=INSERT%20INTO%20lab.sent%20FORMAT%20JSONEachRow&async_insert=0", k.sent.String()); err != nil {
		return nil, fmt.Errorf("lab.sent: %w", err)
	}
	const (
		calm  = 5 * time.Second
		stuck = 40 * time.Second
	)
	var was map[string]float64
	changed := time.Now()
	for {
		// The order matters: first whether everything is read, and then the
		// numbers. Those from before the last block say nothing, and on a busy
		// machine they can be seconds old by the time we look at them.
		asked := time.Now()
		done, err := k.readAll(ctx)
		if err != nil {
			return nil, err
		}
		now := map[string]float64{}
		right := true
		for name, sql := range queries {
			v, err := k.r.number(ctx, sql)
			if err != nil {
				return nil, err
			}
			now[name] = v
			for _, s := range q.SLOs {
				right = right && (s.SLI != name || s.Met(v))
			}
			if v != was[name] {
				changed = time.Now()
			}
		}
		was = now
		if still := asked.Sub(changed); done && (right || still > calm) || still > stuck {
			return now, nil
		}
		if err := sleep(ctx, 500*time.Millisecond); err != nil {
			return nil, err
		}
	}
}

// say prints the last thing that went wrong in each table that reads from Kafka.
func (k *kafkaRun) say(ctx context.Context) error {
	out, err := k.r.Server.Query(ctx, "SELECT table, replaceRegexpAll(substring(exceptions.text[-1], 1, 250), '\\\\s+', ' ') FROM system.kafka_consumers WHERE database = '"+Database+"' AND notEmpty(exceptions.text) ORDER BY table LIMIT 3 FORMAT TSVRaw", nil)
	if err != nil || out == "" {
		return err
	}
	for line := range strings.Lines(out) {
		table, text, _ := strings.Cut(strings.TrimSpace(line), "\t")
		k.r.printf("   ⚠️  %s.%s: %s\n", Database, table, text)
	}
	return nil
}

// eachConsumer waits until holds, a condition on the columns of
// system.kafka_consumers, is true for each of the learner's tables that read from
// Kafka. ok is false if it is not after a minute, or if there is no such table.
func (k *kafkaRun) eachConsumer(ctx context.Context, holds string) (ok bool, err error) {
	for start := time.Now(); time.Since(start) < time.Minute; {
		n, err := k.r.number(ctx, "SELECT count() > 0 AND min(held) FROM (SELECT max("+holds+") AS held FROM system.kafka_consumers WHERE database = '"+
			Database+"' AND notEmpty(dependencies) GROUP BY table)")
		if err != nil {
			return false, err
		}
		if n == 1 {
			return true, nil
		}
		if err := sleep(ctx, 10*time.Millisecond); err != nil {
			return false, err
		}
	}
	return false, nil
}

// crashBeforeCommit kills ClickHouse at the one moment when a block is in its
// tables and Kafka does not know it: Kafka refuses to store offsets, and the
// server dies as soon as each consumer has written a block and was refused.
func (k *kafkaRun) crashBeforeCommit(ctx context.Context) error {
	kill, err := k.r.Server.Killer()
	if err != nil {
		return fmt.Errorf("crash the server: %w", err)
	}
	// A consumer that is still on its way into its group would be refused at the
	// door, and write nothing.
	written, err := k.eachConsumer(ctx, "num_commits > 0")
	if err != nil {
		return err
	}
	if err := k.refuseCommits(ctx, true); err != nil {
		return err
	}
	if written {
		if written, err = k.eachConsumer(ctx, "arrayExists(x -> x LIKE '%All commit attempts failed%', exceptions.text)"); err != nil {
			return err
		}
	}
	if err := kill(); err != nil {
		return fmt.Errorf("crash the server: %w", err)
	}
	if written {
		k.r.printf("💥 ClickHouse crashed (SIGKILL): the last block is in its table, and Kafka has not heard of it\n")
	} else {
		k.r.printf("💥 ClickHouse crashed (SIGKILL). In the minute before, a table read nothing from Kafka, or stored nothing\n")
	}
	if err := k.refuseCommits(ctx, false); err != nil {
		return err
	}
	if err := sleep(ctx, 3*time.Second); err != nil {
		return err
	}
	if err := k.r.Server.Start(ctx); err != nil {
		return err
	}
	k.r.printf("💚 ClickHouse is back\n")
	return nil
}

// refuseCommits takes the permission to store offsets away from every consumer
// group, or gives it back. Reading goes on without it.
func (k *kafkaRun) refuseCommits(ctx context.Context, refuse bool) error {
	groups := func() *kadm.ACLBuilder {
		return kadm.NewACLs().Groups("*").ResourcePatternType(kadm.ACLPatternLiteral)
	}
	if !refuse {
		_, err := k.adm.DeleteACLs(ctx, groups().Operations(kadm.OpAny).Allow().AllowHosts().Deny().DenyHosts())
		return err
	}
	for _, rule := range []*kadm.ACLBuilder{
		groups().Operations(kadm.OpRead).Deny("User:*").DenyHosts(),
		// With one rule in place, what no rule allows is forbidden.
		groups().Operations(kadm.OpDescribe).Allow("User:*").AllowHosts(),
	} {
		results, err := k.adm.CreateACLs(ctx, rule)
		for _, x := range results {
			err = errors.Join(err, x.Err)
		}
		if err != nil {
			return fmt.Errorf("refuse commits: %w", err)
		}
	}
	return nil
}
