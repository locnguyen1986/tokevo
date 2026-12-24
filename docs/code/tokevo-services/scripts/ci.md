# tokevo-services/scripts/ci

## frozen-api-pin.sh

- `set -euo pipefail`: Integration-level frozen-API pin. Hits the gateway and verifies that the three frozen paths (/v1/chat/completions, /v1/messages, /v1/responses) are reachable, present in the route table, and answered by a running gateway and core.

  Runs against `${GATEWAY_URL:-http://localhost:8080}` after `make up-full`. This script is intentionally permissive on auth — every frozen path requires Bearer auth, and we don't have a working token in CI. A 401 response is treated as success since it proves the route exists.

## verify-frozen-api-handlers.sh

- `set -euo pipefail`: Verifies that the frozen-API surfaces — /v1/chat/completions, /v1/messages/\*, /v1/responses — register through contract.Registrar with Frozen: true in their RoutePolicy literal.

  If contract.RoutePolicy ever loses its Frozen field, this script downgrades to a soft warning so we notice in CI without blocking.
- `if ! grep -q 'Frozen\s*bool' services/contract/registry.go 2>/dev/null \`: Pre-flight: does the Frozen field exist in RoutePolicy at all?

## verify-grandfather-shrink.sh

- `set -euo pipefail`: Verifies that every grandfather file is monotone-shrinking vs the base branch. CI-enforced.

  Runs from tokevo-services/. Git reads \<ref>:\<path> from the repository root, so the paths below are passed as \<ref>:./\<path>, relative to this directory.
- `resolved=""`: Resolve base ref to something git can show. Prefer origin/\<ref> when available (PR runs), fall back to bare ref (local), bail out clean if neither exists (fresh clone with no main).
- `grep -vE '^\s*(#|$)' || true`: stdin: file contents. Counts non-blank, non-comment lines.
- `if base_contents=$(git show "${resolved}:./${f}" 2>/dev/null); then`: git show \<ref>:\<path> exits non-zero when the path doesn't exist on the ref. Treat that as a zero-line base (the file is brand new on this branch, so "shrinkage" is undefined — we still gate growth from the brand-new baseline of zero).
- `if [ "$base_count" -eq 0 ] && ! git cat-file -e "${resolved}:./${f}" 2>/dev/null; then`: A new file added with non-zero entries is OK on the first commit that introduces it; flag it only when the file existed on base.

## verify-no-db-from-gateway.sh

- `set -euo pipefail`: Verifies that internal/gateway/\* does not import any database client. Gateway is the public-facing slice; DB access lives in core. The depguard fence catches the structural couplings but this script makes the rule visible at the import-level in plain shell.

  internal/gateway/rbac/cache/ is allowed (Redis-only, not DB).
- `pattern='"gorm\.io/|"database/sql"|"github.com/jackc/pgx|"github.com/lib/pq|pgxpool\.|gorm\.DB'`: Patterns we never want to see inside the gateway tree.

## verify-no-keycloak-import-in-core.sh

- `set -euo pipefail`: Verifies that internal/core/\* contains no Keycloak references in code (comments are fine). Core's only inbound auth is AcceptGatewayJWT verifying a gateway-minted delegation token. If Keycloak code lands in core, the gateway/core auth boundary has been violated.
- `matches=$(grep -rnE 'keycloak|Keycloak' services/core/internal/handlers --include='*.go' 2>/dev/null \`: grep all matches, then filter pure-comment lines and any line that is part of a multi-line // comment continuation.

## verify-no-rbac-snapshot-load-in-core.sh

- `set -euo pipefail`: Verifies that snapshot loads (rbac.Service.LoadUserAccess) only happen in the internalapi surface inside core. Gateway is the single owner of the snapshot cache; core only exposes the loader via /v1/internal/principals/:id/access-snapshot for the gateway to call.

  Any other reader inside internal/core/\* would be a re-introduction of the dual-cache anti-pattern.

  Exception: services/core/internal/handlers/people/rbac/handler.go hosts MyPermissions, the user-facing endpoint the frontend hits to gate UI affordances. It legitimately needs the full snapshot.
- `matches=$(grep -rnE 'LoadUserAccess\s*\(' services/core/internal/handlers --include='*.go' 2>/dev/null \`: Match: rbac.Service.LoadUserAccess(...) / .LoadUserAccess(...) / rbacService.LoadUserAccess(...). Filter out the legitimate caller and obvious comment lines.

## sse-flush-test.sh

- `set -euo pipefail`: Verifies that the gateway → core hop preserves SSE flush semantics (httputil.ReverseProxy.FlushInterval = -1).

  In CI we don't have a working LLM upstream to drive a real stream, so this test asserts the wire-level property that the dispatcher chunks rather than buffers: a streaming-capable endpoint must return either 200 with Transfer-Encoding: chunked / Content-Type: text/event-stream OR a non-2xx (401/4xx) — never 200 with a buffered body.
- `headers_file="$(mktemp)"`: Hit /v1/responses with stream=true. The Bearer is bogus so we expect 401 in CI; what we verify is that the gateway → core hop didn't drop the request (no 502/503) — proving the dispatcher's SSE wiring is alive end-to-end.
- `if [ "$http_code" = "200" ]; then`: If the response is 200, also verify the wire shape is streaming-shaped.
