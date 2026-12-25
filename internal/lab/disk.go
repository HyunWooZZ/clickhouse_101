package lab

import (
	"context"
	"errors"
	"io/fs"
	"path/filepath"
	"sync"
	"syscall"
	"time"
)

const (
	// smallDrift is how wrong the free space of the small disk may get before
	// it is corrected.
	smallDrift = 1 << 20
	// While the disk has at least smallRoomy bytes left, it offers smallCushion
	// more than that. Other programs can use up so much of the real disk between
	// two corrections, and then ClickHouse would find a disk full that is not.
	smallRoomy   = 5_000_000
	smallCushion = 60_000_000
	// Without room for even the smallest part (ClickHouse reserves 1 MiB for
	// it), the disk hides smallHidden bytes of the real one, too: other programs
	// may delete files, and that must not make room on a full disk.
	smallFull   = 1 << 20
	smallHidden = 2_000_000_000
)

// SmallDisk makes the server's disk "small" behave like one of a fixed size. A
// real small disk would need root. ClickHouse can leave some space of a disk
// alone, so SmallDisk keeps changing how much, while files on the disk come and
// go, and while other programs use the real one.
type SmallDisk struct {
	s    *Server
	stop context.CancelFunc
	done sync.WaitGroup

	adjusting sync.Mutex // one correction at a time

	mu       sync.Mutex
	capacity int64
	err      error
}

// LimitSmallDisk gives the running server's small disk the given size in bytes,
// until Release.
func (s *Server) LimitSmallDisk(ctx context.Context, capacity int64) (*SmallDisk, error) {
	ctx, stop := context.WithCancel(ctx)
	d := &SmallDisk{s: s, stop: stop, capacity: capacity}
	if err := d.adjust(ctx); err != nil {
		stop()
		return nil, err
	}
	d.done.Go(func() {
		for {
			select {
			case <-ctx.Done():
				return
			case <-time.After(50 * time.Millisecond):
			}
			if err := d.adjust(ctx); err != nil && ctx.Err() == nil {
				d.mu.Lock()
				d.err = err
				d.mu.Unlock()
			}
		}
	})
	return d, nil
}

// FreeSmallDisk takes a limit away that an earlier run left behind.
func (s *Server) FreeSmallDisk(ctx context.Context) error {
	s.smallKeepFree = 0
	if err := s.writeConfig(); err != nil {
		return err
	}
	_, err := s.Query(ctx, "SYSTEM RELOAD CONFIG", nil)
	return err
}

// Release stops correcting the size, and leaves the disk as it is now. It
// returns the last problem there was with the limit.
func (d *SmallDisk) Release() error {
	d.stop()
	d.done.Wait()
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.err
}

// Free returns how many bytes the disk has left, not counting the files in the
// directories besides (absolute paths), unless something else holds them, too.
func (d *SmallDisk) Free(besides ...string) (int64, error) {
	used, err := d.s.SmallDiskUsed(besides...)
	d.mu.Lock()
	defer d.mu.Unlock()
	return max(0, d.capacity-used), err
}

// Fill makes the disk so small that it stays full until at least slack bytes of
// it are deleted.
func (d *SmallDisk) Fill(ctx context.Context, slack int64) error {
	used, err := d.s.SmallDiskUsed()
	if err != nil {
		return err
	}
	d.mu.Lock()
	d.capacity = min(d.capacity, used-slack)
	d.mu.Unlock()
	return d.adjust(ctx)
}

func (d *SmallDisk) adjust(ctx context.Context) error {
	d.adjusting.Lock()
	defer d.adjusting.Unlock()
	free, err := d.Free()
	if err != nil {
		return err
	}
	switch {
	case free >= smallRoomy:
		free += smallCushion
	case free < smallFull:
		free = -smallHidden
	}
	var real syscall.Statfs_t
	if err := syscall.Statfs(d.s.smallPath(), &real); err != nil {
		return err
	}
	keep := max(0, int64(real.Bavail)*int64(real.Bsize)-free)
	if drift := keep - d.s.smallKeepFree; drift > -smallDrift && drift < smallDrift {
		return nil
	}
	d.s.smallKeepFree = keep
	if err := d.s.writeConfig(); err != nil {
		return err
	}
	_, err = d.s.Query(ctx, "SYSTEM RELOAD CONFIG", nil)
	return err
}

func (s *Server) smallPath() string { return filepath.Join(s.Dir, "small") }

// SmallDiskUsed returns how many bytes the files on the small disk take. A file
// with several names counts once: ClickHouse makes hard links to freeze a part,
// or to change one without writing all of it again. The directories besides are
// left out.
func (s *Server) SmallDiskUsed(besides ...string) (int64, error) {
	skip := map[string]bool{}
	for _, dir := range besides {
		skip[filepath.Clean(dir)] = true
	}
	seen := map[uint64]bool{}
	var used int64
	err := filepath.WalkDir(s.smallPath(), func(path string, e fs.DirEntry, err error) error {
		if err != nil {
			return ignoreGone(err)
		}
		if e.IsDir() {
			if skip[path] {
				return filepath.SkipDir
			}
			return nil
		}
		info, err := e.Info()
		if err != nil {
			return ignoreGone(err)
		}
		if st, ok := info.Sys().(*syscall.Stat_t); ok && !seen[st.Ino] {
			seen[st.Ino] = true
			used += st.Blocks * 512
		}
		return nil
	})
	return used, err
}

// ignoreGone forgives a file that ClickHouse deleted while we looked.
func ignoreGone(err error) error {
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}
