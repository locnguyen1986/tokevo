# tokevo-services/services/core/internal/handlers/inference/refusaldialect

## dialect.go

Package refusaldialect decides which error dialect an admission refusal is written in on the frozen inference routes (an AZ-30 revision).

WHY. AZ-30 gives every admission refusal one flat envelope on every route: `{"error":"<code>","message":...,<siblings>}`. That is not the error shape the agent CLIs parse. Claude Code and omp read Anthropic's `{"type":"error","error":{"type","message"}}` on /v1/messages; Codex and the OpenAI SDKs read `{"error":{"message","type","code"}}` on /v1/chat/completions and /v1/responses. With the flat envelope they cannot find the message, so a 402 shows as a generic failure.

WHAT CHANGES. With a route switched on, the refusal is written in that route's dialect: the `error` field becomes the dialect's error OBJECT (carrying the Tokevo code in `error.code`), and everything else the flat envelope carried beside it — `billing`, `result`, `retryable`, `retry_after_seconds` — stays a top-level sibling. The HTTP status, `Retry-After` and every other header are unchanged, so no client's retry behaviour changes; only what it can read does.

WHY A PER-ROUTE SWITCH. Replacing the top-level `error` string with an object breaks any consumer that string-matches `error`, and these routes are the frozen public API. So the dialect bodies are opt-in per route (TOKEVO_CORE_INFERENCE_DIALECT_REFUSALS), off by default, and the flat envelope is byte-identical while a route is off. See the frozen-API exception recorded next to R11 in tokevo-services/AGENTS.md.

Only admission refusals go through here: the credit gate, the usage-limit 429 and traffic-guard. Provider errors are relayed as the provider sent them. A handler's own request errors are out of scope and keep whatever shape that handler writes: /v1/messages and /v1/responses already answer in their dialect, but /v1/chat/completions still writes some of its own errors (an unknown model's 404, for one) as the platform envelope `{"code":"<uuid>","error":"<text>","message":...}`, switch or no switch.

### `Dialect`

Dialect is the error shape a refusal is written in.

### `Flat`

Flat is the AZ-30 envelope, `{"error":"<code>","message":...}`. It is the default on the three frozen dialect routes, and the only shape on System One. The Images API is not frozen and always answers in OpenAI's shape.

### `Anthropic`

Anthropic is `{"type":"error","error":{"type","message","code"}}`.

### `OpenAI`

OpenAI is `{"error":{"message","type","param","code"}}`, which both Chat Completions and Responses clients decode.

### `RouteChat`

Route names accepted by TOKEVO_CORE_INFERENCE_DIALECT_REFUSALS.

### `Routes`

Routes records which frozen routes answer refusals in their own dialect.

### `Routes.Any`

Any reports whether any route is switched on.

### `RoutesFrom`

RoutesFrom maps the configured route names onto Routes. Names are matched case-insensitively; config.Load has already refused unknown ones.

### `contextKey`

contextKey is where Middleware records the dialect for the matched route.

### `Middleware`

Middleware records, for the route gin matched, which dialect a refusal on it is written in. It must run ahead of every writer that consults Of — v1_route.go mounts it on the /v1 group before traffic-guard.

The route is read from c.FullPath(), the registered pattern, never from the raw URL, so a path a caller spells differently cannot pick a dialect.

### `ForPath`

ForPath is the dialect a registered route pattern answers refusals in.

- `return OpenAI`: Not a frozen route and not behind the switch: the Images API is OpenAI's and its clients (the OpenAI SDKs) read `error.message`.

### `Of`

Of is the dialect the current request's refusals are written in; Flat when the middleware did not run or the route is switched off.

### `Envelope`

Envelope builds the refusal body in dialect d. code is the Tokevo refusal code, message the sentence the caller is shown, and siblings the fields the flat envelope carries beside `error` and `message`; they stay top-level.

For Flat it returns the AZ-30 envelope exactly as the writers built it before the dialects existed: `error` is the code and `message` sits beside it.

### `AnthropicErrorType`

AnthropicErrorType is the Anthropic `error.type` for a status, from Anthropic's published error list. Claude Code and the Anthropic SDKs branch on the status; the type is what they print.

### `OpenAIErrorType`

OpenAIErrorType is the OpenAI-style `error.type` for a status. It matches the types the Responses handler already writes for its own errors, plus billing_error for 402, which OpenAI does not define.

None of these is a type Codex gives special meaning to (it reads `usage_limit_reached`, `usage_not_included` and `insufficient_quota` on a 429), so a refusal written this way is classified exactly as the flat one was: by status.
