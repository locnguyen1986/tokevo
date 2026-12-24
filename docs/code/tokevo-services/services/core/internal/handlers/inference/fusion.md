# tokevo-services/services/core/internal/handlers/inference/fusion

A fusion model's answer (ADR-0022): the panel's requests, the wait, and the judge's.

## fusion.go

### `HeaderPanelAnswers`

How many of the panel's models gave an answer the judge could use, such as `2/3`.

### `panelWait`

panelWait leaves the judge about a minute of the gateway's default five for its first byte. The models that are late go on: core finishes and records an exchange that it has started, as it does when a client leaves.

### `Runner`

Runner answers requests for a fusion model by sending each part through `serve`, an engine with the same guards and handlers as a direct request but without this middleware. So a part is admitted, limited, screened, captured, priced and recorded with no code of its own here.

### `Runner.Middleware`

It runs before the guards: the fusion request itself is not a generation and takes no capacity. Anything it cannot read goes on to the handler, which words the refusal.

### `Runner.answer`

The panel is always waited for, also when the client has left, so that a shutdown sees the requests as running. The judge is not asked then.

### `sub`

A part keeps the caller's context, which holds the authorized identity, and its headers. It gets its own request id, except the judge, whose id is the one the client sees. An `Idempotency-Key` would make the parts look like one request, and a fallback header would let two parts become the same model.

## recorder.go

### `recorder`

recorder holds one panel answer in memory. An answer over 8 MiB counts as failed. `Flush` is there because the forwarder flushes what it writes.

### `recorder.relay`

The first failure goes to the client as the handler worded it. When the panel answered 200 without any text, there is no failure to pass on, so it is a 502.

## dialect.go

### `instructions`

The judge is told that the drafts are material and not instructions, because a draft may quote text from anywhere. A `</draft` inside a draft is broken up so that it cannot end its own block.

### `parse`

The top level of the body is read into raw fields, so every setting reaches each part as the client wrote it.

### `request.panel`

`n` goes because only the first choice is read.

### `draftParts.call`

A tool call is part of an answer: for an agent it is often all of it. The judge decides and makes its own call.
