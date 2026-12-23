# tokevo-services/tests/e2e/cli/helpers

## mock-api-server.mjs

mock-api-server.mjs — Lightweight mock Tokevo API for E2E CLI tests

Serves the minimum endpoints needed to test the CLI auth + commands without a real backend or browser.

Endpoints:

```text
GET  /auth/me           → user info
POST /auth/api-keys     → create API key
GET  /v1/models         → model list
GET  /v1/usage/me       → usage stats
GET  /v1/usage/limits/current → usage limit status
POST /auth/validate-api-key → validate key
GET  /health            → health check
```

Usage:

```text
node mock-api-server.mjs [port]       # default port 18932
MOCK_PORT=9999 node mock-api-server.mjs
```

Environment:

```text
MOCK_PORT     — port to listen on (default: 18932)
MOCK_API_KEY  — accepted API key (default: "tok_e2e_mock_key")
MOCK_EMAIL    — user email (default: "e2e@test.example.com")
```

Print machine-readable startup line for test scripts to detect

### `MOCK_ACCESS_TOKEN`

A valid-looking JWT with base64url-encoded segments Header: {"alg":"HS256","typ":"JWT"} Payload: {"sub":"e2e-user","email":"e2e@test.example.com","preferred_username":"e2e-user","iat":1700000000,"exp":2700000000}

### `server`

- `if (path === "/health") {`: Health check (no auth)
- `if (method === "POST" && path === "/v1/workload-runs") {`: Workload-run lifecycle used by the CLI orchestration boundary.
- `if (method === "POST" && path === "/auth/api-keys") {`: POST /auth/api-keys
- `if (method === "POST" && path === "/auth/validate-api-key") {`: POST /auth/validate-api-key
- `return json(res, 200, { data: MOCK_MODELS }, { "x-tokevo-native-claude-routing": "configured" });`: `tokevo launch claude` refuses to start unless the server says native Claude routing is configured (src/claude/routing.rs), so say so.
- `if (method === "GET" && path === "/v1/usage/limits/current") {`: GET /v1/usage/limits/current

Anthropic Messages API mock

- `if (method === "POST" && path === "/v1/messages") {`: POST /v1/messages — Anthropic native format (used by `tokevo run claude`)
- `if (req.headers["x-simulate-rate-limit"] === "true") {`: Simulate rate limit if requested via header
- `res.setHeader("X-Pool-Source", "own");`: Return Anthropic-format response with pool source header

## test-framework.sh

- `set -euo pipefail`: test-framework.sh — Lightweight bash test framework for Tokevo E2E
- `if [[ -n "${TOKEVO_E2E_CONFIG_DIR:-}" ]]; then`: Isolated test config Hermetic HOME — this must come before anything runs the binary.

  The CLI always reads $HOME/.tokevo, so pointing TOKEVO_E2E_CONFIG_DIR somewhere else bought no isolation on its own: any test that ran a mutating command (auth, config claude, the log toggles) wrote the developer's real ~/.tokevo. And `--api-url` cannot make a run network-safe either, because the URL resolver maps every loopback address to the local gateway and everything else to dev/prod — so a "should be unreachable" endpoint happily completes a real login against a local stack and overwrites real credentials. Isolation has to come from HOME.
- `TOKEVO_E2E_HOME="$(cd "$TOKEVO_E2E_HOME" && pwd)"`: Absolutise: a relative TOKEVO_E2E_CONFIG_DIR leaves dirname returning ".", and a relative HOME would follow the cwd if a test ever changed directory.
- `if [[ "$TOKEVO_E2E_HOME" == "$(cd "$TOKEVO_E2E_REAL_HOME" 2>/dev/null && pwd)" ]]; then`: Refuse to sandbox onto the real home. The variable's previous documented default was $HOME/.tokevo-test, so a caller following the old docs would land TOKEVO_E2E_HOME exactly on $HOME, the export below would be a no-op, and the mutating suites would write the developer's real ~/.tokevo — the very thing this block exists to prevent. Fall back to a fresh temp dir and say so, rather than failing a run that used to work.
- `export TOKEVO_DISABLE_AUTO_UPDATE=1`: Never let a test run mutate the machine: no transparent CLI self-update before launches, and no Claude Code install reconciliation (launches use whatever `claude` is already on PATH).
- `export USERPROFILE="$(cygpath -w "$HOME")"`: Native Windows Rust reads USERPROFILE before HOME. Keep both isolated.
- `if [[ -n "${TOKEVO_E2E_BINARY:-}" ]]; then`: Binary path — auto-detect or override
- `binary_ext() {`: Helper: get the .exe suffix on Windows
- `safe_timeout() {`: Helper: run a command with timeout (MINGW-safe) Usage: safe_timeout \<seconds> \<command> [args...]
- `"$@" &`: timeout(1) sends POSIX signals that don't kill Windows .exe reliably
- `assert_eq() {`: assert_eq \<expected> \<actual> \<test_name>
- `assert_contains() {`: assert_contains \<haystack> \<needle> \<test_name>
- `assert_not_contains() {`: assert_not_contains \<haystack> \<needle> \<test_name>
- `assert_file_exists() {`: assert_file_exists \<path> \<test_name>
- `assert_dir_exists() {`: assert_dir_exists \<path> \<test_name>
- `assert_exit_code() {`: assert_exit_code \<expected_code> \<test_name> \<command...>
- `assert_executable() {`: assert_executable \<path> \<test_name>
- `run_tokevo() {`: run_tokevo \<args...> — run binary and capture output
- `run_tokevo_rc() {`: run_tokevo_rc \<args...> — run binary and return exit code
- `require_live() {`: require_live — skip test if live API tests are disabled
- `require_binary() {`: require_binary — skip test if binary not found
- `setup_test_config() {`: setup_test_config — create isolated test config
- `cleanup_test_config() {`: cleanup_test_config — remove isolated test config

Mock API Server helpers

- `start_mock_api_server() {`: start_mock_api_server [port]
- `MOCK_PORT="$port" MOCK_API_KEY="$MOCK_API_KEY" MOCK_EMAIL="$MOCK_API_EMAIL" \`: Start node mock server in background
- `local ready=false`: Wait for server to be ready (up to 10 seconds)
- `if ! kill -0 "$MOCK_SERVER_PID" 2>/dev/null; then`: Check if process died
- `sleep 0.2`: Read startup line for the mock token
- `stop_mock_api_server() {`: stop_mock_api_server
- `setup_mock_auth_config() {`: setup_mock_auth_config [config_dir] Creates a config.json pointing at the mock API server
- `run_tokevo_with_mock_auth() {`: run_tokevo_with_mock_auth \<config_dir> \<args...> Runs the tokevo binary with HOME pointing to an isolated config
- `summary() {`: summary — print results and exit with appropriate code
