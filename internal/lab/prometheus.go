package lab

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// Prometheus watches the cluster's three servers with the learner's alerting
// rules. It looks once a second, because a night in the lab takes minutes.
type Prometheus struct {
	bin, dir string
	port     int
	base     int // the cluster's
}

// Prometheus returns the one that belongs to the cluster.
func (c *Cluster) Prometheus() *Prometheus {
	return &Prometheus{bin: filepath.Join(c.root, "bin", "prometheus"), dir: filepath.Join(c.root, ".quest", "prometheus"), port: c.base + 7, base: c.base}
}

func (p *Prometheus) URL() string        { return fmt.Sprintf("http://127.0.0.1:%d", p.port) }
func (p *Prometheus) configPath() string { return filepath.Join(p.dir, "prometheus.yml") }
func (p *Prometheus) pidPath() string    { return filepath.Join(p.dir, "prometheus.pid") }

// RulesError says that Prometheus does not accept the learner's rules.
type RulesError struct{ Text string }

func (e *RulesError) Error() string { return e.Text }

// Start starts Prometheus from scratch, without what it measured before, and
// returns once it has seen every server.
func (p *Prometheus) Start(ctx context.Context, rules string) error {
	if _, err := os.Stat(p.bin); err != nil {
		return fmt.Errorf("Prometheus is not installed: run `make tools` (%w)", err)
	}
	if err := p.Stop(); err != nil {
		return err
	}
	if err := os.RemoveAll(p.dir); err != nil {
		return err
	}
	if err := os.MkdirAll(p.dir, 0o755); err != nil {
		return err
	}
	var targets strings.Builder
	for id := 1; id <= Size; id++ {
		fmt.Fprintf(&targets, "      - targets: ['127.0.0.1:%d']\n        labels: {server: '%d'}\n", p.base+3+id, id)
	}
	conf := fmt.Sprintf(`global:
  scrape_interval: 1s
  scrape_timeout: 1s
  evaluation_interval: 1s
rule_files: [%q]
scrape_configs:
  - job_name: clickhouse
    static_configs:
%s`, rules, targets.String())
	if err := os.WriteFile(p.configPath(), []byte(conf), 0o644); err != nil {
		return err
	}
	logPath := filepath.Join(p.dir, "prometheus.log")
	out, err := os.Create(logPath)
	if err != nil {
		return err
	}
	defer out.Close()
	cmd := exec.Command(p.bin, "--config.file="+p.configPath(), "--storage.tsdb.path="+filepath.Join(p.dir, "data"),
		fmt.Sprintf("--web.listen-address=127.0.0.1:%d", p.port), "--storage.tsdb.retention.time=1d")
	cmd.Dir, cmd.Stdout, cmd.Stderr = p.dir, out, out
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return err
	}
	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait() }()
	if err := os.WriteFile(p.pidPath(), []byte(strconv.Itoa(cmd.Process.Pid)), 0o644); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 40*time.Second)
	defer cancel()
	for {
		var up struct {
			Data struct{ Result []json.RawMessage }
		}
		if err := p.get(ctx, "/api/v1/query?query=up==1", &up); err == nil && len(up.Data.Result) == Size {
			return nil
		}
		select {
		case <-exited:
			b, _ := os.ReadFile(logPath)
			if text := rulesError(string(b), filepath.Base(rules)); text != "" {
				return &RulesError{text}
			}
			return fmt.Errorf("Prometheus stopped while starting:\n%s", b[max(0, len(b)-1000):])
		case <-ctx.Done():
			if errors.Is(ctx.Err(), context.Canceled) {
				return ctx.Err()
			}
			return fmt.Errorf("Prometheus does not see three servers; see %s", logPath)
		case <-time.After(100 * time.Millisecond):
		}
	}
}

// rulesError picks what is wrong with the rules out of Prometheus's log, without
// the paths of file in front of it.
func rulesError(log, file string) string {
	var found []string
	for line := range strings.Lines(log) {
		if _, rest, ok := strings.Cut(line, "err="); ok && strings.Contains(line, "level=ERROR") {
			rest = strings.TrimSpace(rest)
			if text, err := strconv.Unquote(rest); err == nil {
				rest = text
			}
			for text := range strings.Lines(rest) {
				if i := strings.LastIndex(text, file+": "); i >= 0 {
					text = text[i+len(file)+2:]
				}
				if text = strings.TrimSpace(text); !slices.Contains(found, text) {
					found = append(found, text)
				}
			}
		}
	}
	return strings.Join(found, "\n")
}

// Stop ends Prometheus, if it runs.
func (p *Prometheus) Stop() error {
	b, err := os.ReadFile(p.pidPath())
	if err != nil {
		return nil
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(b)))
	if err != nil || !p.owns(pid) {
		return nil
	}
	if err := syscall.Kill(pid, syscall.SIGKILL); err != nil {
		return err
	}
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if !p.owns(pid) {
			return nil
		}
	}
	return fmt.Errorf("Prometheus (pid %d) is still running", pid)
}

// owns reports whether pid is this Prometheus, as Server.owns does.
func (p *Prometheus) owns(pid int) bool {
	out, err := exec.Command("ps", "-ww", "-p", strconv.Itoa(pid), "-o", "stat=,command=").Output()
	if err != nil {
		return false
	}
	stat, command, _ := strings.Cut(strings.TrimSpace(string(out)), " ")
	return !strings.HasPrefix(stat, "Z") && strings.Contains(command, p.configPath())
}

// Alert is an alert that is pending or firing now.
type Alert struct {
	Labels map[string]string
	State  string // pending or firing
}

// Alerts returns the alerts that are pending or firing now.
func (p *Prometheus) Alerts(ctx context.Context) ([]Alert, error) {
	var out struct{ Data struct{ Alerts []Alert } }
	err := p.get(ctx, "/api/v1/alerts", &out)
	return out.Data.Alerts, err
}

func (p *Prometheus) get(ctx context.Context, path string, into any) error {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.URL()+path, nil)
	if err != nil {
		return err
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("Prometheus answers %s: %s", resp.Status, b)
	}
	return json.Unmarshal(b, into)
}
