#!/usr/bin/env bash
set -euo pipefail
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
source "$SCRIPT_DIR/../helpers/test-framework.sh"

if ! require_binary; then
  skip "binary not found" "build first"
  summary
fi

suite "Auth — Help"

AUTH_HELP=$(run_tokevo auth --help)
assert_contains "$AUTH_HELP" "Authenticate" "auth --help shows description"
assert_contains "$AUTH_HELP" "--api-url" "auth --help lists --api-url option"

suite "Auth — Source Validation"

AUTH_SRC=$(cat "$CLI_DIR/src/commands/auth.rs" "$CLI_DIR/src/login.rs")

assert_contains "$AUTH_SRC" "pkce" "auth imports pkce module"
assert_contains "$AUTH_SRC" "decode_jwt_payload" "auth decodes JWT"

assert_contains "$AUTH_SRC" "migrate_config" "auth triggers config migration"
assert_contains "$AUTH_SRC" "config_exists" "auth checks if config exists"

assert_contains "$AUTH_SRC" "api_url" "auth supports --api-url flag"
assert_contains "$AUTH_SRC" "TOKEVO_BASE_URL" "auth reads TOKEVO_BASE_URL env"
assert_contains "$AUTH_SRC" "resolve_urls" "auth uses URL resolver"

assert_contains "$AUTH_SRC" "readiness::check" "auth runs the readiness check"
assert_not_contains "$AUTH_SRC" "Select a default model" "auth does not ask for a default model"
assert_not_contains "$AUTH_SRC" "current_exe()" "auth does not re-run itself to launch an agent"
assert_contains "$AUTH_SRC" "getting-started/coding-agents" "auth links the coding-agent guides"

suite "Auth — Config Migration Output"

assert_contains "$AUTH_SRC" "Migrated existing config" "auth shows migration message"
assert_contains "$AUTH_SRC" "api_endpoint" "migration shows api_endpoint changes"

suite "Auth — Auth Without Config (Error Handling)"

AUTH_OUT=$(safe_timeout 5 "$TOKEVO_BIN" auth --api-url "http://localhost:99999" </dev/null 2>&1) || true
assert_not_contains "$AUTH_OUT" "TypeError" "auth does not throw TypeError"
assert_not_contains "$AUTH_OUT" "undefined is not" "auth handles missing config gracefully"

suite "Auth — PKCE Module"

PKCE_SRC=$(cat "$CLI_DIR/src/login.rs")
assert_contains "$PKCE_SRC" "decode_jwt_payload" "pkce exports decode_jwt_payload"

suite "Auth — URL Resolver"

URL_SRC=$(cat "$CLI_DIR/src/urls.rs")
assert_contains "$URL_SRC" "resolve_urls" "url-resolver exports resolve_urls"

summary
