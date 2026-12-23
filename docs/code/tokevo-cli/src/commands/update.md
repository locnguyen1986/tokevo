# tokevo-cli/src/commands/update

## windows_layout.rs

Windows self-update without overwriting a running executable.

Windows refuses to delete or overwrite a running `.exe`, so replacing `bin\tokevo.exe` in place can only happen after every process using it has exited. The old updater staged that replace in a detached PowerShell script and reported success before it ran; when the script was killed or blocked, nothing changed and nobody was told.

Instead, every release gets its own directory and `bin` becomes a directory junction pointing at the current one (the layout the Codex installer uses):

```text %USERPROFILE%\.tokevo\

```text
versions\tokevo-v0.1.81\tokevo.exe
bin  -> junction to versions\tokevo-v0.1.81   (the PATH entry, unchanged)
update.lock
```

```

An update writes a new version directory, checks that its binary reports the expected version, and retargets the junction in place. Running processes keep their own directory; the next run resolves `bin` to the new one. Retargeting needs no administrator rights and never leaves `bin` missing. The first update of an install that predates this layout renames the old `bin` directory aside and creates the junction; if Windows refuses that rename (a shell whose working directory is `bin`, an antivirus handle), it falls back to renaming the running exe aside and moving the new one in, which Windows does allow, and migrates on a later update.

Only a Windows binary installs this layout; elsewhere it is compiled for its tests, which run the same flow with symlinks.

Directory junctions through `FSCTL_SET_REPARSE_POINT`. Setting the reparse data on an existing junction replaces its target in place, so `bin` never disappears between the old and the new version.

### `LOCK_WAIT`

Waiting for another update to finish: long enough for a slow download's final steps, short enough that a wedged process is reported.

### `PROBE_TIMEOUT`

`<new binary> --version` should answer in well under a second; the bound only stops a binary that hangs from wedging the update.

### `STALE_WRAPPER_EXTENSIONS`

Wrappers from the npm era were named `tokevo.<ext>` and shadow the exe.

### `STALE_DOWNLOAD_AGE`

A download nobody installed (the process died mid-way) is reaped after this.

### `Layout`

One band's install: `root` is `%USERPROFILE%\.tokevo` (or the band's directory), `exe_name` is `tokevo.exe` (or the band's file name).

### `Layout::new_download_path`

Where a new download goes before [`install_release`] takes the lock: a directory of its own outside `bin`, so another updater retargeting the junction (or cleaning `versions`) meanwhile cannot move it.

### `Layout::owns`

Whether `exe` is this install's binary, reached either through the `bin` junction or directly inside a version directory.

### `DirLink`

How `bin` and its replacement are linked. Windows uses directory junctions; the unit tests substitute symlinks so the whole flow, including the migration, runs on every platform.

### `DirLink::retarget`

Point an existing link somewhere else without removing it first.

### `same_path`

Paths compare case-insensitively on Windows, and a canonical form also resolves the junction, so both spellings of the same file match.

### `release_dir_name`

The directory name for a release: the manifest version when it is a plain token, else a timestamped placeholder. Never a path separator or `..`.

### `version_output_matches`

Whether `--version` output names the release the manifest promised. Any output is accepted when the manifest names no version.

### `probe_version`

Run `<exe> --version` and require it to report `expected`. The child must not try to update itself.

### `lock`

Hold the per-install update lock, so two updates (a launch's auto-update in one terminal, `tokevo update` in another) never race on `bin`.

### `install_release`

Install the verified download at `downloaded` as a new release of `layout` and point `bin` at it. Returns the path new runs should use.

`probe` checks the installed binary before anything is switched; `keep` lists directories that must survive cleanup (the running binary's).

- `let stamp = now_ms();`: Stage under versions\ so the final move is a rename on one volume.
- `let mut release = versions.join(release_dir_name(version, stamp));`: A directory for this release may exist (a reinstall with --force, or the running version); never touch it, use a fresh name instead.

### `switch_bin`

Point `bin` at `release`: retarget the junction, create it, or migrate a pre-junction `bin` directory.

- `if migrate_legacy_bin(layout, release, link) {`: A real directory from an older install, usually holding the running exe. Windows will not rename or remove a directory while a file in it is running, but it does let the running exe itself be renamed, so the files move out one by one and the emptied directory is replaced.

### `is_install_file`

Whether a file in a pre-junction `bin` is one Tokevo put there: the exe, its download and aside copies, and npm-era wrappers. Anything else means the directory is not ours to move.

### `migrate_legacy_bin`

Move a pre-junction `bin` into `versions\legacy-*` and put the junction in its place. Returns false, with `bin` as it was, when that is not possible now (a file Tokevo did not create, a shell whose working directory is `bin`); the caller then swaps the exe and a later update tries again.

### `swap_into_legacy_bin`

The fallback when `bin` cannot become a junction yet: replace the exe inside it, migrating on a later update.

### `swap_in_place`

Replace `target` with `replacement` while `target` may be running: Windows lets a running exe be renamed, just not overwritten or deleted. The old file is renamed aside first and put back if the replacement cannot be moved (or copied) in, so `target` is never left missing.

- `if had_target {`: Usually fails: the old exe is the one running. Reaped by a later run.

### `undo_swap`

Roll a swap back: put the file moved aside by [`swap_in_place`] back.

### `move_aside`

Move a file that is running out of the way: the closest Windows allows to deleting it. A later install or update removes it.

### `reap_aside_files`

Delete the files earlier swaps moved aside. Ones still running stay.

### `cleanup`

Remove releases, staging and legacy directories nothing points at any more. A directory whose exe is still running cannot be deleted on Windows; it is skipped and retried by the next update.

### `reap_stale_downloads`

Downloads are written before the lock is held, so one that is still in progress must survive; only an old one was abandoned.

### `running_release_dir`

The directory of the running binary, which cleanup must not delete. Only meaningful when that binary lives inside `layout`.

### `MAX_REPARSE_BUFFER`

MAXIMUM_REPARSE_DATA_BUFFER_SIZE.

### `mount_point_buffer`

The REPARSE_DATA_BUFFER for a mount point to `target`.

- `let path_buffer = substitute_bytes + 2 + print_bytes + 2;`: Both names are NUL-terminated inside the path buffer.

### `Symlinks`

Symlinks stand in for junctions; retarget swaps atomically by rename.

### `an_update_retargets_the_link_and_keeps_the_running_release`

- `assert_eq!(`: The release the old process runs from survives; unreferenced ones go.

### `a_download_survives_another_update_switching_bin_meanwhile`

- `let mine = download_into(&layout, "v82");`: This update has downloaded but not yet taken the lock, while another one (install.ps1, a second terminal) installs and cleans.
- `assert!(entries(&layout.downloads()).is_empty());`: Its download directory went with it.

### `a_pre_junction_bin_directory_is_migrated`

- `assert!(!layout.bin().join("tokevo.cmd").exists());`: The wrapper left PATH with the old directory.
- `assert_eq!(entries(&layout.versions()), vec!["tokevo-v0.1.81"]);`: Nothing runs from the old directory here, so cleanup removed it.

### `a_bin_directory_holding_other_files_is_left_in_place`

- `assert!(!Symlinks.is_link(&layout.bin()));`: Not migrated: the exe was swapped inside the existing directory.

### `swapping_in_place_replaces_and_can_be_undone`

- `assert!(!undo_swap(&target));`: On Unix (and for a non-running file on Windows) the old copy is already gone, so there is nothing to undo.
- `std::fs::write(aside_path(&target, 1), "older").unwrap();`: A copy left aside (the running exe on Windows) is restorable.

### `junctions_point_at_their_target_and_retarget_in_place`

- `std::fs::remove_dir(&link).unwrap();`: Removing the junction leaves its target alone.
