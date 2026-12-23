# tokevo-services/tests/e2e/cli/setup

## setup-test.sh

- `set -euo pipefail`: setup-test.sh - Full setup flow verification (macOS/Linux) Tests the complete user journey: install -> auth -> config -> launch
- `VERSION_OUT=$("$INSTALL_BIN" version 2>&1) || true`: Fresh binary should output version
- `REAL_CONFIG="$HOME/.tokevo/config.json"`: These tests only apply when no real config exists on the machine
- `NOAUTH_OUT=$("$INSTALL_BIN" config show 2>&1) || true`: Commands that require auth should fail gracefully
- `HELP_OUT=$("$INSTALL_BIN" help 2>&1) || true`: Help should always work, even without auth
- `TEST_HOME=$(mktemp -d)`: Simulate a config being written (as auth would do)
- `cat > "$TEST_CONFIG_DIR/config-v1.json" << EOF`: Create a v1-style config with old endpoint
- `MIGRATION_SRC=$(cat "$CLI_DIR/src/config.rs")`: Verify the migration source handles this
- `LAUNCHER_SRC=$(cat "$CLI_DIR/src/process.rs")`: Verify agent installation checks
- `LAUNCH_HELP=$("$INSTALL_BIN" launch --help 2>&1) || true`: Launch command should list supported agents
- `assert_contains "$PROGRAM_SRC" '"auth"' "auth command registered"`: Every command from the docs must be registered
- `EXAMPLES=(`: All examples from the docs should at minimum show help without crashing
- `if [[ -z "$OUT" ]]; then`: Non-empty is not enough: clap prints a perfectly non-empty error for a command that does not exist, which is how help checks for four commands that no longer exist kept "passing" here. A documented example has to actually be recognized.
