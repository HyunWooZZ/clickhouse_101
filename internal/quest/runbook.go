package quest

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// runbook runs the learner's shell script file, with quest in its PATH and env
// added to its environment, and prints what it says. ok is false if it failed
// or took longer than limit.
func (r *Runner) runbook(ctx context.Context, file string, limit time.Duration, env ...string) (ok bool, err error) {
	limited, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	cmd := exec.CommandContext(limited, "bash", filepath.Join(r.Root, file))
	cmd.Dir = r.Root
	cmd.Env = append(os.Environ(), "PATH="+filepath.Join(r.Root, "bin")+string(os.PathListSeparator)+os.Getenv("PATH"))
	cmd.Env = append(cmd.Env, env...)
	// A group of its own, so that the end of the script is also the end of what it
	// started: otherwise a client goes on waiting, and its query goes on running.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		if errors.Is(err, syscall.ESRCH) {
			return os.ErrProcessDone
		}
		return err
	}
	cmd.WaitDelay = 2 * time.Second
	out, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		return false, ctx.Err()
	}
	if out = bytes.TrimSpace(out); len(out) > 0 {
		r.printf("      %s\n", strings.ReplaceAll(string(out), "\n", "\n      "))
	}
	switch {
	case limited.Err() != nil:
		r.printf("⏰ %s did not finish within %s\n", file, limit)
	case err != nil:
		r.printf("⚠️  %s ended with an error: %v\n", file, err)
	}
	return err == nil, nil
}
