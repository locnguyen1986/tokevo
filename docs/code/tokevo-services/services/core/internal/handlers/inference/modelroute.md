# tokevo-services/services/core/internal/handlers/inference/modelroute

## chain.go

### `HeaderFallbackModels`

HeaderFallbackModels lets one request name the models to try after the one in its body. It is a header, not a body field, because a body reaches the provider unchanged (ADR-0009). Core reads it and the forward drops it (inference.tokevoClientHeaders).

### `ModelResolver`

ModelResolver resolves a catalog model to its servable offering.

### `Chain`

Chain is the models one request may be served by, in order. `fallsBackOn` says which upstream statuses move on, `decision` is set for `tokevo/auto`, and `announce` says whether the response names the model that served.

### `ChainRequest`

ChainRequest is what a handler knows about the request. Generates is false for count_tokens. Stateful means the provider holds the conversation, so another model cannot continue it (ADR-0005 VM-10).

### `Plan`

Plan names every model a request may be served by, before anything is forwarded: a virtual model's chain, the router's choice and its alternates for `tokevo/auto`, or the requested model and the ones its header names. The header is ignored for the first two: the administrator's chain decides there. A fusion model is answered before this point (ADR-0022); what still arrives is count_tokens, which its judge counts.

### `virtualChain`

virtualChain keeps the servable candidates, at most max_attempts of them. A candidate with no active offering is skipped without counting as an attempt (ADR-0005 VM-8).

### `requestedChain`

requestedChain keeps the requested model first even when it does not resolve, so a wrong model id is still a 404 rather than a silent answer from another model. Fallbacks that cannot serve are skipped, and one that repeats a model already in the chain is dropped.

### `defaultFallsBackOn`

defaultFallsBackOn is the statuses a virtual model falls back on by default. A 400 or 413 is not one: the same request would fail the same way elsewhere.

### `Attempt`

Attempt is one forward. Abandon is nil for the last model, whose answer always reaches the client as sent.

### `Chain.Run`

Run forwards to each model in turn until one answers. It moves on only when the handler reports an abandoned attempt or a usage limit that refused this model at admission, and only while nothing has been written to the client.

- `return ch.fallsBackOn(status) && c.Request.Context().Err() == nil`: A client that went away is not served again by anyone.

### `abandonReason`

abandonReason is empty for an error the next model must not hide: a malformed request, an unknown model, a credit refusal.

### `Chain.begin`

begin prepares the response headers and the routing record for one attempt. An abandoned attempt wrote nothing, so the headers describe the attempt that answers. The organization key state of the previous attempt is dropped: it was about another model.

## modelroute.go

Package modelroute is the seam the dialect handlers call between reading the requested model and resolving it: when the request names `tokevo/auto`, the router's chosen catalog id is resolved instead, and everything after that — admission, limits, pricing, the forward, the usage row — is exactly what naming that model would have done.

### `HeaderRoutedModel`

HeaderRoutedModel names the catalog model that served an auto-routed request, a virtual model's request or a request that named its own fallbacks. It is added only for those; the provider's response is otherwise unchanged (its own `model` field already says which upstream model answered).

### `HeaderVirtualModel`

HeaderVirtualModel names the virtual model a request asked for, on a response that a virtual model's chain served (ADR-0005).

### `HeaderFallbackAttempts`

HeaderFallbackAttempts is how many models were abandoned before the one that answered (ADR-0005 VM-7, ADR-0015).

### `Router`

Router is the routing surface the handlers need (\*modelrouter.Router).

### `Options`

Options carry what only the calling handler knows about the request.

### `Options.CacheOnly`

CacheOnly: the call generates nothing (count_tokens), so it may reuse a classification but never pays for one.

### `Options.Continuation`

Continuation: the request continues provider-held state.

### `Resolve`

Resolve returns the model id the handler should resolve. For any id but `tokevo/auto`, or when no router is wired, or when the caller's organization has no enabled policy, that is the requested id unchanged — so a disabled virtual model fails resolution with the same 404 as any unknown id. Otherwise it is the chosen catalog id, the decision is recorded on the request's routing record, and the response carries HeaderRoutedModel.

A non-nil error is an \*Error: the virtual model is enabled but the request could not be routed.

- `middlewares.MarkAdmissionAutoRoute(c)`: The classifier's wait lands in model_resolution and total; label them so the auto tail is not averaged into direct requests.

### `OrganizationOf`

OrganizationOf is the organization a request is attributed to — the one usage limits attribute it to, else the authorized principal's — and 0 when it has none. It decides which routing policy governs the request, never anything a caller-supplied header could set.

### `Error`

Error is a Resolve failure: the virtual model is enabled for the caller but the request cannot be routed. Status is 403 when every candidate was refused by an access policy and 503 when none is available or the router could not run; Message never carries an internal cause (a database error, a provider host), which stays in Err for the log.

### `Of`

Of adapts the concrete router for a handler field: a nil router stays a nil interface, so Resolve's nil check sees it.

### `VirtualModels`

VirtualModels is what a handler needs from domainmodel.VirtualModelService.
