package lab

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Size is how many servers the lab's cluster has: the fewest that can lose one
// and still have a majority.
const Size = 3

// The same three servers under two names for ON CLUSTER: as three copies of one
// shard, and as three shards without copies. Real clusters have both at once,
// but that takes six servers.
const (
	ClusterName = "studio"
	ShardsName  = "shards"
)

// Cluster is three servers. Each also runs a Keeper, so losing a server loses a
// vote, too. They are plain processes on one
// machine, each with a directory of its own as its disk.
type Cluster struct {
	Servers []*Server
	root    string
	base    int
}

// NewCluster returns the cluster of the course at root. It takes the ports
// from QUEST_CLUSTER_PORT (28300) to 50 above.
func NewCluster(root string) *Cluster {
	c := newCluster(filepath.Join(root, "bin", "clickhouse"), filepath.Join(root, ".quest", "cluster"), port("QUEST_CLUSTER_PORT", 28300))
	c.root = root
	return c
}

func newCluster(bin, dir string, base int) *Cluster {
	c := &Cluster{base: base}
	for id := 1; id <= Size; id++ {
		s := &Server{Bin: bin, Dir: filepath.Join(dir, fmt.Sprintf("server%d", id)), HTTPPort: base + id, TCPPort: base + 10 + id}
		s.cluster = clusterConfig(base, id)
		c.Servers = append(c.Servers, s)
	}
	return c
}

// clusterConfig is what a server needs to know about the other two.
func clusterConfig(base, id int) string {
	interserver, keeper, raft := base+20, base+30, base+40
	var replicas, shards, votes, keepers strings.Builder
	for i := 1; i <= Size; i++ {
		fmt.Fprintf(&shards, "<shard><replica><host>127.0.0.1</host><port>%d</port></replica></shard>", base+10+i)
		fmt.Fprintf(&replicas, "<replica><host>127.0.0.1</host><port>%d</port></replica>", base+10+i)
		fmt.Fprintf(&votes, "<server><id>%d</id><hostname>127.0.0.1</hostname><port>%d</port></server>", i, raft+i)
		// Its own Keeper first: a dead server should cost the others an
		// election at most, not their session.
		fmt.Fprintf(&keepers, "<node><host>127.0.0.1</host><port>%d</port></node>", keeper+(id+i-2)%Size+1)
	}
	return fmt.Sprintf(`<interserver_http_port>%[1]d</interserver_http_port>
    <prometheus>
        <endpoint>/metrics</endpoint>
        <port>%[10]d</port>
        <metrics>true</metrics>
        <events>true</events>
        <asynchronous_metrics>true</asynchronous_metrics>
        <errors>true</errors>
    </prometheus>
    <macros><shard>1</shard><replica>server%[2]d</replica></macros>
    <remote_servers replace="true"><%[3]s><shard><internal_replication>true</internal_replication>%[4]s</shard></%[3]s>
        <%[8]s>%[9]s</%[8]s></remote_servers>
    <distributed_ddl><path>/clickhouse/task_queue/ddl</path></distributed_ddl>
    <keeper_server>
        <tcp_port>%[5]d</tcp_port>
        <server_id>%[2]d</server_id>
        <log_storage_path>{{dir}}/keeper/log</log_storage_path>
        <snapshot_storage_path>{{dir}}/keeper/snapshots</snapshot_storage_path>
        <coordination_settings><raft_logs_level>warning</raft_logs_level><min_session_timeout_ms>5000</min_session_timeout_ms></coordination_settings>
        <raft_configuration>%[6]s</raft_configuration>
    </keeper_server>
    <!-- After session_timeout_ms without a sign of life, a server counts as gone
         (30 s by default). -->
    <zookeeper>%[7]s<session_timeout_ms>5000</session_timeout_ms><zookeeper_load_balancing>in_order</zookeeper_load_balancing></zookeeper>`,
		interserver+id, id, ClusterName, replicas.String(), keeper+id, votes.String(), keepers.String(), ShardsName, shards.String(), base+3+id)
}

// each runs f for every server at the same time.
func (c *Cluster) each(f func(*Server) error) error {
	errs := make([]error, len(c.Servers))
	var wg sync.WaitGroup
	for i, s := range c.Servers {
		wg.Go(func() { errs[i] = f(s) })
	}
	wg.Wait()
	return errors.Join(errs...)
}

// Start starts the servers that are not running, all at once, because a Keeper
// waits for a majority, and returns once each can use Keeper.
func (c *Cluster) Start(ctx context.Context) error {
	return c.each(func(s *Server) error {
		if err := s.Start(ctx); err != nil {
			return err
		}
		return s.WaitKeeper(ctx)
	})
}

// Stop shuts every server down cleanly.
func (c *Cluster) Stop() error { return c.each((*Server).Stop) }

// Reset starts the cluster with empty disks. Dropping the tables would not be
// enough: what Keeper remembers of a replica that is gone would stay.
func (c *Cluster) Reset(ctx context.Context) error {
	if err := c.each((*Server).Destroy); err != nil {
		return err
	}
	return c.Start(ctx)
}

// Running reports whether any server is up.
func (c *Cluster) Running() bool {
	for _, s := range c.Servers {
		if s.Running() {
			return true
		}
	}
	return false
}

// Destroy crashes the server, if it runs, and deletes its disk.
func (s *Server) Destroy() error {
	if s.Running() {
		if err := s.Kill(); err != nil {
			return err
		}
	}
	return os.RemoveAll(s.Dir)
}

// WaitKeeper returns once the server has a working Keeper session.
func (s *Server) WaitKeeper(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	for {
		_, err := s.Query(ctx, "SELECT count() FROM system.zookeeper WHERE path = '/'", nil)
		if err == nil {
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("the server at port %d cannot use Keeper: %w", s.TCPPort, err)
		case <-time.After(100 * time.Millisecond):
		}
	}
}
