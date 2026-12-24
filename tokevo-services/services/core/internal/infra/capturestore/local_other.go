//go:build !linux

package capturestore

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

const descriptorRelative = false

func (s *LocalStore) initPlatform() error { return nil }

func (s *LocalStore) claim() error {
	if err := s.ensureStaging(); err != nil {
		return err
	}
	lockPath := filepath.Join(stagingDir, lockName)
	if fi, err := s.dir.Lstat(lockPath); err == nil && !fi.Mode().IsRegular() {
		return fmt.Errorf("%w: %s is not a regular file", ErrStagingNotOwned, lockPath)
	}
	f, err := s.dir.OpenFile(lockPath, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return err
	}
	if err := lockFile(f); err != nil {
		_ = f.Close()
		return err
	}
	entries, err := fs.ReadDir(s.dir.FS(), stagingDir)
	if err == nil {
		for _, e := range entries {
			if !e.Type().IsRegular() || !isStagingName(e.Name()) {
				continue
			}
			if err = s.dir.Remove(filepath.Join(stagingDir, e.Name())); err != nil && !errors.Is(err, os.ErrNotExist) {
				break
			}
			err = nil
		}
	}
	if err != nil {
		_ = f.Close()
		return fmt.Errorf("reclaim staging: %w", err)
	}
	if err := s.probeStaging(); err != nil {
		_ = f.Close()
		return fmt.Errorf("staging directory is not writable: %w", err)
	}
	s.lock = f
	return nil
}

func (s *LocalStore) probeStaging() error {
	name, err := stagingName()
	if err != nil {
		return err
	}
	f, err := s.createStaged(name)
	if err != nil {
		return err
	}
	_, werr := f.Write([]byte{0})
	serr := f.Sync()
	cerr := f.Close()
	rerr := s.dir.Remove(filepath.Join(stagingDir, name))
	return errors.Join(werr, serr, cerr, rerr)
}

func (s *LocalStore) syncDir(dir string) error {
	f, err := s.dir.Open(dir)
	if err != nil {
		return err
	}
	return syncClose(f)
}

func (s *LocalStore) createStaged(name string) (*os.File, error) {
	return s.dir.OpenFile(filepath.Join(stagingDir, name), os.O_RDWR|os.O_CREATE|os.O_EXCL, 0o600)
}

func (s *LocalStore) removeStaged(name string) { _ = s.dir.Remove(filepath.Join(stagingDir, name)) }

func (s *LocalStore) openObject(rel string) (*os.File, error) {
	if err := s.noSymlinks(rel); err != nil {
		return nil, err
	}
	return s.dir.OpenFile(rel, openReadFlags, 0)
}

func (s *LocalStore) publish(name, rel string) error {
	name = filepath.Join(stagingDir, name)
	dir := filepath.Dir(rel)
	for attempt := 0; ; attempt++ {
		if err := s.noSymlinks(rel); err != nil {
			return err
		}
		if dir != "." {
			if err := s.dir.MkdirAll(dir, 0o700); err != nil {
				return err
			}
		}
		err := s.dir.Rename(name, rel)
		if err == nil {
			return nil
		}
		if !errors.Is(err, os.ErrNotExist) || attempt >= 2 {
			return err
		}
	}
}

func (s *LocalStore) removeObject(rel string) error {
	if err := s.noSymlinks(rel); err != nil {
		return err
	}
	return s.dir.Remove(rel)
}

func (s *LocalStore) noSymlinks(rel string) error {
	cur := ""
	for _, seg := range strings.Split(rel, string(filepath.Separator)) {
		cur = filepath.Join(cur, seg)
		fi, err := s.dir.Lstat(cur)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		if fi.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("%w: %s", ErrSymlinkPath, filepath.ToSlash(cur))
		}
	}
	return nil
}
