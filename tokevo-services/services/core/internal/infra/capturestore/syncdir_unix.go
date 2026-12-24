//go:build !windows

package capturestore

import (
	"errors"
	"os"
	"syscall"
)

var (
	syncRootDir = func(s *LocalStore, dir string) error { return s.syncDir(dir) }
	syncAbsDir  = func(dir string) error {
		fd, err := syscall.Open(dir, syscall.O_RDONLY|syscall.O_DIRECTORY|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0)
		if err != nil {
			return &os.PathError{Op: "open", Path: dir, Err: err}
		}
		return syncClose(os.NewFile(uintptr(fd), dir))
	}
)

func syncClose(f *os.File) error {
	serr := f.Sync()
	if cerr := f.Close(); serr == nil {
		serr = cerr
	}
	return serr
}

func sameDevice(a, b os.FileInfo) bool {
	as, ok1 := a.Sys().(*syscall.Stat_t)
	bs, ok2 := b.Sys().(*syscall.Stat_t)
	return ok1 && ok2 && as.Dev == bs.Dev
}

func lockFile(f *os.File) error {
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return ErrStoreLocked
		}
		return err
	}
	return nil
}

const openReadFlags = os.O_RDONLY | syscall.O_NONBLOCK //nolint:unused // used by the non-Linux fallback in local_other.go
