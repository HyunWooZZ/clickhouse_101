package quest

import (
	"slices"
	"testing"
)

func TestStatements(t *testing.T) {
	for name, c := range map[string]struct {
		script string
		want   []string
	}{
		"one without an end":     {"SELECT 1", []string{"SELECT 1"}},
		"two":                    {"SELECT 1;\nSELECT 2;\n", []string{"SELECT 1", "SELECT 2"}},
		"only comments":          {"-- nothing; yet\n/* or; here */\n", nil},
		"comment stays":          {"-- why;\nSELECT 1; -- done;\n", []string{"-- why;\nSELECT 1"}},
		"semicolon in a text":    {`SELECT 'a;b', 'it''s;', 'c\';d'; SELECT 2`, []string{`SELECT 'a;b', 'it''s;', 'c\';d'`, "SELECT 2"}},
		"semicolon in a name":    {"SELECT `a;b`, \"c;d\"", []string{"SELECT `a;b`, \"c;d\""}},
		"comment in a query":     {"SELECT 1 -- one; or\n + 1 /* ; */ ; SELECT 2", []string{"SELECT 1 -- one; or\n + 1 /* ; */", "SELECT 2"}},
		"dashes in a text":       {"SELECT '--'; SELECT 2", []string{"SELECT '--'", "SELECT 2"}},
		"empty ones":             {";;\n;SELECT 1;;", []string{"SELECT 1"}},
		"a text that never ends": {"SELECT 'a; SELECT 2", []string{"SELECT 'a; SELECT 2"}},
	} {
		if got := statements(c.script); !slices.Equal(got, c.want) {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}
