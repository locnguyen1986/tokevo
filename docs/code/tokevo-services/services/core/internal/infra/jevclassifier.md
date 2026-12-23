# tokevo-services/services/core/internal/infra/jevclassifier

## classifier.go

Package jevclassifier answers domain/routing/modelrouter's tier question with a TypeSafe Jev System One call (POST /systemone on a provider of kind `jev`).

The call is the ordinary provider forward every /v1 dialect makes — endpoint selection, the provider's stored credential, capacity reservation and the 429 cooldown — into memory instead of a client connection, the same way the Insights summariser calls its model. It is not metered as a usage row: its cost (~500-700 input tokens at 42 µUSD/1K, output free) is recorded on the routed request's decision as classifier_input_tokens.

### `Resolver`

Resolver picks the provider row serving a catalog id.

### `Forwarder`

Forwarder is the shared upstream call (inference.InferenceProvider).

### `maxAnswerBytes`

maxAnswerBytes bounds the kept answer; a one-question System One answer is a few hundred bytes.

### `Classifier`

Classifier implements modelrouter.Classifier.

### `New`

New wires the classifier.

### `Classifier.Classify`

Classify implements modelrouter.Classifier.

- `var extra map[string]modelrouter.ChoiceAnswer`: The extra answers ride along: one that is missing is absent, never an error — the tier answer alone still routes the request.

### `Classifier.forward`

forward runs the passthrough into memory and bounds the wait. The forward's upstream context is detached from the caller's (so a disconnected client still has its usage scraped), so the bound is enforced here: past it the answer is abandoned and the request moves on to its fallback tier while the forward finishes on its own.

### `Catalog`

Catalog implements modelrouter.Catalog over the same resolver, including inactive provider models: a policy may name a model an operator has paused, and routing skips it until it is active again.

### `CatalogResolver`

CatalogResolver finds a catalog id's provider model whether or not it is active.

### `NewCatalog`

NewCatalog wires the catalog check.

### `Catalog.ProviderKind`

ProviderKind implements modelrouter.Catalog. The resolver answers an unknown id with a NOT_FOUND error, which is "not in the catalog"; any other error is a failed lookup and is returned as one.
