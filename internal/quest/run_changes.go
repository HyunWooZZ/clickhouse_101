package quest

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"clickhouse101/internal/lab"
)

// changeOrders is how many orders a changes run has, and changeBatches in how
// many INSERTs their changes arrive.
const (
	changeOrders  = 100_000
	changeBatches = 20
)

// changesSQL makes every change to every order: 1 placed, 2 paid (90%),
// 3 refunded (10% of the paid), 4 erased (2%, at the customer's request, only
// if %[2]t). Each is a full row with a later updated_at. Changes arrive in
// that order, except that 3% of the payments arrive last of all.
const changesSQL = `INSERT INTO lab.order_changes
SELECT n AS order_id, toDateTime('2026-11-01 00:00:00') + toUInt32(n * 25.9) AS created_at,
	created_at + 86400 * (k - 1) + if(k = 1, 0, sipHash64(n, k) %% 80000) AS updated_at,
	['placed', 'paid', 'refunded', 'erased'][k] AS status,
	if(k < 3, 1200 + sipHash64(n, 6) %% 9000, 0) AS amount,
	if(k < 4, concat('player', toString(n), '@example.com'), '') AS email,
	k = 4 AS is_deleted,
	if(k = 2 AND sipHash64(n, 9) %% 100 < 3, %[3]d - 1, least(%[3]d - 2, intDiv(toUInt32(updated_at) - toUInt32(toDateTime('2026-11-01 00:00:00')), 160000))) AS batch
FROM (SELECT number AS n, arrayJoin([1, 2, 3, 4]) AS k FROM numbers(%[1]d))
WHERE k = 1 OR (k = 2 AND sipHash64(n, 7) %% 100 < 90) OR (k = 3 AND sipHash64(n, 7) %% 100 < 9) OR (k = 4 AND %[2]t AND sipHash64(n, 8) %% 100 < 2)`

// daysSQL is the truth: revenue per day of the orders whose newest change says
// they are paid.
const daysSQL = `SELECT toDate(created_at) AS day, count() AS orders, sum(amount) AS revenue
FROM (SELECT order_id, any(created_at) AS created_at, argMax(status, updated_at) AS status, argMax(amount, updated_at) AS amount FROM lab.order_changes GROUP BY order_id)
WHERE status = 'paid' GROUP BY day`

// ChangesSLINames lists what changes runs measure.
var ChangesSLINames = []string{"wrong_days_at_once", "wrong_days_after_merge", "leftover_emails"}

// runChanges sends changes to orders into the learner's table and compares the
// learner's revenue query with the truth: before any part is merged, and after
// everything is.
func (r *Runner) runChanges(ctx context.Context, q *Quest) (bool, map[string]float64, error) {
	run := q.Run
	ctx, cancel := context.WithTimeout(ctx, run.Timeout.Duration)
	defer cancel()
	if ok, err := r.prepareTable(ctx, run); !ok || err != nil {
		return false, nil, err
	}
	for _, sql := range []string{
		"CREATE DATABASE IF NOT EXISTS lab",
		"DROP TABLE IF EXISTS lab.order_changes SYNC",
		`CREATE TABLE lab.order_changes (order_id UInt64, created_at DateTime, updated_at DateTime, status LowCardinality(String), amount Int64,
			email String, is_deleted UInt8, batch UInt8) ENGINE = MergeTree ORDER BY (batch, order_id)`,
		fmt.Sprintf(changesSQL, changeOrders, run.Erase, changeBatches),
		"SYSTEM STOP MERGES " + Database + "." + run.Table,
	} {
		if _, err := r.Server.Query(ctx, sql, nil); err != nil {
			return false, nil, err
		}
	}
	table := Database + "." + run.Table
	const columns = "order_id, created_at, updated_at, status, amount, email, is_deleted"
	r.printf("📥 Sending the changes of %s orders in %d INSERTs\n", thousands(changeOrders), changeBatches)
	for i := range changeBatches {
		sql := fmt.Sprintf("INSERT INTO %s (%s) SELECT %s FROM lab.order_changes WHERE batch = %d", table, columns, columns, i)
		if _, err := r.Server.Query(ctx, sql, nil); err != nil {
			return r.rejected("your table refuses the changes", err)
		}
	}
	query, err := os.ReadFile(filepath.Join(r.Root, run.Totals))
	if err != nil {
		return false, nil, err
	}
	want, err := r.Server.Query(ctx, daysSQL, nil)
	if err != nil {
		return false, nil, err
	}
	sli := map[string]float64{"completed": 1}
	grade := func(name, when string) error {
		got, err := r.Server.Query(ctx, string(query), map[string]string{"database": Database})
		if err != nil {
			return err
		}
		if n := strings.Count(firstLine(got), "\t") + 1; got != "" && n != 3 {
			return &lab.Error{Text: fmt.Sprintf("the result needs the three columns day, orders, and revenue, and has %d", n)}
		}
		wrong, example := differentDays(got, want)
		sli[name] = float64(wrong)
		r.printf("   %s: %d of %d days wrong\n", when, wrong, strings.Count(want, "\n")+1)
		if example != "" {
			r.printf("      %s\n", example)
		}
		return nil
	}
	if err := grade("wrong_days_at_once", "right after the INSERTs"); err != nil {
		return r.rejected(run.Totals, err)
	}
	for _, sql := range []string{"SYSTEM START MERGES " + table, "OPTIMIZE TABLE " + table + " FINAL"} {
		if _, err := r.Server.Query(ctx, sql, nil); err != nil {
			return r.rejected("your table cannot be merged", err)
		}
	}
	if err := grade("wrong_days_after_merge", "after all merges"); err != nil {
		return r.rejected(run.Totals, err)
	}
	out, err := r.Server.Query(ctx, "SELECT count() FROM "+table+" WHERE email != '' AND order_id IN (SELECT order_id FROM lab.order_changes WHERE is_deleted)", nil)
	if err != nil {
		return r.rejected("the referee cannot look for emails", err)
	}
	if sli["leftover_emails"], err = strconv.ParseFloat(out, 64); err != nil {
		return false, nil, err
	}
	return r.printSLOs(q, sli), sli, nil
}

// rejected tells an answer from ClickHouse, which is the learner's to fix,
// from a broken lab.
func (r *Runner) rejected(what string, err error) (bool, map[string]float64, error) {
	var answer *lab.Error
	if !errors.As(err, &answer) {
		return false, nil, err
	}
	r.printf("❌ %s:\n%s\n", what, err)
	return false, nil, nil
}

// differentDays counts the days on which two TSV results (day first) differ,
// including days that only one has, or that one has twice. example describes
// the first of them.
func differentDays(got, want string) (n int, example string) {
	days := func(tsv string) map[string]string {
		m := map[string]string{}
		for _, line := range strings.Split(tsv, "\n") {
			if line == "" {
				continue
			}
			day, rest, _ := strings.Cut(line, "\t")
			if m[day] != "" {
				m[day] += " and "
			}
			m[day] += strings.Replace(rest, "\t", " orders, revenue ", 1)
		}
		return m
	}
	g, w := days(got), days(want)
	all := slices.Sorted(maps.Keys(w))
	for day := range g {
		if _, ok := w[day]; !ok {
			all = append(all, day)
		}
	}
	for _, day := range all {
		if g[day] == w[day] {
			continue
		}
		n++
		if example == "" {
			example = fmt.Sprintf("%s: you have %s; right is %s", day, cmp.Or(g[day], "nothing"), cmp.Or(w[day], "nothing"))
		}
	}
	return n, example
}
