# tokevo-services/services/core/internal/handlers/inference/responses: tests

## auto_route_test.go

### `TestCreateResponse_AutoContinuationCarriesThePreviousRoute`

- `next, _ := routes.Find(context.Background(), "resp_2", 7)`: The new response's route remembers the model that produced it.
- `got = modelrouter.Request{}`: A caller with no route for the id gets no continuation.

## codex_fallback_test.go

### `codexSSEForwarder`

codexSSEForwarder stands in for the provider: it answers every forwarded POST /v1/responses with the smallest Responses stream Codex accepts.

### `TestCodexFallsBackToHTTPSOn426`

TestCodexFallsBackToHTTPSOn426 runs the REAL Codex CLI against the REAL /v1/responses registration with WebSocket transport enabled on its provider, and shows it falls back to HTTPS on the first upgrade instead of retrying.

Opt-in, because it needs the Codex binary: set TOKEVO_CODEX_BIN (the B8 gate was run with codex-cli 0.156.1 from the perf-captures harness). Linux or macOS; Codex is started with a throwaway CODEX_HOME and a scrubbed environment, and every proxied connection is refused.

- `"HTTPS_PROXY=http://127.0.0.1:9", "HTTP_PROXY=http://127.0.0.1:9",`: Startup traffic to chatgpt.com / github.com goes nowhere.

## org_key_followup_test.go

### `keyRouter`

keyRouter answers RouteForResponse with a fixed result; it serves no new requests.

### `TestOrgKeyFollowUps`

A follow-up for a response an org key minted goes to that key; a key that cannot serve, or a lookup that fails, is a retryable 503, a deleted key a 404, and a body that could not be captured is refused as on the platform path rather than forwarded empty on the organization's key.

## refusal_route_test.go

### `refusalAuthGate`

refusalAuthGate stands in for the gateway auth chain: it resolves the app user the route reads and lets the request through.

### `refusalRouteEngine`

refusalRouteEngine mounts the REAL ResponseRoute on /v1 behind a principal with an organization and no billing subject.

### `serveRefusedResponse`

serveRefusedResponse drives a paid POST /v1/responses into the real credit gate, which refuses it with principal_provisioning.

### `TestCreateResponse_RefusalMatchesTheGoldenBody`

TestCreateResponse_RefusalMatchesTheGoldenBody drives a real billing refusal through the real handler, the real passthrough admission and the real writer, and pins the body the Responses route answers with.

### `TestCreateResponse_DialectRefusalMatchesTheGoldenBody`

TestCreateResponse_DialectRefusalMatchesTheGoldenBody is the same refusal with the Responses route switched to its own dialect (B3): the OpenAI error object Codex reads `error.code` from, with `billing` beside it.

## response_handler_test.go

### `memRoutes`

memRoutes mirrors the Postgres repository's (response_id, user_id) key.

### `answeringForwarder`

answeringForwarder records the forward and reports the response id the upstream would have minted.

### `TestIDRoutes_SameIDFromAnotherUserDoesNotShadow`

TestIDRoutes_SameIDFromAnotherUserDoesNotShadow: ids are minted by providers, so another caller holding the same id must not block this caller's route.

### `TestErrors_UseTheObjectEnvelope`

TestErrors_UseTheObjectEnvelope: failures this route owns are rendered in the OpenAI object shape, {"error":{"message","type","code"}}.

### `aliasResolver`

aliasResolver knows one model under its id and its alias (exact id, then the alias on a miss) and nothing else, so a wrong spelling cannot pass.

### `TestCreateResponse_AliasIsAdmittedUnderTheCatalogID`

A request naming the alias reaches the provider as the provider's own id and is admitted (credit gate, limits) under the catalog id, the key the usage row and the archive are written under as well.

### `failingResolver`

failingResolver answers every lookup with err.

### `TestCreateResponse_ResolverFailureIs5xxAndNotFoundStays404`

Only an unknown model is a 404. A resolver failure (the alias table unreachable, say) is a logged 5xx, not a silent "model not found".

### `TestCreateResponse_GooglePublicIDFallsBackToTheBareUpstreamID`

The Responses dialect reaches the same bare upstream id for a Google model whose offering has no provider_original_model_id.

## route_ownership_test.go

### `TestIDRoutes_AnotherOrganizationOfTheSamePersonIs404`

A stored response stays with the organization that created it: the same person acting for another organization gets the answer for an unknown id, and neither the platform's nor the organization's key is used.

### `TestCreateResponse_AnotherOrganizationsResponseIsNoContinuation`

Nor does it steer where a new request goes.

### `disconnectingForwarder`

disconnectingForwarder is a client that goes away while the provider answers.

### `TestCreateResponse_ADisconnectKeepsTheRoute`

The provider keeps the response after a disconnect, so its route is kept too.

## websocket_upgrade_test.go

### `upgradeAuthGate`

upgradeAuthGate stands in for the gateway auth chain and records whether it ran, so the test can show the GET is behind the route's auth like every other frozen route.

### `realResponsesEngine`

realResponsesEngine mounts the REAL ResponseRoute registration on /v1, not a stub tree: the frozen pin test lists GET /v1/responses but mounts stubs, so it could not see that the real router never registered it.

### `codexUpgrade`

codexUpgrade is the upgrade request Codex 0.156.1 opens when a provider allows WebSocket transport.

### `TestResponsesWebSocketUpgrade_RealRegistrationAnswers426`

TestResponsesWebSocketUpgrade_RealRegistrationAnswers426 is the B8 gate: the real registration answers a WebSocket upgrade on GET /v1/responses with 426, which Codex treats as "fall back to HTTPS now" rather than as a retryable failure.

- `for _, v := range []string{"WebSocket", "h2c, websocket"} {`: Case and list forms of the Upgrade header are the same request.

### `TestResponsesGET_NonUpgradeIsUnchanged`

TestResponsesGET_NonUpgradeIsUnchanged pins "nothing else on the route changes": a plain GET /v1/responses, or an upgrade to something other than WebSocket, gets byte-for-byte the 404 an unregistered route answers.

### `TestResponsesGET_RegisteredAsFrozen`

TestResponsesGET_RegisteredAsFrozen pins that the new GET goes through contract.Registrar with the frozen policy, so it is in the route manifest with the same auth shapes as the rest of /v1/responses\*.
