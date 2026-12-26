package quest

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"math"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"clickhouse101/internal/lab"
)

// The raid, Event Night (L17): what the runs of run_design.go and
// run_eventnight.go share. The learner's design document says how many shards and
// copies there are, and quest starts three servers in that layout.

// What the studio needs. The guide and design.yaml say the same.
const (
	raidDays   = 90
	raidPerDay = 500_000_000
	raidPeak   = 20_000 // events a second
	raidLoads  = 10_000 // the loader sends a batch when it has so many events, or after a second
	raidDiskGB = 2_000  // of each server
	// raidLayout is the learner's cluster in ON CLUSTER.
	raidLayout    = "night"
	raidDayBegins = "2026-12-28 00:00:00"
)

const (
	raidTable   = Database + ".game_events"
	raidColumns = "event_id, event_type, player_id, server_id, event_time, platform, amount"
	// raidSeason is how many events happened before the night, from midnight of
	// December 24 to 20:00 on December 28. Those after them come at the peak.
	raidSeason = 3_000_000
	// raidEventSQL makes the columns of event number. One in a hundred comes one
	// to three days late, from a phone that was offline.
	raidEventSQL = `UUIDNumToString(sipHash128(number)) AS event_id,
    ['login', 'match_start', 'match_end', 'purchase'][if(sipHash64(number, 1) % 100 < 15, 4, 1 + sipHash64(number, 2) % 3)] AS event_type,
    concat('p', leftPad(toString(sipHash64(number, 3) % 1000000), 7, '0')) AS player_id,
    concat('s', toString(sipHash64(number, 4) % 8)) AS server_id,
    if(number < 3000000,
       toDateTime64('2026-12-24 00:00:00', 3) + toIntervalMicrosecond(number * 139200),
       toDateTime64('2026-12-28 20:00:00', 3) + toIntervalMicrosecond((number - 3000000) * 50))
      - toIntervalDay(if(number % 100 = 7, 1 + intDiv(number, 100) % 3, 0)) AS event_time,
    ['pc', 'ios', 'android'][1 + sipHash64(number, 5) % 3] AS platform,
    if(event_type = 'purchase', 1200 + sipHash64(number, 6) % 9000, 0) AS amount`
	// raidWallSQL is the question of the wall: what the day has brought so far.
	raidWallSQL = "SELECT count(), sum(amount) FROM " + raidTable + " WHERE event_type = 'purchase' AND event_time >= '" + raidDayBegins + "'"
)

// raidEvents returns a SELECT of count events from number first on.
func raidEvents(first, count int) string {
	return fmt.Sprintf("SELECT %s FROM (SELECT number, %s FROM numbers(%d, %d)) ORDER BY number", raidColumns, raidEventSQL, first, count)
}

// design is the learner's design document.
type design struct {
	Shards        int     `yaml:"shards"`
	Copies        int     `yaml:"copies"`
	Why           string  `yaml:"why"`
	BytesPerEvent float64 `yaml:"bytes_per_event"`
	DiskGB        float64 `yaml:"disk_gb_per_server"`
	PartsPerHour  float64 `yaml:"parts_per_hour"`
}

// readDesign reads a design document. An error is the learner's.
func readDesign(path string) (d design, err error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return d, err
	}
	dec := yaml.NewDecoder(bytes.NewReader(b))
	dec.KnownFields(true)
	if err := dec.Decode(&d); err != nil {
		return d, err
	}
	switch {
	case d.Shards < 1 || d.Copies < 1:
		return d, errors.New("shards and copies are whole numbers from 1 on")
	case d.Shards*d.Copies > lab.Size:
		return d, fmt.Errorf("%d shards with %d copies each need %d servers, and we have %d", d.Shards, d.Copies, d.Shards*d.Copies, lab.Size)
	case strings.TrimSpace(d.Why) == "":
		return d, errors.New("why is empty: a design without a reason cannot be discussed")
	case d.BytesPerEvent <= 0 || d.DiskGB <= 0 || d.PartsPerHour <= 0:
		return d, errors.New("every estimate needs a number above 0")
	}
	return d, nil
}

// members is how many of the servers hold a part of the table.
func (d design) members() int { return d.Shards * d.Copies }

// shard returns the shard of server i, from 0, or -1 if it has none.
func (d design) shard(i int) int {
	if i >= d.members() {
		return -1
	}
	return i / d.Copies
}

// says describes the layout.
func (d design) says() string {
	shards, copies := "1 shard", "1 copy"
	if d.Shards > 1 {
		shards = fmt.Sprintf("%d shards", d.Shards)
	}
	if d.Copies > 1 {
		copies = fmt.Sprintf("%d copies", d.Copies)
	}
	if d.Shards > 1 {
		copies += " each"
	}
	return shards + ", " + copies
}

// config is what server i has to know about the layout: ON CLUSTER night, and
// the macros {shard} and {replica}.
func (d design) config(c *lab.Cluster, i int) string {
	var b strings.Builder
	shard := "none"
	if s := d.shard(i); s >= 0 {
		shard = fmt.Sprint(s + 1)
	}
	fmt.Fprintf(&b, "    <!-- quest: the layout that design.yaml asks for. -->\n    <macros replace=\"true\"><shard>%s</shard><replica>server%d</replica></macros>\n", shard, i+1)
	fmt.Fprintf(&b, "    <remote_servers>\n        <%s>\n", raidLayout)
	for s := range d.Shards {
		b.WriteString("            <shard><internal_replication>true</internal_replication>")
		for k := range d.Copies {
			fmt.Fprintf(&b, "<replica><host>127.0.0.1</host><port>%d</port></replica>", c.Servers[s*d.Copies+k].TCPPort)
		}
		b.WriteString("</shard>\n")
	}
	fmt.Fprintf(&b, "        </%s>\n    </remote_servers>", raidLayout)
	return b.String()
}

// stage is three servers in the learner's layout, with their tables.
type stage struct {
	r      *Runner
	c      *lab.Cluster
	d      design
	insert string // the loader's statement
	// local is the table that holds the rows. It is raidTable itself, unless
	// that one only distributes them.
	local string
}

// raise reads the learner's design, starts three servers with empty disks in its
// layout, and creates the tables. It returns nil if the learner has to fix
// something first.
func (r *Runner) raise(ctx context.Context, files map[string]string) (*stage, error) {
	d, err := readDesign(filepath.Join(r.Root, files["design"]))
	if err != nil {
		r.printf("❌ %s: %v\n", files["design"], err)
		return nil, nil
	}
	insert, err := insertStatement(filepath.Join(r.Root, files["insert"]))
	if err != nil {
		r.printf("❌ %s: %v\n", files["insert"], err)
		return nil, nil
	}
	t := &stage{r: r, c: lab.NewCluster(r.Root), d: d, insert: insert, local: raidTable}
	r.printf("🧹 Starting three servers with empty disks: %s, as %s says\n", d.says(), files["design"])
	if err := t.c.Destroy(); err != nil {
		return nil, err
	}
	for i, s := range t.c.Servers {
		if err := s.Override("design.xml", d.config(t.c, i)); err != nil {
			return nil, err
		}
	}
	if err := t.c.Start(ctx); err != nil {
		return nil, err
	}
	for _, s := range t.c.Servers {
		if _, err := s.Query(ctx, "CREATE DATABASE "+Database, nil); err != nil {
			return nil, err
		}
	}
	if ok, err := t.script(ctx, 0, files["schema"]); !ok || err != nil {
		return nil, err
	}
	for i, s := range t.c.Servers[:d.members()] {
		engine, err := s.Query(ctx, "SELECT engine_full FROM system.tables WHERE database = '"+Database+"' AND name = 'game_events'", nil)
		if err != nil {
			return nil, err
		}
		if engine == "" {
			r.printf("❌ Server %d has no table game_events. quest runs %s on server 1 only: what tells the others?\n", i+1, files["schema"])
			return nil, nil
		}
		t.local = localOf(engine)
	}
	return t, nil
}

var distributedOver = regexp.MustCompile(`^Distributed\('?[^',]*'?, '?[^',]*'?, '?([^',)]*)'?`)

// localOf returns the table that holds the rows of one with this engine.
func localOf(engine string) string {
	if m := distributedOver.FindStringSubmatch(strings.ReplaceAll(engine, `\'`, `'`)); m != nil {
		return Database + "." + m[1]
	}
	return raidTable
}

// script runs one of the learner's SQL files on server i. ok is false if
// ClickHouse refuses it.
func (t *stage) script(ctx context.Context, i int, file string) (ok bool, err error) {
	err = t.c.Servers[i].Script(ctx, filepath.Join(t.r.Root, file), Database)
	var answer *lab.Error
	if errors.As(err, &answer) {
		t.r.printf("❌ ClickHouse rejects %s:\n%s\n", file, err)
		return false, nil
	}
	return err == nil, err
}

// fill inserts count events from number first on through server 1, and returns
// once every copy has them. ok is false if the learner's table does not take
// them.
func (t *stage) fill(ctx context.Context, first, count int) (ok bool, err error) {
	_, err = t.c.Servers[0].Query(ctx, "INSERT INTO "+raidTable+" ("+raidColumns+") "+raidEvents(first, count),
		map[string]string{"distributed_foreground_insert": "1"})
	if err != nil {
		ok, _, err = t.r.rejected("ClickHouse cannot fill your table", err)
		return ok, err
	}
	t.sync(ctx)
	return true, nil
}

// sync gives every copy time to fetch what it lacks. A table that is not
// replicated refuses, and one that cannot catch up is found out later.
func (t *stage) sync(ctx context.Context) {
	for _, s := range t.c.Servers[:t.d.members()] {
		ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		s.Query(ctx, "SYSTEM SYNC REPLICA "+t.local, nil)
		cancel()
	}
}

// off is how far an estimate is from what was measured, in percent of that.
func off(estimate, measured float64) float64 {
	return math.Round(100 * math.Abs(estimate-measured) / measured)
}

// raidBatch is what the loader sends at once, and what the wall makes of it.
type raidBatch struct {
	rows      string
	purchases int64 // of the day the wall asks for
}

// batches makes count batches with size events each, from number first on.
func (t *stage) batches(ctx context.Context, first, count, size int) ([]raidBatch, error) {
	out := make([]raidBatch, count)
	s := t.c.Servers[1]
	rows, err := s.Query(ctx, raidEvents(first, count*size)+" FORMAT JSONEachRow", nil)
	if err != nil {
		return nil, err
	}
	for i := range out {
		end := 0
		for range size {
			n := strings.IndexByte(rows[end:], '\n')
			if n < 0 {
				end = len(rows)
				break
			}
			end += n + 1
		}
		out[i].rows, rows = rows[:end], rows[end:]
	}
	counts, err := s.Query(ctx, fmt.Sprintf(`SELECT countIf(event_type = 'purchase' AND event_time >= '%s') FROM (SELECT number, %s FROM numbers(%d, %d))
		GROUP BY intDiv(number - %[3]d, %[5]d) AS batch ORDER BY batch`, raidDayBegins, raidEventSQL, first, count*size, size), nil)
	if err != nil {
		return nil, err
	}
	for i, n := range strings.Fields(counts) {
		if i >= count {
			return nil, errors.New("more counts than batches")
		}
		if out[i].purchases, err = strconv.ParseInt(n, 10, 64); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// raidQuorumWait is how long a server may wait for a batch's other copies: a
// little less than the loader waits for the server (insertTry). By default it
// goes on for ten minutes, also after the loader has left, and the table is in
// use for as long: an UNDROP waits for that INSERT, so that the right runbook
// ran out of time on some nights of a design with two copies.
const raidQuorumWait = insertTry - time.Second

// insertURL is where the loader sends a batch for server i.
func (t *stage) insertURL(i int, user, password string) string {
	return t.c.Servers[i].URL() + "/?" + url.Values{
		"user":                             {user},
		"password":                         {password},
		"database":                         {Database},
		"query":                            {t.insert},
		"async_insert":                     {"0"},
		"insert_quorum_timeout":            {strconv.FormatInt(raidQuorumWait.Milliseconds(), 10)},
		"date_time_input_format":           {"best_effort"},
		"input_format_skip_unknown_fields": {"1"},
	}.Encode()
}
