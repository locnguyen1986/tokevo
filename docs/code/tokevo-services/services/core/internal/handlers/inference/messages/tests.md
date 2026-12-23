# tokevo-services/services/core/internal/handlers/inference/messages: tests

## auto_route_test.go

### `TestCreateMessage_AutoRefusalsKeepTheAnthropicEnvelope`

- `h = &MessagesHandler{forwarder: &recordingForwarder{}, resolver: &fakeResolver{}, modelRouter: stubRouter{}}`: Disabled: the same not_found_error an unknown model gets.

## messages_handler_test.go

Claude Pool wiring at the handler level

### `fakeResolver.err`

- `err     error`: returned for every lookup when set

### `TestCreateMessage_BareClaudeIdIsResolvedUnderTheCatalogPrefix`

- `` if string(fwd.got.Body) != `{"model":"claude-x","max_tokens":5,"messages":[]}` { ``: The body already carried the provider's id, so it goes out untouched.

### `TestAnthropicErrorType`

TestAnthropicErrorType pins the dialect's names for the statuses core itself produces, so clients switching on error.type see what Anthropic would send.

### `poolRepo`

poolRepo is the smallest claudepool.Repository that lets Service.Begin hand out two active credentials, and records every mark so a double observation would show up as a duplicate.

### `rejectingForwarder`

rejectingForwarder plays the upstream: every pooled credential is rejected 401 (so the handler's RetryCredential hook is exercised), the provider key is accepted. It records the credential of every attempt.

### `rejectingForwarder.rejectAll`

rejectAll also rejects the provider key, so the pool runs out of options and the rejection is relayed.

### `TestCreateMessage_RotatesThroughThePoolThenTheProviderKey`

TestCreateMessage_RotatesThroughThePoolThenTheProviderKey wires a real claudepool.Service (fake repository) into the handler and drives one full rotation: pooled credential a → rejected → b → rejected → provider key → served. Each rejection is observed exactly once, and the credential-source header names what finally served the request.

- `if len(repo.invalid) != 2 || repo.invalid[0] != 1 || repo.invalid[1] != 2 {`: Two rejections, two marks — never a duplicate for the same answer.

### `TestCreateMessage_PoolDeclineIsObservedOnce`

TestCreateMessage_PoolDeclineIsObservedOnce: when the pool has nothing left and the rejection is relayed, OnOutcome must not observe the answer that RetryCredential already observed.

- `if c.Writer.Status() != http.StatusUnauthorized || len(fwd.attempts) != 2 {`: a → rejected → provider key → rejected → nothing left → relayed. gin defers the status line until the first write; ask the writer.

### `TestCreateMessage_ResolverFailureIs5xxAndNotFoundStays404`

Only an unknown model is a 404. A resolver failure (the alias table unreachable, say) is a 5xx with a log line, so an outage is not reported as callers asking for models that do not exist.

### `TestForwardResult_UsageLimitBreachIsLeftToTheRoute`

A usage-limit breach is the route's to render as its 429. Writing the dialect's 400 first left the client a 400 whose body was two envelopes.

### `TestCreateMessage_GooglePublicIDFallsBackToTheBareUpstreamID`

The Messages dialect applies the same upstream-id rule as Chat: a provider's own id when it has one, else the public id with Tokevo's synthetic vendor namespace removed.

### `TestNativeRouteMismatchAnswersOnce`

A native provider whose row names another upstream model is refused once: the body is one JSON document.

## native_refresh_test.go

### `recordingRouter`

recordingRouter serves nothing and records what the BYOK lookup was told.

### `TestNativeRefreshRunsBeforeTheBYOKLookup`

The BYOK lookup runs after a not-yet-discovered Claude model is refreshed, so it knows Tokevo can serve it: platform_first and fallback depend on that. A discovery outage still lets the organization's key have its turn.

## refusal_route_test.go

### `refusalAuthGate`

refusalAuthGate stands in for the gateway auth chain: it resolves the app user the route reads and lets the request through.

### `refusalEngine`

refusalEngine mounts the REAL MessagesRoute on /v1 behind a principal with an organization and no billing subject, so the real credit gate refuses the paid request with principal_provisioning.

### `TestCreateMessage_RefusalMatchesTheGoldenBody`

TestCreateMessage_RefusalMatchesTheGoldenBody drives a real billing refusal through the real handler, the real passthrough admission and the real route writer, and pins the body the Messages route answers with.

### `TestCreateMessage_DialectRefusalMatchesTheGoldenBody`

TestCreateMessage_DialectRefusalMatchesTheGoldenBody is the same refusal with the Messages route switched to its own dialect (B3): the Anthropic error object Claude Code and omp read, with `billing` beside it.

## reject_metrics_test.go

### `TestCreateMessage_UnknownModelIsCountedAtTheModelStage`

An unknown model is counted at stage=model: the series that shows how many 404s reach the model step, and so how many pay traffic-guard first (B2).

- `before = inferencemetrics.RejectCount(inferencemetrics.StageModel, inferencemetrics.CodeModelNotFound)`: A missing model is a malformed request, not a model-stage refusal.

## virtual_test.go

### `scriptedForwarder`

scriptedForwarder answers each upstream model with a fixed status, and hands a rejection back the way the real forwarder does: only when the caller's AbandonOnRejection asks for it, with nothing written.

### `scriptedForwarder.status`

- `status map[string]int`: upstream model id -> status (default 200)

### `TestVirtualModel_AStatusOutsideFallbackOnReachesTheClient`

- `fwd := &scriptedForwarder{status: map[string]int{"claude-opus-5-5": 400}}`: A 400 would fail the same way on any model: never retried.

### `overBudget`

overBudget stands in for the billing gate refusing one catalog model at admission (a per-member budget on Opus): that attempt returns the typed breach with nothing forwarded or written, every other one forwards as usual.
