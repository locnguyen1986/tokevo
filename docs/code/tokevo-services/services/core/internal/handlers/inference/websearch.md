# tokevo-services/services/core/internal/handlers/inference/websearch

## handler.go

Package websearch serves POST /v1/web_search and POST /v1/web_fetch.

The request and response are Tokevo's own format, the same whichever provider answers: the three providers share no field names, limits, filter syntax or response layout, so a raw forward would give callers three APIs behind one URL. This is a documented exception to the forwarding rule, which governs the model dialects; these routes are not model calls and touch no model request.

Each call is admitted, dispatched and settled through the credit gate like any billed route, priced from the provider's own settings: per_web_search for a search, per_request for a fetch. A call that returns nothing or fails is released uncharged.

### `selector`

selector picks the provider for a call (domain.Service).

### `Handler`

Handler serves the two routes.

### `Handler.now`

now is the clock (tests).

### `Handler.observe`

observe, when set, sees every settlement (tests).

### `NewHandler`

NewHandler is the DI constructor.

### `Handler.Search`

- `results = []domain.Result{}`: An empty search is `"results": []`, never null.

### `Handler.selectProvider`

selectProvider resolves the caller's `provider` and writes the refusal when nothing can serve the call.

### `call`

call is one admitted provider call, from the guardrail screen to the response.

### `call.screen`

screen runs the organization's guardrail policy on the call's text (the query, or the URL). A block answers here; a mask or cloak edits the text through apply.

### `call.admit`

admit asks the credit gate for the call, priced from the provider's settings.

### `call.dispatch`

dispatch runs the provider call inside the gate's dispatch saga.

- `log.Error().Err(err).Str("model", k.model).Msg("[websearch] the dispatch could not be recorded")`: The gate could not record the dispatch; the provider was not called.

### `call.settle`

settle writes the usage row and resolves the attempt. charge is true only for a call that produced something (results, or a page): everything else is released uncharged.

### `call.event`

- `if reported {`: The call's own price, so an unbilled deployment's analytics still shows what it would cost; a billed row is overwritten by the settlement's charge.

### `call.fail`

fail writes the provider error and records the call for data capture.

### `call.respond`

respond writes a successful answer.

### `statusFor`

statusFor maps a provider error to the caller's status.

### `readBody`

readBody decodes a JSON body strictly: an unknown field is refused, so a misspelt option is not silently ignored.

## route.go

### `Route`

Route registers POST /v1/web_search and POST /v1/web_fetch.

### `NewRoute`

NewRoute is the DI constructor.

### `Route.RegisterRouter`

RegisterRouter registers the routes. AuthzAuthOnly + ScopeNone, as for the inference dialects: the call is caller-scoped through the app user, and the gateway's inference key class covers both paths.
