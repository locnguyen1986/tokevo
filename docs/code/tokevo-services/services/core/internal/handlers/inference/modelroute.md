# tokevo-services/services/core/internal/handlers/inference/modelroute

## modelroute.go

Package modelroute is the seam the dialect handlers call between reading the requested model and resolving it: when the request names `tokevo/auto`, the router's chosen catalog id is resolved instead, and everything after that — admission, limits, pricing, the forward, the usage row — is exactly what naming that model would have done.

### `HeaderRoutedModel`

HeaderRoutedModel names the catalog model that served an auto-routed request or a virtual model's request. It is added only when the request named `tokevo/auto` or a virtual model; the provider's response is otherwise unchanged (its own `model` field already says which upstream model answered).

### `HeaderVirtualModel`

HeaderVirtualModel names the virtual model a request asked for, on a response that a virtual model's chain served (ADR-0005).

### `HeaderFallbackAttempts`

HeaderFallbackAttempts is how many candidates of a virtual model were abandoned before the one that answered (ADR-0005 VM-7).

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

### `CandidateResolver`

CandidateResolver resolves a catalog model to its servable offering.

### `FirstVirtualCandidate`

FirstVirtualCandidate is the dialects without a fallback loop yet (Chat Completions, Responses; ADR-0005 scope): a request naming a virtual model is served by its first servable candidate, exactly as a request naming that model would be, and the response says so. It returns the id to resolve and whether the request named a virtual model; a virtual model with no servable candidate returns its own id, which then answers the ordinary 404.

- `for _, candidate := range vm.Candidates {`: A candidate that cannot be served is skipped without counting as an attempt, and this makes only one attempt, so max_attempts never ends the search (ADR-0005 VM-8).
