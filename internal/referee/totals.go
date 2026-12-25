package referee

import (
	"fmt"
	"strings"
)

// TotalsSQL is the truth about the live revenue: what a totals quest's table
// must say, computed from the events themselves.
const TotalsSQL = `SELECT toStartOfInterval(event_time, INTERVAL 10 SECOND) AS slot, platform,
	count() AS purchases, sum(amount) AS revenue, uniqExact(player_id) AS buyers
	FROM %s WHERE event_type = 'purchase' GROUP BY slot, platform FORMAT TSV`

// CompareTotals counts the slots whose purchases or revenue are wrong, and
// those whose buyers are. Both results are TSV with the columns of TotalsSQL.
// A slot that is missing, extra, or reported in several rows is wrong in both.
func CompareTotals(got, want string) (wrongRevenue, wrongBuyers int, err error) {
	g, err := slots(got)
	if err != nil {
		return 0, 0, err
	}
	w, err := slots(want)
	if err != nil {
		return 0, 0, err
	}
	for key, rows := range w {
		if len(g[key]) != 1 {
			wrongRevenue++
			wrongBuyers++
			continue
		}
		if g[key][0].revenue != rows[0].revenue {
			wrongRevenue++
		}
		if g[key][0].buyers != rows[0].buyers {
			wrongBuyers++
		}
	}
	for key := range g {
		if len(w[key]) == 0 {
			wrongRevenue++
			wrongBuyers++
		}
	}
	return wrongRevenue, wrongBuyers, nil
}

type slot struct{ revenue, buyers string } // revenue holds purchases too

func slots(tsv string) (map[string][]slot, error) {
	out := map[string][]slot{}
	if tsv == "" {
		return out, nil
	}
	for _, line := range strings.Split(tsv, "\n") {
		f := strings.Split(line, "\t")
		if len(f) != 5 {
			return nil, fmt.Errorf("want 5 columns (slot, platform, purchases, revenue, buyers), got %d: %q", len(f), line)
		}
		key := f[0] + " " + f[1]
		out[key] = append(out[key], slot{f[2] + " " + f[3], f[4]})
	}
	return out, nil
}
