//go:build !windows && !linux

package capturestore

import (
	"path/filepath"

	"golang.org/x/sys/unix"
)

const pruneSupported = true

func (s *LocalStore) removeEmptyDir(dir string) bool {
	parent, err := s.dir.Open(filepath.Dir(dir))
	if err != nil {
		return false
	}
	defer parent.Close()
	return unix.Unlinkat(int(parent.Fd()), filepath.Base(dir), unix.AT_REMOVEDIR) == nil
}
