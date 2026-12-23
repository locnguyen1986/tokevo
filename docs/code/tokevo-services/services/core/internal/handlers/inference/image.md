# tokevo-services/services/core/internal/handlers/inference/image

## handler.go

Package image serves the OpenAI Images API (/v1/images/generations and /v1/images/edits) as a passthrough dialect.

The request is forwarded byte-for-byte to the catalog provider of the requested model, exactly as /v1/chat/completions, /v1/messages and /v1/responses are: `model` is resolved in the catalog and replaced by the provider's own id, and nothing else in the body is read for any purpose but bounding its cost. The provider's answer is relayed unchanged — the images as the provider returned them (b64_json), its own `usage` block, its own error shapes.

Tokevo owns no image product here. There is no image-only provider kind, no default-image flag, no re-upload of the result into media storage and no invented token count: a second image model is one catalog row. What this handler adds over a plain forward is what every dialect gets — admission under the per_image price (passthrough.Admission.Images), the usage row, the usage-limit reservation, guardrails on the prompt (the JSON body as is; the multipart form's prompt through a JSON projection, multipartScreen) and data capture.

### `usageSource`

usageSource is the token_usage `source` of an Images API row. Distinct from "proxy" so analytics can tell an image generation from a text forward: its cost is the per_image line, and its token counts are the provider's own `usage` block when it sends one (zero when it does not).

### `ImageHandler`

ImageHandler forwards Images API requests.

### `ImageHandler.imagesCap`

imagesCap is TOKEVO_BILLING_MAX_IMAGES_PER_REQUEST: the most images one request may ask for. The body goes out unchanged, so a larger `n` is refused where billing is enforced rather than clamped.

### `NewImageHandler`

NewImageHandler is the DI constructor.

### `ImageHandler.serve`

serve is the one path both routes take: read what bounds the cost, resolve the model, forward.

- `if req.Stream {`: A streamed answer carries no countable data[] (the usage scanner's SSE ledger has no image count), so the per_image charge would be lost; the Images API is served as one JSON answer.
- `providerModel, provider, err := h.resolver.SelectProviderModelForModelPublicID(ctx, model)`: Only active models are served, whatever the principal. Only an unknown model is a 404; any other resolver error is ours.
- `model = passthrough.CanonicalModelKey(model, providerModel)`: Record and admit under the catalog id, not the caller's spelling (which may be an alias); see passthrough.CanonicalModelKey.
- `upstream := strings.TrimSpace(providerModel.ProviderOriginalModelID)`: Always handed to the rewrite, which leaves an already-matching value alone.
- `EstimatedInputTokens: estimateTextTokens(req.TextBytes),`: The prompt and the other text fields; an edit's image bytes are not a prompt and are not estimated as one.

### `estimateTextTokens`

estimateTextTokens is four characters per token, rounded up and at least one, the ratio usagelimits.EstimateJSONStringTokens uses, computed from a byte count, so a 32 MiB body is not copied three times to be counted. Bytes are at least as many as characters, so the estimate is the same or higher.

### `parseRequest`

parseRequest reads what bounds an Images API request's cost from the captured body: the model, the image count, the requested quality and the prompt. A JSON body is a generation; OpenAI's multipart form is an edit, read with the boundary the Content-Type header declares (the one the upstream parses with), which is returned for the rewrite and the screen. The body itself is never decoded into a struct — it is forwarded as sent.

- `req.Model = passthrough.ModelOfRequest(c, raw)`: One parse per request: the model gate already read `model`.

## multipart.go

### `rewriteMultipartModel`

rewriteMultipartModel replaces the value of the `model` field in OpenAI's multipart/form-data edits body with the provider's own model id, in place.

It is the multipart counterpart of passthrough.RewriteBody's `model` edit, and it keeps the same promise: every other byte of the form — the image parts, the mask, the boundary, the part order, the headers — goes out as the caller sent it. The form is not decoded and re-encoded (which would change the boundary and the part headers); the model part's value bytes are spliced.

boundary is the Content-Type header's, the one the upstream parses with; the body's own first line is never consulted.

### `multipartScreen`

multipartScreen is the guardrail projection of an edits form (passthrough.Admission.Screen). Guardrails read JSON, and the form is not JSON, so the prompt is screened as the JSON object it would have been on /images/generations — `{"model": …, "prompt": …}` — and a masked or cloaked prompt is spliced back into the form's `prompt` part. A block is written by the hook itself, exactly as for a JSON body.

## route.go

### `ImageRoute`

ImageRoute registers the Images API routes.

### `NewImageRoute`

NewImageRoute creates a new ImageRoute instance.

### `ImageRoute.RegisterRouter`

RegisterRouter registers the image routes.

AuthzAuthOnly + ScopeNone, as for the other inference dialects: the request is caller-scoped through the app user handed to the handler, and the gateway's inference key class covers the /v1/images prefix. There is no /variations route: OpenAI serves variations for dall-e-2 only, and the catalog carries no such model, so the gateway's NoRoute 404 is the truthful answer.
