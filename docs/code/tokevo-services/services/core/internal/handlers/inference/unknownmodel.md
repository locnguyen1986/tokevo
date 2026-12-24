# tokevo-services/services/core/internal/handlers/inference/unknownmodel

## unknownmodel.go

Package unknownmodel records an inference request answered 404 because nothing can serve the model it named.

Every such answer is counted, on the existing reject series and on tokevo_inference_unknown_model_total by endpoint family and by what answered it, and is logged at most once per credential per SampleInterval. The log line names the requested model, truncated to MaxLoggedModelBytes, with the organization, principal and API-key row id, so a client stuck in a loop on a model Tokevo does not carry can be identified from logs alone. It never carries the request body or any credential material.

### `SampleInterval`

SampleInterval is the shortest gap between two log lines for one credential.

### `MaxLoggedModelBytes`

MaxLoggedModelBytes bounds the logged model string. The field is caller-supplied and may be any length up to the body limit.

### `samplerMaxKeys`

samplerMaxKeys bounds the sampler's memory. Keys are authenticated credentials (an API-key row id, or a user id), never caller-chosen strings.

### `Note`

Note records one unknown-model 404 written by a dialect handler.

### `NoteReplayed`

NoteReplayed records one unknown-model 404 the model gate replayed.

### `notedKey`

notedKey marks a request answered as an unknown model, so the model gate records only that 404 and never another one a handler might write.

### `Noted`

Noted reports whether Note or NoteReplayed ran for this request.

### `sampler.emit`

emit is the log sink; tests replace it.

### `logLine`

logLine is what one sampled log line carries.

### `sampler.allow`

allow reports whether key may log at now, and how many lines it suppressed since its last one.

### `sampler.evictLocked`

evictLocked drops idle entries, or everything when none is idle. Losing an entry only lets that credential log one line early.

### `Truncate`

Truncate cuts s to at most max bytes without splitting a UTF-8 sequence.
