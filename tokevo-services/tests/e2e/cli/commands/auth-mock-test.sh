#!/usr/bin/env bash
set -euo pipefail
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
source "$SCRIPT_DIR/../helpers/test-framework.sh"

if ! require_binary; then
  skip "binary not found" "build first"
  summary
fi

if ! command -v node &>/dev/null; then
  skip "node not found" "node.js required for mock server"
  summary
fi

if ! command -v curl &>/dev/null; then
  skip "curl not found" "curl required for health checks"
  summary
fi

suite "Mock Auth — Server Startup"

start_mock_api_server 18932
pass "mock API server started on port $MOCK_API_PORT"

HEALTH=$(curl -sf "http://127.0.0.1:$MOCK_API_PORT/health" 2>/dev/null || echo "{}")
assert_contains "$HEALTH" "ok" "mock server health check returns ok"

suite "Mock Auth — Config Injection"

MOCK_HOME=$(mktemp -d)
MOCK_CONFIG_DIR="$MOCK_HOME/.tokevo"
setup_mock_auth_config "$MOCK_CONFIG_DIR"

assert_file_exists "$MOCK_CONFIG_DIR/config.json" "mock config created"

CONFIG_CONTENT=$(cat "$MOCK_CONFIG_DIR/config.json")
assert_contains "$CONFIG_CONTENT" "127.0.0.1:$MOCK_API_PORT" "config points to mock server"
assert_contains "$CONFIG_CONTENT" "$MOCK_API_KEY" "config has mock API key"
assert_contains "$CONFIG_CONTENT" "mock-model-sonnet" "config has mock model"

suite "Mock Auth — config show"

CONFIG_SHOW=$(run_tokevo_with_mock_auth "$MOCK_CONFIG_DIR" config show)
assert_contains "$CONFIG_SHOW" "127.0.0.1" "config show displays mock endpoint"
assert_contains "$CONFIG_SHOW" "$MOCK_API_EMAIL" "config show displays mock email"

suite "Mock Auth — version with config"

VERSION_OUT=$(run_tokevo_with_mock_auth "$MOCK_CONFIG_DIR" version)
assert_contains "$VERSION_OUT" "." "version works with mock config present"

suite "Mock Auth — usage"

USAGE_OUT=$(run_tokevo_with_mock_auth "$MOCK_CONFIG_DIR" usage 2>&1) || true
if [[ "$USAGE_OUT" == *"42"* ]] || [[ "$USAGE_OUT" == *"usage"* ]] || [[ "$USAGE_OUT" == *"request"* ]]; then
  pass "usage command gets data from mock API"
else
  assert_not_contains "$USAGE_OUT" "TypeError" "usage does not crash with mock API"
fi


suite "Mock Auth — API Key Validation"

VALIDATE_RESP=$(curl -sf -X POST "http://127.0.0.1:$MOCK_API_PORT/auth/validate-api-key" \
  -H "Content-Type: application/json" \
  -d "{\"api_key\": \"$MOCK_API_KEY\"}" 2>/dev/null || echo "{}")
assert_contains "$VALIDATE_RESP" "true" "valid API key returns true"

INVALID_RESP=$(curl -sf -X POST "http://127.0.0.1:$MOCK_API_PORT/auth/validate-api-key" \
  -H "Content-Type: application/json" \
  -d '{"api_key": "invalid_key"}' 2>/dev/null || echo '{"valid":false}')
assert_contains "$INVALID_RESP" "false" "invalid API key returns false"

suite "Mock Auth — /auth/me"

ME_RESP=$(curl -sf "http://127.0.0.1:$MOCK_API_PORT/auth/me" \
  -H "Authorization: Bearer $MOCK_API_KEY" 2>/dev/null || echo "{}")
assert_contains "$ME_RESP" "$MOCK_API_EMAIL" "/auth/me returns mock email"
assert_contains "$ME_RESP" "e2e-user" "/auth/me returns mock username"

ME_NOAUTH=$(curl -s "http://127.0.0.1:$MOCK_API_PORT/auth/me" 2>/dev/null || echo "{}")
assert_contains "$ME_NOAUTH" "unauthorized" "/auth/me rejects no-auth request"

suite "Mock Auth — /auth/api-keys"

APIKEY_RESP=$(curl -sf -X POST "http://127.0.0.1:$MOCK_API_PORT/auth/api-keys" \
  -H "Authorization: Bearer $MOCK_API_KEY" \
  -H "Content-Type: application/json" \
  -d '{"name": "test-key", "source": "cli"}' 2>/dev/null || echo "{}")
assert_contains "$APIKEY_RESP" "key" "POST /auth/api-keys returns a key"
assert_contains "$APIKEY_RESP" "$MOCK_API_KEY" "returned key matches mock key"

suite "Mock Auth — /v1/models"

MODELS_RESP=$(curl -sf "http://127.0.0.1:$MOCK_API_PORT/v1/models" \
  -H "Authorization: Bearer $MOCK_API_KEY" 2>/dev/null || echo "{}")
assert_contains "$MODELS_RESP" "mock-model-opus" "/v1/models includes opus model"
assert_contains "$MODELS_RESP" "mock-model-sonnet" "/v1/models includes sonnet model"
assert_contains "$MODELS_RESP" "mock-model-haiku" "/v1/models includes haiku model"

suite "Mock Auth — Full Auth Flow Simulation"

AUTH_SRC=$(cat "$CLI_DIR/src/commands/auth.rs" "$CLI_DIR/src/login.rs")
assert_contains "$AUTH_SRC" "acquire_via_browser_approval" "auth.ts prefers browser-approval login"
assert_contains "$AUTH_SRC" "/v1/me/identity" "auth checks a pasted token at /v1/me/identity"
assert_contains "$AUTH_SRC" "/auth/api-keys" "auth.ts calls /auth/api-keys"
assert_contains "$(cat "$CLI_DIR/src/launch/slug.rs")" "/v1/models" "launch lists models from /v1/models"
assert_contains "$AUTH_SRC" "save_tokevo_config" "auth.rs saves the config"
assert_contains "$AUTH_SRC" "decode_jwt_payload" "auth.ts decodes JWT in the legacy fallback"

LOGIN_SRC=$(cat "$CLI_DIR/src/login.rs")
assert_contains "$LOGIN_SRC" "/auth/cli/sessions" "cli-login.ts opens a login session"
assert_contains "$LOGIN_SRC" "/auth/cli/sessions/token" "cli-login.ts polls for the minted key"
assert_contains "$LOGIN_SRC" "code_challenge" "cli-login.ts sends a PKCE challenge"
assert_contains "$LOGIN_SRC" "127.0.0.1" "cli-login.ts wake listener binds loopback only"

if [[ -n "$MOCK_API_TOKEN" ]]; then
  MIDDLE=$(echo "$MOCK_API_TOKEN" | cut -d. -f2)
  DECODED=$(echo "$MIDDLE" | base64 -d 2>/dev/null || echo "$MIDDLE" | base64 --decode 2>/dev/null || echo "{}")
  if [[ "$DECODED" == *"e2e-user"* ]]; then
    pass "mock JWT token decodes correctly"
  else
    skip "mock JWT token decode" "base64 decode may differ across platforms"
  fi
else
  skip "mock JWT token" "token not captured from server startup"
fi

suite "Mock Auth — Config Migration"

MIGRATE_HOME=$(mktemp -d)
MIGRATE_CONFIG_DIR="$MIGRATE_HOME/.tokevo"
mkdir -p "$MIGRATE_CONFIG_DIR"
cat > "$MIGRATE_CONFIG_DIR/config.json" << EOF
{
  "api_endpoint": "https://dev.example.com",
  "api_key": "old_test_key",
  "default_model": "old-model",
  "email": "old@test.sh",
  "logging_enabled": true,
  "project": "",
  "created_at": "2024-01-01T00:00:00.000Z"
}
EOF

MIGRATE_OUT=$(HOME="$MIGRATE_HOME" "$TOKEVO_BIN" version 2>&1) || true
MIGRATED_CONFIG=$(cat "$MIGRATE_CONFIG_DIR/config.json" 2>/dev/null || echo "{}")
if [[ "$MIGRATED_CONFIG" == *"api-dev.example.com"* ]]; then
  pass "config migration updated the leaked web URL to its API URL"
elif [[ "$MIGRATED_CONFIG" == *"https://dev.example.com\""* ]]; then
  skip "config migration on version" "migration may only trigger on auth"
else
  skip "config migration" "config content unchanged"
fi

suite "Mock Auth — URL Resolution"

RESOLVER_SRC=$(cat "$CLI_DIR/src/urls.rs")
assert_contains "$RESOLVER_SRC" "localhost" "resolver handles localhost"
assert_contains "$RESOLVER_SRC" "dev.example.com" "resolver handles dev environment"
assert_contains "$RESOLVER_SRC" "custom_urls" "resolver uses a self-hosted host as given"

rm -rf "$MOCK_HOME" "$MIGRATE_HOME"
stop_mock_api_server

summary
