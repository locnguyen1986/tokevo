# tokevo-services/services/core/internal/handlers/platform/middleware: tests

## accept_gateway_jwt_test.go

### `tokenSpec`

mintToken builds a signed delegation JWT directly (mirrors what the gateway minter produces) so tests don't need to spin up the minter.

### `TestOnboardingClaimsOnlyApplyToHumanSessions`

- `if request.Principal.EmailVerified != (kind != pkgdelegation.PrincipalService) {`: A person's key speaks for the person's address; a service does not.

### `TestAcceptGatewayJWT_AcceptableMCPPurpose`

- `}, rec.record)`: AllowedPurposes left default — accepts core-access + MCP / tool-call.

### `TestAcceptGatewayJWT_CarriesAPIKeyID`

TestAcceptGatewayJWT_CarriesAPIKeyID pins the canonical-key-id half of the delegation contract: an api_key principal's key id reaches contract.Principal so future per-key spend limits can key on it, while a key id smuggled onto a non-api_key principal is dropped — attributing a session request to somebody's key would misdirect that accounting.

### `TestAcceptGatewayJWT_CarriesBillingSubjectAndClass`

TestAcceptGatewayJWT_CarriesBillingSubjectAndClass is the core half of A2b's claim plumbing. Three properties are asserted together because each one is a way the payer could silently become wrong:

- the subject arrives as an opaque string, distinct from the numeric org claim (contract BS-3/PB-8);
- an ABSENT subject stays absent and is never defaulted from the org id — PB-9 makes the billing gate fail closed on absence, and a substituted value would replace that refusal with a wrong payer;
- the credential CLASS is dropped for non-api_key principals, exactly like the key id, so a hand-crafted-but-validly-signed token cannot assert a class the gateway never verified.

- `if ar.Principal.OrgID != 7 {`: The numeric org claim is 7 in every minted fixture. It must stay independent of the subject: present when the subject is absent, and never used to fill it in.

### `TestAcceptGatewayJWT_FormerTransitionalPathsNowVerify`

TestAcceptGatewayJWT_FormerTransitionalPathsNowVerify guards the narrowed isTransitionalServiceOwnedPath skip list. /v1/pm/task-agent, /v1/pm/task-executions, and /api/agent-delegations (non-webhooks) reach Core through the compat fallback. They used to bypass AcceptGatewayJWT and left AuthorizedRequest unset, which downstream RequireGatewayPrincipal turned into a 401. Now they must verify against the inbound token like any other Core route — the gateway mints a JWT whose audience includes tokevo-core so this hop succeeds with audience "tokevo-core".

- `req := httptest.NewRequest(http.MethodGet, path, nil)`: No token → 401 (would have been 200 under the old skip).
- `arSeen = false`: With a valid Core-audience token → 200 and AR is populated.

### `TestAcceptGatewayJWT_SkipsOTLPIngest`

TestAcceptGatewayJWT_SkipsOTLPIngest keeps telemetry ingest reachable without a delegation token: the OTLPAPIKey middleware checks its API key.

- `"/v1/metrics/iss_abc/v1/logs",`: OTLP ingest endpoints — runner uses X-API-Key validated by the OTLPAPIKey middleware (registered alongside the route). AcceptGatewayJWT must let them through unchecked so that middleware can run.

### `TestBuildARCarriesAgentAttributionOnlyForAPIKeys`

The agent claims reach the principal only on api_key principals and only when the identity is well-formed — the same guard APIKeyID and KeyClass carry, for the same reason: a validly-signed token must not be able to attach an agent to a session request or smuggle an unvalidated string into the usage fact (workspace redesign).

- `claims.TokevoPrincipalAgentType = "codex"`: The type is derived from the validated identity, never trusted from its own claim.
- `claims.TokevoPrincipalAgentID = "Support assistant"`: A malformed identity is dropped whole.
- `claims.TokevoPrincipalAgentID = "codex"`: So is a well-formed identity without the positive revision every assignment carries: never a half-stamped triple.
- `session := &pkgdelegation.Claims{`: A session principal never carries one, whatever the token says.

### `TestBuildARCarriesCaptureCapOnlyForAgentKeys`

The agent's capture ceiling is read only beside the agent it belongs to: a personal key or a session token cannot carry one, whatever it says.

### `TestBuildARCarriesServiceAccountNameOnlyForAgentKeys`

The agent's name is read only beside the agent it names, and only in the shape auth issues.
