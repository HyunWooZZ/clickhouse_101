package quest

import (
	"testing"
	"time"

	"clickhouse101/internal/lab"
)

func TestOncallCountsPages(t *testing.T) {
	alert := func(name, server, severity, state string) lab.Alert {
		return lab.Alert{Labels: map[string]string{"alertname": name, "server": server, "severity": severity}, State: state}
	}
	o := &oncall{firing: map[string]time.Time{}}
	t0 := time.Unix(1000, 0)
	at := func(s int) time.Time { return t0.Add(time.Duration(s) * time.Second) }

	o.update([]lab.Alert{alert("A", "1", "page", "pending"), alert("B", "1", "ticket", "firing")}, at(0))
	if len(o.current()) != 0 || len(o.since(t0)) != 0 {
		t.Fatal("a pending alert or a ticket paged somebody")
	}
	o.update([]lab.Alert{alert("A", "1", "page", "firing")}, at(1))
	o.update([]lab.Alert{alert("A", "1", "page", "firing"), alert("A", "2", "page", "firing")}, at(2))
	if n := len(o.since(t0)); n != 2 {
		t.Fatalf("%d pages, want one for each server", n)
	}
	if got := o.since(at(2)); len(got) != 1 || got[0].server != "2" {
		t.Fatalf("pages since second 2: %v, want only the new one", got)
	}
	o.update(nil, at(3))
	if len(o.current()) != 0 {
		t.Fatal("a page goes on after its alert is over")
	}
	o.update([]lab.Alert{alert("A", "1", "page", "firing")}, at(4))
	if got := o.since(at(3)); len(got) != 1 {
		t.Fatalf("an alert that fires again is a new page, got %v", got)
	}
	// Two alerts that differ only in other labels are one page.
	twice := alert("C", "1", "page", "firing")
	o.update([]lab.Alert{twice, twice}, at(5))
	if got := o.since(at(5)); len(got) != 1 {
		t.Fatalf("got %v, want one page", got)
	}
}

// TestSlowRestart checks who is to blame for a page during a restart: the rule,
// if it did not wait for as long as a restart may take, and else the machine.
func TestSlowRestart(t *testing.T) {
	const s = time.Second
	for _, c := range []struct {
		name                   string
		after, lasted, planned time.Duration
		want                   bool
	}{
		{"at once, normal restart", 1 * s, 4 * s, 6 * s, false},
		{"at once, slow restart", 1 * s, 12 * s, 6 * s, false},
		{"after 10 s, slow restart", 10 * s, 12 * s, 6 * s, true},
		{"later, normal restart", 9 * s, 4 * s, 6 * s, false},
		{"an event without a plan", 10 * s, 12 * s, 0, false},
	} {
		if got := deserved(c.after, c.lasted, c.planned); got != c.want {
			t.Errorf("%s: deserved is %v, want %v", c.name, got, c.want)
		}
	}
}
