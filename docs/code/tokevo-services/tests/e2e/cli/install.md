# tokevo-services/tests/e2e/cli/install

## install-test.sh

- `set -euo pipefail`: install-test.sh — Verify Tokevo CLI install flow (macOS/Linux)
- `TOKEVO_HOME="$HOME/.tokevo"`: Tokevo expects ~/.tokevo — verify installer would create it
- `EXPECTED_INSTALL_DIR="$HOME/.local/bin"`: The update command installs to ~/.local/bin on Linux/macOS
- `SOURCE_UPDATE=$(cat "$CLI_DIR/src/commands/update.rs")`: Check the install dir convention from update.ts
- `assert_contains "$SOURCE_UPDATE" "set_permissions" "update.ts sets executable permission (set_permissions)"`: Verify chmod for non-Windows
- `assert_not_contains "$SOURCE_INSTALL" "com.apple.security.cs.allow-jit" "install.sh no longer grants Bun JI...`: The Bun build needed a JIT/W^X entitlement set; the Rust binary must be signed plainly, so assert those entitlements are \*gone\* from both the installer and the CLI's own updater.
- `assert_contains "$SOURCE_INSTALL" "sha256_" "install.sh reads the manifest checksum"`: The manifest publishes sha256_\<binary>; the installer must verify the reassembled download before moving it into place. This is the one moment the user is piping a remote script into a shell.

The assertions above read install.sh as text. This suite actually runs it against a mock release source served over file:// — curl treats it like any other URL — so the download, checksum decision and install are exercised for real, in a throwaway HOME. Without this, a refactor could keep every string the greps look for while breaking the behaviour they stand for.

- `file_sha256_for_test() {`: The same four-hasher ladder install.sh itself walks, so the suite runs wherever the installer does. Empty only if none of the four exist, which the caller treats as "cannot run this suite" rather than a failure: an empty checksum would fail install.sh's 64-hex grep and make the good-download assertions misreport.
- `PAYLOAD="$CDN_DIR/payload"`: A stand-in for the release binary. install.sh finishes by running `tokevo auth`, so make that instantaneous and harmless.
- `for name in tokevo-linux-x64 tokevo-linux-arm64 tokevo-darwin-x64 tokevo-darwin-arm64; do`: Publish the payload under every name install.sh may ask for, so the suite runs on whatever platform the runner is.
- `write_mock_manifest() {`: $1 = the sha to advertise, or "none" to publish no checksum at all.
- `FAKE_HOME=""`: Runs install.sh in a throwaway HOME and echoes its output. install.sh ends with `tokevo auth </dev/tty`, which fails on a runner with no controlling terminal — that is after the install, so the exit code is not the signal here; what landed in HOME is.

  FAKE_HOME is rotated by its own function because the caller reads the output with $(...), and an assignment made inside that subshell would never reach the assertions below.
- `write_mock_manifest none`: A manifest entry always carries its checksum; one without it is refused.
- `PS1_SKIP_REASON=""`: install.ps1 is the Windows install path, and nothing anywhere executed it: there is no Windows job in tokevo-cli-ci, so its only coverage was the source greps above. A wrong property lookup in the checksum block would have shipped. Run it for real the same way install.sh is run — except PowerShell rejects file:// URIs ("The 'file' scheme is not supported"), so this one needs a local HTTP server.

  pwsh on Linux/macOS runs the script fine; the parts of install.ps1 that are genuinely Windows-only (the user PATH registry write) are no-ops off Windows and come after the checksum decision this suite is about.
- `printf '#!/bin/sh\n[ "$1" = --version ] && echo 0.0.0-test\nexit 0\n' > "$PS_CDN/payload"`: install.ps1 checks the new binary's --version against the manifest, then finishes by running it for auth; make both instant and harmless.
- `PS_PORT_FILE=$(mktemp)`: Bind port 0 so concurrent runs cannot collide, and report what we got.
- `PS_HOME=""`: install.ps1 installs to $USERPROFILE\.tokevo\versions\\<release>, with bin a link to it, so bin\tokevo.exe is the installed binary. Rotated in its own function because the caller reads output with $(...), where an assignment made in that subshell would not survive.
- `new_ps_home`: An install from before the versioned layout: bin is a real directory holding the exe and an npm-era wrapper. It is migrated, not overwritten.
- `write_ps_manifest "$PS_SHA"`: A binary that does not report the promised release is never linked.
- `write_ps_manifest none`: A manifest without a checksum entry publishes no binary.
- `PATH_TOKEVO=$(command -v tokevo 2>/dev/null || true)`: If a `tokevo` on PATH is the binary under test, verify it runs from PATH. Asserting on whatever else happens to be named `tokevo` makes this suite depend on unrelated host state (a stale global install, or another tool of the same name), so that case is skipped rather than failed.
- `HELP_OUT=$("$INSTALL_BIN" help 2>&1) || true`: Verify the update command exists in the binary
- `UPDATE_HELP=$("$INSTALL_BIN" update --help 2>&1) || true`: Verify update command help
- `TEST_CONFIG_DIR="$TOKEVO_E2E_CONFIG_DIR"`: Simulate: create config, re-install, verify config untouched
- `cp "$TOKEVO_BIN" "$INSTALL_BIN"`: Simulate re-install (copy binary again)
