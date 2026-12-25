package quest

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os/exec"
	"strings"
	"time"

	"clickhouse101/internal/gen"
)

// feed is what the game servers send their events to: the learner's program,
// or quest's own loader in quests about tables only.
type feed struct {
	sink  gen.Sink
	close func() error  // no more events
	ready chan struct{} // closed once it reads
	done  chan error    // its result
}

// startProgram runs the learner's program as the feed.
func (r *Runner) startProgram(ctx context.Context, bin, url string, run *Run) (*feed, error) {
	cmd := exec.CommandContext(ctx, bin, "-url", url, "-database", Database, "-table", run.Table)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	f := &feed{sink: lineSink{stdin}, close: stdin.Close, ready: make(chan struct{}), done: make(chan error, 1)}
	cmd.Stdout, cmd.Stderr = &readyWatcher{out: r.Out, ready: f.ready}, r.Out
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	go func() { f.done <- cmd.Wait() }()
	return f, nil
}

// startLoader runs quest's own loader as the feed: a batch a second, and every
// batch is sent again unchanged until ClickHouse acknowledges it.
func (r *Runner) startLoader(ctx context.Context, front string, run *Run) *feed {
	events := make(chan []byte, 1000)
	f := &feed{sink: chanSink(events), ready: make(chan struct{}), done: make(chan error, 1)}
	f.close = func() error { close(events); return nil }
	close(f.ready)
	target := front + "/?" + url.Values{
		"database":                         {Database},
		"query":                            {"INSERT INTO " + run.Table + " FORMAT JSONEachRow"},
		"async_insert":                     {"0"},
		"date_time_input_format":           {"best_effort"},
		"input_format_skip_unknown_fields": {"1"},
	}.Encode()
	go func() { f.done <- r.load(ctx, target, events) }()
	return f
}

func (r *Runner) load(ctx context.Context, target string, events <-chan []byte) error {
	return batches(ctx, events, func(batch string) error {
		for {
			err := post(ctx, target, batch)
			if err == nil {
				return nil
			}
			r.printf("   loader: no OK, sending the same batch again (%s)\n", firstLine(err.Error()))
			select {
			case <-ctx.Done():
				return err
			case <-time.After(300 * time.Millisecond):
			}
		}
	})
}

// batches collects events and hands over what arrived every second.
func batches(ctx context.Context, events <-chan []byte, store func(string) error) error {
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	var batch strings.Builder
	flush := func() error {
		if batch.Len() == 0 {
			return nil
		}
		defer batch.Reset()
		return store(batch.String())
	}
	for {
		select {
		case ev, more := <-events:
			if !more {
				return flush()
			}
			batch.Write(ev)
			batch.WriteByte('\n')
		case <-tick.C:
			if err := flush(); err != nil {
				return err
			}
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

func post(ctx context.Context, target, body string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, target, strings.NewReader(body))
	if err != nil {
		return err
	}
	resp, err := backendClient.Do(req)
	if err != nil {
		return fmt.Errorf("no answer")
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		return fmt.Errorf("no answer")
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%s", b)
	}
	return nil
}

type chanSink chan<- []byte

func (s chanSink) Send(ctx context.Context, _, value []byte) error {
	select {
	case s <- value:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
