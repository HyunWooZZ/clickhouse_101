// Package lab runs the ClickHouse server that quests play against: one plain
// process on this machine, so that a crash is a real crash (SIGKILL) and
// nothing between the client and the server hides it.
package lab

import (
	"bytes"
	"context"
	_ "embed"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// Version is the ClickHouse release scripts/get-clickhouse.sh installs.
const Version = "26.8.74.6"

//go:embed config.xml
var configTemplate string

// Server is the lab's ClickHouse server. It outlives quest, so learners can
// query it between checks.
type Server struct {
	Bin      string // the clickhouse binary
	Dir      string // config, data, logs, and the pid file
	HTTPPort int
	TCPPort  int
	// cluster is the part of the config that makes it a member of a Cluster.
	cluster string
	// smallKeepFree is how much of the real disk's free space the disk "small"
	// does not offer.
	smallKeepFree int64
	// kafkaPort is where the lab's Kafka is, or 0 for a server that has none.
	kafkaPort int
}

// New returns the lab server of the course at root. The ports are not
// ClickHouse's defaults, so the lab does not collide with another server.
func New(root string) *Server {
	return &Server{
		Bin:       filepath.Join(root, "bin", "clickhouse"),
		Dir:       filepath.Join(root, ".quest", "server"),
		HTTPPort:  port("QUEST_HTTP_PORT", 28123),
		TCPPort:   port("QUEST_TCP_PORT", 29000),
		kafkaPort: kafkaPort(),
	}
}

// port lets scripts/verify-level.sh play next to a learner's own server.
func port(env string, fallback int) int {
	if p, err := strconv.Atoi(os.Getenv(env)); err == nil {
		return p
	}
	return fallback
}

func (s *Server) URL() string        { return fmt.Sprintf("http://127.0.0.1:%d", s.HTTPPort) }
func (s *Server) configPath() string { return filepath.Join(s.Dir, "config.xml") }
func (s *Server) pidPath() string    { return filepath.Join(s.Dir, "server.pid") }

// BackupDir is the disk "backups", where BACKUP writes. The servers of a
// cluster share one that outlives their own disks.
func (s *Server) BackupDir() string {
	if s.cluster != "" {
		return filepath.Join(filepath.Dir(s.Dir), "backups")
	}
	return filepath.Join(s.Dir, "backups")
}

// Start starts the server and waits until it answers. It does nothing if the
// lab's server is already up.
func (s *Server) Start(ctx context.Context) error {
	if pid := s.pid(); pid != 0 && s.stopping(pid) {
		// It may still answer, but not for long.
		if err := s.waitGone(pid, 60*time.Second); err != nil {
			return err
		}
	} else if pid != 0 {
		err := s.waitReady(ctx, nil)
		if !errors.Is(err, errGone) {
			return err
		}
		// It disappeared while we waited: start it again.
	}
	if s.listening() {
		return fmt.Errorf("port %d is taken by a program that is not the lab's server", s.HTTPPort)
	}
	if _, err := os.Stat(s.Bin); err != nil {
		return fmt.Errorf("ClickHouse is not installed: run `make tools` (%w)", err)
	}
	for _, d := range []string{filepath.Join(s.Dir, "data"), filepath.Join(s.Dir, "tmp"), s.smallPath(), s.BackupDir()} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return err
		}
	}
	if err := s.writeConfig(); err != nil {
		return err
	}
	if s.kafkaPort != 0 {
		if err := writeKafkaConfig(s.Dir, s.kafkaPort); err != nil {
			return err
		}
	}
	out, err := os.OpenFile(filepath.Join(s.Dir, "stderr.log"), os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer out.Close()

	cmd := exec.Command(s.Bin, "server", "-C", s.configPath())
	cmd.Dir, cmd.Stdout, cmd.Stderr = s.Dir, out, out
	// By default the server runs as the child of a watchdog process. Killing
	// the process we started would then kill only the watchdog, and the
	// server would live on: a crash that never happened.
	cmd.Env = append(os.Environ(), "CLICKHOUSE_WATCHDOG_ENABLE=0")
	// Its own session: Ctrl-C in the learner's terminal must not stop it.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return err
	}
	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait() }()
	if err := os.WriteFile(s.pidPath(), []byte(strconv.Itoa(cmd.Process.Pid)), 0o644); err != nil {
		return err
	}
	return s.waitReady(ctx, exited)
}

func (s *Server) writeConfig() error {
	conf := strings.NewReplacer(
		"{{cluster}}", strings.ReplaceAll(s.cluster, "{{dir}}", s.Dir),
		"{{dir}}", s.Dir,
		"{{backups}}", s.BackupDir(),
		"{{http_port}}", strconv.Itoa(s.HTTPPort),
		"{{tcp_port}}", strconv.Itoa(s.TCPPort),
		"{{small_keep_free}}", strconv.FormatInt(s.smallKeepFree, 10),
	).Replace(configTemplate)
	return os.WriteFile(s.configPath(), []byte(conf), 0o644)
}

var errGone = errors.New("the server is gone")

// waitReady waits until the server answers. exited reports the end of a server
// that this process started; without it, a server that disappears is errGone.
func (s *Server) waitReady(ctx context.Context, exited <-chan error) error {
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	refusal := "" // it runs, but answers this
	for {
		out, err := s.Query(ctx, "SELECT 1", nil)
		if err == nil && out == "1" {
			return nil
		}
		var answer *Error
		if errors.As(err, &answer) {
			refusal, _, _ = strings.Cut(answer.Text, "\n")
		}
		select {
		case err := <-exited:
			b, _ := os.ReadFile(filepath.Join(s.Dir, "stderr.log"))
			return fmt.Errorf("the ClickHouse server stopped while starting: %v\n%s", err, b[max(0, len(b)-1500):])
		case <-ctx.Done():
			if errors.Is(ctx.Err(), context.Canceled) {
				return ctx.Err() // Ctrl-C: nothing is wrong with the server
			}
			errLog := filepath.Join(s.Dir, "server.err.log")
			if refusal != "" {
				return fmt.Errorf("the ClickHouse server refuses every query: %s\nSee %s", refusal, errLog)
			}
			b, _ := os.ReadFile(errLog)
			return fmt.Errorf("the ClickHouse server does not answer; %s ends with:\n%s", errLog, b[max(0, len(b)-1500):])
		case <-time.After(50 * time.Millisecond):
		}
		if exited == nil && s.pid() == 0 {
			return errGone
		}
	}
}

// Kill crashes the server with SIGKILL and returns once it is really gone.
func (s *Server) Kill() error {
	kill, err := s.Killer()
	if err != nil {
		return err
	}
	return kill()
}

// Killer finds the running server and returns a function that crashes it at
// once. Finding it takes a `ps`, which on a busy machine takes long enough for
// ClickHouse to write a buffer to disk that the crash was meant to lose.
func (s *Server) Killer() (kill func() error, err error) {
	pid := s.pid()
	if pid == 0 {
		return nil, errors.New("the server is not running")
	}
	return func() error {
		if err := syscall.Kill(pid, syscall.SIGKILL); err != nil {
			return err
		}
		return s.waitGone(pid, 10*time.Second)
	}, nil
}

// Stop shuts the server down cleanly.
func (s *Server) Stop() error {
	pid := s.pid()
	if pid == 0 {
		return nil
	}
	// Tell a quest that runs at the same time not to count on this server.
	if err := os.WriteFile(s.stoppingPath(), []byte(strconv.Itoa(pid)), 0o644); err != nil {
		return err
	}
	if err := syscall.Kill(pid, syscall.SIGTERM); err != nil {
		return err
	}
	return s.waitGone(pid, 60*time.Second)
}

func (s *Server) waitGone(pid int, limit time.Duration) error {
	for end := time.Now().Add(limit); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		// A process that is still exiting has lost its command line in ps, but
		// not yet its port.
		if !s.owns(pid) && !s.listening() {
			return nil
		}
	}
	return fmt.Errorf("the server (pid %d) is still running", pid)
}

func (s *Server) stoppingPath() string { return filepath.Join(s.Dir, "server.stopping") }

// stopping reports whether Stop has asked the server pid to end.
func (s *Server) stopping(pid int) bool {
	b, err := os.ReadFile(s.stoppingPath())
	return err == nil && strings.TrimSpace(string(b)) == strconv.Itoa(pid)
}

// Running reports whether the lab's server process exists.
func (s *Server) Running() bool { return s.pid() != 0 }

// MemoryMB returns how much memory the server's process takes, or 0 if it is
// not running.
func (s *Server) MemoryMB() int {
	out, err := exec.Command("ps", "-o", "rss=", "-p", strconv.Itoa(s.pid())).Output()
	if err != nil {
		return 0
	}
	kb, _ := strconv.Atoi(strings.TrimSpace(string(out)))
	return kb / 1024
}

// pid returns the server's process ID, or 0 if it is not running.
func (s *Server) pid() int {
	b, err := os.ReadFile(s.pidPath())
	if err != nil {
		return 0
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(b)))
	if err != nil || !s.owns(pid) {
		return 0
	}
	return pid
}

// owns reports whether pid is the lab's server. The pid file can be stale,
// and the system may have given the number to another program, which quest
// must never signal.
func (s *Server) owns(pid int) bool {
	out, err := exec.Command("ps", "-ww", "-p", strconv.Itoa(pid), "-o", "stat=,command=").Output()
	if err != nil {
		return false
	}
	stat, command, _ := strings.Cut(strings.TrimSpace(string(out)), " ")
	return !strings.HasPrefix(stat, "Z") && strings.Contains(command, s.configPath())
}

func (s *Server) listening() bool {
	c, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", s.HTTPPort), time.Second)
	if err != nil {
		return false
	}
	c.Close()
	return true
}

// Error is an answer from ClickHouse that says a query failed.
type Error struct{ Text string }

func (e *Error) Error() string { return e.Text }

// client keeps no idle connections: a stopping server waits for them, and
// after a crash they are broken. It asks for plain answers: an error that comes
// in the middle of a compressed one cannot be read.
var client = &http.Client{Transport: &http.Transport{DisableKeepAlives: true, DisableCompression: true}}

// Query runs one statement over HTTP and returns its output without the last
// newline.
func (s *Server) Query(ctx context.Context, sql string, settings map[string]string) (string, error) {
	v := url.Values{}
	for k, x := range settings {
		v.Set(k, x)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.URL()+"/?"+v.Encode(), strings.NewReader(sql))
	if err != nil {
		return "", err
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", err
	}
	out := string(bytes.TrimRight(b, "\n"))
	if resp.StatusCode != http.StatusOK {
		return "", &Error{out}
	}
	return out, nil
}

// Script runs the statements of a SQL file one after another, as the
// learner's `clickhouse client` would.
func (s *Server) Script(ctx context.Context, path, database string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	cmd := exec.CommandContext(ctx, s.Bin, "client", "--host", "127.0.0.1", "--port", strconv.Itoa(s.TCPPort), "--database", database, "--multiquery")
	cmd.Stdin = f
	if out, err := cmd.CombinedOutput(); err != nil {
		return &Error{strings.TrimSpace(string(out))}
	}
	return nil
}
