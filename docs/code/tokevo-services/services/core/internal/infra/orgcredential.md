# tokevo-services/services/core/internal/infra/orgcredential

## prober.go

Package orgcredential holds the infrastructure behind domain/routing/orgcredential: the side-effect-free HTTP probe that tests an organization's provider key.

### `anthropicVersion`

anthropicVersion is the API version the probe speaks; the request path forwards whatever the caller sent.

### `Prober`

Prober implements domain/routing/orgcredential.Prober over HTTP.

Every call it makes is free and generates nothing: GET /models to list, and for Anthropic POST /messages/count_tokens (which counts, it does not complete) or for OpenAI GET /models/{id} to prove one model is reachable. Nothing it does reaches token_usage. It never follows a redirect, so a key cannot be walked to another host.

### `NewProber`

NewProber builds the prober with a bounded timeout.

### `authorize`

authorize sets the key in its kind's header, then the key's configured upstream headers, so the probe tests the key as the request path will send it (a configured Anthropic-Version replaces the default; no configured header can name an auth header).

### `Prober.ListModels`

ListModels implements domain.Prober.

### `Prober.CheckModel`

CheckModel implements domain.Prober.

- `req, err = http.NewRequestWithContext(ctx, http.MethodGet, base+"/models/"+url.PathEscape(upstream), nil)`: The id is owner-supplied: escaped, it can only ever name a model.

### `errorMessage`

errorMessage is the provider's own short reason, never more than a line.
