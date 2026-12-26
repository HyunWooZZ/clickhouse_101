package quest

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A script that runs out of time takes along what it started. Otherwise a
// client goes on waiting, and the query it sent goes on running.
func TestRunbookLeavesNothingRunning(t *testing.T) {
	root := t.TempDir()
	// The child would write the file after the limit.
	script := "bash -c 'touch started; sleep 2; touch survived'\n"
	if err := os.WriteFile(filepath.Join(root, "slow.sh"), []byte(script), 0o644); err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	r := &Runner{Root: root, Out: &out}
	ok, err := r.runbook(context.Background(), "slow.sh", time.Second)
	if ok || err != nil {
		t.Errorf("runbook() = %v, %v, want false, nil", ok, err)
	}
	if !strings.Contains(out.String(), "did not finish within 1s") {
		t.Errorf("it says %q", out.String())
	}
	if _, err := os.Stat(filepath.Join(root, "started")); err != nil {
		t.Fatalf("the child never ran: %v", err)
	}
	time.Sleep(2 * time.Second)
	if _, err := os.Stat(filepath.Join(root, "survived")); err == nil {
		t.Error("the script's child went on after the limit")
	}
}
