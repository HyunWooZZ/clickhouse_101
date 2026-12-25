package quest

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"clickhouse101/internal/lab"
)

func TestCompareAudit(t *testing.T) {
	const truth = "support_app\t203.0.113.50\t2026-12-28 09:00:03\t7\nnightly_export\t198.51.100.7\t2026-12-28 09:00:04\t1"
	want, bad := parseAudit("support_app\t203.0.113.50\t2026-12-28 09:00:03\t7\t2026-12-28 09:00:09\nnightly_export\t198.51.100.7\t2026-12-28 09:00:04\t1\t2026-12-28 09:00:04", 5)
	if bad != "" || len(want) != 2 {
		t.Fatalf("%v, %q", want, bad)
	}
	for name, c := range map[string]struct {
		got   string
		wrong int
		says  string
	}{
		"right, in another order": {"nightly_export\t198.51.100.7\t2026-12-28 09:00:04\t1\nsupport_app\t203.0.113.50\t2026-12-28 09:00:02.123456\t7", 0, "✅ support_app"},
		"the end of a slow one":   {strings.Replace(truth, "09:00:03", "09:00:09", 1), 0, "✅ support_app"},
		"counts start and end":    {strings.ReplaceAll(truth, "\t7", "\t14"), 1, "14 times"},
		"an innocent colleague":   {truth + "\nlena\t192.0.2.10\t2026-12-28 09:00:00\t1", 1, "lena"},
		"first login, not read":   {strings.Replace(truth, "09:00:03", "09:00:00", 1), 1, "another time"},
		"one is missing":          {strings.Split(truth, "\n")[0], 1, "missing: 1"},
		"listed twice":            {truth + "\n" + strings.Split(truth, "\n")[0], 1, "listed twice"},
		"empty":                   {"", 2, "missing: 2"},
	} {
		rows, bad := parseAudit(c.got, 4)
		if bad != "" {
			t.Errorf("%s: %s", name, bad)
		}
		wrong, notes := compareAudit(rows, want)
		if text := strings.Join(notes, "\n"); wrong != c.wrong || !strings.Contains(text, c.says) {
			t.Errorf("%s: %d wrong rows, want %d and %q:\n%s", name, wrong, c.wrong, c.says, text)
		}
	}
	for _, line := range []string{"support_app\t7", "a\tb\tyesterday\t7", "a\tb\t2026-12-28 09:00:03\tmany", "a\tb\tc\td\te"} {
		if _, bad := parseAudit(line, 4); bad == "" {
			t.Errorf("%q passes for a row of the audit", line)
		}
	}
}

func TestSupportLogin(t *testing.T) {
	l := supportLogin{path: filepath.Join(t.TempDir(), "support_app.env")}
	if _, _, ok := l.read(); ok {
		t.Error("a file that is not there gives a login")
	}
	want := visitor{user: "support_app", password: "a=b"}
	if err := l.write(want); err != nil {
		t.Fatal(err)
	}
	if got, changed, ok := l.read(); !ok || got != want || time.Since(changed) > time.Minute {
		t.Errorf("read %+v, %v", got, ok)
	}
	for text, ok := range map[string]bool{
		"":                                       false, // emptied, and about to be written
		"SUPPORT_USER=support_app\nSUPPORT_PASS": false,
		"SUPPORT_USER=support_app\nSUPPORT_PASSWORD=half":      false,
		"# new\nSUPPORT_PASSWORD='x'\nSUPPORT_USER=\"next\"\n": true,
	} {
		if err := os.WriteFile(l.path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		if got, _, whole := l.read(); whole != ok || (ok && got != visitor{user: "next", password: "x"}) {
			t.Errorf("%q: %+v, %v", text, got, whole)
		}
	}
}

func TestRefusalOf(t *testing.T) {
	const answer = "Code: 497. DB::Exception: loader: Not enough privileges. To execute this query, it's necessary to have the grant SELECT(amount) ON game.events: while pushing to view game.revenue_mv. (ACCESS_DENIED) (version 26.8.74.6 (official build))"
	if got, want := refusalOf(answer), "loader: Not enough privileges. Missing: SELECT(amount) ON game.events: while pushing to view game.revenue_mv. (ACCESS_DENIED)"; got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

func TestExcused(t *testing.T) {
	old, new := visitor{user: "support_app", password: "old"}, visitor{user: "support_app", password: "new"}
	changed := time.Now()
	for _, c := range []struct {
		name string
		told visitor
		at   time.Duration
		want bool
	}{
		{"the password ended before anybody was told", old, time.Minute, false},
		{"too early", new, supportPromise - time.Millisecond, false},
		{"a request that hung on a slow machine", new, supportPromise, true},
	} {
		if got := excused(old, c.told, changed, changed.Add(c.at)); got != c.want {
			t.Errorf("%s: %v", c.name, got)
		}
	}
}

func TestCountTries(t *testing.T) {
	const answer, refusal = "an answer\n", "Code: 497. DB::Exception: mira: Not enough privileges.\n(query: SELECT 'an answer' FROM (SELECT 1) LIMIT 1;)\n"
	for _, c := range []struct {
		out  string
		n    int
		open bool
	}{
		{"", 0, false},
		{answer + answer, 2, true},
		{answer + refusal, 2, false},
		{answer + refusal + "(query: SELECT sleep(1) FORMAT Null;)\n", 2, false},
		{refusal + answer, 2, true}, // the right came back
	} {
		if n, open := countTries(c.out); n != c.n || open != c.open {
			t.Errorf("%q: %d, %v", c.out, n, open)
		}
	}
}

// TestOpenSessionEnds plays an account that is dropped: the client is refused
// again and again, and is gone before anybody looks.
func TestOpenSessionEnds(t *testing.T) {
	client := filepath.Join(t.TempDir(), "clickhouse")
	script := "#!/bin/sh\necho 'an answer'\nfor i in 1 2 3; do echo \"(query: SELECT 'an answer' FROM (SELECT 1) LIMIT 1;)\" >&2; done\nexit 1\n"
	if err := os.WriteFile(client, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	r := &Runner{Server: &lab.Server{Bin: client}}
	s, err := r.openSession("mira", "x", "SELECT 1")
	if err != nil {
		t.Fatal(err)
	}
	defer s.close()
	select {
	case <-s.ended:
	case <-time.After(20 * time.Second):
		t.Fatal("the client never ends")
	}
	if n := s.tries(); n != 4 || !s.triedSince(n) || s.open() {
		t.Errorf("tries %d, tried since %v, open %v", n, s.triedSince(n), s.open())
	}
}

// TestInsertCaughtByDrop plays a loader whose first INSERT is on its way while
// the definer is dropped: its events are stored, and their revenue is not.
func TestInsertCaughtByDrop(t *testing.T) {
	const caught = "Code: 192. DB::Exception: mira: User has been dropped: while pushing to view game.revenue_mv (e80). (UNKNOWN_USER) (version 26.8.74.6 (official build))"
	refusals := []string{caught}
	var events, revenue int
	seen := map[string]bool{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		sql := string(b)
		switch {
		case strings.HasPrefix(sql, "INSERT"):
			if id := strings.Split(sql, "'")[1]; seen[id] {
				t.Errorf("%s is sent twice", id)
			} else {
				seen[id] = true
			}
			events += loaderAmount
			if len(refusals) > 0 {
				w.WriteHeader(http.StatusForbidden)
				io.WriteString(w, refusals[0])
				refusals = refusals[1:]
				return
			}
			revenue += loaderAmount
		case strings.HasPrefix(sql, "SELECT count()"):
			io.WriteString(w, "1\n")
		case strings.Contains(sql, "game.events"):
			fmt.Fprintf(w, "DE\t%d\n", 1000+events)
		default:
			fmt.Fprintf(w, "DE\t%d\n", 1000+revenue)
		}
	}))
	defer server.Close()
	_, port, _ := strings.Cut(strings.TrimPrefix(server.URL, "http://"), ":")
	n, _ := strconv.Atoi(port)
	w := &world{r: &Runner{Server: &lab.Server{HTTPPort: n}, Out: io.Discard}, base: map[string]int{"DE": 1000}}
	for range 3 {
		if err := w.insert(t.Context(), 0); err != nil {
			t.Fatal(err)
		}
	}
	if wrong, err := w.wrongTotals(t.Context()); wrong != 0 || err != nil || w.caught != 1 || w.halfway != 1 || w.accepted != 2 {
		t.Errorf("%v wrong totals, %v, caught %d, halfway %d, accepted %d", wrong, err, w.caught, w.halfway, w.accepted)
	}
	for text, want := range map[string]bool{
		caught: true,
		"Code: 492. DB::Exception: ID(ea47) not found in `user directories`: while pushing to view game.revenue_mv. (ACCESS_ENTITY_NOT_FOUND)": true,
		"Code: 497. DB::Exception: mira: Not enough privileges. (ACCESS_DENIED)":                                                               false,
		"Code: 516. DB::Exception: loader: Authentication failed. (AUTHENTICATION_FAILED)":                                                     false,
	} {
		if got := caughtByDrop(&lab.Error{Text: text}); got != want {
			t.Errorf("%s: %v", text, got)
		}
	}
	// It cannot go on: then it is not bad luck.
	refusals = []string{caught, caught, caught}
	var err error
	for range 3 {
		if err = w.insert(t.Context(), 0); err != nil {
			break
		}
	}
	if err == nil {
		t.Error("every refusal is forgiven")
	}
}

func TestQuoteName(t *testing.T) {
	if got, want := quoteName("a`b\\"), "`a\\`b\\\\`"; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}
