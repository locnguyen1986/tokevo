package capturestore

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"tokevo/core/internal/domain/content/capture"
)

func newLocal(t *testing.T) *LocalStore {
	t.Helper()
	s, err := NewLocal(t.TempDir(), "/captures/")
	require.NoError(t, err)
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func TestLocalStoreRoundTripNestedKeys(t *testing.T) {
	ctx := context.Background()
	s := newLocal(t)
	require.Equal(t, "local", s.Bucket())
	require.Equal(t, "captures", s.Prefix())

	key := capture.ObjectKey(s.Prefix(), 7, time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC), "exec_1")
	require.NoError(t, s.Put(ctx, key, []byte("one"), "application/json", "gzip"))
	got, err := s.Get(ctx, key)
	require.NoError(t, err)
	require.Equal(t, []byte("one"), got)

	require.NoError(t, s.Put(ctx, key, []byte("two"), "", ""))
	got, err = s.Get(ctx, key)
	require.NoError(t, err)
	require.Equal(t, []byte("two"), got)
	entries, err := os.ReadDir(filepath.Dir(filepath.Join(s.Root(), filepath.FromSlash(key))))
	require.NoError(t, err)
	require.Len(t, entries, 1)

	block := capture.BlockKey(s.Prefix(), 7, "ab"+"cdef0123")
	require.NoError(t, s.Put(ctx, block, []byte("blk"), "application/gzip", ""))
	got, err = s.Get(ctx, block)
	require.NoError(t, err)
	require.Equal(t, []byte("blk"), got)
}

func TestLocalStoreMissingAndDelete(t *testing.T) {
	ctx := context.Background()
	s := newLocal(t)

	_, err := s.Get(ctx, "captures/org=1/missing.json.gz")
	require.ErrorIs(t, err, capture.ErrNotFound)
	require.NoError(t, s.Delete(ctx, "captures/org=1/missing.json.gz"))

	key := "captures/org=1/dt=2026-01-02/hour=03/x.json.gz"
	require.NoError(t, s.Put(ctx, key, []byte("x"), "", ""))
	require.NoError(t, s.Delete(ctx, key))
	_, err = s.Get(ctx, key)
	require.ErrorIs(t, err, capture.ErrNotFound)
	_, err = os.Stat(filepath.Join(s.Root(), "captures"))
	require.Equal(t, pruneSupported, os.IsNotExist(err))
	_, err = os.Stat(s.Root())
	require.NoError(t, err)
	require.NoError(t, s.Put(ctx, key, []byte("y"), "", ""))
}

func TestLocalStoreRefusesTraversal(t *testing.T) {
	ctx := context.Background()
	s := newLocal(t)
	for _, key := range []string{"", "../x", "/abs", "a/../../x", "a/../b", `a\b`, `..\x`, "a\x00b", "."} {
		require.ErrorIs(t, s.Put(ctx, key, []byte("x"), "", ""), ErrInvalidKey, key)
		_, err := s.Get(ctx, key)
		require.ErrorIs(t, err, ErrInvalidKey, key)
		require.ErrorIs(t, s.Delete(ctx, key), ErrInvalidKey, key)
	}
	entries, err := os.ReadDir(filepath.Dir(s.Root()))
	require.NoError(t, err)
	require.Len(t, entries, 1)
}

func TestLocalStorePresignUnsupported(t *testing.T) {
	url, err := newLocal(t).Presign(context.Background(), "captures/x", time.Minute)
	require.Empty(t, url)
	require.ErrorIs(t, err, ErrPresignUnsupported)
}

func TestNewLocalRequiresPath(t *testing.T) {
	_, err := NewLocal("  ", "captures")
	require.Error(t, err)
}

func TestFactoryPlatformLocal(t *testing.T) {
	s := newLocal(t)
	require.Same(t, s, NewFactory(s, false).Platform())
	require.Nil(t, NewFactory((*LocalStore)(nil), false).Platform())
	require.Nil(t, NewFactory((*Store)(nil), false).Platform())
	require.Nil(t, NewFactory(nil, false).Platform())
}

func TestLocalStoreSizeCapIsExplicit(t *testing.T) {
	ctx := context.Background()
	s := newLocal(t)
	key := "captures/org=1/exports/cex_a/data/part-00000.jsonl.gz"
	require.NoError(t, s.Put(ctx, key, []byte("0123456789"), "", ""))

	prev := maxObjectBytes
	maxObjectBytes = 4
	t.Cleanup(func() { maxObjectBytes = prev })

	got, err := s.Get(ctx, key)
	require.ErrorIs(t, err, ErrObjectTooLarge)
	require.Nil(t, got)
	require.ErrorIs(t, s.Put(ctx, key, []byte("toolarge"), "", ""), ErrObjectTooLarge)
	r, size, err := s.Open(ctx, key)
	require.NoError(t, err)
	defer r.Close()
	require.EqualValues(t, 10, size)
	b, err := io.ReadAll(r)
	require.NoError(t, err)
	require.Equal(t, "0123456789", string(b))

	_, _, err = s.Open(ctx, "captures/org=1/missing")
	require.ErrorIs(t, err, capture.ErrNotFound)
}

func TestLocalStoreSymlinkCannotEscapeRoot(t *testing.T) {
	ctx := context.Background()
	base := t.TempDir()
	outside := filepath.Join(base, "outside")
	require.NoError(t, os.MkdirAll(outside, 0o700))
	victim := filepath.Join(outside, "x.json.gz")
	require.NoError(t, os.WriteFile(victim, []byte("secret"), 0o600))

	s, err := NewLocal(filepath.Join(base, "root"), "captures")
	require.NoError(t, err)
	t.Cleanup(func() { _ = s.Close() })
	require.NoError(t, os.MkdirAll(filepath.Join(s.Root(), "captures"), 0o700))
	if err := os.Symlink(outside, filepath.Join(s.Root(), "captures", "org=1")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}

	key := "captures/org=1/x.json.gz"
	_, err = s.Get(ctx, key)
	require.Error(t, err)
	_, _, err = s.Open(ctx, key)
	require.Error(t, err)
	require.Error(t, s.Put(ctx, "captures/org=1/new.json.gz", []byte("w"), "", ""))
	_ = s.Delete(ctx, key)

	b, err := os.ReadFile(victim)
	require.NoError(t, err)
	require.Equal(t, "secret", string(b))
	entries, err := os.ReadDir(outside)
	require.NoError(t, err)
	require.Len(t, entries, 1)
	_, err = os.Stat(outside)
	require.NoError(t, err)
}

func recordSyncs(t *testing.T) (rootDirs, absDirs *[]string) {
	t.Helper()
	prevRoot, prevAbs := syncRootDir, syncAbsDir
	t.Cleanup(func() { syncRootDir, syncAbsDir = prevRoot, prevAbs })
	rootDirs, absDirs = &[]string{}, &[]string{}
	syncRootDir = func(_ *LocalStore, dir string) error {
		*rootDirs = append(*rootDirs, filepath.ToSlash(dir))
		return nil
	}
	syncAbsDir = func(dir string) error {
		*absDirs = append(*absDirs, dir)
		return nil
	}
	return rootDirs, absDirs
}

func TestLocalStorePutSyncsWholeDirectoryChain(t *testing.T) {
	ctx := context.Background()
	s := newLocal(t)
	rootDirs, _ := recordSyncs(t)
	key := "captures/org=1/dt=2026-01-02/hour=03/x.json.gz"
	want := []string{"captures/org=1/dt=2026-01-02/hour=03", "captures/org=1/dt=2026-01-02", "captures/org=1", "captures", "."}

	require.NoError(t, s.Put(ctx, key, []byte("x"), "", ""))
	require.Equal(t, want, *rootDirs)

	*rootDirs = nil
	require.NoError(t, s.Put(ctx, "captures/org=1/dt=2026-01-02/hour=03/y.json.gz", []byte("y"), "", ""))
	require.Equal(t, want, *rootDirs)

	syncRootDir = func(*LocalStore, string) error { return errors.New("disk gone") }
	require.ErrorContains(t, s.Put(ctx, key, []byte("z"), "", ""), "disk gone")
}

func TestNewLocalSyncsRootChainOnEveryStart(t *testing.T) {
	_, absDirs := recordSyncs(t)
	base, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	root := filepath.Join(base, "a", "b")
	wantPrefix := []string{root, filepath.Join(base, "a"), base}

	syncAbsDir = func(dir string) error {
		*absDirs = append(*absDirs, dir)
		if dir == filepath.Join(base, "a") {
			return errors.New("disk gone")
		}
		return nil
	}
	_, err = NewLocal(root, "captures")
	require.ErrorContains(t, err, "disk gone")

	*absDirs = nil
	syncAbsDir = func(dir string) error {
		*absDirs = append(*absDirs, dir)
		return nil
	}
	s, err := NewLocal(root, "captures")
	require.NoError(t, err)
	t.Cleanup(func() { _ = s.Close() })
	require.GreaterOrEqual(t, len(*absDirs), len(wantPrefix))
	require.Equal(t, wantPrefix, (*absDirs)[:len(wantPrefix)])
}

func TestLocalStoreDeleteSyncsSurvivingParent(t *testing.T) {
	ctx := context.Background()
	s := newLocal(t)
	keep := "captures/org=1/dt=2026-01-02/hour=03/keep.json.gz"
	gone := "captures/org=1/dt=2026-01-02/hour=03/gone.json.gz"
	other := "captures/org=1/dt=2026-01-03/hour=00/x.json.gz"
	for _, k := range []string{keep, gone, other} {
		require.NoError(t, s.Put(ctx, k, []byte("x"), "", ""))
	}
	rootDirs, _ := recordSyncs(t)

	require.NoError(t, s.Delete(ctx, gone))
	require.Equal(t, []string{"captures/org=1/dt=2026-01-02/hour=03", "captures/org=1/dt=2026-01-02", "captures/org=1", "captures", "."}, *rootDirs)

	*rootDirs = nil
	syncRootDir = func(ls *LocalStore, dir string) error {
		r := ls.dir
		*rootDirs = append(*rootDirs, filepath.ToSlash(dir))
		_, err := r.Stat(dir)
		return err
	}
	require.NoError(t, s.Delete(ctx, other))
	require.Equal(t, []string{"captures/org=1/dt=2026-01-03/hour=00", "captures/org=1/dt=2026-01-03", "captures/org=1", "captures", "."}, *rootDirs)
	_, err := os.Stat(filepath.Join(s.Root(), "captures", "org=1", "dt=2026-01-03"))
	require.Equal(t, pruneSupported, os.IsNotExist(err))

	*rootDirs = nil
	require.NoError(t, s.Delete(ctx, other))
	require.Equal(t, []string{"captures/org=1/dt=2026-01-03/hour=00", "captures/org=1/dt=2026-01-03", "captures/org=1", "captures", "."}, *rootDirs)

	syncRootDir = func(*LocalStore, string) error { return errors.New("disk gone") }
	require.ErrorContains(t, s.Delete(ctx, keep), "disk gone")
}

func TestLocalStoreDeleteRetryAfterRecreatedPath(t *testing.T) {
	ctx := context.Background()
	s := newLocal(t)
	key := "captures/org=1/dt=2026-01-03/hour=00/x.json.gz"
	require.NoError(t, s.Put(ctx, key, []byte("x"), "", ""))
	rootDirs, _ := recordSyncs(t)

	syncRootDir = func(*LocalStore, string) error { return errors.New("disk gone") }
	require.ErrorContains(t, s.Delete(ctx, key), "disk gone")

	syncRootDir = func(*LocalStore, string) error { return nil }
	require.NoError(t, s.Put(ctx, "captures/org=1/dt=2026-01-03/hour=00/y.json.gz", []byte("y"), "", ""))

	*rootDirs = nil
	syncRootDir = func(_ *LocalStore, dir string) error {
		*rootDirs = append(*rootDirs, filepath.ToSlash(dir))
		return nil
	}
	require.NoError(t, s.Delete(ctx, key))
	require.Equal(t, []string{"captures/org=1/dt=2026-01-03/hour=00", "captures/org=1/dt=2026-01-03", "captures/org=1", "captures", "."}, *rootDirs)
}

func TestLocalStoreStagingIsReclaimedAndOwned(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	s, err := NewLocal(dir, "captures")
	require.NoError(t, err)
	key := "captures/org=1/exports/cex_a/data/part-00000.jsonl.gz"
	require.NoError(t, s.Put(ctx, key, []byte("part"), "", ""))
	entries, err := os.ReadDir(filepath.Join(s.Root(), stagingDir))
	require.NoError(t, err)
	wantEntries := 2
	if descriptorRelative {
		wantEntries = 1
	}
	require.Len(t, entries, wantEntries)
	require.NoError(t, s.Close())

	leftover := filepath.Join(dir, stagingDir, "0123456789abcdef01234567")
	require.NoError(t, os.WriteFile(leftover, []byte("orphan"), 0o600))
	unrelated := filepath.Join(dir, "captures", "org=1", ".tmp-x")
	require.NoError(t, os.WriteFile(unrelated, []byte("theirs"), 0o600))

	s, err = NewLocal(dir, "captures")
	require.NoError(t, err)
	t.Cleanup(func() { _ = s.Close() })
	_, err = os.Stat(leftover)
	require.True(t, os.IsNotExist(err), "staging leftover must be reclaimed")
	b, err := os.ReadFile(unrelated)
	require.NoError(t, err)
	require.Equal(t, "theirs", string(b))
	got, err := s.Get(ctx, key)
	require.NoError(t, err)
	require.Equal(t, []byte("part"), got)

	for _, k := range []string{".staging", ".staging/x", ".staging/.lock", "./.staging/x"} {
		require.ErrorIs(t, s.Put(ctx, k, []byte("x"), "", ""), ErrInvalidKey, k)
		require.ErrorIs(t, s.Delete(ctx, k), ErrInvalidKey, k)
	}
	require.NoError(t, s.Put(ctx, "captures/.staging-not/x", []byte("x"), "", ""))
}

func TestNewLocalResolvesSymlinkedRoot(t *testing.T) {
	_, absDirs := recordSyncs(t)
	base := t.TempDir()
	real := filepath.Join(base, "volume", "data")
	require.NoError(t, os.MkdirAll(real, 0o700))
	link := filepath.Join(base, "link")
	if err := os.Symlink(filepath.Join(base, "volume"), link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	physBase, err := filepath.EvalSymlinks(base)
	require.NoError(t, err)

	s, err := NewLocal(filepath.Join(link, "data", "captures"), "captures")
	require.NoError(t, err)
	t.Cleanup(func() { _ = s.Close() })
	physRoot := filepath.Join(physBase, "volume", "data", "captures")
	require.Equal(t, physRoot, s.Root())
	want := []string{physRoot, filepath.Join(physBase, "volume", "data"), filepath.Join(physBase, "volume"), physBase}
	require.GreaterOrEqual(t, len(*absDirs), len(want))
	require.Equal(t, want, (*absDirs)[:len(want)])
	require.NotContains(t, *absDirs, link)
}

func TestNewLocalOwnershipLock(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the ownership lock is a no-op on Windows")
	}
	dir := t.TempDir()
	s, err := NewLocal(dir, "captures")
	require.NoError(t, err)
	_, err = NewLocal(dir, "captures")
	require.ErrorIs(t, err, ErrStoreLocked)
	require.NoError(t, s.Close())
	s, err = NewLocal(dir, "captures")
	require.NoError(t, err)
	require.NoError(t, s.Close())
}

func TestLocalStoreDeleteSyncsChainWhenPrunedDirIsRecreated(t *testing.T) {
	ctx := context.Background()
	s := newLocal(t)
	key := "captures/org=1/dt=2026-01-03/hour=00/x.json.gz"
	require.NoError(t, s.Put(ctx, key, []byte("x"), "", ""))
	rootDirs, _ := recordSyncs(t)

	recreated := false
	syncRootDir = func(ls *LocalStore, dir string) error {
		r := ls.dir
		if !recreated {
			recreated = true
			require.NoError(t, r.MkdirAll(filepath.FromSlash("captures/org=1/dt=2026-01-03/hour=00"), 0o700))
		}
		*rootDirs = append(*rootDirs, filepath.ToSlash(dir))
		return nil
	}
	require.NoError(t, s.Delete(ctx, key))
	require.True(t, recreated)
	require.Equal(t, []string{"captures/org=1/dt=2026-01-03/hour=00", "captures/org=1/dt=2026-01-03", "captures/org=1", "captures", "."}, *rootDirs)
}

func TestNewLocalRefusesUnmarkedStaging(t *testing.T) {
	dir := t.TempDir()
	imports := filepath.Join(dir, stagingDir, "imports")
	require.NoError(t, os.MkdirAll(imports, 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(imports, "a.csv"), []byte("theirs"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, stagingDir, "0123456789abcdef01234567"), []byte("theirs"), 0o600))

	_, err := NewLocal(dir, "captures")
	require.ErrorIs(t, err, ErrStagingNotOwned)
	b, err := os.ReadFile(filepath.Join(imports, "a.csv"))
	require.NoError(t, err)
	require.Equal(t, "theirs", string(b))
	entries, err := os.ReadDir(filepath.Join(dir, stagingDir))
	require.NoError(t, err)
	require.Len(t, entries, 2)

	dir2 := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir2, stagingDir), []byte("x"), 0o600))
	_, err = NewLocal(dir2, "captures")
	require.ErrorIs(t, err, ErrStagingNotOwned)
}

func TestNewLocalRefusesStagingSymlink(t *testing.T) {
	dir := t.TempDir()
	other := filepath.Join(dir, "elsewhere")
	require.NoError(t, os.MkdirAll(other, 0o700))
	victim := filepath.Join(other, "0123456789abcdef01234567")
	require.NoError(t, os.WriteFile(victim, []byte("theirs"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(other, markerName), []byte("x"), 0o600))
	if err := os.Symlink("elsewhere", filepath.Join(dir, stagingDir)); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	_, err := NewLocal(dir, "captures")
	require.ErrorIs(t, err, ErrStagingNotOwned)
	b, err := os.ReadFile(victim)
	require.NoError(t, err)
	require.Equal(t, "theirs", string(b))
}

func TestNewLocalRecoveryUnlinksOnlyStagingFiles(t *testing.T) {
	dir := t.TempDir()
	s, err := NewLocal(dir, "captures")
	require.NoError(t, err)
	require.NoError(t, s.Close())
	staging := filepath.Join(dir, stagingDir)
	_, err = os.Stat(filepath.Join(staging, markerName))
	require.NoError(t, err)

	leftover := filepath.Join(staging, "0123456789abcdef01234567")
	require.NoError(t, os.WriteFile(leftover, []byte("orphan"), 0o600))
	keepDir := filepath.Join(staging, "0123456789abcdef0123456a")
	require.NoError(t, os.MkdirAll(filepath.Join(keepDir, "nested"), 0o700))
	keepFiles := []string{filepath.Join(staging, "notes.txt"), filepath.Join(staging, "ABCDEF0123456789ABCDEF01"), filepath.Join(staging, "0123")}
	for _, f := range keepFiles {
		require.NoError(t, os.WriteFile(f, []byte("keep"), 0o600))
	}

	s, err = NewLocal(dir, "captures")
	require.NoError(t, err)
	t.Cleanup(func() { _ = s.Close() })
	_, err = os.Stat(leftover)
	require.True(t, os.IsNotExist(err), "a staging-pattern file must be reclaimed")
	_, err = os.Stat(filepath.Join(keepDir, "nested"))
	require.NoError(t, err)
	for _, f := range keepFiles {
		_, err = os.Stat(f)
		require.NoError(t, err, f)
	}
	_, err = os.Stat(filepath.Join(staging, markerName))
	require.NoError(t, err)
}

func TestLocalStoreRefusesSymlinkedObjectPaths(t *testing.T) {
	ctx := context.Background()
	s := newLocal(t)
	real := "captures/org=1/dt=2026-01-02/real"
	a, b := real+"/a.json.gz", real+"/b.json.gz"
	require.NoError(t, s.Put(ctx, a, []byte("a"), "", ""))
	require.NoError(t, s.Put(ctx, b, []byte("b"), "", ""))
	if err := os.Symlink("real", filepath.Join(s.Root(), filepath.FromSlash("captures/org=1/dt=2026-01-02/hour=03"))); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	viaLink := "captures/org=1/dt=2026-01-02/hour=03/a.json.gz"

	require.ErrorIs(t, s.Delete(ctx, viaLink), ErrSymlinkPath)
	for k, want := range map[string]string{a: "a", b: "b"} {
		got, err := s.Get(ctx, k)
		require.NoError(t, err, k)
		require.Equal(t, want, string(got))
	}
	_, err := os.Lstat(filepath.Join(s.Root(), filepath.FromSlash("captures/org=1/dt=2026-01-02/hour=03")))
	require.NoError(t, err, "the link itself must not be unlinked")
	_, err = s.Get(ctx, viaLink)
	require.ErrorIs(t, err, ErrSymlinkPath)
	require.ErrorIs(t, s.Put(ctx, viaLink, []byte("x"), "", ""), ErrSymlinkPath)

	require.NoError(t, s.Delete(ctx, a))
	require.NoError(t, s.Delete(ctx, b))
	_, err = os.Stat(filepath.Join(s.Root(), filepath.FromSlash(real)))
	require.Equal(t, pruneSupported, os.IsNotExist(err))
	_, err = os.Lstat(filepath.Join(s.Root(), filepath.FromSlash("captures/org=1/dt=2026-01-02/hour=03")))
	require.NoError(t, err)
}

func TestLocalStorePruneIsDirectoryOnly(t *testing.T) {
	if !pruneSupported {
		t.Skip("no pruning on this platform")
	}
	ctx := context.Background()
	s := newLocal(t)
	key := "captures/org=1/dt=2026-01-02/hour=03/x.json.gz"
	require.NoError(t, s.Put(ctx, key, []byte("x"), "", ""))
	hour := filepath.Join(s.Root(), filepath.FromSlash("captures/org=1/dt=2026-01-02/hour=03"))
	require.False(t, s.removeEmptyDir(filepath.FromSlash("captures/org=1/dt=2026-01-02/hour=03")))
	require.NoError(t, os.Remove(filepath.Join(hour, "x.json.gz")))
	require.NoError(t, os.Remove(hour))
	require.NoError(t, os.WriteFile(hour, []byte("not a dir"), 0o600))
	require.False(t, s.removeEmptyDir(filepath.FromSlash("captures/org=1/dt=2026-01-02/hour=03")))
	b, err := os.ReadFile(hour)
	require.NoError(t, err)
	require.Equal(t, "not a dir", string(b))
	require.NoError(t, os.Remove(hour))
	if err := os.Symlink("..", hour); err == nil {
		require.False(t, s.removeEmptyDir(filepath.FromSlash("captures/org=1/dt=2026-01-02/hour=03")))
		_, err = os.Lstat(hour)
		require.NoError(t, err, "the link must survive")
		require.NoError(t, os.Remove(hour))
	}
	require.NoError(t, os.Mkdir(hour, 0o700))
	require.True(t, s.removeEmptyDir(filepath.FromSlash("captures/org=1/dt=2026-01-02/hour=03")))
	_, err = os.Stat(hour)
	require.True(t, os.IsNotExist(err))
}

func TestLocalStoreOperationsRefuseSymlinkComponents(t *testing.T) {
	ctx := context.Background()
	s := newLocal(t)
	require.NoError(t, s.Put(ctx, "captures/org=2/x.json.gz", []byte("org2"), "", ""))
	if err := os.Symlink("org=2", filepath.Join(s.Root(), "captures", "org=1")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	require.NoError(t, os.Symlink("x.json.gz", filepath.Join(s.Root(), "captures", "org=2", "alias.json.gz")))

	for _, key := range []string{"captures/org=1/x.json.gz", "captures/org=2/alias.json.gz"} {
		_, err := s.Get(ctx, key)
		require.ErrorIs(t, err, ErrSymlinkPath, key)
		_, _, err = s.Open(ctx, key)
		require.ErrorIs(t, err, ErrSymlinkPath, key)
		require.ErrorIs(t, s.Delete(ctx, key), ErrSymlinkPath, key)
	}
	require.ErrorIs(t, s.Put(ctx, "captures/org=1/x.json.gz", []byte("over"), "", ""), ErrSymlinkPath)
	got, err := s.Get(ctx, "captures/org=2/x.json.gz")
	require.NoError(t, err)
	require.Equal(t, "org2", string(got))
	for _, l := range []string{"captures/org=1", "captures/org=2/alias.json.gz"} {
		_, err := os.Lstat(filepath.Join(s.Root(), filepath.FromSlash(l)))
		require.NoError(t, err, l)
	}
}

func TestNewLocalRefusedOffLinux(t *testing.T) {
	prev := allowPathBasedStore
	allowPathBasedStore = false
	t.Cleanup(func() { allowPathBasedStore = prev })
	s, err := NewLocal(t.TempDir(), "captures")
	if descriptorRelative {
		require.NoError(t, err)
		require.NoError(t, s.Close())
		return
	}
	require.ErrorIs(t, err, ErrLocalStoreUnsupported)
}

func TestLocalStoreRefusesNonCanonicalKeys(t *testing.T) {
	ctx := context.Background()
	s := newLocal(t)
	canonical := "captures/org=1/x.json.gz"
	require.NoError(t, s.Put(ctx, canonical, []byte("original"), "", ""))
	for _, key := range []string{
		"captures/./org=1/x.json.gz",
		"./captures/org=1/x.json.gz",
		"captures//org=1/x.json.gz",
		"captures/org=1/x.json.gz/",
		"captures/org=1/./x.json.gz",
	} {
		require.ErrorIs(t, s.Put(ctx, key, []byte("alias"), "", ""), ErrInvalidKey, key)
		require.ErrorIs(t, s.Delete(ctx, key), ErrInvalidKey, key)
		_, err := s.Get(ctx, key)
		require.ErrorIs(t, err, ErrInvalidKey, key)
	}
	got, err := s.Get(ctx, canonical)
	require.NoError(t, err)
	require.Equal(t, "original", string(got))
}

func TestReadCappedRefusesShortRead(t *testing.T) {
	_, err := readCapped(strings.NewReader("abc"), 10, "k")
	require.ErrorIs(t, err, ErrShortObject)
	require.ErrorIs(t, err, io.ErrUnexpectedEOF)
	_, err = readCapped(strings.NewReader("abcdef"), 3, "k")
	require.ErrorIs(t, err, ErrShortObject)
	b, err := readCapped(strings.NewReader("abc"), 3, "k")
	require.NoError(t, err)
	require.Equal(t, "abc", string(b))
	b, err = readCapped(strings.NewReader("abc"), -1, "k")
	require.NoError(t, err)
	require.Equal(t, "abc", string(b))
}

func TestNewLocalRejectsInvalidPrefix(t *testing.T) {
	for _, prefix := range []string{".staging", "/.staging/", ".staging/x", "a/../b", "..", "a//b", "a/./b", `a\b`} {
		dir := filepath.Join(t.TempDir(), "root")
		_, err := NewLocal(dir, prefix)
		require.ErrorIs(t, err, ErrInvalidKey, prefix)
		_, statErr := os.Stat(dir)
		require.True(t, os.IsNotExist(statErr), "%q: nothing may be created or claimed", prefix)
	}
	for _, prefix := range []string{"", "/", "captures", "/captures/", "tenant/captures"} {
		s, err := NewLocal(t.TempDir(), prefix)
		require.NoError(t, err, prefix)
		require.NoError(t, s.Close())
	}
}

func TestNewLocalRejectsOverlongPrefixComponent(t *testing.T) {
	long := strings.Repeat("a", 256)
	for _, prefix := range []string{long, "captures/" + long, long + "/captures", strings.Repeat("é", 128)} {
		dir := filepath.Join(t.TempDir(), "root")
		_, err := NewLocal(dir, prefix)
		require.ErrorIs(t, err, ErrInvalidKey, len(prefix))
		_, statErr := os.Stat(dir)
		require.True(t, os.IsNotExist(statErr), "nothing may be created or claimed")
	}
	s, err := NewLocal(t.TempDir(), strings.Repeat("a", 255))
	require.NoError(t, err)
	require.NoError(t, s.Close())
	s = newLocal(t)
	require.ErrorIs(t, s.Put(context.Background(), "captures/"+long, []byte("x"), "", ""), ErrInvalidKey)
}
