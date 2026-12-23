# tokevo-services/services/core/internal/handlers/inference/systemone

## handler.go

### `Path`

Path is the dialect suffix appended to the provider's endpoint.

### `providerResolver`

providerResolver is the narrow resolution surface the handler needs. Tests inject a fake; production injects the concrete \*ProviderHandler.

### `Handler`

Handler forwards POST /v1/systemone to the Jev provider serving the model.

It is a router, not a rewriter: the body goes upstream byte-for-byte except for the provider's own model id (passthrough.RewriteBody), and the provider's answer — status, headers, JSON — comes back untouched plus the X-Tokevo-Execution-Id header. What the handler owns is the routing decision, the check that the selected provider actually speaks this dialect, admission and settlement through passthrough.Forward, and the usage row.

Usage is read from the answer's top-level usage.input_tokens / usage.output_tokens, the same Anthropic-style pair the passthrough scanner already understands, so no dialect-specific metering exists here.

### `Handler.creditGate`

creditGate is the billing admission seam. Nil means the pre-billing behaviour — see the note on chat.ChatHandler.

### `NewHandler`

NewHandler creates the handler.

### `Handler.Evaluate`

Evaluate forwards POST /v1/systemone. When it returns nil the response has been written; a non-nil error has either been rendered here in the TypeSafe error envelope, or is an admission refusal the route renders.

- `model := strings.TrimSpace(passthrough.ModelOfRequest(c, raw))`: One fact is read from the body, and nothing is decoded for any other reason: the model, to route. State and questions are the provider's to validate (it answers 422 naming the offending field).
- `if err != nil && !platformerrors.IsErrorType(err, platformerrors.ErrorTypeNotFound) {`: Only an unknown model is a 404; any other resolver error is ours.
- `if provider.Kind != domainmodel.ProviderJev {`: Only a Jev provider speaks this dialect. A chat provider that happens to serve a model of the same public id would answer 404 from its own /systemone path, or worse, something that parses; refuse before spending.
- `if providerModel.ModelPublicID != "" {`: The public id the catalog is keyed on may have been normalised during resolution ("jev-latest" → "jev/jev-latest"); providerModel carries it.
- `if creditgate.IsAdmissionRefusal(err) {`: Admission refusals are rendered by the ROUTE (creditgate.WriteAdmissionRefusal checks first); a 402 rendered here would blame the provider for the customer's balance.
- `_ = h.writeError(c, http.StatusBadGateway, "api_error", forwardErr.ClientMessage(), model)`: ClientMessage, not err.Error(): the latter wraps \*url.Error, whose string contains the provider's internal host.

### `Handler.resolve`

resolve finds the active provider model for a public id, for every principal: an inactive model is off for API keys as well as sessions. A bare Jev id ("jev-latest") is retried under the "jev/" prefix the catalog uses.

### `ModelLookups`

ModelLookups is every id resolve tries for a requested model, in order: the id as sent, then its "jev/" form when that differs. The model gate (handlers/inference/modelgate) resolves the same list before traffic-guard.

### `normalizeJevModelID`

normalizeJevModelID maps a bare Jev id onto the catalog's public id.

### `Handler.writeError`

writeError writes the TypeSafe error envelope — {"detail":{"error_type", "message"}}, the shape api.typesafe.ai itself uses for 401/403 — with the caller's real status, and returns an error carrying the same message.

### `errorTypeFor`

errorTypeFor names a status the way the upstream names its own errors.

### `statusOf`

statusOf maps a platform error to the status the envelope carries.

## route.go

Package systemone forwards TypeSafe's Jev "System One" dialect — POST /v1/systemone — to the Jev provider that serves the requested model.

The dialect evaluates a `state` against a map of typed `questions` and answers each with a probability, a choice or a score (docs.typesafe.ai/api). It is not a chat dialect and is not one of the three frozen surfaces; it is forwarded the same way they are, byte-for-byte through handlers/inference/passthrough, with only the provider's own model id substituted.

### `Route`

Route mounts the System One dialect under /v1.

### `NewRoute`

NewRoute creates the route.

### `Route.RegisterRouter`

RegisterRouter mounts POST /v1/systemone. Same auth chain as the LLM dialects (Bearer JWT or Bearer sk_\*), scope none — the caller is scoped by core's own auth chain and the gateway's inference key-class gate.

### `Route.Evaluate`

- `middlewares.CaptureRawBody(reqCtx)`: The raw bytes ARE the request: nothing is bound into a struct beyond the model, so nothing the caller sent can be lost on the way to the provider.
- `creditgate.WriteAdmissionRefusal(reqCtx, err)`: Admission refusals render their own envelope; every other error was already written by the handler in the TypeSafe error shape.
