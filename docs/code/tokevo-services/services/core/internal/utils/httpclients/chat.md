# tokevo-services/services/core/internal/utils/httpclients/chat

## chat_model_client.go

### `ModelsResponse.UnmarshalJSON`

UnmarshalJSON accepts the OpenAI list shape, {"object":"list","data":[…]}, the same rows as a bare array (Together AI), and the TypeSafe (Jev) shape, {"models":[{"name","description","release_date"}]}.

Every provider is probed at GET {base_url}/models and decoded into the same Model rows, so a listing that names its array differently and its ids "name" is folded here rather than in a per-kind probe. A Jev row keeps its whole raw object (description, release_date) for the catalog extractors and gains an "id" so downstream readers that key on it see the same thing the OpenAI shape gives them.

### `ErrModelListUnsupported`

ErrModelListUnsupported marks a listing the upstream answered with 404, 405 or 501: it has no model list at this address, as opposed to refusing the key or failing.

### `ChatModelClient.ListModels`

- `if resp.IsStatusFailure() || (resp.StatusCode() >= 300 && resp.StatusCode() < 400) {`: A stopped redirect is not an empty catalog: sync would deactivate models.

## helpers.go

### `normalizeBaseURL`

normalizeBaseURL trims whitespace and a trailing slash from a provider base URL.

### `statusCode`

statusCode is the response status, 0 when there was no response.
