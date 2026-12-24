# tokevo-services/services/core/internal/handlers/inference/chat

## chat_handler.go

### `providerResolver`

providerResolver is the narrow resolution surface the handler needs. Production injects the concrete \*ProviderHandler; tests inject a fake so the forward can be asserted without a database.

### `ChatHandler`

ChatHandler forwards POST /v1/chat/completions to the provider that serves the requested model.

It is a router, not a rewriter. The caller's body goes upstream byte-for-byte except for the two edits passthrough.RewriteBody documents (the provider's own model id, and stream_options.include_usage so a stream can be metered); the provider's response — status, headers, JSON or SSE — comes back untouched, plus the X-Tokevo-Execution-Id header. What the handler does own is the routing decision (which provider model serves the public id), admission and settlement (creditgate, through passthrough.Forward) and the usage row.

Everything that used to live here — prompt orchestration, server-side conversations, document injection, the vision fallback, message trimming, outbound sanitizing, catalog parameter defaults, model swaps, the synthetic 200 on upstream failure — was a transformation of the customer's request or the provider's answer, and is gone on purpose. See docs/architecture/overview.md, "Request fidelity".

### `ChatHandler.creditGate`

creditGate is the billing admission seam. Nil is a SUPPORTED state: every creditgate.Gate method is nil-safe with the pre-billing behaviour, which is what keeps handler tests free of a billing stack.

### `ChatHandler.modelRouter`

modelRouter serves `tokevo/auto` (handlers/inference/modelroute). Nil means the virtual model is unknown here, like any other unconfigured id.

### `ChatHandler.byok`

byok is the organization's own provider keys (domain/routing/orgcredential), tried before the platform route; nil means Tokevo serves everything.

### `ChatHandler.virtual`

virtual serves virtual models by their first servable candidate (ADR-0005); nil means none exist.

### `ChatHandler.forward`

forward is passthrough.Forward; nil means exactly that. A test sets it to read the Admission, the one place the credit gate's and the limits' model key is visible without a billing stack.

### `forwardFunc`

forwardFunc is passthrough.Forward's signature.

### `NewChatHandler`

NewChatHandler creates a new chat handler.

### `ChatHandler.Forward`

Forward resolves the requested model and forwards the captured raw body to its provider. When it returns nil the response has already been written to c; when it returns an error nothing has been written and the route renders it.

- `if !passthrough.IsJSONObjectRequest(c, raw) {`: The body must be one JSON object before anything is read from it: a malformed body is the caller's mistake (400) even when the model it names would not resolve, so resolution never turns "malformed" into "not found".
- `ctx = routingcost.WithRequest(ctx, raw)`: `model` is required. There is no server default: a router that picks a model the caller did not ask for is answering a different question.
- `model, _ = modelroute.FirstVirtualCandidate(ctx, c, h.virtual, h.resolver, model)`: A virtual model is served by its first servable candidate here; the fallback loop is Messages-only for now (ADR-0005).
- `resolveStart := time.Now()`: `tokevo/auto` becomes the catalog model the router chose; from here on the request is exactly one that named it.
- `providerModel, provider, err := h.resolver.SelectProviderModelForModelPublicID(ctx, model)`: Only active models are served, whatever the principal: an inactive model is off for API keys as well as sessions.
- `platformRoutable := err == nil && providerModel != nil && provider != nil`: Bring your own key: the organization's own key for this model is tried before the platform route (domain/routing/orgcredential); see byokroute.
- `case byokroute.Unavailable:`: run the platform path below
- `model = passthrough.CanonicalModelKey(model, providerModel)`: From here on `model` is the catalog id, not the caller's spelling: the request may have named an alias, and the usage row, the credit gate, the limit reservation and the archive all key on model_public_id.
- `upstream := domainmodel.UpstreamModelID(providerModel)`: The provider's own id always goes to RewriteBody, which leaves a value that already matches untouched. Comparing here against the TRIMMED public id would let `" acme/model "` (resolved after trimming) reach the provider with its whitespace when the two ids coincide.
- `return platformerrors.NewError(ctx, platformerrors.LayerHandler, platformerrors.ErrorTypeInternal,`: A captured body cannot decline; if it ever does, say so rather than answering 200 with nothing.

### `ChatHandler.forwardOrgKey`

forwardOrgKey serves the completion through the organization's own key, metered at the internal price and charged nothing (byokroute.Configure).

### `writeKeyUnavailable`

writeKeyUnavailable answers a request the org key could not serve when fallback is off, in the OpenAI error envelope.

## completion_route.go

### `ChatCompletionRoute`

ChatCompletionRoute mounts /v1/chat/completions and delegates to the chat handler.

### `ChatCompletionRoute.RegisterRouter`

RegisterRouter mounts /v1/chat/completions — a FROZEN public API (R9). Wire contract is immutable: path, method, request/response shape, accepted Authorization headers (Bearer JWT or Bearer sk_\*).

Manifest:

- AuthzKind = TargetAuthzKind = AuthzAPIKeyOrJWT (the existing auth middleware on the parent group accepts both shapes today).
- ScopeKind = ScopeNone, ScopeSource = ScopeNotApplicable.
- Frozen = true so the path-param standardization and other migration lints leave it alone.

### `ChatCompletionRoute.PostCompletion`

- `middlewares.CaptureRawBody(reqCtx)`: The raw bytes ARE the request: nothing is bound into a struct, so nothing the caller sent can be lost on the way to the provider.
- `return`: the provider's response has been relayed
- `if creditgate.WriteAdmissionRefusal(reqCtx, err) {`: Admission refusals first: both families (the billing refusal and the usage-limit 429) render their own envelope.
- `var routeErr *modelroute.Error`: `tokevo/auto` enabled but not routable: its own status (403/503).
- `var forwardErr *passthrough.ForwardError`: A forward that never obtained a status line from the provider. The generic message is deliberate: the wrapped \*url.Error embeds the provider's internal host. The cause is logged in passthrough.Forward.
- `responses.HandleError(reqCtx, err, "chat completion request rejected")`: Validation (no model, malformed body), not-found (unknown model), policy rejections: each keeps its own status and its own message. The `error` field is a fixed label rather than err.Error(): a wrapped resolver or database failure must not narrate its internals to the caller.
