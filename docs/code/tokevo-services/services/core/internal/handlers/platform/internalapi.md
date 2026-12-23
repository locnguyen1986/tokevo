# tokevo-services/services/core/internal/handlers/platform/internalapi

## handler.go

Package internalapi exposes the cluster-private /v1/internal/\* surface that tokevo-gateway uses to read its runtime configuration, report its environment and trigger maintenance jobs without ever touching the Postgres credentials.

Every endpoint here is reachable only when AcceptGatewayJWT has populated contract.AuthorizedRequest from a delegation JWT whose purpose claim is "core-access". Handler-level middleware (RequireCoreAccessPurpose) re-asserts that constraint as defense in depth: a future code change that loosens AcceptGatewayJWT's purpose allowlist cannot accidentally expose /v1/internal/\* to MCP-connector tokens.

### `Handler`

Handler holds the dependencies used by /v1/internal/\* endpoints. Wire constructs one at boot via NewHandler; every method takes a gin context, reads inputs, and returns 4xx + a typed JSON error on failure or 200 + a result struct on success.

### `NewHandler`

NewHandler builds the handler with its collaborators. All of these already exist in the wire graph; this constructor only collects them behind one struct so the route file stays terse.

### `errorBody`

errorBody is the consistent shape this package returns on failure.

### `RequireCoreAccessPurpose`

RequireCoreAccessPurpose rejects any request whose delegation JWT purpose isn't "core-access". This is the per-prefix guard of /v1/internal/\*. AcceptGatewayJWT may legitimately accept other purposes (mcp.connector.outbound, responses.tool-call) on other routes; this layer narrows the window further.

The gateway mints core-access tokens carrying permissions=["core-access"] (or the route's explicit permission when AR.Permission is set). Either case is acceptable here as long as the verified purpose claim was core-access — the middleware reads it from the contract.AuthorizedRequest the AcceptGatewayJWT middleware populated upstream.

- `if !slices.Contains([]string{contract.PurposeCoreAccess}, ar.Permission) {`: AcceptGatewayJWT stores the verified purpose on AR.Permission when the token's only permission is a recognised purpose MCP / tool-call tokens use other purposes; the dispatcher minted ours with core-access.

## route.go

### `Route`

Route binds the /v1/internal/\* surface onto a router group. Mounted on core via the v1 router; only the gateway can reach it — enforced by AcceptGatewayJWT + RequireCoreAccessPurpose (handler-level). Path params follow scoped camelCase per the manifest invariants.

### `NewRoute`

NewRoute wires the route. AuthGate is intentionally absent here: authentication for /v1/internal/\* is the gateway-minted JWT, which AcceptGatewayJWT verifies before any handler runs.

## runtime_config.go

GET /v1/internal/runtime-config/:service
