package lab

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

// testServer is a server of its own, away from the learner's.
func testServer(t *testing.T) *Server {
	t.Helper()
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	s := New(root)
	if _, err := os.Stat(s.Bin); err != nil {
		t.Skip("bin/clickhouse is not installed (make tools)")
	}
	s.Dir, s.HTTPPort, s.TCPPort = t.TempDir(), 28223, 29100
	t.Cleanup(func() {
		if err := s.Stop(); err != nil {
			t.Error(err)
		}
	})
	return s
}

// TestKillIsACrash checks that Kill ends the process that serves queries, not
// a watchdog in front of it, and that acknowledged rows survive.
func TestKillIsACrash(t *testing.T) {
	s := testServer(t)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if err := s.Start(ctx); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{"CREATE TABLE t (id UInt64) ENGINE = MergeTree ORDER BY id", "INSERT INTO t SELECT number FROM numbers(1000)"} {
		if _, err := s.Query(ctx, q, nil); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Kill(); err != nil {
		t.Fatal(err)
	}
	if out, err := s.Query(ctx, "SELECT 1", nil); err == nil {
		t.Fatalf("the server still answers after Kill: %q", out)
	}
	if err := s.Start(ctx); err != nil {
		t.Fatal(err)
	}
	if out, err := s.Query(ctx, "SELECT count() FROM t", nil); err != nil || out != "1000" {
		t.Fatalf("after the restart: %q, %v; want 1000 rows", out, err)
	}
}

// TestStartDuringStop checks that starting a server that is just shutting down
// starts it again, instead of waiting for the old one to answer.
func TestStartDuringStop(t *testing.T) {
	s := testServer(t)
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	if err := s.Start(ctx); err != nil {
		t.Fatal(err)
	}
	pid := s.pid()
	stopped := make(chan error, 1)
	go func() { stopped <- s.Stop() }()
	for !s.stopping(pid) {
		time.Sleep(time.Millisecond)
	}
	if err := s.Start(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-stopped; err != nil {
		t.Fatal(err)
	}
	if out, err := s.Query(ctx, "SELECT 1", nil); err != nil || out != "1" {
		t.Fatalf("got %q, %v", out, err)
	}
}

// TestStalePid checks that a pid file left behind never points quest at
// somebody else's process.
func TestStalePid(t *testing.T) {
	s := &Server{Dir: t.TempDir(), HTTPPort: 28224}
	other := exec.Command("sleep", "30")
	if err := other.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { other.Process.Kill(); other.Wait() }()
	if err := os.WriteFile(s.pidPath(), []byte(strconv.Itoa(other.Process.Pid)), 0o644); err != nil {
		t.Fatal(err)
	}
	if s.Running() {
		t.Fatal("takes another program for the lab's server")
	}
	if err := s.Kill(); err == nil {
		t.Fatal("Kill signalled another program")
	}
}
