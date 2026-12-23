# tokevo-web/public

## install.ps1

- `$env:TOKEVO_RELEASES_URL="https://mirror.example.com/tokevo"; iwr -useb https://raw.githubusercontent.com/l...`: A mirror, via environment variable
- `.\install.ps1 -ReleasesUrl "http://localhost:3001/cli" -ApiUrl "http://localhost:8080"`: Local script with parameters
- `function Write-Detail  { param([string]$Message); if ($env:TOKEVO_DEBUG) { Write-Host "    $Message" -Foreg...`: Download details (URLs, hashes) are for debugging, not for a first install: shown only with TOKEVO_DEBUG set.
- `return "https://github.com/locnguyen1986/tokevo/releases/latest/download" # TOKEVO_INSTALLER_DEFAULT_URL`: Rewritten for the deployment by the web build. iex cannot recover the URL that Invoke-WebRequest fetched before piping this script into it.
- `function Lock-Install {`: Exclusive lock shared with the CLI's self-update (fs2 LockFileEx on the same file); waits up to a minute for an update in progress.
- `function Get-ReleaseNumber {`: The release number inside a tag: tokevo-v0.1.81, tokevo-stag-v0.1.81 and 0.1.81 all name 0.1.81 (mirrors release_number in commands/update.rs).
- `function Test-ReleaseBinary {`: Run `<exe> --version`; returns an error message, or nothing when it reports the expected release.
- `function Get-BinLinkType {`: Windows makes bin a junction (no administrator rights needed). PowerShell 7 off Windows, where the install end-to-end test runs, has only symlinks.
- `function Set-JunctionTarget {`: Point an existing junction at a new target by replacing its reparse data (FSCTL_SET_REPARSE_POINT), as tokevo-cli/src/commands/update/windows_layout.rs does. Deleting and recreating it would leave a moment with no bin at all.
- `function Test-IsInstallFile {`: Files Tokevo itself puts in a pre-junction bin directory.
- `function Switch-BinDirectory {`: Point bin at the release: retarget the junction, create it, or migrate a bin directory from an older install. Falls back to renaming the (possibly running) exe aside and copying the new one in when bin cannot become a junction yet; a later update migrates it.
- `try {`: In place, like the CLI's updater: bin never stops existing, so a launch meanwhile (or an installer killed here) still finds it.
- `[System.IO.Directory]::Delete($BinDir)`: Symlinks (only off Windows, in the end-to-end test) are recreated.
- `$children = @(Get-ChildItem -LiteralPath $BinDir -Force)`: Windows will not move a directory while a file in it runs, but it does let the running exe itself be renamed, so move the files one by one.
- `if (-not (Get-ChildItem -LiteralPath $legacyDir -Force)) {`: Only once empty: anything still in it is a file we could not put back.
- `if ($movedAside) {`: Only once the original is safely aside: whatever is at $target now is a partial copy (a full disk), never the working binary.
- `Remove-Item -LiteralPath $aside -Force -ErrorAction SilentlyContinue`: Usually fails while the old exe runs; a later update reaps it.
- `function Remove-UnusedReleases {`: Drop releases nothing points at. A release whose exe is still running cannot be deleted; it is skipped and removed by a later update.
- `$cliName = "tokevo"`: Binary name: plain tokevo.exe, or a band's own binary (tokevo-dev.exe / tokevo-stag.exe under %USERPROFILE%\.tokevo-\<band>\bin) when the release source publishes one. See tokevo-cli/src/band.rs.
- `$expectedHash = $manifest."sha256_$binaryName"`: Checksum the manifest publishes as `sha256_<binary>`. A manifest entry always carries one, so its absence means no such binary is published.
- `$installRoot = Join-Path $env:USERPROFILE $configDirName`: Layout (see tokevo-cli/src/commands/update/windows_layout.rs): every release in its own versions\\<release> directory, and bin - the PATH entry - a junction to the current one. A running tokevo.exe can then stay where it is while the junction moves to the new release; Windows refuses to overwrite or delete a running exe.
- `$lock = Lock-Install (Join-Path $installRoot "update.lock")`: The CLI's self-update takes the same lock, so the two never race on bin.
- `$actualHash = (Get-FileHash -Path $tmpPath -Algorithm SHA256).Hash`: Verify before installing. This is the one moment the user is piping a remote script into their shell, so a tampered or truncated download must never be moved into place and run.
- `if ($actualHash -ne $expectedHash) {`: PowerShell's -ne on strings is case-insensitive, which is what we want: Get-FileHash returns upper-case, the manifest lower-case.
- `$releaseName = Get-ReleaseDirName $manifest.version $stamp`: A release directory that already exists may be the running version (a reinstall); never touch it, use a fresh name.
- `if ((Get-BinLinkType) -eq "SymbolicLink") { & chmod +x $releaseExe }`: Off Windows (the end-to-end test) a download is not executable yet.
- `$probeError = Test-ReleaseBinary $releaseExe $manifest.version`: The new binary must run and report the release the manifest promised before anything on PATH changes.
- `$currentPath = [Environment]::GetEnvironmentVariable("PATH", "User")`: Add to user PATH if needed
- `Write-Info "'$cliName' works here now; terminals that were already open need a restart."`: This session already has it (set above); only other, already-open terminals need a restart.
- `Write-Info "Signing in..."`: Run auth flow via the installed binary

## install.sh

Tokevo CLI Installer Downloads the compiled Tokevo CLI binary, verifies its SHA-256 against the release manifest, installs it, and runs initial authentication.

Usage:

```text
curl -fsSL https://raw.githubusercontent.com/locnguyen1986/tokevo/main/tokevo-web/public/install.sh | bash
curl -fsSL http://localhost:3001/install.sh | bash      # a self-hosted web app
```

Where the binary comes from (the "release source": a URL that serves manifest.json and the tokevo-\<os>-\<arch> binaries). In order:

```text
--releases-url <url>      this option
TOKEVO_RELEASES_URL      this environment variable (also read by `tokevo update`)
the default               the latest GitHub Release of locnguyen1986/tokevo
```

Options:

```text
--releases-url <url>      Override the release source (a mirror or internal server)
--api-url <url>           API to sign in to (e.g., http://localhost:8080); the
                          default is the CLI's built-in local stack
```

Environment:

```text
TOKEVO_BAND=dev|stag     Install the `tokevo-dev` / `tokevo-stag` binary
                          published by a custom release source (default: tokevo)
TOKEVO_SKIP_AUTH=1       Install only; do not run `tokevo auth`
```

- `log_detail()  { [[ -n "${TOKEVO_DEBUG:-}" ]] && echo -e "    $1"; return 0; }`: Download details (URLs, hashes) are for debugging, not for a first install: shown only with TOKEVO_DEBUG set.
- `echo "https://github.com/locnguyen1986/tokevo/releases/latest/download" # TOKEVO_INSTALLER_DEFAULT_URL`: Rewritten for the deployment by the web build; a pipe carries no source URL.
- `detect_platform() {`: The caller captures stdout, so what a person must read goes to stderr.
- `file_sha256() {`: SHA-256 of a file, using whichever hasher this machine has: Linux ships sha256sum (coreutils or busybox), macOS ships shasum, and openssl/python3 cover the rest. Empty only if somehow none of the four exist.
- `manifest_sha256() {`: The checksum the manifest publishes for a binary (`sha256_<binary>`), or nothing when the manifest has no entry for it.
- `echo "$1" \`: `|| true`: a manifest without this key makes grep exit non-zero, and the script runs under `set -euo pipefail`.
- `verify_download() {`: Verify the download against the checksum the manifest publishes as `sha256_<binary>`. This is the one moment the user is piping a remote script into a shell, so a tampered or truncated download must not be run.
- `log_error "The manifest publishes no checksum for ${binary_name}."`: Fail closed: a manifest entry always carries the checksum, so a missing one means a broken or tampered manifest.
- `log_error "Cannot verify the download: no SHA-256 tool found."`: Fail closed. The manifest says what this binary must hash to, and installing it unverified is exactly what the check exists to prevent — warning and continuing would make the guarantee decorative.
- `if [[ "$(echo "$actual" | tr 'A-F' 'a-f')" != "$(echo "$expected" | tr 'A-F' 'a-f')" ]]; then`: Lower-case both sides: the manifest may publish either casing.
- `xattr -c "$binary_path" 2>/dev/null || true`: macOS refuses to run a downloaded binary that carries the quarantine attribute, and arm64 requires \*a\* signature, so ad-hoc sign it.

  No entitlements: the Bun build needed a JIT/W^X set (allow-jit, allow-unsigned-executable-memory, disable-executable-page-protection, allow-dyld-environment-variables, disable-library-validation) to run its JavaScript engine. The Rust binary needs none of them, and granting them would weaken the process for nothing.
- `local cli_name="${3:-tokevo}"`: `tokevo` or `tokevo-<band>`: both the asset prefix and the installed file name. Defaults to `tokevo` for callers that pass two args.
- `if echo "$manifest" | grep -qi '<!DOCTYPE\|<html'; then`: Validate manifest is JSON (not an HTML error page)
- `if [[ "$(uname -s)" == "Darwin" ]]; then`: macOS: strip quarantine and ad-hoc sign the downloaded binary
- `local install_dir`: Prefer ~/.local/bin (no sudo), /usr/local/bin if root
- `if [[ ":$PATH:" != *":${install_dir}:"* ]]; then`: Add to PATH if needed
- `log_warning "Open a new terminal, or run this, before using '${cli_name}' here:"`: `curl | bash` runs in a child shell, so the export above never reaches the terminal the user typed into: say how to get the command there.
- `local releases_url`: Resolve the release source
- `local cli_name="tokevo"`: Binary name: plain `tokevo`, or a band's own binary (see tokevo-cli/src/band.rs) when the release source publishes one.
- `local platform`: Detect platform and download binary
- `log_info "Signing in..."`: Run auth flow via the installed binary
