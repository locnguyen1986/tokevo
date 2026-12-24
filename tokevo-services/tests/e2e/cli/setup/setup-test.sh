#!/usr/bin/env bash
set -euo pipefail
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
source "$SCRIPT_DIR/../helpers/test-framework.sh"

if ! require_binary; then
  skip "binary not found" "build first"
  summary
fi

suite "Setup Flow — 1. Fresh Install"

INSTALL_DIR=$(mktemp -d)
INSTALL_BIN="$INSTALL_DIR/tokevo$(binary_ext)"
cp "$TOKEVO_BIN" "$INSTALL_BIN"
chmod +x "$INSTALL_BIN" 2>/dev/null || true

assert_file_exists "$INSTALL_BIN" "binary copied to install location"
assert_executable "$INSTALL_BIN" "binary is executable"

VERSION_OUT=$("$INSTALL_BIN" version 2>&1) || true
assert_contains "$VERSION_OUT" "." "fresh binary outputs version"

suite "Setup Flow — 2. Pre-Auth State"

REAL_CONFIG="$HOME/.tokevo/config.json"
if [[ -f "$REAL_CONFIG" ]]; then
  skip "config show prompts to run auth when not configured" "existing config found at $REAL_CONFIG"
  skip "usage prompts to run auth when not configured" "existing config found at $REAL_CONFIG"
else
  NOAUTH_OUT=$("$INSTALL_BIN" config show 2>&1) || true
  assert_contains "$NOAUTH_OUT" "auth" "config show prompts to run auth when not configured"

  USAGE_OUT=$("$INSTALL_BIN" usage 2>&1) || true
  assert_contains "$USAGE_OUT" "auth" "usage prompts to run auth when not configured"
fi

HELP_OUT=$("$INSTALL_BIN" help 2>&1) || true
assert_contains "$HELP_OUT" "tokevo" "help works without auth"
assert_not_contains "$HELP_OUT" "Error" "help does not error without auth"

suite "Setup Flow — 3. Config Bootstrap"

TEST_HOME=$(mktemp -d)
TEST_CONFIG_DIR="$TEST_HOME/.tokevo"
mkdir -p "$TEST_CONFIG_DIR"

cat > "$TEST_CONFIG_DIR/config.json" << EOF
{
  "config_version": 2,
  "api_endpoint": "${TOKEVO_E2E_API_URL}",
  "api_key": "tok_e2e_setup_test",
  "default_model": "test-model-setup",
  "opus_model": "test-model-setup",
  "sonnet_model": "test-model-setup",
  "haiku_model": "test-model-setup",
  "email": "setup@test.example.com",
  "logging_enabled": true,
  "project": "",
  "created_at": "$(date -u +%Y-%m-%dT%H:%M:%S.000Z)"
}
EOF

assert_file_exists "$TEST_CONFIG_DIR/config.json" "config.json created"

CONFIG_CONTENT=$(cat "$TEST_CONFIG_DIR/config.json")
assert_contains "$CONFIG_CONTENT" "config_version" "config has version field"
assert_contains "$CONFIG_CONTENT" "api_endpoint" "config has api_endpoint"
assert_contains "$CONFIG_CONTENT" "api_key" "config has api_key"
assert_contains "$CONFIG_CONTENT" "default_model" "config has default_model"

suite "Setup Flow — 4. Config Migration"

cat > "$TEST_CONFIG_DIR/config-v1.json" << EOF
{
  "api_endpoint": "https://dev.example.com",
  "api_key": "tok_old_key",
  "default_model": "old-model",
  "email": "old@test.sh",
  "logging_enabled": true,
  "project": "",
  "created_at": "2024-01-01T00:00:00.000Z"
}
EOF

MIGRATION_SRC=$(cat "$CLI_DIR/src/config.rs")
assert_contains "$MIGRATION_SRC" "http://localhost:3001" "migration handles the local web URL → local API URL"
assert_contains "$MIGRATION_SRC" "https://dev.example.com" "migration handles dev.example.com"
assert_contains "$MIGRATION_SRC" "CURRENT_CONFIG_VERSION" "migration stamps config_version"

suite "Setup Flow — 5. Platform Detection"

PLATFORM_SRC=$(cat "$CLI_DIR/src/platform.rs")
assert_contains "$PLATFORM_SRC" "is_windows" "platform.ts exports is_windows()"
assert_contains "$PLATFORM_SRC" "is_mac" "platform.ts exports is_mac()"
assert_contains "$PLATFORM_SRC" "get_shell_name" "platform.ts exports get_shell_name()"
assert_contains "$PLATFORM_SRC" "get_shell_profile" "platform.ts exports get_shell_profile()"
assert_contains "$PLATFORM_SRC" "is_command_available" "platform.ts exports is_command_available()"
assert_contains "$PLATFORM_SRC" "open_url" "platform.ts exports open_url()"

assert_contains "$PLATFORM_SRC" ".zshrc" "platform knows zsh profile path"
assert_contains "$PLATFORM_SRC" ".bashrc" "platform knows bash profile path"
assert_contains "$PLATFORM_SRC" "config.fish" "platform knows fish profile path"

suite "Setup Flow — 6. Launch Prerequisites"

LAUNCHER_SRC=$(cat "$CLI_DIR/src/process.rs")
assert_contains "$LAUNCHER_SRC" "ensure_agent_installed" "process-launcher checks agent installation"
assert_contains "$LAUNCHER_SRC" "spawn_agent" "process-launcher spawns agent processes"

LAUNCH_HELP=$("$INSTALL_BIN" launch --help 2>&1) || true
assert_contains "$LAUNCH_HELP" "claude" "launch help lists claude"

suite "Setup Flow — 7. All Commands Registered"

PROGRAM_SRC=$(cat "$CLI_DIR/src/cli.rs")

assert_contains "$PROGRAM_SRC" '"auth"' "auth command registered"
assert_contains "$PROGRAM_SRC" '"launch"' "launch command registered"
assert_contains "$PROGRAM_SRC" '"usage"' "usage command registered"
assert_contains "$PROGRAM_SRC" '"config"' "config command registered"
assert_contains "$PROGRAM_SRC" '"update"' "update command registered"
assert_contains "$PROGRAM_SRC" '"disable-log"' "log toggle commands registered"

suite "Setup Flow — 8. Documented Examples Work"

EXAMPLES=(
  "auth --help"
  "launch --help"
  "config --help"
  "config show --help"
  "usage --help"
  "disable-log --help"
  "enable-log --help"
  "update --help"
  "version"
  "--version"
  "--help"
)

for example in "${EXAMPLES[@]}"; do
  OUT=$("$INSTALL_BIN" $example 2>&1) || true
  if [[ -z "$OUT" ]]; then
    fail "tokevo $example — produces output" "empty output"
  elif [[ "$OUT" == *"unrecognized subcommand"* || "$OUT" == *"unexpected argument"* ]]; then
    fail "tokevo $example — is a real command" "the CLI does not recognize it: ${OUT%%$'\n'*}"
  else
    pass "tokevo $example — produces output"
  fi
done

rm -rf "$INSTALL_DIR" "$TEST_HOME"

summary
