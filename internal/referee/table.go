// Package referee compares what a learner's pipeline delivered with the
// ledger of what it was given.
package referee

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"clickhouse101/internal/ledger"
)

// Querier runs a statement on the lab's server.
type Querier interface {
	Query(ctx context.Context, sql string, settings map[string]string) (string, error)
}

// SLINames lists what load runs measure, then what query runs do.
var SLINames = []string{
	"lost_rows", "duplicate_rows", "unexpected_rows", "inserted_parts", "max_staleness_seconds",
	"wrong_revenue", "wrong_buyers", "totals_read_rows",
	"wrong_answers", "wrong_results", "table_mb", "revenue_read_rows", "player_read_rows",
}

type Report struct {
	SLI        map[string]float64
	Expected   int // distinct events handed over
	Rows       int
	LostSample []string
}

// CheckTable reads every event_id in table and counts events that are
// missing, stored more than once, or were never handed over.
func CheckTable(ctx context.Context, q Querier, table, ledgerPath string) (Report, error) {
	given, err := ledger.Read(ledgerPath)
	if err != nil {
		return Report{}, err
	}
	stored, err := StoredEvents(ctx, q, table)
	if err != nil {
		return Report{}, err
	}
	return compare(given, stored), nil
}

// StoredEvents returns how often each event_id is in table.
func StoredEvents(ctx context.Context, q Querier, table string) (map[string]int, error) {
	out, err := q.Query(ctx, "SELECT event_id, count() FROM "+table+" GROUP BY event_id FORMAT TSV", nil)
	if err != nil {
		return nil, err
	}
	return parseCounts(out)
}

// CompareServers compares the tables of several servers that should all hold
// the same events. An event is lost if no server has it, and a duplicate if
// one server has it twice. A server is incomplete if it lacks an event that
// another one has.
func CompareServers(given []ledger.Row, tables []map[string]int) Report {
	most := map[string]int{}
	for _, t := range tables {
		for id, n := range t {
			most[id] = max(most[id], n)
		}
	}
	incomplete := 0
	for _, t := range tables {
		if len(t) < len(most) {
			incomplete++
		}
	}
	rep := compare(given, most)
	rep.SLI["incomplete_servers"] = float64(incomplete)
	return rep
}

func parseCounts(tsv string) (map[string]int, error) {
	counts := map[string]int{}
	for line := range strings.Lines(tsv) {
		id, n, ok := strings.Cut(strings.TrimSuffix(line, "\n"), "\t")
		c, err := strconv.Atoi(n)
		if !ok || err != nil {
			return nil, fmt.Errorf("unexpected line from ClickHouse: %q", line)
		}
		counts[id] = c
	}
	return counts, nil
}

func compare(given []ledger.Row, stored map[string]int) Report {
	rep := Report{SLI: map[string]float64{}}
	want := map[string]bool{}
	lost, duplicates, unexpected := 0, 0, 0
	for _, r := range given {
		if want[r.EventID] {
			continue // the game servers sent it twice; it still counts once
		}
		want[r.EventID] = true
		if stored[r.EventID] == 0 {
			lost++
			if len(rep.LostSample) < 3 {
				rep.LostSample = append(rep.LostSample, r.EventID)
			}
		}
	}
	for id, n := range stored {
		rep.Rows += n
		if !want[id] {
			unexpected += n
			continue
		}
		duplicates += n - 1
	}
	rep.Expected = len(want)
	rep.SLI["lost_rows"] = float64(lost)
	rep.SLI["duplicate_rows"] = float64(duplicates)
	rep.SLI["unexpected_rows"] = float64(unexpected)
	return rep
}

// CompareShards compares the events that all shards hold together with the
// ledger. Here the same event on two servers is a duplicate.
func CompareShards(given []ledger.Row, all map[string]int) Report { return compare(given, all) }

// InsertedParts counts the parts INSERTs made in database.name since the
// table was created. Each INSERT makes at least one, and the server has to
// merge them all.
func InsertedParts(ctx context.Context, q Querier, database, name string) (float64, error) {
	if _, err := q.Query(ctx, "SYSTEM FLUSH LOGS part_log", nil); err != nil {
		return 0, err
	}
	out, err := q.Query(ctx, fmt.Sprintf(`SELECT count() FROM system.part_log WHERE event_type = 'NewPart' AND table_uuid =
		(SELECT uuid FROM system.tables WHERE database = '%s' AND name = '%s')`, database, name), nil)
	if err != nil {
		return 0, err
	}
	return strconv.ParseFloat(out, 64)
}
