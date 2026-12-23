# tokevo-services/tests/e2e/cli/commands

## auth-mock-test.sh

- `set -euo pipefail`: auth-mock-test.sh — Test CLI auth flow with mock API (no browser)

  This test verifies the full auth pipeline by running a local mock API server that responds to /auth/me, /auth/api-keys, /v1/models, etc. No browser or real credentials are needed.

Start Mock API Server

Test: Config injection with mock endpoint

Test: config show with mock auth

Test: version (no auth needed, but config present)

Test: usage with mock API

- `if [[ "$USAGE_OUT" == *"42"* ]] || [[ "$USAGE_OUT" == *"usage"* ]] || [[ "$USAGE_OUT" == *"request"* ]]; then`: Usage command calls /v1/usage/me — mock server responds with data
- `assert_not_contains "$USAGE_OUT" "TypeError" "usage does not crash with mock API"`: May show different format but should not crash

Test: Mock API key validation endpoint

Test: Mock /auth/me endpoint

Test: Mock /auth/api-keys endpoint

Test: Mock /v1/models endpoint

Test: Full auth flow simulation

The actual `tokevo auth` requires a browser approval (or, on servers that predate the flow, interactive token paste). We verify the building blocks work with mock:

1. /auth/cli/sessions opens a browser-approval session (preferred path)
2. /auth/me validates a pasted token (legacy fallback)
3. /auth/api-keys creates a key (legacy fallback)
4. /v1/models returns models
5. Config is written correctly

- `AUTH_SRC=$(cat "$CLI_DIR/src/commands/auth.rs" "$CLI_DIR/src/login.rs")`: Verify source handles all steps
- `if [[ -n "$MOCK_API_TOKEN" ]]; then`: Verify JWT decode works with our mock token
- `MIDDLE=$(echo "$MOCK_API_TOKEN" | cut -d. -f2)`: The token middle segment should be base64url-encoded JSON
- `DECODED=$(echo "$MIDDLE" | base64 -d 2>/dev/null || echo "$MIDDLE" | base64 --decode 2>/dev/null || echo "{}")`: Decode (add padding if needed)

Test: Config migration with mock endpoint

- `MIGRATE_HOME=$(mktemp -d)`: Create an old-style config whose api_endpoint is the leaked web URL
- `MIGRATE_OUT=$(HOME="$MIGRATE_HOME" "$TOKEVO_BIN" version 2>&1) || true`: Run any command — should trigger migration
- `MIGRATED_CONFIG=$(cat "$MIGRATE_CONFIG_DIR/config.json" 2>/dev/null || echo "{}")`: Check if config was migrated
- `skip "config migration on version" "migration may only trigger on auth"`: Migration may only happen on auth command

Test: URL resolver with different base URLs

## auth-test.sh

- `set -euo pipefail`: auth-test.sh — Verify tokevo auth command (macOS/Linux)
- `assert_contains "$AUTH_SRC" "pkce" "auth imports pkce module"`: Verify auth uses PKCE flow
- `assert_contains "$AUTH_SRC" "migrate_config" "auth triggers config migration"`: Verify config migration on auth
- `assert_contains "$AUTH_SRC" "api_url" "auth supports --api-url flag"`: Verify URL resolution chain: flag > env > config > defaults
- `assert_contains "$AUTH_SRC" "readiness::check" "auth runs the readiness check"`: Login no longer asks for a default model (agents that need one ask at first launch); it checks readiness instead: models, credits, Claude Code.
- `assert_not_contains "$AUTH_SRC" "current_exe()" "auth does not re-run itself to launch an agent"`: Login ends with a guide and never starts an agent: a child launched from `auth` under an installer had no usable terminal and left orphaned sessions.
- `assert_contains "$AUTH_SRC" "Migrated existing config" "auth shows migration message"`: Verify documented migration output format
- `AUTH_OUT=$(safe_timeout 5 "$TOKEVO_BIN" auth --api-url "http://localhost:99999" </dev/null 2>&1) || true`: Running auth without config should start the auth flow, not crash We can't fully test interactive auth, but verify the error path Use safe_timeout to prevent hanging on browser-open prompt NOTE: --api-url cannot point this at "nowhere" — the URL resolver maps any loopback to the local gateway (:8080) and anything else to dev/prod, so on a machine with the local stack up this can complete a real login. It is safe only because the framework sandboxes HOME; keep stdin closed and the timeout short so it can never block on a prompt either.
- `assert_not_contains "$AUTH_OUT" "TypeError" "auth does not throw TypeError"`: Should either start auth flow or show connection error — not crash

## config-test.sh

- `set -euo pipefail`: config-test.sh — Verify tokevo config commands (macOS/Linux)
- `setup_test_config`: Override HOME so the binary uses our test config
- `CONFIG_HELP=$(run_tokevo config --help)`: config show requires a valid config — test the help at minimum
- `CONFIG_SRC=$(cat "$CLI_DIR/src/config.rs")`: Verify config schema matches documentation
- `assert_contains "$CONFIG_SRC" "DEPRECATED_ENDPOINTS" "config has deprecated endpoint mapping"`: Verify deprecated endpoint migration
- `assert_contains "$CONFIG_SRC" "0o600" "config file saved with 0o600 permissions"`: Verify that saveConfig sets restrictive permissions

## log-toggle-test.sh

- `set -euo pipefail`: log-toggle-test.sh — Verify tokevo enable-log / disable-log (macOS/Linux)

## orchestrate-test.sh

- `set -euo pipefail`: orchestrate-test.sh — Verify `tokevo orchestrate` end to end

  The pipeline suite runs the real binary against a scripted fake `claude` that answers as planner / phase planner / worker / conflict resolver / validator, in a throwaway git repo and sandbox HOME. That exercises the engine for real: checklist creation, parallel worktrees, merges with a forced conflict, a failing shell check that spawns a fix task, validator verdict parsing, checkpointing and resume.
- `cat > "$ORCH_TMP/home/.tokevo/config.json" <<'EOF'`: A Tokevo config so the env bridge has something to bridge.
- `cat > "$ORCH_TMP/bin/claude" <<'FAKE'`: The scripted claude: answers by role, forces one merge conflict (both tasks own the same line of shared.txt) and one failing shell check (check.sh fails until fixed.txt exists). It takes its input the way Claude Code's `-p` does: a positional prompt when one is given, else stdin, where the orchestrator writes it. `--session-id` saves the conversation; `--resume` continues a saved one, or fails with Claude Code's "No conversation found" error when there is none.
- `GATE_OUT=$(cd "$ORCH_TMP/repo" && \`: Ordinary profiles must stop at the unreachable routing gate without invoking Claude. This also initializes the stock orchestrator config.
- `start_mock_api_server`: Economic run tracking uses the local API fixture after the refusal test.
- `python3 - "$ORCH_TMP/home/.tokevo/orchestrator/config.yaml" <<'PY'`: The pipeline uses a scripted catalog model, not a live Claude Pool. Choose it explicitly so the pipeline stays offline without bypass flags.
- `DONE_LINE=$(printf '%s\n' "$ORCH_OUT" | grep -oE 'Done: [0-9]+/[0-9]+ tasks verified' | tail -1)`: Fix tasks join the checklist, so the final count is tasks + fix tasks; what matters is that verified == total and nothing was left behind.
- `if [[ -z "$(find "$ORCH_TMP/repo/.tokevo/worktrees" -mindepth 1 2>/dev/null)" ]]; then`: Worktrees are ephemeral: none may remain after the run.
- `SESSION=$(ls -d "$ORCH_TMP"/home/.tokevo/orchestrator/sessions/*/ 2>/dev/null | head -1)`: status + resume on the completed session.

## run-test.sh

- `set -euo pipefail`: run-test.sh — Verify tokevo launch command (macOS/Linux)
- `assert_not_contains "$CLAUDE_HELP" "TypeError" "launch claude --help does not crash"`: May show error if not authed, but should not crash
- `LAUNCHER_SRC=$(cat "$CLI_DIR/src/process.rs")`: Verify process-launcher module
- `suite "Launch — Passthrough: Claude Flags (source)"`: Passthrough: Claude-specific flags (source-level)
- `assert_contains "$LAUNCH_SRC" '"--model-selection"' "parser recognizes --model-selection"`: Tokevo-owned flags are recognized and stripped from the passthrough
- `assert_contains "$LAUNCH_SRC" '(deps.spawn_agent)' "claude receives passthrough args"`: Verify passthrough args flow into the claude spawn
- `assert_contains "$LAUNCH_SRC" 'after_separator' "parser honors the -- separator"`: A bare -- always ends option parsing (everything after passes through)
- `assert_contains "$CODEX_SRC" 'model_provider=' "codex config selects the tokevo provider"`: The Tokevo provider is selected by per-invocation overrides in the real home.
- `suite "Launch — Live: Claude --version passthrough"`: Live passthrough tests (require claude to be installed)
- `if command -v claude &>/dev/null && require_live; then`: Live passthrough tests spawn the real claude binary through an authed Tokevo config — they only run when live tests are enabled.
- `LIVE_HOME=""`: `launch` refuses to run unauthenticated, and this harness deliberately runs under a throwaway HOME with no credentials (see test-framework.sh) — reading the developer's real ~/.tokevo/config.json is what these tests must never do. So seed the throwaway HOME with a mock-auth config: it clears the auth gate, and the assertions below only look at how arguments reach claude, which no API call is involved in. The mock endpoint serves only the model listing the routing gate reads; launch carries on to spawn claude.
- `start_mock_api_server`: `launch` verifies native Claude routing against the endpoint's model listing before it spawns claude, so the mock endpoint must be running.
- `run_launch_live() {`: Same contract as run_tokevo, but through the seeded HOME above.
- `if [[ -n "$LIVE_HOME" ]]; then rm -rf "$LIVE_HOME"; stop_mock_api_server; fi`: The suites below make real API calls, which the mock endpoint cannot serve — they degrade to skips on their own — so the seeded HOME is done here.
- `for UNKNOWN_ARGS in "foobar" "foobar --check"; do`: A word that is not a tool fails before auth or any network call, with or without a key, so this needs no live API. Models go in --model.

## update-test.sh

- `set -euo pipefail`: update-test.sh — Verify tokevo update command (macOS/Linux)
- `assert_contains "$UPDATE_SRC" ".local" "update installs to ~/.local/bin on Unix"`: macOS/Linux: ~/.local/bin
- `WINDOWS_LAYOUT_SRC=$(cat "$CLI_DIR/src/commands/update/windows_layout.rs")`: The Windows install layout (release directories behind a bin junction) lives in its own module.
- `assert_contains "$UPDATE_SRC" "tmp_download_path" "update uses tmp_download_path for safe write"`: Atomic rename: write to tmp_download_path, then rename to binaryPath

## usage-test.sh

- `set -euo pipefail`: usage-test.sh — Verify tokevo usage command (macOS/Linux)

## version-test.sh

- `set -euo pipefail`: version-test.sh — Verify tokevo version command (macOS/Linux)
- `EXPECTED_VER=$(grep '^version = ' "$CLI_DIR/Cargo.toml" | head -1 | sed 's/.*"\(.*\)".*/\1/')`: Match expected version from source
