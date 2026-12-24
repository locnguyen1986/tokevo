# tokevo-services/tests/cmd/usagestub

## chat.go

### `stub.chat`

- `writeJSON(w, http.StatusBadRequest, map[string]any{"error": map[string]any{"message": "bad json"}})`: Preserve the original malformed-JSON Chat error body.
- `if stream.terminal("", map[string]any{`: Legacy Chat final usage is unconditional, regardless of stream_options.

## config.go

### `config`

Counts are synthetic wire evidence, not tokenizer output or financial prices. Messages input excludes read/create cache tokens; Chat/Responses input includes cached tokens, exactly as in the respective native dialects.

### `rejectSecretEnvironment`

Local test-only server: it never loads keys, makes upstream requests or stores caller bodies. Reject inherited provider/financial credentials at process boot.

## images.go

### `syntheticPNG`

A dummy transparent 1x1 PNG; no remote URL, filesystem write or image fetch.

### `stub.images`

- `writeError(w, http.StatusBadRequest, false, "image streaming is outside this synthetic stub slice")`: This minimal slice supports native JSON Images, not an invented Chat SSE translation. Messages/Responses use their own native SSE below.

## main.go

Command usagestub is a deterministic, credential-free upstream for local usage tests. It serves native Chat, Messages, Responses and Images shapes, makes no outbound calls and stores no request data. Explicit :9876 binding is retained for the existing dev-container invocation; local default is loopback.

### `handleChat`

Kept for the legacy regression tests and existing in-package test callers.

## wire.go

### `stub.prepare`

- `if strings.Contains(req.Model, "error") {`: Preserve the original Chat alias/substring failure behavior in all dialects.

### `streamWriter.terminal`

- `return false`: incomplete streams never manufacture final usage/stop evidence
