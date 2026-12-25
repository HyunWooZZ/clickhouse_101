package quest

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"clickhouse101/internal/lab"
)

// statements splits a SQL script at the semicolons that end a statement: not
// the ones in a text, a quoted name, or a comment. Statements that are only
// comments are left out.
func statements(script string) []string {
	var out []string
	start, code := 0, false // whether there is more than comments since start
	end := func(i int) {
		if code {
			out = append(out, strings.TrimSpace(script[start:i]))
		}
		start, code = i+1, false
	}
	// skip returns the index of the last byte of what begins at i and ends with
	// until, or of the script.
	skip := func(i, from int, until string) int {
		if n := strings.Index(script[i+from:], until); n >= 0 {
			return i + from + n + len(until) - 1
		}
		return len(script) - 1
	}
	for i := 0; i < len(script); i++ {
		switch c := script[i]; {
		case c == ';':
			end(i)
		case strings.HasPrefix(script[i:], "--"), strings.HasPrefix(script[i:], "# "), strings.HasPrefix(script[i:], "#!"):
			i = skip(i, 1, "\n")
		case strings.HasPrefix(script[i:], "/*"):
			i = skip(i, 2, "*/")
		case c == '\'', c == '"', c == '`':
			code = true
			for i++; i < len(script) && script[i] != c; i++ {
				if script[i] == '\\' {
					i++
				}
			}
		case c != ' ' && c != '\t' && c != '\n' && c != '\r':
			code = true
		}
	}
	end(len(script))
	return out
}

// play runs the learner's SQL file as a client would: a statement after the
// other, in one session, until one fails. Between them, quest can cause things
// that otherwise happen by bad luck: after is called when a statement has
// worked, with its number from 1, and ends the file early by returning false.
// refusal is what ClickHouse says to a statement that fails.
func (r *Runner) play(ctx context.Context, file string, after func(n int) (goOn bool, err error)) (refusal *lab.Error, err error) {
	b, err := os.ReadFile(filepath.Join(r.Root, file))
	if err != nil {
		return nil, err
	}
	settings := map[string]string{"database": Database, "session_id": "quest-" + strconv.FormatInt(time.Now().UnixNano(), 36), "session_timeout": "600"}
	for i, sql := range statements(string(b)) {
		if _, err := r.Server.Query(ctx, sql, settings); err != nil {
			if errors.As(err, &refusal) {
				return refusal, nil
			}
			return nil, err
		}
		if after == nil {
			continue
		}
		if goOn, err := after(i + 1); err != nil || !goOn {
			return nil, err
		}
	}
	return nil, nil
}
