# tokevo-services/services/core/internal/handlers/inference/messages

## messages_handler.go

### `providerResolver`

providerResolver is the narrow resolution surface the handler needs. Tests inject a fake; production injects the concrete \*ProviderHandler.

### `MessagesHandler`

MessagesHandler forwards the Anthropic dialect — POST /v1/messages and POST /v1/messages/count_tokens — to the provider that serves the requested model.

It is a router, not a rewriter. The caller's body goes upstream byte-for-byte except for the provider's own model id (passthrough.RewriteBody); the provider's answer — status, headers, JSON or SSE — comes back untouched, plus the X-Tokevo-Execution-Id header. What the handler owns is the routing decision, the Claude Pool credential choice (with rotation to the next pooled token when the upstream rejects one before producing anything), admission and settlement through passthrough.Forward, and the usage row.

Everything the previous handler did to the request — folding system-role messages, presenting non-Claude-Code callers as Claude Code, replacing server tools with its own web search, stripping thinking and cache_control for other upstreams, pre-checking the context window, retrying on another provider after a 429 — and to the response — reordering thinking blocks, dropping empty text blocks, rewriting the model id, merging a charge into the final SSE frame — was a transformation, and is gone on purpose. See docs/architecture/overview.md, "Request fidelity".

### `MessagesHandler.creditGate`

creditGate is the billing admission seam. Nil is supported and means the pre-billing behaviour — see the note on chat.ChatHandler.

### `MessagesHandler.claudePool`

claudePool is the Claude Pool credential source (domain/routing/claudepool). Nil or platform-disabled means the provider key everywhere.

### `MessagesHandler.modelRouter`

modelRouter serves `tokevo/auto` (handlers/inference/modelroute); nil leaves it an unknown id.

### `MessagesHandler.byok`

byok is the organization's own provider keys (domain/routing/orgcredential), tried before the platform route; nil means Tokevo serves everything.

### `MessagesHandler.virtual`

virtual serves virtual models (ADR-0005): a chain of catalog models with fallback before the first byte (virtual.go). Nil means none exist.

### `NewMessagesHandler`

NewMessagesHandler creates a new messages handler.

### `MessagesHandler.CreateMessage`

CreateMessage forwards POST /v1/messages. When it returns nil the response has been written; a non-nil error has either been rendered here in the Anthropic error envelope, or is an admission refusal the route renders.

### `MessagesHandler.CountTokens`

CountTokens forwards POST /v1/messages/count_tokens. It is not a generation, so it is neither admitted nor metered; the provider's count is relayed as is.

### `MessagesHandler.forward`

- `var req messagesrequests.AnthropicMessagesRequest`: Two facts are read from the body, and nothing is decoded for any other reason: the model, to route; the first system block, so the Claude Pool can tell a Claude Code request from any other.
- `if h.virtual != nil {`: A virtual model is a chain of catalog models served with fallback (virtual.go); everything below is the single-model path each attempt takes.
- `resolveStart := time.Now()`: `tokevo/auto` becomes the catalog model the router chose; from here on the request is exactly one that named it — including the Claude Pool, whose affinity and Haiku rules read the model. count_tokens generates nothing, so it reuses a classification of the same turns but never pays for one.
- `var discoveryErr error`: A Claude model not yet discovered is refreshed before the BYOK lookup, so that lookup knows whether Tokevo can serve it (platform_first, and fallback when the key fails). The refresh is throttled to once a minute. Its failure answers only after BYOK has had its turn: a model the organization's key serves needs no discovery.
- `dialect := orgcredential.DialectMessages`: Bring your own key: the organization's own key for this model is tried before the platform route (domain/routing/orgcredential). A key that cannot serve hands the request back before anything is written, and the platform path below then serves it as an ordinary, charged request.
- `case byokroute.Unavailable:`: run the platform path below
- `if err != nil && !platformerrors.IsErrorType(err, platformerrors.ErrorTypeNotFound) {`: Only an unknown model is a 404; any other resolver error is ours.
- `if providerModel.ModelPublicID != "" {`: The public id the catalog is keyed on may have been normalised during resolution ("claude-x" → "anthropic/claude-x"); providerModel carries it.

### `attemptOptions`

attemptOptions are what a virtual model's fallback loop adds to one platform forward; the zero value is a plain request.

### `attemptOptions.abandon`

abandon, when set, hands an upstream rejection back before anything is written (passthrough.Admission.AbandonOnRejection).

### `errNativeRouteMismatch`

errNativeRouteMismatch is a Claude-native provider whose model row names a different upstream model. forwardResult renders it.

### `MessagesHandler.forwardPlatform`

forwardPlatform is one forward of a resolved catalog model on Tokevo capacity: the Claude Pool, admission, the forward and the usage row. It returns what passthrough.Forward returned; the caller renders the result.

- `upstream := domainmodel.UpstreamModelID(providerModel)`: Always handed to RewriteBody, which leaves an already-matching value alone; comparing trimmed ids here would forward a padded model string untouched.
- `observedFinal := false`: Every upstream answer is observed exactly once. A rejection that goes through RetryCredential is observed there (the pool needs it to choose the next credential); when the pool declines to rotate, that same answer is the one the client receives, and OnOutcome must not observe it again — MarkInvalid/MarkRateLimited happen to be idempotent today, but the contract is one observation per answer, not "twice is harmless".
- `adm.RetryCredential = func(status int, header http.Header, errorBody string) (*credentialsource.Credential,...`: The pool's rotation: an upstream 401/403/429 before anything was produced moves the request to the next credential in the order, bounded by the session's retry cap. The request bytes are re-sent unchanged.

### `MessagesHandler.forwardOrgKey`

forwardOrgKey serves the request through the organization's own key: the template endpoint, the mapped upstream id, metered at the internal price and charged nothing (byokroute.Configure). count_tokens is forwarded the same way and, as on the platform path, neither admitted nor metered.

### `MessagesHandler.forwardResult`

forwardResult renders what passthrough.Forward left unsaid: nothing when the response was written, the Anthropic error envelope otherwise.

- `if creditgate.IsAdmissionRefusal(err) {`: Admission refusals are rendered by the ROUTE (creditgate.WriteAdmissionRefusal checks first); a 402 rendered here as api_error would blame the provider for the customer's balance, and a usage-limit breach rendered here as a 400 would be followed by the route's 429 envelope in the same body.
- `var forwardErr *passthrough.ForwardError`: A forward that never obtained a status line from the provider. The message is ForwardError.ClientMessage(), not err.Error(): the latter wraps \*url.Error, whose string contains the provider's internal host. The cause is logged in passthrough.Forward.
- `status := statusOf(err)`: Anything else (a body RewriteBody could not read, a policy rejection) keeps its own status.

### `anthropicErrorType`

anthropicErrorType is the dialect's error type for a status core itself produces, so a client that switches on `error.type` sees the same names it would from Anthropic.

### `MessagesHandler.resolve`

resolve finds the active provider model for a public id, for every principal: an inactive model is off for API keys as well as sessions. A bare Anthropic id ("claude-x") is retried under the "anthropic/" prefix the catalog uses.

### `ModelLookups`

ModelLookups is every id resolve tries for a requested model, in order: the id as sent, then its "anthropic/" form when that differs. The model gate (handlers/inference/modelgate) resolves the same list before traffic-guard, so the two agree on which models are unknown.

### `MayDiscoverModel`

MayDiscoverModel reports a model the handler does not give up on after a miss: a Claude id, which it looks up again after refreshing the native Claude models. The model gate leaves such a request to the handler.

### `normalizeAnthropicModelID`

normalizeAnthropicModelID maps a bare Claude id onto the catalog's public id.

### `MessagesHandler.writeErrorResponse`

writeErrorResponse writes the Anthropic error envelope with the caller's real status and returns an error carrying the same message.

### `statusOf`

statusOf maps a platform error to the status the envelope carries.

## pool_dispatch.go

### `credentialSourceHeader`

credentialSourceHeader tells a debugging client which credential source was chosen. Never the credential id.

### `poolShapeOf`

poolShapeOf reads the two facts the selector needs from the bound request.

### `MessagesHandler.beginPool`

beginPool opens the pool session for this request, or returns nil when the pool does not apply (off, wrong provider kind, the request is not from Claude Code, no usable credential). A nil session is the provider-key path everywhere.

- `orgID := subject.OrganizationID`: The org is the usage-limit subject's when one was resolved, otherwise the authenticated principal's — both come from the gin context, never from a header, which is what the pool requires.
- `var affinity sessionrouting.Key`: Affinity is per session: HMAC over the org, user, model and the request's routing session key, shared across replicas when Redis is configured. No org means Begin declines anyway.
- `poolStart := time.Now()`: The pool_credential admission stage. A declined session is not a refusal: the provider key serves the request instead.
- `c.Header(credentialSourceHeader, string(credentialsource.SourceOf(sess.Credential())))`: Only when the pool actually took part: the frozen /v1/messages surface must not grow a header on deployments that never enabled the pool. The rotation hook refreshes it when the credential changes, before anything is written to the client.

### `providerEndpointURLs`

providerEndpointURLs lists EVERY URL the provider row could route to: the endpoints list and base_url, because the forwarder falls back to base_url when the endpoint list is unhealthy. The pool releases a secret only when all of them pass its host allowlist.

## route.go

### `MessagesRoute`

MessagesRoute handles Anthropic Messages API endpoints

### `NewMessagesRoute`

NewMessagesRoute creates a new messages route

### `MessagesRoute.RegisterRouter`

RegisterRouter mounts /v1/messages/\* — a FROZEN public API (R9). Wire contract is immutable: path, method, accepted Authorization shapes, request/response schema, and SSE event names (message_start, content_block_start, content_block_delta, ...).

Manifest entries carry Frozen=true + AuthzAPIKeyOrJWT. Auth chain (WithAppUserAuthChain) and the existing DebugRequestResponse logging middleware are preserved verbatim so wire-level behavior is byte-identical to before this commit.

### `MessagesRoute.CreateMessage`

- `middlewares.CaptureRawBody(reqCtx)`: The raw bytes ARE the request: nothing is bound into a struct, so nothing the caller sent can be lost on the way to the provider.
- `creditgate.WriteAdmissionRefusal(reqCtx, err)`: Admission refusals render their own envelope; every other error was already written by the handler in the Anthropic error shape.

## virtual.go

### `virtualModels`

virtualModels is what the handler needs from domainmodel.VirtualModelService.

### `forwardAttempt`

forwardAttempt is the seam one candidate's attempt goes through; tests replace it to stand in for an admission the concrete billing gate would make.

### `virtualCandidate`

virtualCandidate is one servable link of a virtual model's chain.

### `MessagesHandler.forwardVirtual`

forwardVirtual serves a request that named a virtual model (ADR-0005).

The chain's candidates are resolved first; one with no active offering is skipped without an attempt (VM-8). Each servable candidate is then forwarded as its own request — its own admission at its own price, the Claude Pool's rotation first (VM-5) — and handed back, recorded as a failed request, when its upstream answers a status in the chain's fallback_on before anything reached the client (VM-3, VM-4, VM-6). A candidate a usage limit refuses at admission is skipped the same way, with nothing forwarded or recorded (VM-6). The last candidate's answer always reaches the client as sent. The organization's own keys (BYOK) are not consulted: a virtual model is served on Tokevo capacity.

- `if !billable {`: count_tokens generates nothing and is not admitted: the first servable candidate counts, with no fallback.
- `header := c.Writer.Header()`: Set before each attempt: an abandoned attempt wrote nothing, so the attempt that answers is the one these headers describe (VM-7).
- `return vm.FallsBackOn(status) && c.Request.Context().Err() == nil`: A client that went away is not served again by anyone.
- `var breach *usagelimits.LimitExceededError`: A usage limit that caps this candidate (a per-member budget on one model, say) refuses it at admission, before anything is forwarded or written, so the next candidate is free to answer. The last candidate's breach is the route's 429, as for a plain request.
- `return h.writeErrorResponse(c, http.StatusServiceUnavailable, "api_error",`: Only reachable if the last candidate was abandoned, which opts forbids.

### `MessagesHandler.virtualCandidates`

virtualCandidates resolves the chain in order, keeping the servable candidates, at most MaxAttempts of them.
