#!/usr/bin/env bash
# ──────────────────────────────────────────────────────────────────────
# log-toggle-test.sh — Verify tokevo enable-log / disable-log (macOS/Linux)
# ──────────────────────────────────────────────────────────────────────
set -euo pipefail
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
source "$SCRIPT_DIR/../helpers/test-framework.sh"

if ! require_binary; then
  skip "binary not found" "build first"
  summary
fi

suite "Log Toggle — Help"

DISABLE_HELP=$(run_tokevo disable-log --help)
assert_contains "$DISABLE_HELP" "does not act on this header" "disable-log --help says what the header does not do"
assert_contains "$DISABLE_HELP" "--no-capture" "disable-log --help names the capture switch"
assert_contains "$DISABLE_HELP" "--permanent" "disable-log has --permanent option"

ENABLE_HELP=$(run_tokevo enable-log --help)
assert_contains "$ENABLE_HELP" "Stop sending" "enable-log --help shows description"

suite "Log Toggle — Saved choice"

FAKE_HOME=$(mktemp -d)
trap 'rm -rf "$FAKE_HOME"' EXIT
mkdir -p "$FAKE_HOME/.tokevo"
cat > "$FAKE_HOME/.tokevo/config.json" <<'JSON'
{"config_version":5,"api_endpoint":"http://127.0.0.1:1","api_key":"tok_e2e_log","default_model":"m","email":"e2e@test","logging_enabled": true,"created_at":"2026-01-01T00:00:00.000Z"}
JSON
toggle() { HOME="$FAKE_HOME" run_tokevo "$@" 2>&1; }
saved() { cat "$FAKE_HOME/.tokevo/config.json"; }

OUT=$(toggle disable-log --session)
assert_contains "$OUT" "--session has no effect" "--session says it does nothing"
assert_contains "$(saved)" '"logging_enabled": true' "--session changes nothing"

OUT=$(toggle disable-log --permanent)
assert_contains "$OUT" "does not act on this header" "disable-log says the server records anyway"
assert_contains "$(saved)" '"logging_enabled": false' "disable-log saves the choice"

toggle enable-log > /dev/null
assert_contains "$(saved)" '"logging_enabled": true' "enable-log undoes it"

summary
