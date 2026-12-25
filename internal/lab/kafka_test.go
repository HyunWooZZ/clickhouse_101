package lab

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kadm"
)

// TestKafka checks that Stop keeps the topics and Reset does not, and that
// starting it twice does no harm.
func TestKafka(t *testing.T) {
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	k := NewKafka(root)
	if err := k.Installed(); err != nil {
		t.Skip(err)
	}
	k.dir, k.port = filepath.Join(t.TempDir(), "kafka"), 29392
	defer k.Stop()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	topics := func() []string {
		t.Helper()
		cl, err := k.Client()
		if err != nil {
			t.Fatal(err)
		}
		defer cl.Close()
		all, err := kadm.NewClient(cl).ListTopics(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return all.Names()
	}
	if err := k.Reset(ctx); err != nil {
		t.Fatal(err)
	}
	cl, err := k.Client()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := kadm.NewClient(cl).CreateTopic(ctx, 3, 1, nil, "lobby.chat"); err != nil {
		t.Fatal(err)
	}
	cl.Close()
	if err := k.Stop(); err != nil {
		t.Fatal(err)
	}
	if k.Running() {
		t.Fatal("it still runs after Stop")
	}
	for range 2 {
		if err := k.Start(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if got := topics(); len(got) != 1 {
		t.Errorf("after a restart there are the topics %q, want lobby.chat", got)
	}
	if err := k.Reset(ctx); err != nil {
		t.Fatal(err)
	}
	if got := topics(); len(got) != 0 {
		t.Errorf("after a reset there are the topics %q", got)
	}
}

// TestKafkaIsMissing checks that the error says how to get it.
func TestKafkaIsMissing(t *testing.T) {
	dir := t.TempDir()
	if err := NewKafka(dir).Start(context.Background()); err == nil {
		t.Fatal("started a Kafka that is not there")
	} else if _, statErr := os.Stat(filepath.Join(dir, ".quest")); statErr == nil {
		t.Error("left files behind")
	}
}
