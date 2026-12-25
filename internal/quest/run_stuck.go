package quest

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"clickhouse101/internal/lab"
)

const (
	// purchasesTable is what both runs break.
	purchasesTable = Database + ".purchases"
	// erasedPlayer asked to be deleted.
	erasedPlayer = "p0000042"
	// poisonSQL fails for ever on a price that is not only digits, and eraseSQL
	// waits behind it.
	poisonSQL = "ALTER TABLE " + purchasesTable + " UPDATE amount = toUInt32(price) WHERE 1"
	eraseSQL  = "ALTER TABLE " + purchasesTable + " DELETE WHERE player_id = '" + erasedPlayer + "'"
	// runbookLimit is far more than a runbook needs, also on a busy machine.
	runbookLimit = 90 * time.Second
	// stuckGrace is how long mutations and fetches that the runbook started may
	// go on after its end, unless they keep failing.
	stuckGrace = 90 * time.Second
	// stuckTries is how often breakCluster may play the night. A slow machine
	// can lose a Keeper session at the wrong moment, and then it is another one.
	stuckTries = 3
)

// Part and batch sizes. Up to four parts of these sizes are not merged by
// themselves, so the parts have the same names in every run.
const (
	poisonParts    = 4
	poisonPartRows = 100_000

	stuckBatchRows = 5_000
	stuckHistory   = 20 // batches that are long there
	stuckLost      = 21 // got its OK, and is on no server
	stuckCopy      = 22 // the same crash, but the second try was stored
	stuckAlone     = 23 // only server 2 has it
	stuckBatches   = 24
)

func init() {
	register("poisoned", kind{
		play: (*Runner).runPoisoned,
		facts: func(*Run) []string {
			return []string{thousands(poisonParts*poisonPartRows) + " purchases in " + strconv.Itoa(poisonParts) + " parts", "two mutations that do not finish"}
		},
		slis: map[string]string{
			"unfinished_mutations": "No mutation is left unfinished",
			"wrong_amounts":        "Every purchase has the amount that its price says",
			"erased_player_rows":   "No purchase of the player who asked to be deleted is left",
			"lost_purchases":       "No other purchase is gone",
		},
		files: func(r *Run) []string { return []string{r.Runbook} },
	})
	register("stuck", kind{
		play: (*Runner).runStuck,
		facts: func(*Run) []string {
			return []string{fmt.Sprintf("three servers, %d batches of %s purchases, each with its OK", stuckBatches, thousands(stuckBatchRows)), "three causes at once"}
		},
		slis: map[string]string{
			"unfinished_mutations": "No mutation is left unfinished",
			"wrong_amounts":        "Every purchase has the amount that its price says",
			"erased_player_rows":   "No purchase of the player who asked to be deleted is left",
			"lost_purchases":       "No other purchase is gone",
			"doubled_purchases":    "No purchase is in the table twice",
			"stuck_servers":        "Every server takes INSERTs and has what the others have",
		},
		files:   func(r *Run) []string { return []string{r.Runbook} },
		trouble: true,
	})
}

// sentSQL makes the purchases that the loader sent, with the right amounts.
// Two prices are more than digits, %[2]d and %[3]d are their row numbers.
const sentSQL = `CREATE TABLE lab.sent ENGINE = MergeTree ORDER BY purchase_id AS
SELECT toUInt32(1 + intDiv(number, %[1]d)) AS batch, concat('b', leftPad(toString(number), 7, '0')) AS purchase_id,
	concat('p', leftPad(toString(sipHash64(number, 3) %% 500), 7, '0')) AS player_id,
	toUInt32(multiIf(number = %[2]d, 1250, number = %[3]d, 980, 100 + sipHash64(number, 6) %% 9000)) AS amount,
	multiIf(number = %[2]d, '1,250', number = %[3]d, ' 980', toString(amount)) AS price
FROM numbers(%[4]d)`

// runPoisoned leaves one server with a mutation that cannot finish and a
// deletion behind it, runs the learner's runbook, and compares the table with
// what was sent.
func (r *Runner) runPoisoned(ctx context.Context, q *Quest) (bool, map[string]float64, error) {
	run := q.Run
	ctx, cancel := context.WithTimeout(ctx, run.Timeout.Duration)
	defer cancel()
	const rows = poisonParts * poisonPartRows
	r.printf("🧹 Starting ClickHouse and filling %s with %s purchases\n", purchasesTable, thousands(rows))
	if err := r.Server.Start(ctx); err != nil {
		return false, nil, err
	}
	if err := r.queries(ctx,
		"DROP DATABASE IF EXISTS "+Database+" SYNC",
		"CREATE DATABASE "+Database,
		"CREATE DATABASE IF NOT EXISTS lab",
		"DROP TABLE IF EXISTS lab.sent SYNC",
		fmt.Sprintf(sentSQL, poisonPartRows, poisonPartRows*3/2, poisonPartRows*5/2, rows),
		"CREATE TABLE "+purchasesTable+` (purchase_id String, player_id String, price String COMMENT 'Whole cents, as the shop wrote it: 1,250 means 1250')
			ENGINE = MergeTree ORDER BY purchase_id`,
	); err != nil {
		return false, nil, err
	}
	for part := range poisonParts {
		if err := r.queries(ctx, fmt.Sprintf("INSERT INTO %s SELECT purchase_id, player_id, price FROM lab.sent WHERE batch = %d", purchasesTable, part+1)); err != nil {
			return false, nil, err
		}
	}
	r.printf("💥 Somebody adds a column and fills it: UPDATE amount = toUInt32(price)\n")
	if err := r.queries(ctx, "ALTER TABLE "+purchasesTable+" ADD COLUMN amount UInt32", poisonSQL); err != nil {
		return false, nil, err
	}
	r.printf("📨 A player asks to be deleted: DELETE WHERE player_id = '%s'\n", erasedPlayer)
	if err := r.queries(ctx, eraseSQL); err != nil {
		return false, nil, err
	}
	// The parts without a bad price finish both. Two are left.
	if err := r.until(ctx, r.Server, "both mutations are stuck", "SELECT count() = 2 AND min(parts_to_do) = 2 AND max(parts_to_do) = 2 AND min(latest_fail_reason != '') FROM system.mutations WHERE database = '"+Database+"' AND NOT is_done"); err != nil {
		return false, nil, err
	}
	r.printf("⏳ Neither is done, and neither will be. Running %s\n", run.Runbook)
	ok, err := r.runbook(ctx, run.Runbook, runbookLimit)
	if err != nil {
		return false, nil, err
	}
	if err := r.Server.Start(ctx); err != nil { // the runbook may have stopped it
		return false, nil, err
	}
	if err := r.settle(ctx, r.Server); err != nil {
		return false, nil, err
	}
	r.printf("⚖️  Grading: comparing the table with what the loader sent\n\n")
	s, err := lookAt(ctx, r.Server)
	if err != nil {
		return r.rejected("the referee cannot read "+purchasesTable, err)
	}
	if !s.exists {
		r.printf("❌ There is no table %s any more\n", purchasesTable)
		return false, nil, nil
	}
	r.printStuck([]stuckServer{s})
	sli := gradeStuck([]stuckServer{s})
	sli["completed"] = 0
	if ok {
		sli["completed"] = 1
	}
	return r.printSLOs(q, sli), sli, nil
}

// runStuck breaks a cluster in three ways that do not heal by themselves, runs
// the learner's runbook, and compares every server's table with what was sent.
func (r *Runner) runStuck(ctx context.Context, q *Quest) (bool, map[string]float64, error) {
	run := q.Run
	ctx, cancel := context.WithTimeout(ctx, run.Timeout.Duration)
	defer cancel()
	c := lab.NewCluster(r.Root)
	// Whatever happens, leave three running servers behind.
	defer c.Start(context.WithoutCancel(ctx))
	for try := 1; ; try++ {
		r.printf("🧹 Starting three servers with empty disks, and %s with %d batches on each\n", purchasesTable, stuckHistory)
		if err := c.Reset(ctx); err != nil {
			return false, nil, err
		}
		err := r.breakCluster(ctx, c)
		if err == nil {
			break
		}
		if try == stuckTries || ctx.Err() != nil {
			return false, nil, fmt.Errorf("break the cluster: %w", err)
		}
		r.printf("   (the night went another way: %s. quest plays it again)\n", firstLine(err.Error()))
	}
	r.printf("📖 All servers are up, and nothing gets better. Running %s\n", run.Runbook)
	ok, err := r.runbook(ctx, run.Runbook, runbookLimit)
	if err != nil {
		return false, nil, err
	}
	if err := c.Start(ctx); err != nil { // the runbook may have stopped one
		return false, nil, err
	}
	if err := r.settle(ctx, c.Servers...); err != nil {
		return false, nil, err
	}
	r.printf("⚖️  Grading: comparing the table on every server with what the loader sent\n\n")
	var servers []stuckServer
	for i, s := range c.Servers {
		found, err := lookAt(ctx, s)
		if err != nil {
			return r.rejected(fmt.Sprintf("the referee cannot read %s on server %d", purchasesTable, i+1), err)
		}
		servers = append(servers, found)
	}
	r.printStuck(servers)
	sli := gradeStuck(servers)
	sli["completed"] = 0
	if ok {
		sli["completed"] = 1
	}
	return r.printSLOs(q, sli), sli, nil
}

// breakCluster plays the night before the boss fight. Every step waits until
// what it should cause is there, so that each run starts from the same state.
func (r *Runner) breakCluster(ctx context.Context, c *lab.Cluster) error {
	s1, s2, s3 := c.Servers[0], c.Servers[1], c.Servers[2]
	for _, s := range c.Servers {
		for _, sql := range []string{
			"CREATE DATABASE " + Database,
			"CREATE DATABASE lab",
			fmt.Sprintf(sentSQL, stuckBatchRows, 7*stuckBatchRows/2, 15*stuckBatchRows/2, stuckBatches*stuckBatchRows),
			"CREATE TABLE " + purchasesTable + ` (batch UInt32 COMMENT 'The loader numbers its batches from 1, without gaps', purchase_id String, player_id String,
				price String COMMENT 'Whole cents, as the shop wrote it: 1,250 means 1250', amount UInt32)
				ENGINE = ReplicatedMergeTree('/clickhouse/tables/{shard}/purchases', '{replica}') ORDER BY (batch, purchase_id)`,
		} {
			if _, err := s.Query(ctx, sql, nil); err != nil {
				return fmt.Errorf("%s: %w", firstLine(sql), err)
			}
		}
	}
	// As a loader does, it sends rows, not a query: only then is a batch that
	// comes twice recognized.
	send := func(ctx context.Context, s *lab.Server, first, last int, settings map[string]string) error {
		rows, err := s3.Query(ctx, fmt.Sprintf("SELECT batch, purchase_id, player_id, price FROM lab.sent WHERE batch BETWEEN %d AND %d ORDER BY purchase_id FORMAT TSV", first, last), nil)
		if err != nil {
			return err
		}
		all := map[string]string{"async_insert": "0"}
		for k, v := range settings {
			all[k] = v
		}
		_, err = s.Query(ctx, "INSERT INTO "+purchasesTable+" (batch, purchase_id, player_id, price) FORMAT TSV\n"+rows, all)
		return err
	}
	system := func(what string, servers ...*lab.Server) error {
		for _, s := range servers {
			if _, err := s.Query(ctx, "SYSTEM "+what+" "+purchasesTable, nil); err != nil {
				return fmt.Errorf("%s: %w", what, err)
			}
		}
		return nil
	}
	// The history is two parts. The prices that are no numbers are in the first.
	for _, half := range [][2]int{{1, stuckHistory / 2}, {stuckHistory/2 + 1, stuckHistory}} {
		if err := r.again(ctx, "the first batches", func() error {
			return send(ctx, s1, half[0], half[1], map[string]string{"insert_quorum": "3"})
		}); err != nil {
			return err
		}
	}

	// 1. Two batches that only server 1 has when it dies.
	if err := system("STOP FETCHES", s2, s3); err != nil {
		return err
	}
	quorum := map[string]string{"insert_quorum": "2"}
	unanswered := make(chan error, 2)
	for _, batch := range []int{stuckLost, stuckCopy} {
		go func() { unanswered <- send(ctx, s1, batch, batch, quorum) }()
		if err := r.until(ctx, s1, "server 1 has the batch", fmt.Sprintf("SELECT count() > 0 FROM %s WHERE batch = %d", purchasesTable, batch)); err != nil {
			return err
		}
	}
	if err := s1.Kill(); err != nil {
		return err
	}
	for range 2 {
		if err := <-unanswered; err == nil {
			return errors.New("server 1 gave an OK for a batch that no other server has")
		}
	}
	r.printf("💥 Server 1 crashed with two batches that it had not acknowledged. The loader sends them to server 3\n")
	// If server 1 led the Keepers, the others elect a leader and may need new
	// sessions. A quorum that waits meanwhile ends with an error.
	for _, s := range []*lab.Server{s2, s3} {
		if err := r.until(ctx, s, "server 1 is gone for the others", "SELECT count() = 1 FROM system.replicas WHERE active_replicas = 2 AND NOT is_readonly AND NOT is_session_expired"); err != nil {
			return err
		}
	}
	// Nobody has looked for the first batch yet, so server 3 knows the block, and
	// waits for its second copy. Then the servers look, find that nobody has the
	// part, and give it up. Before 27.1, ClickHouse says OK to whoever waits:
	// https://github.com/ClickHouse/ClickHouse/issues/136103
	// A version with the fix needs another way to put an acknowledged batch aside.
	waits := make(chan error, 1)
	go func() { waits <- send(ctx, s3, stuckLost, stuckLost, quorum) }()
	if err := r.again(ctx, "server 3 waits for a second copy", func() error {
		n, err := r.askNumber(ctx, s3, "SELECT count() FROM system.processes WHERE ProfileEvents['QuorumParts'] > 0")
		if err == nil && n == 0 && len(waits) == 0 { // if it has its answer, look at that
			err = errors.New("not yet")
		}
		return err
	}); err != nil {
		return err
	}
	if err := system("START FETCHES", s2, s3); err != nil {
		return err
	}
	if err := <-waits; err != nil {
		return fmt.Errorf("batch %d again: %w", stuckLost, err)
	}
	if err := r.until(ctx, s3, "both parts are given up", "SELECT count() = 2 FROM system.zookeeper WHERE path = '/clickhouse/tables/1/purchases/quorum/failed_parts'"); err != nil {
		return err
	}
	// The second comes after that, so it is a new block, and is stored.
	if err := r.again(ctx, fmt.Sprintf("batch %d again", stuckCopy), func() error { return send(ctx, s3, stuckCopy, stuckCopy, quorum) }); err != nil {
		return err
	}
	if out, err := s3.Query(ctx, fmt.Sprintf("SELECT groupUniqArray(batch) FROM %s WHERE batch > %d", purchasesTable, stuckHistory), nil); err != nil || out != fmt.Sprintf("[%d]", stuckCopy) {
		return fmt.Errorf("of the two batches, server 3 has %s, %v", out, err)
	}
	r.printf("   loader: OK from server 3 for both\n")
	if err := s1.Start(ctx); err != nil {
		return err
	}
	if err := r.until(ctx, s1, "server 1 puts the two parts aside", "SELECT count() = 2 FROM system.detached_parts WHERE reason = 'noquorum'"); err != nil {
		return err
	}
	// Until it starts again, a replica may refuse to merge parts across the gap
	// that a given-up part leaves.
	if err := system("RESTART REPLICA", s3); err != nil {
		return err
	}
	r.printf("💚 Server 1 is back\n")

	// 2. A batch that only server 2 has, and a server 2 that Keeper forgets.
	if err := r.again(ctx, "all servers have the same", func() error { return system("SYNC REPLICA", s1, s2, s3) }); err != nil {
		return err
	}
	if err := system("STOP REPLICATED SENDS", s2); err != nil {
		return err
	}
	if err := send(ctx, s2, stuckAlone, stuckAlone, nil); err != nil {
		return err
	}
	if err := s2.Kill(); err != nil {
		return err
	}
	r.printf("💥 Server 2 took one more batch, said OK, and went down\n")
	if err := r.again(ctx, "drop the replica of server 2", func() error {
		_, err := s3.Query(ctx, "SYSTEM DROP REPLICA 'server2' FROM TABLE "+purchasesTable, nil)
		return err
	}); err != nil {
		return err
	}
	r.printf("🤦 Somebody takes it for dead, and runs SYSTEM DROP REPLICA 'server2' on server 3\n")
	if err := r.again(ctx, "the last batch", func() error { return send(ctx, s3, stuckBatches, stuckBatches, quorum) }); err != nil {
		return err
	}
	if err := s2.Start(ctx); err != nil {
		return err
	}
	if err := r.until(ctx, s2, "server 2 is read-only", "SELECT count() = 1 FROM system.replicas WHERE is_readonly AND zookeeper_exception LIKE '%No node%'"); err != nil {
		return err
	}
	r.printf("💚 Server 2 is back, with its disk\n")

	// 3. The mutation of the mission, on all servers that Keeper knows.
	for _, sql := range []string{poisonSQL, eraseSQL} {
		if err := r.again(ctx, firstLine(sql), func() error {
			_, err := s3.Query(ctx, sql, nil)
			return err
		}); err != nil {
			return err
		}
	}
	r.printf("💥 Somebody runs UPDATE amount = toUInt32(price), and then a player asks to be deleted\n")
	// Servers 1 and 3 have given up the batch of server 2, too, and all parts
	// but the first are written again: what server 2 has of them is old now.
	for _, s := range []*lab.Server{s1, s3} {
		if err := r.until(ctx, s, "the mutations are stuck at one part", "SELECT count() = 2 AND min(parts_to_do) = 1 AND max(parts_to_do) = 1 AND max(latest_fail_reason != '') FROM system.mutations WHERE database = '"+Database+"' AND NOT is_done"); err != nil {
			return err
		}
		if err := r.until(ctx, s, "nothing else is left to do", "SELECT count() = 1 AND any(type) = 'MUTATE_PART' FROM system.replication_queue"); err != nil {
			return err
		}
	}
	return nil
}

// until waits for a query on s to answer 1.
func (r *Runner) until(ctx context.Context, s *lab.Server, what, sql string) error {
	return r.again(ctx, what, func() error {
		out, err := s.Query(ctx, sql, nil)
		if err == nil && out != "1" {
			err = errors.New("not yet")
		}
		return err
	})
}

// again tries f until it works. Every step of a broken cluster needs a while: a
// session has to end, or Keeper has to elect a leader.
func (r *Runner) again(ctx context.Context, what string, f func() error) error {
	for start := time.Now(); ; {
		err := f()
		if err == nil {
			return nil
		}
		if time.Since(start) > 2*time.Minute {
			return fmt.Errorf("%s: %s", what, short(err.Error()))
		}
		if err := sleep(ctx, 200*time.Millisecond); err != nil {
			return fmt.Errorf("%s: %w", what, err)
		}
	}
}

// settle gives what the runbook started some time to finish. It ends early if a
// mutation goes on failing: two failures that are newer than the runbook's end
// say so, and one alone may be the last try of a mutation that was killed.
func (r *Runner) settle(ctx context.Context, servers ...*lab.Server) error {
	began, err := r.askNumber(ctx, servers[0], "SELECT toUnixTimestamp(now())")
	if err != nil {
		return err
	}
	failures := map[string]bool{}
	for start := time.Now(); time.Since(start) < stuckGrace; {
		busy := false
		for i, s := range servers {
			n, err := r.askNumber(ctx, s, `SELECT (SELECT count() FROM system.mutations WHERE NOT is_done AND database = '`+Database+`')
				+ (SELECT count() FROM system.replication_queue WHERE database = '`+Database+`')
				+ (SELECT count() FROM system.replicas WHERE is_session_expired AND database = '`+Database+`')`)
			if err != nil {
				return err
			}
			busy = busy || n > 0
			failed, err := r.askNumber(ctx, s, "SELECT toUnixTimestamp(max(latest_fail_time)) FROM system.mutations WHERE NOT is_done AND database = '"+Database+"'")
			if err != nil {
				return err
			}
			if i == 0 && failed > began {
				failures[strconv.FormatFloat(failed, 'f', 0, 64)] = true
			}
		}
		if !busy || len(failures) >= 2 {
			return nil
		}
		if err := sleep(ctx, 300*time.Millisecond); err != nil {
			return err
		}
	}
	return nil
}

// askNumber asks one server of the cluster for a number.
func (r *Runner) askNumber(ctx context.Context, s *lab.Server, sql string) (float64, error) {
	return (&Runner{Server: s}).number(ctx, sql)
}

// stuckServer is what the referee found on one server.
type stuckServer struct {
	exists, readonly       bool
	rows                   float64
	missing                map[string]string // purchase to batch
	doubled, erased, wrong float64
	unfinished             float64
}

// lookAt compares the purchases on a server with what was sent.
func lookAt(ctx context.Context, s *lab.Server) (stuckServer, error) {
	found := stuckServer{missing: map[string]string{}}
	out, err := s.Query(ctx, "EXISTS TABLE "+purchasesTable, nil)
	if err != nil || out != "1" {
		return found, err
	}
	found.exists = true
	if out, err = s.Query(ctx, "SELECT count() FROM system.replicas WHERE is_readonly AND database = '"+Database+"' AND table = 'purchases'", nil); err != nil {
		return found, err
	}
	found.readonly = out != "0"
	out, err = s.Query(ctx, `SELECT (SELECT count() FROM `+purchasesTable+`), sumIf(held.n - 1, NOT erased AND held.n > 1), sumIf(held.n, erased),
		countIf(NOT erased AND held.n > 0 AND held.amounts != [toInt64(truth.amount)]),
		(SELECT count() FROM system.mutations WHERE NOT is_done AND database = '`+Database+`')
		FROM (SELECT purchase_id, amount, player_id = '`+erasedPlayer+`' AS erased FROM lab.sent) AS truth
		LEFT JOIN (SELECT purchase_id, count() AS n, groupUniqArray(toInt64(amount)) AS amounts FROM `+purchasesTable+` GROUP BY purchase_id) AS held USING (purchase_id)`, nil)
	if err != nil {
		return found, err
	}
	if _, err := fmt.Sscan(out, &found.rows, &found.doubled, &found.erased, &found.wrong, &found.unfinished); err != nil {
		return found, fmt.Errorf("unexpected answer %q: %w", firstLine(out), err)
	}
	out, err = s.Query(ctx, "SELECT purchase_id, batch FROM lab.sent WHERE player_id != '"+erasedPlayer+"' AND purchase_id NOT IN (SELECT purchase_id FROM "+purchasesTable+")", nil)
	if err != nil {
		return found, err
	}
	for line := range strings.Lines(out) {
		id, batch, _ := strings.Cut(strings.TrimSpace(line), "\t")
		found.missing[id] = batch
	}
	return found, nil
}

// gradeStuck sums up what the referee found on every server. A purchase is lost
// if no server has it. A server is stuck if it takes no INSERTs, or lacks what
// another one has. Of the rest, the worst server counts.
func gradeStuck(servers []stuckServer) map[string]float64 {
	sli := map[string]float64{"lost_purchases": float64(len(lostEverywhere(servers))), "stuck_servers": 0,
		"doubled_purchases": 0, "erased_player_rows": 0, "wrong_amounts": 0, "unfinished_mutations": 0}
	for _, s := range servers {
		if !s.exists || s.readonly || float64(len(s.missing)) > sli["lost_purchases"] {
			sli["stuck_servers"]++
		}
		sli["doubled_purchases"] = max(sli["doubled_purchases"], s.doubled)
		sli["erased_player_rows"] = max(sli["erased_player_rows"], s.erased)
		sli["wrong_amounts"] = max(sli["wrong_amounts"], s.wrong)
		sli["unfinished_mutations"] = max(sli["unfinished_mutations"], s.unfinished)
	}
	return sli
}

// lostEverywhere returns the purchases that no server has, with their batches.
// A server without the table lacks them all, so it changes nothing.
func lostEverywhere(servers []stuckServer) map[string]string {
	var lost map[string]string
	for _, s := range servers {
		if !s.exists {
			continue
		}
		both := map[string]string{}
		for id, batch := range s.missing {
			if _, ok := lost[id]; ok || lost == nil {
				both[id] = batch
			}
		}
		lost = both
	}
	return lost
}

// printStuck prints what each server holds. Batches tell more than numbers of
// rows do about where to look.
func (r *Runner) printStuck(servers []stuckServer) {
	tw := tabwriter.NewWriter(r.Out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "   server\trows\tmissing\tdoubled\tof the erased player\twrong amounts\tmutations left\t")
	for i, s := range servers {
		if !s.exists {
			fmt.Fprintf(tw, "   %d\tno table\t\t\t\t\t\t\n", i+1)
			continue
		}
		state := ""
		if s.readonly {
			state = "read-only"
		}
		fmt.Fprintf(tw, "   %d\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n", i+1, thousands(int64(s.rows)), thousands(int64(len(s.missing))), thousands(int64(s.doubled)),
			thousands(int64(s.erased)), thousands(int64(s.wrong)), thousands(int64(s.unfinished)), state)
	}
	tw.Flush()
	if gone := lostEverywhere(servers); len(gone) > 0 && len(servers) > 1 {
		r.printf("   on no server: purchases of batch %s\n", strings.Join(batchesOf(gone), ", "))
	}
}

// batchesOf lists the batches of purchases, in order.
func batchesOf(purchases map[string]string) []string {
	var numbers []int
	for _, batch := range purchases {
		if n, err := strconv.Atoi(batch); err == nil && !slices.Contains(numbers, n) {
			numbers = append(numbers, n)
		}
	}
	slices.Sort(numbers)
	var out []string
	for _, n := range numbers {
		out = append(out, strconv.Itoa(n))
	}
	return out
}
