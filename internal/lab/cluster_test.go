package lab

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// The failures of Act 2 must be real: an empty disk is empty, a server that is
// gone leaves the others working, and a majority is needed to write.
func TestCluster(t *testing.T) {
	bin, _ := filepath.Abs("../../bin/clickhouse")
	if _, err := os.Stat(bin); err != nil {
		t.Skip("bin/clickhouse is not installed (make tools)")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	c := newCluster(bin, t.TempDir(), 18300)
	if err := c.Reset(ctx); err != nil {
		t.Fatal(err)
	}
	defer c.each((*Server).Destroy)
	one, two, three := c.Servers[0], c.Servers[1], c.Servers[2]
	do := func(s *Server, sql string, settings map[string]string) string {
		t.Helper()
		out, err := s.Query(ctx, sql, settings)
		if err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
		return out
	}
	do(one, "CREATE TABLE default.t ON CLUSTER studio (n UInt64) ENGINE = ReplicatedMergeTree('/clickhouse/tables/{shard}/t', '{replica}') ORDER BY n", nil)
	quorum := map[string]string{"insert_quorum": "2"}
	do(one, "INSERT INTO default.t VALUES (1)", quorum)

	if err := one.Destroy(); err != nil {
		t.Fatal(err)
	}
	if one.Running() {
		t.Fatal("server 1 is still running")
	}
	if err := two.WaitKeeper(ctx); err != nil {
		t.Fatal(err)
	}
	// While the servers that are left register with Keeper again, one may refuse
	// an INSERT. Like the quests' loader, send the same rows until it takes them.
	for end := time.Now().Add(15 * time.Second); ; time.Sleep(200 * time.Millisecond) {
		_, err := two.Query(ctx, "INSERT INTO default.t VALUES (2)", quorum)
		if err == nil {
			break
		}
		if time.Now().After(end) {
			t.Fatalf("no INSERT works with two of three servers: %v", err)
		}
	}
	do(three, "SYSTEM SYNC REPLICA default.t", nil)
	if got := do(three, "SELECT groupArray(n) FROM (SELECT n FROM default.t ORDER BY n)", nil); got != "[1,2]" {
		t.Errorf("server 3 has %s after server 1 was lost, want [1,2]", got)
	}

	if err := c.Start(ctx); err != nil {
		t.Fatal(err)
	}
	if got := do(one, "SELECT count() FROM system.tables WHERE database = 'default'", nil); got != "0" {
		t.Errorf("the new server 1 has %s tables, want an empty disk", got)
	}
}
