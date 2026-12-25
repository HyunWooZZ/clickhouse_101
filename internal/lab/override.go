package lab

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
)

// Override puts a file into the server's config.d, which ClickHouse merges into
// config.xml: that is how operators change one thing without touching the rest.
// An empty text takes the file away. The server reads it when it starts, and
// most of it also at SYSTEM RELOAD CONFIG.
func (s *Server) Override(name, xml string) error {
	path := filepath.Join(s.Dir, "config.d", name)
	if xml == "" {
		if err := os.Remove(path); !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, []byte("<clickhouse>\n"+xml+"\n</clickhouse>\n"), 0o644)
}

// Destroy crashes every server and deletes the disks, so that a run can give
// them files with Override before they Start.
func (c *Cluster) Destroy() error { return c.each((*Server).Destroy) }
