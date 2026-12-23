# tokevo-services/services/core/internal/infra/capturestore: tests

## local_linux_test.go

### `TestOpenObjectWalkFallback`

The openat2 fallback (kernels without it, seccomp) gives the same answers.

### `TestStagingIsPinned`

The staging directory is pinned at NewLocal: swapping .staging for a link afterwards redirects neither temp files nor publication.

- `require.NoError(t, s.Close())`: The next start refuses the link instead of adopting it.

### `TestOwnershipLockIsOnTheRoot`

The ownership lock is the root's: a second store on the same tree is refused even after .staging was replaced, and admitted after Close.

- `require.NoError(t, os.Rename(filepath.Join(s.Root(), stagingDir), filepath.Join(s.Root(), "old-staging")))`: Replace staging: a fresh marked directory a second process could adopt.

### `TestDirectorySyncRefusesFIFO`

A FIFO where the durability pass expects a directory fails at once.

- `go func() { done <- s.Delete(context.Background(), "captures/org=1/x.json.gz") }()`: Delete's chain sync of a key under it fails promptly too, never hangs.

### `TestLongKeyRoundTrip`

A key longer than PATH_MAX whose components are all valid round-trips: Put walks it component by component, and Get falls back to the same walk when openat2 reports ENAMETOOLONG.

### `TestUnwritableStagingIsRefused`

A marked staging directory core cannot write is refused at NewLocal (so the local backend is never claimed for it), and nothing is left behind. Root ignores directory permissions, so this needs a non-root run.

- `require.NoError(t, os.Chmod(staging, 0o700))`: Writable again: admitted, and the probe leaves nothing behind.

## local_test.go

### `TestLocalStoreRoundTripNestedKeys`

- `require.NoError(t, s.Put(ctx, key, []byte("two"), "", ""))`: Overwrite is atomic and leaves no temp files behind.

### `TestLocalStoreMissingAndDelete`

- `_, err = os.Stat(filepath.Join(s.Root(), "captures"))`: Emptied directories are pruned (where supported); the root stays.
- `require.NoError(t, s.Put(ctx, key, []byte("y"), "", ""))`: A later Put recreates the tree.

### `TestLocalStoreRefusesTraversal`

- `entries, err := os.ReadDir(filepath.Dir(s.Root()))`: Nothing was written outside (or inside) the root.

### `TestFactoryPlatformLocal`

- `require.Nil(t, NewFactory((*LocalStore)(nil), false).Platform())`: Typed nils read as no platform store.

### `TestLocalStoreSizeCapIsExplicit`

- `got, err := s.Get(ctx, key)`: Get refuses an object over the cap instead of returning a prefix.
- `require.ErrorIs(t, s.Put(ctx, key, []byte("toolarge"), "", ""), ErrObjectTooLarge)`: Put refuses one too, and leaves the existing object untouched.
- `r, size, err := s.Open(ctx, key)`: Open streams the whole object regardless, with its size.

### `TestLocalStoreSymlinkCannotEscapeRoot`

- `require.NoError(t, os.MkdirAll(filepath.Join(s.Root(), "captures"), 0o700))`: An intermediate directory inside the root is a symlink to outside it.
- `b, err := os.ReadFile(victim)`: The file outside is untouched and nothing was written there.
- `_, err = os.Stat(outside)`: Pruning removed at most the symlink itself, never the target directory.

### `recordSyncs`

recordSyncs replaces the directory fsyncs with recorders for one test.

### `TestLocalStorePutSyncsWholeDirectoryChain`

- `*rootDirs = nil`: A directory that already exists (another writer may not have synced it yet) still gets the full chain.
- `syncRootDir = func(*LocalStore, string) error { return errors.New("disk gone") }`: A sync failure fails the Put.

### `TestNewLocalSyncsRootChainOnEveryStart`

- `wantPrefix := []string{root, filepath.Join(base, "a"), base}`: The chain starts root, parent, grandparent... and stays on one filesystem.
- `syncAbsDir = func(dir string) error {`: The first start fails while syncing the new root's parent.
- `*absDirs = nil`: The retry finds the root already there and still performs the missed syncs before returning a store.

### `TestLocalStoreDeleteSyncsSurvivingParent`

- `require.NoError(t, s.Delete(ctx, gone))`: The directory still holds another object: it and its chain through the root are synced.
- `*rootDirs = nil`: Emptied directories are pruned; every surviving directory through the root is synced, the pruned ones skipped.
- `_, err := r.Stat(dir)`: a pruned directory cannot be opened to sync
- `*rootDirs = nil`: A retry of an already-deleted key does the same.
- `syncRootDir = func(*LocalStore, string) error { return errors.New("disk gone") }`: A sync failure fails the Delete.

### `TestLocalStoreDeleteRetryAfterRecreatedPath`

- `syncRootDir = func(*LocalStore, string) error { return errors.New("disk gone") }`: The first Delete unlinks and prunes, then fails to sync.
- `syncRootDir = func(*LocalStore, string) error { return nil }`: A writer recreates the pruned path before the retry.
- `*rootDirs = nil`: The retry syncs the whole chain through the root, not just the first directory it finds.

### `TestLocalStoreStagingIsReclaimedAndOwned`

- `entries, err := os.ReadDir(filepath.Join(s.Root(), stagingDir))`: Put leaves nothing behind in staging or next to the object.
- `wantEntries := 2`: Only the marker, plus the staging lock file where the path-based implementation keeps its lock (Linux locks the root instead).
- `leftover := filepath.Join(dir, stagingDir, "0123456789abcdef01234567")`: An interrupted Put's file, seconds old, and an unrelated .tmp- file elsewhere on the volume.
- `s, err = NewLocal(dir, "captures")`: An immediate restart reclaims staging, whatever its age, and touches nothing outside it.
- `for _, k := range []string{".staging", ".staging/x", ".staging/.lock", "./.staging/x"} {`: The staging namespace is not an object key.
- `require.NoError(t, s.Put(ctx, "captures/.staging-not/x", []byte("x"), "", ""))`: A key merely starting with the same characters is fine.

### `TestNewLocalResolvesSymlinkedRoot`

- `s, err := NewLocal(filepath.Join(link, "data", "captures"), "captures")`: The configured root is reached through the symlink and is created by NewLocal inside the real directory.
- `want := []string{physRoot, filepath.Join(physBase, "volume", "data"), filepath.Join(physBase, "volume"), ph...`: The physical chain is synced: the real parent that holds the new entry, never the symlink's lexical parent.

### `TestNewLocalOwnershipLock`

- `_, err = NewLocal(dir, "captures")`: A second owner is refused while the first holds the store...
- `require.NoError(t, s.Close())`: ...and admitted once it is closed.

### `TestLocalStoreDeleteSyncsChainWhenPrunedDirIsRecreated`

- `recreated := false`: Between the prune and the first sync, a writer recreates the pruned hour directory. Delete must still sync every directory through the root, not stop at the replacement.

### `TestNewLocalRefusesUnmarkedStaging`

- `imports := filepath.Join(dir, stagingDir, "imports")`: Another application's .staging on an existing volume.
- `b, err := os.ReadFile(filepath.Join(imports, "a.csv"))`: Nothing was adopted, created or removed.
- `dir2 := t.TempDir()`: A plain file named .staging is refused too.

### `TestNewLocalRefusesStagingSymlink`

- `require.NoError(t, os.WriteFile(filepath.Join(other, markerName), []byte("x"), 0o600))`: Even a symlink to a marked directory inside the volume is refused.

### `TestNewLocalRecoveryUnlinksOnlyStagingFiles`

- `_, err = os.Stat(filepath.Join(staging, markerName))`: The marker is on disk.
- `keepDir := filepath.Join(staging, "0123456789abcdef0123456a")`: Entries Put never makes are left alone.

### `TestLocalStoreRefusesSymlinkedObjectPaths`

- `if err := os.Symlink("real", filepath.Join(s.Root(), filepath.FromSlash("captures/org=1/dt=2026-01-02/hour=...`: An in-root relative symlink: hour=03 -> real.
- `require.ErrorIs(t, s.Delete(ctx, viaLink), ErrSymlinkPath)`: Deleting one object through the link is refused: neither the object nor the link is removed, and both objects stay readable at their keys.
- `_, err = s.Get(ctx, viaLink)`: Reads and writes through the link are refused too.
- `require.NoError(t, s.Delete(ctx, a))`: Deleting the last object under real prunes real (where pruning is supported) but stops at the parent that still holds the link.

### `TestLocalStorePruneIsDirectoryOnly`

- `require.False(t, s.removeEmptyDir(filepath.FromSlash("captures/org=1/dt=2026-01-02/hour=03")))`: removeEmptyDir refuses a non-empty directory and a file in a directory's place.
- `require.NoError(t, os.Remove(hour))`: ...and a symlink in a directory's place.
- `require.NoError(t, os.Mkdir(hour, 0o700))`: An empty directory is removed.

### `TestLocalStoreOperationsRefuseSymlinkComponents`

- `if err := os.Symlink("org=2", filepath.Join(s.Root(), "captures", "org=1")); err != nil {`: A directory symlink in the middle of a path and one at the key.
- `require.ErrorIs(t, s.Put(ctx, "captures/org=1/x.json.gz", []byte("over"), "", ""), ErrSymlinkPath)`: Put through the directory link is refused; the target is untouched.

### `TestReadCappedRefusesShortRead`

- `_, err := readCapped(strings.NewReader("abc"), 10, "k")`: A reader that ends in an ordinary EOF before the declared length.
- `_, err = readCapped(strings.NewReader("abcdef"), 3, "k")`: Longer than declared is refused too; exact and unknown lengths pass.

### `TestNewLocalRejectsInvalidPrefix`

- `for _, prefix := range []string{"", "/", "captures", "/captures/", "tenant/captures"} {`: Empty and ordinary prefixes (slashes trimmed) are accepted.

### `TestNewLocalRejectsOverlongPrefixComponent`

- `s, err := NewLocal(t.TempDir(), strings.Repeat("a", 255))`: Exactly 255 bytes is accepted.
- `s = newLocal(t)`: The same limit applies to object keys.

## main_test.go

### `TestMain`

TestMain admits the path-based implementation for this package's own tests, so they still run on a non-Linux development machine. Production NewLocal refuses it (ErrLocalStoreUnsupported).

## s3_test.go

### `fakeS3`

fakeS3 answers every request with status and body.

### `TestGuardedClientRefusesLoopbackAtDialTime`

- `s, err := New(Config{Endpoint: srv.URL, Bucket: "org-capture", AccessKeyID: "k", SecretKey: "s", UsePathSty...`: Constructed directly, past the save-time endpoint check: the dial guard alone must refuse (DNS rebinding reaches exactly this point).
