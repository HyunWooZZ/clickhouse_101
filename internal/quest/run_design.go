package quest

import (
	"context"
	"fmt"
	"strings"
	"text/tabwriter"
	"time"

	"clickhouse101/internal/lab"
)

func init() {
	register("design", kind{
		play: (*Runner).runDesign,
		facts: func(*Run) []string {
			return []string{"three servers in the layout you chose", thousands(raidSeason) + " events of five days",
				fmt.Sprintf("%d seconds of the peak, %s events each", designPeak, thousands(raidPeak))}
		},
		slis: map[string]string{
			"lonely_events":      "Every event is on at least two servers",
			"disk_pct":           "After 90 days, the data takes at most {n}% of the fullest disk",
			"wall_read_rows":     "The question of the wall reads at most {n} rows of the sample",
			"worst_estimate_pct": "None of your estimates is more than {n}% off",
		},
		files: func(r *Run) []string { return []string{r.Files["design"], r.Files["schema"], r.Files["insert"]} },
	})
}

// designPeak is how many seconds of the peak a design run plays.
const designPeak = 10

// runDesign builds what the learner's design document says, plays a sample of
// the traffic, and compares every estimate with what it measures.
func (r *Runner) runDesign(ctx context.Context, q *Quest) (bool, map[string]float64, error) {
	ctx, cancel := context.WithTimeout(ctx, q.Run.Timeout.Duration)
	defer cancel()
	t, err := r.raise(ctx, q.Run.Files)
	if t == nil || err != nil {
		return false, nil, err
	}
	// The first copy of each shard stands for all of them.
	var first []*lab.Server
	for i := 0; i < t.d.members(); i += t.d.Copies {
		first = append(first, t.c.Servers[i])
	}
	r.printf("📥 Inserting %s events of five days\n", thousands(raidSeason))
	began := time.Now()
	if ok, err := t.fill(ctx, 0, raidSeason); !ok || err != nil {
		return false, nil, err
	}
	took := time.Since(began)
	one := &Runner{Root: r.Root, Server: t.c.Servers[0], Out: r.Out}
	stored, err := one.number(ctx, "SELECT count() FROM "+raidTable)
	if err != nil {
		return r.rejected("the referee cannot count your events", err)
	}
	if stored != raidSeason {
		r.printf("❌ Your table has %s of the %s events\n", thousands(int64(stored)), thousands(raidSeason))
		return false, nil, nil
	}
	r.printf("   stored on every copy after %.1f s, which is %s events a second. The peak has %s\n",
		took.Seconds(), thousands(int64(raidSeason/took.Seconds())), thousands(raidPeak))

	// What the events take once they are merged, with everything that belongs to
	// them: projections, and other tables that a view fills.
	var total, fullest float64
	columns := ""
	for _, s := range first {
		on := &Runner{Server: s}
		tables, err := s.Query(ctx, "SELECT name FROM system.tables WHERE database = '"+Database+"' AND engine LIKE '%MergeTree'", nil)
		if err != nil {
			return false, nil, err
		}
		for _, name := range strings.Fields(tables) {
			if _, err := s.Query(ctx, "OPTIMIZE TABLE "+Database+"."+name+" FINAL", nil); err != nil {
				return r.rejected("ClickHouse cannot merge "+name, err)
			}
		}
		size, err := on.number(ctx, "SELECT sum(bytes_on_disk) FROM system.parts WHERE active AND database = '"+Database+"'")
		if err != nil {
			return false, nil, err
		}
		total, fullest = total+size, max(fullest, size)
		if columns == "" {
			columns, err = s.Query(ctx, fmt.Sprintf(`SELECT arrayStringConcat(groupArray(concat(name, ' ', toString(b))), ' · ') FROM (
				SELECT name, round(data_compressed_bytes / (SELECT count() FROM %s), 1) AS b FROM system.columns
				WHERE database = '%s' AND table = '%s' ORDER BY b DESC, name)`, t.local, Database, strings.TrimPrefix(t.local, Database+".")), nil)
			if err != nil {
				return false, nil, err
			}
		}
	}
	const events = float64(raidDays) * raidPerDay
	perEvent := total / raidSeason
	disk := fullest / raidSeason * events / 1e9

	_, cost, err := one.costOf(ctx, raidWallSQL)
	if err != nil {
		return r.rejected("ClickHouse cannot answer the question of the wall", err)
	}

	batches, err := t.batches(ctx, raidSeason, designPeak*raidPeak/raidLoads, raidLoads)
	if err != nil {
		return false, nil, err
	}
	r.printf("🎮 Playing %d seconds of the peak: %d batches with %s events each, and your %s\n", designPeak, len(batches), thousands(raidLoads), q.Run.Files["insert"])
	parts, err := t.countParts(ctx, func() (bool, error) {
		for i, b := range batches {
			if err := post(ctx, t.insertURL(i%t.d.members(), "default", ""), b.rows); err != nil {
				if ctx.Err() != nil {
					return false, ctx.Err()
				}
				r.printf("❌ Server %d does not take a batch: %s\n", i%t.d.members()+1, short(err.Error()))
				return false, nil
			}
		}
		return true, nil
	})
	if err != nil || parts < 0 {
		return false, nil, err
	}
	perHour := parts / float64(t.d.Shards) * 3600 / designPeak

	lonely, err := t.lonely(ctx, raidSeason, designPeak*raidPeak)
	if err != nil {
		return r.rejected("the referee cannot look for your events", err)
	}

	sli := map[string]float64{
		"completed":      1,
		"lonely_events":  lonely,
		"disk_pct":       max(1, float64(int(100*disk/raidDiskGB+0.5))),
		"wall_read_rows": cost.rows,
	}
	r.printf("⚖️  Your design against what quest measured\n")
	tw := tabwriter.NewWriter(r.Out, 0, 0, 2, ' ', tabwriter.AlignRight)
	fmt.Fprintf(tw, "\n   \tyours\tmeasured\toff\t\n")
	for _, e := range []struct {
		name           string
		yours, measure float64
	}{
		{"bytes_per_event", t.d.BytesPerEvent, perEvent},
		{"disk_gb_per_server", t.d.DiskGB, disk},
		{"parts_per_hour", t.d.PartsPerHour, perHour},
	} {
		wrong := off(e.yours, e.measure)
		sli["worst_estimate_pct"] = max(sli["worst_estimate_pct"], wrong)
		fmt.Fprintf(tw, "   %s\t%s\t%s\t%.0f%%\t\n", e.name, estimate(e.yours), estimate(e.measure), wrong)
	}
	tw.Flush()
	r.printf("\n   bytes per event and column: %s\n", columns)
	r.printf("   the fullest disk after %d days: %s of %s GB, or %.0f%%. Merges need the rest\n", raidDays, thousands(int64(disk)), thousands(raidDiskGB), sli["disk_pct"])
	r.printf("   parts that a batch became on a server: %.1f · the wall read %s of %s rows\n", parts/float64(t.d.Shards)/float64(len(batches)), thousands(int64(cost.rows)), thousands(raidSeason))
	return r.printSLOs(q, sli), sli, nil
}

// estimate prints a number as people write estimates: small ones with one digit
// after the point, large ones without.
func estimate(v float64) string {
	if v < 100 {
		return fmt.Sprintf("%.1f", v)
	}
	return thousands(int64(v + 0.5))
}

// countParts runs work, and returns how many parts INSERTs made meanwhile on
// all servers together. Copies that a server fetched do not count, because each
// belongs to a part that was counted where it was made. It returns -1 if work
// did not succeed.
func (t *stage) countParts(ctx context.Context, work func() (bool, error)) (float64, error) {
	var since [lab.Size]string
	for i, s := range t.c.Servers {
		var err error
		if since[i], err = s.Query(ctx, "SELECT now64(6)", nil); err != nil {
			return 0, err
		}
	}
	if ok, err := work(); !ok || err != nil {
		return -1, err
	}
	// What was inserted into a distributed table may still be on its way from
	// the server that took it. Other tables refuse this.
	for _, s := range t.c.Servers {
		s.Query(ctx, "SYSTEM FLUSH DISTRIBUTED "+raidTable, nil)
	}
	sum := 0.0
	for i, s := range t.c.Servers {
		on := &Runner{Server: s}
		if err := on.queries(ctx, "SYSTEM FLUSH LOGS part_log"); err != nil {
			return 0, err
		}
		n, err := on.number(ctx, "SELECT count() FROM system.part_log WHERE event_type = 'NewPart' AND database = '"+Database+"' AND event_time_microseconds >= '"+since[i]+"'")
		if err != nil {
			return 0, err
		}
		sum += n
	}
	return sum, nil
}

// lonely counts the events from number first on that are on fewer than two
// servers.
func (t *stage) lonely(ctx context.Context, first, count int) (float64, error) {
	t.sync(ctx)
	var hosts []string
	for _, s := range t.c.Servers[:t.d.members()] {
		hosts = append(hosts, fmt.Sprintf("127.0.0.1:%d", s.TCPPort))
	}
	// Addresses with a comma between them are shards, so every server is asked.
	ids := fmt.Sprintf("SELECT UUIDNumToString(sipHash128(number)) FROM numbers(%d, %d)", first, count)
	return (&Runner{Server: t.c.Servers[0]}).number(ctx, fmt.Sprintf(`SELECT %[1]d - countIf(servers >= 2) FROM (
		SELECT toString(event_id) AS id, uniqExact(_shard_num) AS servers FROM remote('%[2]s', %[3]s) WHERE id IN (%[4]s) GROUP BY id)`,
		count, strings.Join(hosts, ","), t.local, ids))
}
