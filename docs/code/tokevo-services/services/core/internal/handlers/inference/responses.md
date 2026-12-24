# tokevo-services/services/core/internal/handlers/inference/responses

## response_handler.go

### `providerResolver`

providerResolver is the narrow resolution surface the handler needs. Tests inject a fake; production injects the concrete \*ProviderHandler.

### `providerLookup`

providerLookup resolves a provider row by id, for requests that name a response id rather than a model.

### `writeError`

writeError renders ErrorResponse with the dialect's type for the status.

### `ResponseHandler`

ResponseHandler forwards the Responses dialect.

POST /v1/responses goes to the provider that serves the requested model, byte-for-byte except for the provider's own model id. The provider owns the state the dialect implies — previous_response_id chains, stored responses, input items — so retrieve / delete / cancel / input_items are forwarded to the provider that minted the response id, which core remembers in responseroute as it streams past. Nothing is emulated, stored or replayed.

### `ResponseHandler.modelRouter`

modelRouter serves `tokevo/auto` (handlers/inference/modelroute); nil leaves it an unknown id.

### `ResponseHandler.byok`

byok is the organization's own provider keys (domain/routing/orgcredential), tried before the platform route on create; nil means Tokevo serves everything.

### `ResponseHandler.virtual`

virtual serves virtual models (ADR-0005); nil means none exist.

### `ResponseHandler.forward`

forward is passthrough.Forward; nil means exactly that. A test sets it to read the Admission, the one place the credit gate's and the limits' model key is visible without a billing stack.

### `forwardFunc`

forwardFunc is passthrough.Forward's signature.

### `NewResponseHandler`

NewResponseHandler creates the handler.

### `ResponseHandler.CreateResponse`

CreateResponse plans the models that may serve the request and tries them in order (modelroute.Chain).

### `errAnswered`

errAnswered says the response was already written, so the chain stops and the route adds nothing.

### `continuesProviderState`

continuesProviderState reports a request that names a previous response or a conversation. Another provider does not hold it, so it never falls back (ADR-0005 VM-10).

### `ResponseHandler.serve`

serve forwards the create to one model.

- `providerModel, provider, err := h.resolver.SelectProviderModelForModelPublicID(ctx, model)`: Only active models are served, whatever the principal.
- `limitSubject := usagelimitguard.ResolveSubject(ctx, c, h.usageLimitSvc, user.ID)`: Only an unknown model is a 404. Any other resolver error (the alias table unreachable, a database failure) is ours, and must not read as a caller asking for a model that does not exist.
- `platformRoutable := err == nil && providerModel != nil && provider != nil`: Bring your own key: the organization's own key for this model is tried before the platform route (domain/routing/orgcredential); see byokroute. The response it mints lives in the org's upstream account: it is remembered with that key, so follow-ups and continuations reach the same account.
- `case byokroute.Unavailable:`: run the platform path below
- `model = passthrough.CanonicalModelKey(model, providerModel)`: Record and admit under the catalog id, not the caller's spelling (which may be an alias); see passthrough.CanonicalModelKey.
- `upstream := domainmodel.UpstreamModelID(providerModel)`: Always handed to RewriteBody, which leaves an already-matching value alone.
- `handled, err := h.forwardPassthrough()(ctx, c, h.forwarder, provider, "/responses",`: No Claude Pool here, deliberately: pooled credentials are Anthropic subscription tokens that only serve Claude Code's Messages-dialect requests; the Responses dialect is OpenAI's and is always served by the provider's own key.

### `ResponseHandler.forwardOrgKey`

forwardOrgKey serves a create through the organization's own key, metered at the internal price and charged nothing (byokroute.Configure).

### `ResponseHandler.remember`

remember records which provider minted the response id the upstream reported, so the follow-up routes below can find it. Best effort: a miss means a later retrieve answers 404, never a wrong provider.

### `saveRouteTimeout`

saveRouteTimeout bounds the write of one response route.

### `ResponseHandler.saveRoute`

saveRoute outlives the request: the forward goes on after the client disconnects, and the provider still stores the response.

### `ResponseHandler.rememberOrgKey`

rememberOrgKey is remember for a response an organization's own key minted: the route names the key, not a provider row.

### `ResponseHandler.previousRoute`

previousRoute is the caller's route for the request's previous_response_id, or nil when there is none or another organization created it.

### `ResponseHandler.ownedByRequestOrg`

ownedByRequestOrg reports whether the request is for the organization that created the stored response. A route with no organization belongs to the person alone.

### `ResponseHandler.continuationOf`

continuationOf describes the conversation a `tokevo/auto` request continues through previous_response_id: the provider that minted that id holds the conversation, and the route remembers which model answered. nil for any other request, or when the caller has no route for the id.

### `ResponseHandler.forwardByID`

forwardByID resolves the provider behind a response id and forwards the request to it. These are not generations: nothing is admitted, metered or archived, and the query string is forwarded with the path.

- `if route == nil || route.UserID != user.ID || !h.ownedByRequestOrg(ctx, c, route) {`: A response is visible to the person who created it, in the organization that created it: another organization of the same person never reaches its provider account. An unknown id and somebody else's id read the same, so nothing is disclosed.
- `provider, err := h.providers.GetByID(ctx, route.ProviderID)`: A provider deleted after minting the id leaves its routes pointing at nothing: those ids answer 404 from here on, deliberately — the stored response lived on that provider's account and is not reachable through any other, so there is nothing to reconcile to. The retention reaper removes the rows in time.
- `if middlewares.RawBodyTooLarge(c) {`: These routes usually carry no body, which AllowEmptyBody permits — but a body that WAS sent and could not be captured must not be forwarded as if it were empty.

### `responseKeyRouter`

responseKeyRouter resolves the org key behind a stored response (orgcredential.Service).

### `ResponseHandler.forwardByIDOrgKey`

forwardByIDOrgKey forwards a follow-up to the organization key that minted the response. The object lives only in that upstream account, so there is no fallback: a key that cannot serve now answers 503 byok_key_unavailable, and a deleted key reads as an unknown id.

- `if err != nil {`: A failed lookup is transient: the object still exists in the org's account, so it is a retryable 503, never a 404 that says it is gone.
- `if middlewares.RawBodyTooLarge(c) {`: The same preconditions as the platform path (forwardByID): a body that was sent and could not be captured is not forwarded as if it were empty, least of all on the organization's own key.

### `ResponseHandler.finish`

finish renders what Forward handed back. Success means the provider's response has already been relayed.

## route.go

### `ResponseRoute`

ResponseRoute handles response-related routes

### `NewResponseRoute`

NewResponseRoute creates a new ResponseRoute

### `ResponseRoute.RegisterRouter`

RegisterRouter registers /v1/responses\* — FROZEN public API. Wire contract is immutable: path, method, accepted auth shapes (Bearer JWT or Bearer sk_\*). The :response_id param is intentionally NOT renamed to :responseId — the names of frozen routes do not change.

Every route forwards to a provider: POST to the one serving the requested model, the id-addressed routes to the one that minted the id. The legacy "/:response_id/items" spelling is kept as an alias of the dialect's own "/:response_id/input_items".

- `reg.Register(http.MethodGet, "", policy, WebSocketUpgradeRequired, mw)`: GET "" exists only to refuse a WebSocket upgrade with 426. See WebSocketUpgradeRequired.

## websocket_upgrade.go

### `websocketNotSupported`

websocketNotSupported is the code on the 426 body. Codex does not read the body (it falls back on the status alone); the code is for a person reading the response.

### `WebSocketUpgradeRequired`

WebSocketUpgradeRequired answers GET /v1/responses.

A Codex configured by hand with WebSocket transport on (the Tokevo launcher sets supports_websockets = false) opens the Responses API with a WebSocket upgrade on GET /v1/responses. Core has never served that route, so the upgrade got a 404, which Codex 0.156.1 treats as a retryable failure: 5 counted retries, 7 upgrade attempts, about 6.4 s, before it falls back to HTTPS. On 426 Upgrade Required it falls back at once (codex-rs core/src/client.rs, WebsocketStreamOutcome::FallbackToHttp).

So an upgrade request gets 426 with an OpenAI-shaped error body, and core still does NOT serve Responses over WebSocket; that stays a non-goal.

Everything else on the route is unchanged: a GET that is not a WebSocket upgrade gets exactly the 404 the unregistered route answered before (gin's default "404 page not found", text/plain).

### `isWebSocketUpgrade`

isWebSocketUpgrade reports whether r asks to switch to WebSocket: an Upgrade header naming the websocket token (RFC 6455 §4.1), case-insensitively.
