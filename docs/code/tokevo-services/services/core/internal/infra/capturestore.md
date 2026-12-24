# tokevo-services/services/core/internal/infra/capturestore

## backend.go

### `BackendS3`

The two platform backends, as capture_platform_backend records them.

## local.go

The local store keeps objects up to maxObjectBytes (256 MiB; export parts are 64 MiB, records and blocks far smaller): Put refuses anything larger and Get reports ErrObjectTooLarge rather than returning a truncated body. Open streams any size.

### `ErrPresignUnsupported`

ErrPresignUnsupported is Presign's answer on a local store: there is no bucket to sign a URL for. It is capture.ErrPresignUnsupported, on which the domain marks links Served and the HTTP layer streams the object through its own authenticated routes.

### `maxComponentBytes`

maxComponentBytes is the longest path component the store accepts: NAME_MAX on Linux filesystems (ext4, xfs, btrfs), counted in bytes.

### `LocalBucket`

LocalBucket is the bucket name the local store reports (Bucket) and so the bucket capture records written to it carry.

### `ErrInvalidKey`

ErrInvalidKey refuses a key that is not a clean relative path under the root.

### `ErrStoreLocked`

ErrStoreLocked is NewLocal's answer when another process owns the store.

### `stagingDir`

stagingDir holds Put's unpublished files and markerName the file that proves the directory was created by this store; lockName is the lock file the path-based (test-only, non-Linux) implementation keeps there. No object key may start with stagingDir.

### `stagingNameN`

- `stagingNameN = 24`: hex characters in a staging file name (12 random bytes)

### `ErrStagingNotOwned`

ErrStagingNotOwned is NewLocal's refusal of a .staging entry it did not create: a symlink, a non-directory, or a directory without the marker.

### `LocalStore`

LocalStore is the platform capture store on a local directory (CAPTURE_LOCAL_STORAGE_PATH), for a single-host Lite deployment with no object storage. Keys are the same slash paths the S3 store uses (they already carry the prefix), stored as files under the root. Several core replicas would each see only their own disk, so this is single-host only.

contentType and contentEncoding are not stored: every reader goes through Get or Open, which return bytes only, and the domain knows each object's format from its key (records and blocks are gzip JSON). The download routes set their own headers.

Every file operation goes through an os.Root on the directory, so a symlink inside it (a restored volume, say) cannot redirect a read, write or retention delete outside the root.

The store owns \<root>/.staging: Put writes there and renames into place. The first NewLocal creates it with a marker file, durably; a later start adopts only a real directory carrying that marker and refuses anything else (a symlink, or a directory some other software made). On Linux, NewLocal takes an exclusive flock on the pinned root directory descriptor for the store's lifetime (released when Close closes it), before staging is inspected, so one process owns the whole object tree whatever happens to .staging; with that ownership it unlinks the regular files an earlier process's Put left in staging (names of the staging pattern only). Nothing else is ever swept. (The path-based implementation, admitted only in this package's tests off Linux, locks .staging/.lock instead.)

### `LocalStore.rootFD`

rootFD is the root directory and stagingFD the verified staging directory, opened once, for the descriptor-relative operations on Linux (local_linux.go); nil elsewhere.

### `LocalStore.pruneMu`

pruneMu orders publishing against pruning: Put creates directories and renames into them under the read lock, Delete prunes under the write lock, so a prune never removes a directory a Put is about to publish into (with a pinned parent descriptor, a rename into a directory unlinked meanwhile would succeed and lose the object).

### `ErrLocalStoreUnsupported`

ErrLocalStoreUnsupported is NewLocal's refusal off Linux. The store's guarantees (no symlink followed between a check and its use, a pinned staging directory) rest on descriptor-relative Linux calls; elsewhere there is no safe implementation, so local capture storage is Linux only, as in the Lite image. Deployments with an S3 bucket are unaffected.

### `allowPathBasedStore`

allowPathBasedStore admits the path-based (non-Linux) implementation. It is false in every build; only this package's tests set it, so the shared unit tests still run on a Windows development machine.

### `NewLocal`

NewLocal builds a store rooted at root, creating it (0700) when absent. The configured path is resolved to its physical directory (symlinks followed) before anything else uses it, so the root handle and the durability syncs see the directories that really hold the entries.

- `if p := strings.Trim(prefix, "/"); p != "" {`: Every key the domain builds starts with the prefix, so a prefix Put would refuse (non-canonical, traversing, or the reserved .staging) would make every write fail at run time: refuse it here, with Put's exact rules, before any directory is created or claimed. An empty prefix stays supported.
- `for _, d := range durableChain(phys) {`: Make the root durable before any object is acknowledged under it: the physical root and every ancestor on its filesystem are synced on EVERY start, not only when this start created them, so a start interrupted between MkdirAll and the syncs is completed by the next one.

### `LocalStore.ensureStaging`

ensureStaging adopts an existing staging directory only when it is a real directory carrying the marker, and otherwise creates one: built under a fresh name with its marker synced, then renamed into place and the root synced, so a crash leaves either no .staging or a marked one (never an unmarked one this store would then refuse).

- `if !fi.IsDir() {`: a symlink (Lstat does not follow it) or a file
- `err = s.dir.Rename(build, stagingDir)`: Fails (ENOTEMPTY / exists) if another start won the race with its own marked directory; that one is then adopted below.

### `isStagingName`

isStagingName reports whether name is one stagingName makes.

### `durableChain`

durableChain is abs and each ancestor on the same filesystem, deepest first: the directories whose entries must be on disk for abs to survive a crash. abs must be physical (symlinks resolved), so each lexical parent is the directory that really holds the child's entry. It stops at the mount point (included: its own directory holds our entries; its entry in the parent filesystem is not ours).

### `LocalStore.Close`

Close releases the ownership lock and the root directory handle.

- `_ = s.lock.Close()`: closing the descriptor releases the lock

### `LocalStore.Bucket`

Bucket names the storage in index rows and the console.

### `LocalStore.path`

path maps a key to a relative path under the root, refusing anything that is not a clean relative slash path inside it, and the store's own staging namespace. os.Root enforces the containment lexically and, unlike this check, across symlinks.

- `if len(seg) > maxComponentBytes {`: A component the filesystem cannot create (NAME_MAX, 255 bytes on Linux filesystems) would fail every Put with ENAMETOOLONG.
- `if clean != key {`: Only canonical keys: "a/./b", "a//b" and "a/b/" would otherwise alias the file of "a/b", which S3 keeps as distinct objects.

### `ErrSymlinkPath`

ErrSymlinkPath refuses an object path with a symlink in it. The store never creates links, so one under the root came from elsewhere (a restored volume, say); following it could alias two keys to one file, and pruning through it could unlink a live directory.

### `stagingName`

stagingName is a fresh file name (base name) in the staging directory.

### `LocalStore.Put`

Put writes body atomically: a file in the staging directory, synced, then renamed over the key (same filesystem, inside the root). A concurrent Delete may prune the target directory between MkdirAll and the rename, so that step is retried. A process that dies before the rename leaves the file in staging, which the next NewLocal discards.

### `LocalStore.syncDirs`

syncDirs makes Put's rename durable: it fsyncs the object's directory and every ancestor up to and including the root, whoever created them, so the whole chain of entries is on disk before Put reports success (the index row that names the object is committed after it). Seeing a directory does not prove its entry is durable: another writer may have created it and not synced yet. A no-op where directories cannot be synced (Windows).

### `LocalStore.Open`

Open streams one object with its size; a missing key is an error wrapping capture.ErrNotFound. The caller closes the reader.

- `f, err := s.openObject(rel)`: openObject refuses a symlink anywhere in the path as part of the open itself, and opens without blocking, so a FIFO (or other special file) at the key cannot hang it; the type check below then refuses it.

### `LocalStore.Get`

Get reads one object whole; a missing key is an error wrapping capture.ErrNotFound, and one over the read cap is ErrObjectTooLarge (never a truncated body).

### `LocalStore.Delete`

Delete removes one object (absent is nil) and prunes the directories it leaves empty, up to the root, so retention does not leave a tree of empty dt=/hour= directories behind (on Unix; see removeEmptyDir). The change is synced before Delete returns: retention removes the index row next, and a body that reappeared after a crash would have nothing left to delete it.

- `if !s.removeEmptyDir(dir) {`: not empty, not a directory, gone, or unsupported: stop
- `return s.syncChain(filepath.Dir(rel))`: Sync the whole surviving chain through the root, on a removal and on an absent key alike. Which directory survived is not knowable here: a concurrent Delete may prune further, and a writer may recreate a pruned directory, before this sync, and an absent key may be a retry after a failed sync. Syncing every existing ancestor persists every entry change between the key and the root, whoever made it.

### `LocalStore.syncChain`

syncChain fsyncs every existing directory from dir up to and including the root; one that does not exist (pruned) is skipped.

### `LocalStore.Presign`

Presign is unsupported: there is no URL a browser could fetch.

## local_linux.go

On Linux every object operation resolves its path without following a symlink AS PART OF the operation, relative to descriptors pinned on the store root, so nothing can be swapped between a check and its use: reads use openat2(RESOLVE_NO_SYMLINKS|RESOLVE_BENEATH) (or, on a kernel without it, the walk below); Put, Delete and pruning walk the parent directories one openat(O_DIRECTORY|O_NOFOLLOW) at a time and then renameat / unlinkat relative to the pinned parent.

### `pruneSupported`

pruneSupported reports whether Delete prunes emptied directories here.

### `descriptorRelative`

descriptorRelative: this is the implementation NewLocal admits.

### `LocalStore.claim`

claim makes sure the staging directory is this store's and pins it: after ensureStaging (which creates a marked directory or refuses a foreign one), .staging is opened ONCE with O_DIRECTORY|O_NOFOLLOW relative to the root descriptor, and every later step works relative to that descriptor: the marker check, the enumeration and cleanup of an earlier process's leftovers, Put's temp files and the source of its rename. A .staging swapped for a link or another directory after the open cannot redirect any of them.

Ownership is the root's, not staging's: before staging is inspected or created, an exclusive flock is taken on the pinned root descriptor and held for the store's lifetime (released when Close closes rootFD), so a second process on the same object tree is refused whatever has happened to .staging.

### `probeStaging`

probeStaging proves Put can stage an object before the store is admitted (and its backend claimed): it creates an exclusive file through the pinned staging descriptor, fsyncs it and removes it. Readability alone would admit a marked staging directory core cannot write (wrong owner, read-only mount, full disk), where every Put would then fail. The probe is named like a staging file, so if the process dies mid-probe the next start's recovery removes it.

### `reclaimStaging`

reclaimStaging unlinks, relative to the pinned staging descriptor, every regular file named like a staging file (an earlier process's unpublished Put). Anything else is left alone.

- `dir := os.NewFile(uintptr(dfd), stagingDir)`: its own descriptor: its own read offset

### `LocalStore.createStaged`

createStaged creates the staging file name exclusively, relative to the pinned staging descriptor.

### `LocalStore.removeStaged`

removeStaged discards an unpublished staging file.

### `pathErr`

pathErr classifies a failed lookup of name under parent: a symlink is ErrSymlinkPath, anything else is returned as is (ENOENT satisfies os.ErrNotExist).

### `LocalStore.openDir`

openDir opens dir (relative, "." for the root) one component at a time, never following a symlink, creating missing components when create is set. The caller closes the returned descriptor.

### `LocalStore.openObject`

openObject opens rel for reading without following any symlink and without blocking (a FIFO is then refused by the caller's type check).

- `case errors.Is(err, unix.EAGAIN) && attempt < 3:`: a concurrent rename raced the lookup
- `return s.openObjectWalk(rel, flags)`: No openat2 (kernel before 5.6, or a seccomp filter), or a key longer than one syscall's pathname limit (PATH_MAX) although every component is valid, as Put allows: the same guarantee from the pinned, no-follow directory walk, one component per call.

### `LocalStore.publish`

publish renames the staging file name over rel: from the pinned staging descriptor to the target's pinned no-follow parent; renameat replaces the final entry itself.

### `LocalStore.removeObject`

removeObject unlinks rel relative to its pinned parent; a symlink at the key is refused, a missing key wraps os.ErrNotExist.

- `if err := unix.Unlinkat(pfd, base, 0); err != nil {`: unlinkat without AT_REMOVEDIR refuses a directory; the entry is the one in the pinned parent, so a link swapped in after the Fstatat is unlinked itself, never followed.

### `LocalStore.syncDir`

syncDir fsyncs dir (relative, "." for the root), opened through the pinned no-follow directory walk: a missing component is an error wrapping os.ErrNotExist, a link or non-directory (a FIFO, say) fails without blocking.

### `LocalStore.removeEmptyDir`

removeEmptyDir removes dir only if it is an empty directory, in one directory-only operation relative to its pinned no-follow parent.

## local_other.go

Off Linux the object operations go through the os.Root by path, after an Lstat walk that refuses symlink components (noSymlinks). os.Root still keeps every lookup inside the store root; the walk and the operation are separate steps here, which Linux closes with descriptor-relative calls.

### `descriptorRelative`

descriptorRelative is false: NewLocal refuses this implementation outside this package's tests (ErrLocalStoreUnsupported).

### `LocalStore.claim`

claim makes sure the staging directory is this store's, takes the ownership lock and, holding it, unlinks every leftover staging file (an earlier process's unpublished Put), whatever its age: only this store writes there, and the lock means no other process is writing now.

- `if !e.Type().IsRegular() || !isStagingName(e.Name()) {`: Only what Put creates: a regular file named by stagingName. Anything else (the lock, the marker, a directory, a link) is left alone.

### `LocalStore.probeStaging`

probeStaging proves Put can stage an object (see local_linux.go).

### `LocalStore.syncDir`

syncDir fsyncs dir through the root (path-based; see the file comment).

### `LocalStore.createStaged`

createStaged creates the staging file name exclusively.

### `LocalStore.removeStaged`

removeStaged discards an unpublished staging file.

### `LocalStore.openObject`

openObject opens rel for reading, refusing a symlink component.

### `LocalStore.publish`

publish renames the staging file name over rel, creating its directories.

### `LocalStore.removeObject`

removeObject unlinks rel (absent is an error wrapping os.ErrNotExist).

### `LocalStore.noSymlinks`

noSymlinks Lstats each existing component of rel through the root and refuses a symlink anywhere in it. A missing component ends the check (nothing below it exists yet).

## prune_unix.go

### `pruneSupported`

pruneSupported reports whether Delete prunes emptied directories here.

### `LocalStore.removeEmptyDir`

removeEmptyDir removes dir only if it is an empty directory, in one directory-only operation: unlinkat(AT_REMOVEDIR) relative to the parent opened through the root. A symlink, a file or a non-empty directory that took dir's place is refused by the kernel, so there is no window between a type check and the removal.

## prune_windows.go

### `pruneSupported`

pruneSupported reports whether Delete prunes emptied directories here.

### `LocalStore.removeEmptyDir`

removeEmptyDir never prunes on Windows (development only): there is no directory-only removal relative to an opened parent, and a general Remove could unlink a link or file that replaced the directory. Empty directories are left behind.

## s3.go

Package capturestore is domain/content/capture's object storage: the platform bucket (ARCHIVE_S3_\* settings) and per-organization S3-compatible buckets built from a decrypted destination, cached by organization and update time.

An organization's endpoint is caller-supplied, so its client dials through a guard that refuses loopback, private, link-local (cloud metadata) and other non-public addresses AFTER DNS resolution — the check at save time alone would fall to DNS rebinding or a bucket label that resolves inside. The platform bucket is operator configuration and is not guarded.

### `Config`

Config is one bucket.

### `Config.HTTPClient`

HTTPClient overrides the SDK's HTTP client (the organization-destination dial guard); nil keeps the default.

### `Store`

Store is an S3-compatible bucket with a key prefix.

### `New`

New builds a store; it does not contact the bucket.

### `Store.Put`

- `in := &s3.PutObjectInput{Bucket: aws.String(s.bucket), Key: aws.String(key), Body: bytes.NewReader(body),`: no-transform asks any proxy between core and the bucket (Cloudflare in front of an S3-compatible origin, for one) to serve the object bytes as stored rather than re-encoding them on the way back.

### `maxObjectBytes`

maxObjectBytes is the read cap for Get, which buffers a whole object. Open streams without it. A variable only so tests can lower it.

### `ErrObjectTooLarge`

ErrObjectTooLarge is Get's answer for an object over the read cap (and the local store's Put for one it will not keep): never a truncated body.

### `ErrShortObject`

ErrShortObject is Get's answer when an object ends before its declared length; it wraps io.ErrUnexpectedEOF. A partial body is never returned.

### `readCapped`

readCapped reads r whole, refusing more than maxObjectBytes. size is the object's declared length, or -1 when unknown; a known length must be met exactly.

### `Store.Open`

Open streams one object with its length (-1 when the endpoint sends none). The caller closes the reader.

### `Store.Delete`

Delete removes one object. S3 answers 204 for an absent key; an endpoint that answers 404 / NoSuchKey instead gets an error wrapping capture.ErrNotFound, which callers treat as deleted.

### `Factory`

Factory implements capture.StoreFactory.

### `Factory.platform`

platform is the S3 platform bucket or, on a single-host Lite deployment, a LocalStore; nil when neither is configured.

### `Factory.allowPrivate`

allowPrivate is CAPTURE_DESTINATION_ALLOW_PRIVATE_ENDPOINTS: local development only, it relaxes the endpoint rules and the dial guard to refuse link-local (cloud metadata) addresses alone.

### `NewFactory`

NewFactory builds the factory; platform may be nil (no platform store). allowPrivateEndpoints admits http and private organization endpoints.

- `switch p := platform.(type) {`: A typed nil (a nil \*Store or \*LocalStore) must read as "no platform store", not as a store whose every call panics.

### `GuardedControl`

GuardedControl is a net.Dialer Control func that refuses to connect to an address capture.BlockedAddr rejects. It sees the resolved address, so it holds against DNS rebinding and names that resolve inside the deployment.

### `GuardedHTTPClient`

GuardedHTTPClient is the SDK HTTP client for organization destinations: the dial guard on every connection and no proxy (a proxy would dial on our behalf, out of the guard's sight).

### `MetadataControl`

MetadataControl is the dial guard with private endpoints allowed: it refuses link-local addresses only.

### `Factory.ForDestination`

- `if err := capture.ValidateEndpoint(d.Endpoint, f.allowPrivate); err != nil {`: Re-checked here, not only at save: a row written before the rule (or with the flag on) must not be dialled once the flag is off.

## syncdir_unix.go

### `syncRootDir`

Directory fsyncs. Variables only so tests can record the calls.

syncRootDir fsyncs one directory under the store root (s.syncDir: on Linux the descriptor-relative O_DIRECTORY|O_NOFOLLOW walk, so a FIFO or link in a directory's place fails at once instead of blocking or redirecting the sync).

### `syncAbsDir`

syncAbsDir fsyncs a directory outside any root (NewLocal's physical parents), opened O_DIRECTORY|O_NOFOLLOW for the same reason.

### `sameDevice`

sameDevice reports whether two directories are on the same filesystem.

### `lockFile`

lockFile takes an exclusive, non-blocking flock on f; the lock lives as long as the descriptor.

### `openReadFlags`

openReadFlags opens an object without blocking on a FIFO or device.

## syncdir_windows.go

### `syncRootDir`

Directory fsyncs are no-ops on Windows: a directory handle cannot be fsynced there (FlushFileBuffers refuses it), and NTFS journals the metadata. Lite runs on Linux; Windows is development only. Variables only so tests can record the calls.

### `sameDevice`

sameDevice is always true here: the chain then ends at the volume root, and the directory syncs it feeds are no-ops on Windows anyway.

### `lockFile`

lockFile is a no-op on Windows (development only): Lite's single core process runs on Linux, where the flock holds.

### `syncClose`

syncClose fsyncs and closes f (unused for directories on Windows, where syncRootDir is a no-op; kept for the path-based implementation).

### `openReadFlags`

openReadFlags: Windows has no FIFOs at a path a key could name.
