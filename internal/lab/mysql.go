package lab

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/go-sql-driver/mysql"
)

// MySQL is the database of another team: a plain process next to the lab's
// ClickHouse, small enough for a laptop. Only L15 needs it.
type MySQL struct {
	home string // the installed release
	dir  string // data, log, and the pid file
	Port int
}

// MySQL returns the one that belongs to the lab of s.
func (s *Server) MySQL() *MySQL {
	return &MySQL{
		home: filepath.Join(filepath.Dir(s.Bin), "mysql"),
		dir:  filepath.Join(filepath.Dir(s.Dir), "mysql"),
		Port: port("QUEST_MYSQL_PORT", s.HTTPPort+2000),
	}
}

func (m *MySQL) Bin() string     { return filepath.Join(m.home, "bin", "mysqld") }
func (m *MySQL) data() string    { return filepath.Join(m.dir, "data") }
func (m *MySQL) pidPath() string { return filepath.Join(m.dir, "mysqld.pid") }
func (m *MySQL) logPath() string { return filepath.Join(m.dir, "mysqld.log") }

// MySQLNeeds names what MySQL expects of the system: nothing on macOS.
func MySQLNeeds() string {
	if runtime.GOOS != "linux" {
		return ""
	}
	packages := "libaio1 (or libaio1t64) and libnuma1"
	if runtime.GOARCH == "arm64" {
		packages = "libaio1 (or libaio1t64), libnuma1, rpm2cpio, and cpio"
	}
	return " (on Debian and Ubuntu, it needs the packages " + packages + ")"
}

// Installed reports whether MySQL is in bin/.
func (m *MySQL) Installed() bool {
	_, err := os.Stat(m.Bin())
	return err == nil
}

// Running reports whether the lab's MySQL process exists.
func (m *MySQL) Running() bool { return m.pid() != 0 }

// initSQL runs at every start, a statement a line. The user clickhouse may only
// read, and only its statements are recorded: what quest does for the shop would
// push them out of the history.
const initSQL = `CREATE USER IF NOT EXISTS quest@'%';
GRANT ALL ON *.* TO quest@'%' WITH GRANT OPTION;
CREATE DATABASE IF NOT EXISTS shop;
CREATE USER IF NOT EXISTS clickhouse@'%';
GRANT SELECT ON shop.* TO clickhouse@'%';
UPDATE performance_schema.setup_actors SET ENABLED = 'NO', HISTORY = 'NO' WHERE USER = '%';
INSERT INTO performance_schema.setup_actors VALUES ('%', 'clickhouse', '%', 'YES', 'YES');
UPDATE performance_schema.setup_consumers SET ENABLED = 'YES' WHERE NAME = 'events_statements_history_long';
`

// args are mysqld's. It listens on this machine only, without passwords and
// without TLS, and its buffers are small.
func (m *MySQL) args(more ...string) []string {
	args := []string{"--no-defaults", "--basedir=" + m.home, "--datadir=" + m.data(),
		"--innodb-buffer-pool-size=64M", "--innodb-log-buffer-size=4M", "--innodb-redo-log-capacity=64M",
		"--innodb-flush-log-at-trx-commit=0", "--innodb-doublewrite=OFF", "--skip-log-bin",
		"--auto-generate-certs=OFF", "--caching-sha2-password-auto-generate-rsa-keys=OFF"}
	if os.Geteuid() == 0 {
		args = append(args, "--user=root")
	}
	return append(args, more...)
}

// Start starts MySQL and waits until it answers. The first time, it makes an
// empty data directory, which takes some seconds. It does nothing if the lab's
// MySQL is already up.
func (m *MySQL) Start(ctx context.Context) error {
	if m.pid() != 0 {
		return m.waitReady(ctx, nil)
	}
	if !m.Installed() {
		return errors.New("MySQL is not installed: run `make tools-mysql`")
	}
	if err := m.initialize(ctx); err != nil {
		return err
	}
	initPath := filepath.Join(m.dir, "init.sql")
	if err := os.WriteFile(initPath, []byte(initSQL), 0o644); err != nil {
		return err
	}
	cmd := exec.Command(m.Bin(), m.args("--init-file="+initPath, fmt.Sprintf("--port=%d", m.Port), "--bind-address=127.0.0.1",
		// A path that is relative to the data directory: a long one is refused.
		"--socket=mysqld.sock", "--mysqlx=OFF", "--tls-version=", "--skip-name-resolve", "--log-error="+m.logPath(),
		"--default-time-zone=+00:00", "--max-connections=40", "--table-open-cache=200",
		"--performance-schema-digests-size=200", "--performance-schema-events-statements-history-long-size=1000")...)
	out, err := os.Create(filepath.Join(m.dir, "stderr.log"))
	if err != nil {
		return err
	}
	defer out.Close()
	cmd.Dir, cmd.Stdout, cmd.Stderr = m.dir, out, out
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return err
	}
	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait() }()
	if err := os.WriteFile(m.pidPath(), []byte(strconv.Itoa(cmd.Process.Pid)), 0o644); err != nil {
		return err
	}
	return m.waitReady(ctx, exited)
}

// initialize makes the data directory, unless there is one. It works on the
// side, so that one that was interrupted does not count.
func (m *MySQL) initialize(ctx context.Context) error {
	if _, err := os.Stat(m.data()); err == nil {
		return nil
	}
	if err := os.MkdirAll(m.dir, 0o755); err != nil {
		return err
	}
	side := *m
	side.dir = filepath.Join(m.dir, "new")
	if err := os.RemoveAll(side.dir); err != nil {
		return err
	}
	if err := os.MkdirAll(side.dir, 0o755); err != nil {
		return err
	}
	cmd := exec.CommandContext(ctx, m.Bin(), side.args("--initialize-insecure")...)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("MySQL cannot make its data directory: %w\n%s", err, out[max(0, len(out)-1500):])
	}
	return os.Rename(side.data(), m.data())
}

func (m *MySQL) waitReady(ctx context.Context, exited <-chan error) error {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	db, err := m.Open()
	if err != nil {
		return err
	}
	defer db.Close()
	for {
		if err = db.PingContext(ctx); err == nil {
			return nil
		}
		select {
		case <-exited:
			b, _ := os.ReadFile(m.logPath())
			return fmt.Errorf("MySQL stopped while starting:\n%s", b[max(0, len(b)-1500):])
		case <-ctx.Done():
			if errors.Is(ctx.Err(), context.Canceled) {
				return ctx.Err()
			}
			return fmt.Errorf("MySQL does not answer; see %s: %w", m.logPath(), err)
		case <-time.After(50 * time.Millisecond):
		}
	}
}

// Open returns connections of the shop itself, which may do everything.
func (m *MySQL) Open() (*sql.DB, error) {
	conf := mysql.NewConfig()
	conf.User, conf.Net, conf.Addr, conf.DBName = "quest", "tcp", fmt.Sprintf("127.0.0.1:%d", m.Port), "shop"
	conf.MultiStatements, conf.InterpolateParams = true, true
	conf.Logger = &mysql.NopLogger{} // it complains while MySQL is down, which quests want
	connector, err := mysql.NewConnector(conf)
	if err != nil {
		return nil, err
	}
	return sql.OpenDB(connector), nil
}

// Stop shuts MySQL down cleanly, if it runs.
func (m *MySQL) Stop() error {
	pid := m.pid()
	if pid == 0 {
		return nil
	}
	if err := syscall.Kill(pid, syscall.SIGTERM); err != nil {
		return err
	}
	for end := time.Now().Add(2 * time.Minute); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if !m.owns(pid) {
			return nil
		}
	}
	return fmt.Errorf("MySQL (pid %d) is still running", pid)
}

func (m *MySQL) pid() int {
	b, err := os.ReadFile(m.pidPath())
	if err != nil {
		return 0
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(b)))
	if err != nil || !m.owns(pid) {
		return 0
	}
	return pid
}

// owns reports whether pid is this MySQL, as Server.owns does.
func (m *MySQL) owns(pid int) bool {
	out, err := exec.Command("ps", "-ww", "-p", strconv.Itoa(pid), "-o", "stat=,command=").Output()
	if err != nil {
		return false
	}
	stat, command, _ := strings.Cut(strings.TrimSpace(string(out)), " ")
	return !strings.HasPrefix(stat, "Z") && strings.Contains(command, "--datadir="+m.data()+" ")
}
