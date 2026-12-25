package quest

import (
	"context"
	"fmt"
	"os/exec"
	"strings"
	"syscall"
	"time"

	"clickhouse101/internal/lab"
)

// Check is one line of `quest doctor` output.
type Check struct {
	Name   string
	OK     bool
	Detail string
	Fix    string // what to do when the check fails
}

// Doctor inspects the lab from the outside in: tools, disk, then the server.
func Doctor(ctx context.Context, s *lab.Server) []Check {
	checks := []Check{
		command(ctx, "go", "rebuild the dev container, or install Go", "go", "version"),
		java(ctx),
		diskCheck(s.Dir),
	}
	bin := command(ctx, "clickhouse", "run `make tools`", s.Bin, "local", "--version")
	if bin.OK && !strings.Contains(bin.Detail, " "+lab.Version+" ") {
		bin.OK = false
		bin.Detail += ", but the course uses " + lab.Version
	}
	checks = append(checks, bin)
	if !bin.OK {
		return checks
	}
	server := Check{Name: "server", OK: true, Detail: "answers at " + s.URL(), Fix: "look at .quest/server/server.err.log, then `quest down` and `quest up`"}
	if err := s.Start(ctx); err != nil {
		server.OK, server.Detail = false, err.Error()
	} else if mb, err := s.Query(ctx, "SELECT toUInt32(value / 1e6) FROM system.asynchronous_metrics WHERE metric = 'MemoryResident'", nil); err == nil && mb != "" {
		server.Detail += ", with " + mb + " MB of memory"
	}
	return append(checks, server)
}

func java(ctx context.Context) Check {
	c := command(ctx, "java", "rebuild the dev container, or install JDK 25", "java", "-version")
	c.Detail, _, _ = strings.Cut(c.Detail, "\n")
	if c.OK && !strings.Contains(c.Detail, `"25`) {
		c.OK = false
		c.Detail += ", but the course's programs need Java 25"
	}
	return c
}

func command(ctx context.Context, name, fix string, args ...string) Check {
	cctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	out, err := exec.CommandContext(cctx, args[0], args[1:]...).CombinedOutput()
	detail := strings.TrimSpace(string(out))
	if err != nil && detail == "" {
		detail = err.Error()
	}
	return Check{Name: name, OK: err == nil, Detail: detail, Fix: fix}
}

func diskCheck(dir string) Check {
	const want = 5 << 30
	var st syscall.Statfs_t
	if err := syscall.Statfs("/", &st); err != nil {
		return Check{Name: "free disk", OK: true, Detail: "unknown: " + err.Error()}
	}
	free := st.Bavail * uint64(st.Bsize)
	return Check{
		Name:   "free disk",
		OK:     free >= want,
		Detail: fmt.Sprintf("%.1f GB free", float64(free)/(1<<30)),
		Fix:    "free some space; the lab keeps its data in " + dir,
	}
}
