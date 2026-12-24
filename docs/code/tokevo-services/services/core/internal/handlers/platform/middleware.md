# tokevo-services/services/core/internal/handlers/platform/middleware

## accept_gateway_jwt.go

Package middleware holds the auth middleware that runs on core's gin engine. AcceptGatewayJWT is the only one; depguard keeps every other core package from importing the delegation verifier (contract/authz/delegation).

The flow: every inbound request to the core listener carries `Authorization: Bearer <gateway-jwt>`. AcceptGatewayJWT verifies the Ed25519 signature, audience, purpose, TTL, jti revocation, and custom claims, then sets contract.AuthorizedRequest on the gin context. Handlers read ar like in monolith mode. No special-casing.

### `AcceptGatewayJWTConfig`

AcceptGatewayJWTConfig pins the verifier behaviour at boot. The AllowedPurposes list intentionally includes the non-core-access purposes (mcp.connector.outbound, responses.tool-call) so connector MCPs that already mint their own delegated tokens continue to work — handler-level guards (RequireCoreAccessPurpose, see internalapi/handler.go) narrow per-prefix when stricter purpose is required.

### `AcceptGatewayJWT`

AcceptGatewayJWT is the gateway → core authentication middleware Returns a gin.HandlerFunc that:

- Reads `Authorization: Bearer <token>`. Missing → 401.
- Verifies the token against cfg via pkgdelegation.Verify. Any failure → 401 (no 500s leak to clients).
- Translates the verified claims into a contract.AuthorizedRequest and stores it on the gin context. Handlers read it via the standard contract.AuthorizedRequestFromContext path; behavior is identical to monolith mode.

Metrics: every outcome (ok | missing | signature | audience | purpose | expired | revoked | other) increments a counter via the Recorder callback if non-nil. We accept a function rather than a concrete Prometheus type so this package stays import-light.

- `switch {`: Public probes and the static swagger surface are exempt: they need to answer without a gateway envelope so healthchecks + ops tools work in any mode; this scopes the verifier to authenticated routes only.
- `ctx, span := otel.Tracer("tokevo-core/accept-gateway-jwt").Start(c.Request.Context(), "AcceptGatewayJWT")`: Child span linked to the inbound traceparent extracted by the shared ExtractTraceparent middleware. With no SDK installed this is a no-op span; with the SDK enabled it surfaces the gateway-jwt verify outcome on the trace.

### `isOTLPIngestPath`

isOTLPIngestPath returns true for telemetry ingest, the one route family the gateway forwards without a delegation token.

- `if strings.HasSuffix(path, "/v1/logs") || strings.HasSuffix(path, "/v1/metrics") || strings.HasSuffix(path,...`: OTLP telemetry ingest: the runner sends an X-API-Key that the dedicated OTLPAPIKey middleware (registered alongside the route) validates. AcceptGatewayJWT must not reject these — the gateway forwards them unminted via isOTLPIngestPath. Pattern: /v1/metrics/\<taskId>/v1/{logs,metrics,traces} and /v1/telemetry/users/\<userId>/v1/{logs,metrics,traces}.

### `classify`

classify maps a delegation.Verify error to a short metric tag. The tags are ("ok | expired | aud | purpose | signature | missing") plus the explicit revocation/unknownKey buckets.

### `buildAR`

buildAR projects a verified Claims set onto contract.AuthorizedRequest. Numeric Subject parses back to int64 best-effort; non-numeric subjects (e.g. service principals identified by name) leave Principal.ID = 0 and surface the raw value on Principal.Subject.

- `if permission == "" {`: When the dispatcher mints a core-access token it sets permissions=[core-access] AND purpose=core-access. The handler- level RequireCoreAccessPurpose guard reads AR.Permission, so we surface the verified purpose there for the /v1/internal/\* gate.
- `apiKeyID := ""`: The canonical api_keys id travels only on api_key principals (the minter refuses any other combination). Guard here too so a hand-crafted-but-validly-signed token cannot attach a key id — and therefore future per-key spend attribution — to a session request.
- `if serviceAccountID != "" {`: The agent's capture ceiling belongs to the agent: it is read only with the agent id beside it, so a person's token cannot carry one.
- `if name := strings.TrimSpace(claims.TokevoPrincipalServiceAccountName); serviceaccount.ValidName(name) {`: Its display name likewise, and only in the shape auth issues: it becomes the label on the agent's usage.
- `keyClass = contract.KeyClass(strings.ToLower(strings.TrimSpace(claims.TokevoPrincipalCredentialClass)))`: Same guard, same reason: the minter refuses to sign a class on a non-api_key principal, and re-checking here means a hand-crafted-but-validly-signed token cannot attach one either. KeyClassUnset must never be read as "management" — during a rolling deploy an api_key principal legitimately arrives without a class.
- `if id := strings.TrimSpace(claims.TokevoPrincipalAgentID); agentattr.ValidIdentity(id) && claims.TokevoPrin...`: The agent classification rides only on api_key principals as well: a session token must not be able to attribute its traffic to an agent. The triple is carried whole or not at all — a malformed identity, or one without the positive revision every assignment has, is dropped rather than persisted, so the token_usage shape CHECK (identity, its own type and a positive revision, together) can never meet a half-stamped row from this path.
- `return contract.AuthorizedRequest{`: The billing subject is NOT restricted to api_key principals: a session bearer has a payer too (their active org). It is also NOT defaulted from orgID — contract BS-3 forbids money from keying on either numeric org id, and PB-8 keeps the two claims independent, so an absent subject must stay absent and let the billing gate fail closed (PB-9).
- `KeyClass:         keyClass,`: A2b: the credential's class and the billing subject it is bound to.
- `ServiceAccountName: serviceAccountName,`: The agent's name: a label only.
