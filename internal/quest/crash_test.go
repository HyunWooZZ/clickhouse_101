package quest

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"clickhouse101/internal/lab"
)

// A loader that does not wait for the flush must lose rows in the crash, also
// on a busy machine where the crash comes late; one that waits must not.
func TestCrashLosesWhatWasOnlyBuffered(t *testing.T) {
	bin, _ := filepath.Abs("../../bin/clickhouse")
	if _, err := os.Stat(bin); err != nil {
		t.Skip("ClickHouse is not installed: make tools")
	}
	const late = 50 * time.Millisecond
	for i, tc := range []struct{ wait, survivors string }{{"0", "0"}, {"1", "4000"}} {
		t.Run("wait_for_async_insert="+tc.wait, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			s := &lab.Server{Bin: bin, Dir: t.TempDir(), HTTPPort: 28610 + i, TCPPort: 29610 + i}
			if err := s.Start(ctx); err != nil {
				t.Fatal(err)
			}
			defer s.Stop()
			if _, err := s.Query(ctx, "CREATE TABLE t (night UInt8, n UInt64) ENGINE = MergeTree ORDER BY n", nil); err != nil {
				t.Fatal(err)
			}
			p, err := newProxy(s.URL())
			if err != nil {
				t.Fatal(err)
			}
			defer p.Close()
			insert := func(night int) error {
				var rows strings.Builder
				for n := range 4000 {
					fmt.Fprintf(&rows, "(%d,%d)", night, n)
				}
				resp, err := backendClient.Post(p.URL()+"/?async_insert=1&wait_for_async_insert="+tc.wait, "",
					strings.NewReader("INSERT INTO t VALUES "+rows.String()))
				if err != nil {
					return err
				}
				return resp.Body.Close()
			}
			// A quiet second between INSERTs, as in the quest: now ClickHouse
			// would write the next one at once.
			for range 2 {
				if err := insert(1); err != nil {
					t.Fatal(err)
				}
				time.Sleep(time.Second)
			}
			kill, err := s.Killer()
			if err != nil {
				t.Fatal(err)
			}
			crashed := make(chan error, 1)
			p.AfterNextAck(func() { time.Sleep(late); crashed <- kill() })
			if err := insert(2); err != nil {
				t.Fatal(err)
			}
			if err := <-crashed; err != nil {
				t.Fatal(err)
			}
			if err := s.Start(ctx); err != nil {
				t.Fatal(err)
			}
			if got, err := s.Query(ctx, "SELECT count() FROM t WHERE night = 2", nil); err != nil || got != tc.survivors {
				t.Errorf("%s of 4000 acknowledged rows survived the crash (%v), want %s", got, err, tc.survivors)
			}
		})
	}
}
