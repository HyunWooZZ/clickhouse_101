package lab

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A mistake in the rules has to come back in Prometheus's own words, not as a
// lab that does not start.
func TestPrometheusRejectsRules(t *testing.T) {
	bin, _ := filepath.Abs("../../bin/prometheus")
	if _, err := os.Stat(bin); err != nil {
		t.Skip("bin/prometheus is not installed (make tools)")
	}
	for name, c := range map[string]struct{ rules, says string }{
		"query": {"groups:\n- name: g\n  rules:\n  - {alert: A, expr: 'up === 0'}\n", "parse"},
		"yaml":  {"groups:\n- name: g\n  rules:\n  - alert: A\n   expr: up\n", "yaml"},
		"field": {"groups:\n- name: g\n  rules:\n  - {alert: A, expr: up, wait: 5s}\n", "wait"},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			rules := filepath.Join(dir, "alerts.yml")
			if err := os.WriteFile(rules, []byte(c.rules), 0o644); err != nil {
				t.Fatal(err)
			}
			p := &Prometheus{bin: bin, dir: filepath.Join(dir, "prometheus"), port: 18457, base: 18450}
			defer p.Stop()
			err := p.Start(context.Background(), rules)
			var wrong *RulesError
			if !errors.As(err, &wrong) {
				t.Fatalf("got %v, want a RulesError", err)
			}
			if !strings.Contains(wrong.Text, c.says) {
				t.Errorf("%q does not mention %q", wrong.Text, c.says)
			}
			t.Log(wrong.Text)
		})
	}
}
