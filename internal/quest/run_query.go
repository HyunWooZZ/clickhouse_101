package quest

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"clickhouse101/internal/lab"
)

// DatasetRows is the size of lab.game_events, a month of events that query
// quests copy into the learner's table. The server makes it from hashes of the
// row number, so it is the same everywhere, without a file to download.
const DatasetRows = 10_000_000

const datasetSQL = `INSERT INTO lab.game_events SELECT
	concat('e', toString(number)),
	['login', 'match_start', 'match_end', 'purchase'][sipHash64(number, 1) %% 100 < 15 ? 4 : 1 + sipHash64(number, 2) %% 3] AS type,
	concat('p', leftPad(toString(sipHash64(number, 3) %% 100000), 7, '0')),
	concat('s', toString(sipHash64(number, 4) %% 8)),
	toDateTime64('2026-11-01 00:00:00', 3) + toIntervalMillisecond(intDiv(number * 2592000000, %[1]d)),
	['pc', 'ios', 'android'][1 + sipHash64(number, 5) %% 3],
	if(type = 'purchase', 1200 + sipHash64(number, 6) %% 9000, 0)
FROM numbers(%[1]d)`

const datasetColumns = "event_id, event_type, player_id, server_id, event_time, platform, amount"

// prepareDataset makes lab.game_events unless it is already complete.
func (r *Runner) prepareDataset(ctx context.Context) error {
	out, err := r.Server.Query(ctx, "SELECT sum(total_rows) FROM system.tables WHERE database = 'lab' AND name = 'game_events'", nil)
	if err != nil {
		return err
	}
	if out == strconv.Itoa(DatasetRows) {
		return nil
	}
	r.printf("🧩 Making a month of events (%s rows, once)\n", thousands(DatasetRows))
	for _, sql := range []string{
		"DROP DATABASE IF EXISTS lab SYNC",
		"CREATE DATABASE lab",
		`CREATE TABLE lab.game_events (event_id String, event_type LowCardinality(String), player_id String, server_id LowCardinality(String),
			event_time DateTime64(3), platform LowCardinality(String), amount UInt32) ENGINE = MergeTree ORDER BY event_time`,
		fmt.Sprintf(datasetSQL, DatasetRows),
		// One part, so that everybody who looks inside sees the same.
		"OPTIMIZE TABLE lab.game_events FINAL",
	} {
		if _, err := r.Server.Query(ctx, sql, nil); err != nil {
			return err
		}
	}
	return nil
}

// runQueries fills the learner's table with the dataset, runs the quest's
// queries on it, and measures what they read and whether they are right.
func (r *Runner) runQueries(ctx context.Context, q *Quest) (bool, map[string]float64, error) {
	run := q.Run
	ctx, cancel := context.WithTimeout(ctx, run.Timeout.Duration)
	defer cancel()
	if ok, err := r.prepareTable(ctx, run); !ok || err != nil {
		return false, nil, err
	}
	if err := r.prepareDataset(ctx); err != nil {
		return false, nil, err
	}
	table := Database + "." + run.Table
	r.printf("📥 Copying %s rows into %s\n", thousands(DatasetRows), table)
	// One part per partition, so that what a query reads depends on the
	// design of the table and not on which merges happen to be done.
	for _, sql := range []string{
		fmt.Sprintf("INSERT INTO %s (%s) SELECT %s FROM lab.game_events", table, datasetColumns, datasetColumns),
		"OPTIMIZE TABLE " + table + " FINAL",
	} {
		if _, err := r.Server.Query(ctx, sql, nil); err != nil {
			var answer *lab.Error
			if errors.As(err, &answer) {
				r.printf("❌ ClickHouse cannot fill your table:\n%s\n", err)
				return false, nil, nil
			}
			return false, nil, err
		}
	}

	sli := map[string]float64{"completed": 1, "wrong_results": 0}
	tw := tabwriter.NewWriter(r.Out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "\n   query\trows read\tdata read\ttime\tanswer")
	for _, query := range run.Queries {
		b, err := os.ReadFile(filepath.Join(r.Root, query.File))
		if err != nil {
			return false, nil, err
		}
		cost, right, err := r.measure(ctx, string(b), run.Table)
		if err != nil {
			var answer *lab.Error
			if !errors.As(err, &answer) {
				return false, nil, err
			}
			fmt.Fprintf(tw, "   %s\t-\t-\t-\t❌ %s\n", filepath.Base(query.File), firstLine(err.Error()))
			sli["wrong_results"]++
			continue
		}
		verdict := "right"
		if !right {
			verdict = "❌ wrong"
			sli["wrong_results"]++
		}
		sli[query.SLI] = cost.rows
		fmt.Fprintf(tw, "   %s\t%s\t%.1f MB\t%s\t%s\n", filepath.Base(query.File), thousands(int64(cost.rows)), cost.bytes/1e6, cost.took, verdict)
	}
	tw.Flush()
	size, err := r.Server.Query(ctx, fmt.Sprintf("SELECT sum(bytes_on_disk) / 1e6 FROM system.parts WHERE active AND database = '%s' AND table = '%s'", Database, run.Table), nil)
	if err != nil {
		return false, nil, err
	}
	if sli["table_mb"], err = strconv.ParseFloat(size, 64); err != nil {
		return false, nil, err
	}
	return r.printSLOs(q, sli), sli, nil
}

type queryCost struct {
	rows, bytes float64
	took        time.Duration
}

// measure runs sql in the learner's database and, as the reference, on the
// dataset. The caches are off: they would hide what the table's design costs.
func (r *Runner) measure(ctx context.Context, sql, table string) (queryCost, bool, error) {
	got, cost, err := r.costOf(ctx, sql)
	if err != nil {
		return queryCost{}, false, err
	}
	want, err := r.Server.Query(ctx, sql, map[string]string{"database": "lab"})
	if err != nil {
		return queryCost{}, false, err
	}
	return cost, sameRows(got, want), nil
}

// costOf runs sql in the learner's database and reads its cost from the
// query log.
func (r *Runner) costOf(ctx context.Context, sql string) (result string, c queryCost, err error) {
	id := fmt.Sprintf("quest-%d", time.Now().UnixNano())
	settings := map[string]string{"database": Database, "query_id": id, "use_query_condition_cache": "0", "use_query_cache": "0"}
	if result, err = r.Server.Query(ctx, sql, settings); err != nil {
		return "", c, err
	}
	if err := queryLogged(ctx, r.Server, id); err != nil {
		return "", c, err
	}
	out, err := r.Server.Query(ctx, "SELECT read_rows, read_bytes, query_duration_ms FROM system.query_log WHERE type = 'QueryFinish' AND query_id = '"+id+"'", nil)
	if err != nil {
		return "", c, err
	}
	var ms int64
	if _, err := fmt.Sscan(out, &c.rows, &c.bytes, &ms); err != nil {
		return "", c, fmt.Errorf("query_log has no line for %s: %q", id, out)
	}
	c.took = time.Duration(ms) * time.Millisecond
	return result, c, nil
}

// queryLogged returns once s has written down that the query id is over. The
// server does that after it has sent the last of the answer, so somebody who
// looks right away may be too early.
func queryLogged(ctx context.Context, s *lab.Server, id string) error {
	for end := time.Now().Add(10 * time.Second); ; {
		if _, err := s.Query(ctx, "SYSTEM FLUSH LOGS query_log", nil); err != nil {
			return err
		}
		out, err := s.Query(ctx, "SELECT count() FROM system.query_log WHERE type != 'QueryStart' AND query_id = '"+id+"'", nil)
		if err != nil {
			return err
		}
		if out != "0" {
			return nil
		}
		if time.Now().After(end) {
			return fmt.Errorf("query_log has no line for the end of %s", id)
		}
		if err := sleep(ctx, 20*time.Millisecond); err != nil {
			return err
		}
	}
}

// sameRows compares two TSV results without regard to the order of rows.
func sameRows(a, b string) bool {
	x, y := strings.Split(a, "\n"), strings.Split(b, "\n")
	slices.Sort(x)
	slices.Sort(y)
	return slices.Equal(x, y)
}

func firstLine(s string) string {
	s, _, _ = strings.Cut(s, "\n")
	return s[:min(len(s), 160)]
}
