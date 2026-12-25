package quest

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"clickhouse101/internal/lab"
)

// ShardRows is how many events a shards run spreads over the three servers.
const ShardRows = 3_000_000

// runShards spreads a month of events over three shards with the learner's
// tables, and runs the quest's queries on them.
func (r *Runner) runShards(ctx context.Context, q *Quest) (bool, map[string]float64, error) {
	run := q.Run
	ctx, cancel := context.WithTimeout(ctx, run.Timeout.Duration)
	defer cancel()
	x := &clusterRun{r: r, c: lab.NewCluster(r.Root), run: run, table: Database + "." + run.Table}
	r.printf("🧹 Starting three servers with empty disks and running %s on server 1\n", run.Schema)
	if err := x.c.Reset(ctx); err != nil {
		return false, nil, err
	}
	if ok, err := x.prepare(ctx); !ok || err != nil {
		return false, nil, err
	}
	first := x.c.Servers[0]
	r.printf("📥 Making %s events on server 1 and inserting them into %s\n", thousands(ShardRows), run.Table)
	for _, sql := range []string{
		"CREATE DATABASE lab",
		`CREATE TABLE lab.game_events (event_id String, event_type LowCardinality(String), player_id String, server_id LowCardinality(String),
			event_time DateTime64(3), platform LowCardinality(String), amount UInt32) ENGINE = MergeTree ORDER BY event_time`,
		fmt.Sprintf(datasetSQL, ShardRows),
	} {
		if _, err := first.Query(ctx, sql, nil); err != nil {
			return false, nil, err
		}
	}
	copySQL := fmt.Sprintf("INSERT INTO %s (%s) SELECT %s FROM lab.game_events", x.table, datasetColumns, datasetColumns)
	if _, err := first.Query(ctx, copySQL, map[string]string{"distributed_foreground_insert": "1"}); err != nil {
		return r.rejected("ClickHouse cannot fill your table", err)
	}

	sli := map[string]float64{"completed": 1, "wrong_results": 0}
	var sizes []string
	largest, total := 0, 0
	for i, s := range x.c.Servers {
		out, err := s.Query(ctx, "SELECT count() FROM "+Database+"."+run.Local, nil)
		if err != nil {
			return r.rejected("the referee cannot count "+run.Local, err)
		}
		n, err := strconv.Atoi(out)
		if err != nil {
			return false, nil, err
		}
		largest, total = max(largest, n), total+n
		sizes = append(sizes, fmt.Sprintf("shard %d: %s", i+1, thousands(int64(n))))
	}
	r.printf("\n   rows on %s\n", strings.Join(sizes, " · "))
	if total != ShardRows {
		r.printf("❌ The three tables %s hold %s rows together, and %s were inserted\n", run.Local, thousands(int64(total)), thousands(ShardRows))
		return false, nil, nil
	}
	sli["largest_shard_pct"] = 100 * float64(largest) / float64(total)

	tw := tabwriter.NewWriter(r.Out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "\n   query\tservers asked\tanswer")
	for _, query := range run.Queries {
		b, err := os.ReadFile(filepath.Join(r.Root, query.File))
		if err != nil {
			return false, nil, err
		}
		want, err := first.Query(ctx, query.Truth, nil)
		if err != nil {
			return false, nil, err
		}
		name := filepath.Base(query.File)
		id := fmt.Sprintf("quest-%d", time.Now().UnixNano())
		got, err := first.Query(ctx, string(b), map[string]string{"database": Database, "query_id": id})
		if err != nil {
			var answer *lab.Error
			if !errors.As(err, &answer) {
				return false, nil, err
			}
			fmt.Fprintf(tw, "   %s\t-\t❌ %s\n", name, short(err.Error()))
			sli["wrong_results"]++
			continue
		}
		asked, err := x.serversAsked(ctx, id)
		if err != nil {
			return false, nil, err
		}
		verdict := "right"
		if !sameRows(got, want) {
			verdict = "❌ wrong"
			// One number tells more than "wrong"; a page of rows does not.
			if !strings.ContainsAny(got+want, "\n\t") {
				verdict = fmt.Sprintf("❌ wrong: %s, and right is %s", got, want)
			}
			sli["wrong_results"]++
		}
		if query.SLI != "" {
			sli[query.SLI] = float64(asked)
		}
		fmt.Fprintf(tw, "   %s\t%d\t%s\n", name, asked, verdict)
	}
	tw.Flush()
	return r.printSLOs(q, sli), sli, nil
}

// serversAsked counts the servers that read data for the query that began as id
// on server 1. That server itself counts only if it read some of its own rows.
func (x *clusterRun) serversAsked(ctx context.Context, id string) (int, error) {
	if err := queryLogged(ctx, x.c.Servers[0], id); err != nil {
		return 0, err
	}
	asked := 0
	for _, s := range x.c.Servers {
		if _, err := s.Query(ctx, "SYSTEM FLUSH LOGS query_log", nil); err != nil {
			return 0, err
		}
		// The other servers may still be writing down that they are done.
		out, err := s.Query(ctx, fmt.Sprintf(`SELECT count() > 0 FROM system.query_log WHERE initial_query_id = '%s'
			AND if(is_initial_query, type = 'QueryFinish' AND ProfileEvents['SelectedParts'] > 0, type = 'QueryStart')`, id), nil)
		if err != nil {
			return 0, err
		}
		if out == "1" {
			asked++
		}
	}
	return asked, nil
}
