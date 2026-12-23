# tokevo-services/services/core/internal/handlers/inference/chat: tests

## auto_route_test.go

### `byModelResolver`

byModelResolver resolves each catalog id to its own provider model and records what was asked.

## chat_handler_test.go

### `newGinCtx`

newGinCtx builds a request context that looks like the real one when Forward runs: an authorized principal plus the captured raw body.

### `fakeResolver`

fakeResolver resolves every model to one provider model, recording which resolution path was taken.

### `recordingForwarder`

recordingForwarder captures what would have gone upstream and answers 200.

### `TestForward_InactiveModelsAreOffForAPIKeysToo`

An inactive model is off for every principal. API keys used to reach inactive rows through the including-inactive lookup; that is gone.

### `TestForward_MalformedBodyIsRejectedBeforeTheProvider`

- `` err := h.Forward(context.Background(), newGinCtx(`{"model":"acme/model","messages":[`, contract.PrincipalUs... ``: parseBodyShape reads the model out of a truncated object, but the substitution refuses to rewrite bytes it cannot fully parse.

### `TestForward_ProviderFailureSurfacesAsForwardError`

- `prov.BaseURL = ""`: no endpoints: the real forwarder fails before any status line

### `TestForward_PaddedModelIsStillSubstituted`

- `pm.ProviderOriginalModelID = "acme/model"`: same as the public id

### `TestPostCompletion_StatusesAndFidelity`

Route-level: the status and envelope a caller sees for each failure the route owns, and that a relayed success is not touched.

- `rec := run(&ChatHandler{forwarder: &recordingForwarder{}, resolver: &fakeResolver{pm: pm, provider: prov}},...`: A relayed success: the recording forwarder wrote 200 and nothing else; the route must not append anything.

### `TestForward_MalformedBodyIs400EvenWhenTheModelIsUnknown`

TestForward_MalformedBodyIs400EvenWhenTheModelIsUnknown: the body is checked before anything in it is trusted, so a truncated request naming a model that does not exist is still the caller's malformed request, not a missing model.

### `aliasResolver`

aliasResolver knows one model under its id and its alias, the way ProviderHandler resolves after that schema change: the exact id, then the alias on a miss. Anything else is unknown, so a test that sends the wrong spelling fails instead of passing on a resolver that ignores its input.

### `TestForward_AliasRequestIsForwardedAndAdmittedUnderTheCatalogID`

A request that names an alias is forwarded like one naming the id: the provider receives its own id, never the alias, and the credit gate and the limits admit it under the catalog id. That is the key the usage row, the reservation and the archive are written under too (the same `model`), so a per-model limit or price set on the id covers alias traffic.

- `h := &ChatHandler{forwarder: &recordingForwarder{}, resolver: &aliasResolver{pm: pm, provider: prov, alias:...`: The resolver is not a pass-through: an unknown spelling is a 404.

### `TestForward_GooglePublicIDFallsBackToTheBareUpstreamID`

A Google model a custom provider serves by its bare id reaches the provider bare even when the offering never recorded a provider_original_model_id: the catalog's "google/" namespace is Tokevo's, not the upstream's.

## refusal_route_test.go

### `refusalAuthGate`

refusalAuthGate stands in for the gateway auth chain: it resolves the app user the route reads and lets the request through.

### `serveRefusedCompletion`

serveRefusedCompletion mounts the REAL chat routes on /v1 behind a principal with an organization and no billing subject, so the real credit gate refuses the paid request with principal_provisioning, and returns what the route answered.

### `TestPostCompletion_RefusalMatchesTheGoldenBody`

TestPostCompletion_RefusalMatchesTheGoldenBody drives a real billing refusal through the real handler, the real passthrough admission and the real route writer, and pins the body the Chat Completions route answers with.

### `TestPostCompletion_DialectRefusalMatchesTheGoldenBody`

TestPostCompletion_DialectRefusalMatchesTheGoldenBody is the same refusal with the Chat Completions route switched to its own dialect (B3): the OpenAI error object, with `billing` beside it.
