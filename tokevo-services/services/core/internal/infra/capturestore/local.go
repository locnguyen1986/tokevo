package capturestore

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"tokevo/core/internal/domain/content/capture"
)

var ErrPresignUnsupported = capture.ErrPresignUnsupported

const maxComponentBytes = 255

const LocalBucket = "local"

var ErrInvalidKey = errors.New("capture: invalid object key")

var ErrStoreLocked = errors.New("capture local storage is in use by another process")

const (
	stagingDir   = ".staging"
	lockName     = ".lock"
	markerName   = ".tokevo-capture-staging"
	markerBody   = "tokevo capture staging directory: owned by core's local capture store; do not write here\n"
	stagingNameN = 24
)

var ErrStagingNotOwned = errors.New("capture local storage: .staging exists but is not this store's staging directory (no marker); move it aside")

type LocalStore struct {
	root      string
	dir       *os.Root
	lock      *os.File
	prefix    string
	rootFD    *os.File
	stagingFD *os.File
	pruneMu   sync.RWMutex
}

var ErrLocalStoreUnsupported = errors.New("capture local storage (CAPTURE_LOCAL_STORAGE_PATH) is supported on Linux only, as in the Lite image; use an S3-compatible bucket (ARCHIVE_S3_*) on this platform")

var allowPathBasedStore = false

func NewLocal(root, prefix string) (*LocalStore, error) {
	if strings.TrimSpace(root) == "" {
		return nil, errors.New("capture local storage path is required")
	}
	if !descriptorRelative && !allowPathBasedStore {
		return nil, ErrLocalStoreUnsupported
	}
	if p := strings.Trim(prefix, "/"); p != "" {
		if _, err := (&LocalStore{}).path(p + "/org=0/probe.json.gz"); err != nil {
			return nil, fmt.Errorf("capture local storage key prefix %q: %w", prefix, err)
		}
	}
	abs, err := filepath.Abs(root)
	if err != nil {
		return nil, fmt.Errorf("capture local storage path: %w", err)
	}
	if err := os.MkdirAll(abs, 0o700); err != nil {
		return nil, fmt.Errorf("capture local storage path: %w", err)
	}
	phys, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return nil, fmt.Errorf("capture local storage path: resolve %s: %w", abs, err)
	}
	for _, d := range durableChain(phys) {
		if err := syncAbsDir(d); err != nil {
			return nil, fmt.Errorf("capture local storage path: sync %s: %w", d, err)
		}
	}
	dir, err := os.OpenRoot(phys)
	if err != nil {
		return nil, fmt.Errorf("capture local storage path: %w", err)
	}
	s := &LocalStore{root: phys, dir: dir, prefix: strings.Trim(prefix, "/")}
	if err := s.initPlatform(); err != nil {
		_ = dir.Close()
		return nil, fmt.Errorf("capture local storage path: %w", err)
	}
	if err := s.claim(); err != nil {
		_ = s.Close()
		return nil, fmt.Errorf("capture local storage path: %w", err)
	}
	return s, nil
}

func (s *LocalStore) ensureStaging() error {
	fi, err := s.dir.Lstat(stagingDir)
	if err == nil {
		if !fi.IsDir() {
			return fmt.Errorf("%w: it is a %s", ErrStagingNotOwned, fi.Mode().Type())
		}
		mfi, err := s.dir.Lstat(filepath.Join(stagingDir, markerName))
		if err != nil || !mfi.Mode().IsRegular() {
			return ErrStagingNotOwned
		}
		return nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return err
	}
	build := stagingDir + "-init-" + hex.EncodeToString(b[:])
	if err := s.dir.Mkdir(build, 0o700); err != nil {
		return err
	}
	m, err := s.dir.OpenFile(filepath.Join(build, markerName), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	_, err = m.WriteString(markerBody)
	if err == nil {
		err = m.Sync()
	}
	if cerr := m.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = syncRootDir(s, build)
	}
	if err == nil {
		err = s.dir.Rename(build, stagingDir)
	}
	if err != nil {
		_ = s.dir.RemoveAll(build)
		if fi, lerr := s.dir.Lstat(stagingDir); lerr == nil && fi.IsDir() {
			if _, merr := s.dir.Lstat(filepath.Join(stagingDir, markerName)); merr == nil {
				return nil
			}
		}
		return fmt.Errorf("create staging: %w", err)
	}
	return syncRootDir(s, ".")
}

func isStagingName(name string) bool {
	if len(name) != stagingNameN {
		return false
	}
	for _, c := range name {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

func durableChain(abs string) []string {
	fi, err := os.Stat(abs)
	if err != nil {
		return []string{abs}
	}
	chain := []string{abs}
	for d := abs; ; {
		parent := filepath.Dir(d)
		if parent == d {
			return chain
		}
		pfi, err := os.Stat(parent)
		if err != nil || !sameDevice(fi, pfi) {
			return chain
		}
		chain = append(chain, parent)
		d = parent
	}
}

func (s *LocalStore) Close() error {
	if s.lock != nil {
		_ = s.lock.Close()
		s.lock = nil
	}
	for _, f := range []**os.File{&s.stagingFD, &s.rootFD} {
		if *f != nil {
			_ = (*f).Close()
			*f = nil
		}
	}
	return s.dir.Close()
}

func (s *LocalStore) Bucket() string { return LocalBucket }
func (s *LocalStore) Prefix() string { return s.prefix }
func (s *LocalStore) Root() string   { return s.root }

func (s *LocalStore) path(key string) (string, error) {
	if key == "" || strings.ContainsAny(key, "\\\x00") || path.IsAbs(key) {
		return "", fmt.Errorf("%w: %q", ErrInvalidKey, key)
	}
	for _, seg := range strings.Split(key, "/") {
		if seg == ".." {
			return "", fmt.Errorf("%w: %q", ErrInvalidKey, key)
		}
		if len(seg) > maxComponentBytes {
			return "", fmt.Errorf("%w: a path component of %q is %d bytes (limit %d)", ErrInvalidKey, key, len(seg), maxComponentBytes)
		}
	}
	clean := path.Clean(key)
	if clean != key {
		return "", fmt.Errorf("%w: %q is not canonical", ErrInvalidKey, key)
	}
	if clean == "." || clean == "/" || clean == stagingDir || strings.HasPrefix(clean, stagingDir+"/") {
		return "", fmt.Errorf("%w: %q", ErrInvalidKey, key)
	}
	rel := filepath.FromSlash(clean)
	if filepath.IsAbs(rel) || filepath.VolumeName(rel) != "" || !filepath.IsLocal(rel) {
		return "", fmt.Errorf("%w: %q", ErrInvalidKey, key)
	}
	return rel, nil
}

var ErrSymlinkPath = errors.New("capture local store: object path contains a symlink")

func stagingName() (string, error) {
	var b [stagingNameN / 2]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}

func (s *LocalStore) Put(ctx context.Context, key string, body []byte, _, _ string) error {
	rel, err := s.path(key)
	if err != nil {
		return err
	}
	if int64(len(body)) > maxObjectBytes {
		return fmt.Errorf("%w: %d bytes (limit %d)", ErrObjectTooLarge, len(body), maxObjectBytes)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	name, err := stagingName()
	if err != nil {
		return err
	}
	tmp, err := s.createStaged(name)
	if err != nil {
		return err
	}
	published := false
	defer func() {
		if !published {
			_ = tmp.Close()
			s.removeStaged(name)
		}
	}()
	if _, err := tmp.Write(body); err != nil {
		return err
	}
	if err := tmp.Sync(); err != nil {
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	s.pruneMu.RLock()
	err = s.publish(name, rel)
	s.pruneMu.RUnlock()
	if err != nil {
		return err
	}
	published = true
	return s.syncDirs(filepath.Dir(rel))
}

func (s *LocalStore) syncDirs(dir string) error {
	for {
		if err := syncRootDir(s, dir); err != nil {
			return fmt.Errorf("capture local store: sync %s: %w", dir, err)
		}
		if dir == "." {
			return nil
		}
		dir = filepath.Dir(dir)
	}
}

func (s *LocalStore) Open(ctx context.Context, key string) (io.ReadCloser, int64, error) {
	rel, err := s.path(key)
	if err != nil {
		return nil, 0, err
	}
	if err := ctx.Err(); err != nil {
		return nil, 0, err
	}
	f, err := s.openObject(rel)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, 0, fmt.Errorf("%w: %s", capture.ErrNotFound, key)
		}
		return nil, 0, err
	}
	fi, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return nil, 0, err
	}
	if !fi.Mode().IsRegular() {
		_ = f.Close()
		return nil, 0, fmt.Errorf("%w: %s", capture.ErrNotFound, key)
	}
	return f, fi.Size(), nil
}

func (s *LocalStore) Get(ctx context.Context, key string) ([]byte, error) {
	f, size, err := s.Open(ctx, key)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return readCapped(f, size, key)
}

func (s *LocalStore) Delete(ctx context.Context, key string) error {
	rel, err := s.path(key)
	if err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	removeErr := s.removeObject(rel)
	if removeErr != nil && !errors.Is(removeErr, os.ErrNotExist) {
		return removeErr
	}
	if removeErr == nil {
		s.pruneMu.Lock()
		for dir := filepath.Dir(rel); dir != "." && filepath.IsLocal(dir); dir = filepath.Dir(dir) {
			if !s.removeEmptyDir(dir) {
				break
			}
		}
		s.pruneMu.Unlock()
	}
	return s.syncChain(filepath.Dir(rel))
}

func (s *LocalStore) syncChain(dir string) error {
	for {
		if err := syncRootDir(s, dir); err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("capture local store: sync %s: %w", dir, err)
		}
		if dir == "." {
			return nil
		}
		dir = filepath.Dir(dir)
	}
}

func (s *LocalStore) Presign(context.Context, string, time.Duration) (string, error) {
	return "", ErrPresignUnsupported
}

var (
	_ capture.ObjectStore  = (*LocalStore)(nil)
	_ capture.ObjectOpener = (*LocalStore)(nil)
)
