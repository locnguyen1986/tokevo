# tokevo-services/services/core/internal/handlers/inference/refusaldialect: tests

## dialect_test.go

### `TestForPath`

- `{all, "/v1/images/generations", OpenAI},`: Not a frozen dialect route: System One is always flat, the Images API always OpenAI (its clients are the OpenAI SDKs), switch or not.

### `TestMiddlewareUsesTheMatchedRoute`

The middleware decides from the REGISTERED route, so the same URL reaches the same dialect however the caller spells it, and an unmatched path is flat.

### `TestEnvelopeShapes`

- `if len(siblings) != 1 {`: The siblings map the caller passed is not mutated.

### `TestOpenAITypesAreNotCodexQuotaTypes`

None of the OpenAI types is one Codex gives meaning to on a 429 (usage_limit_reached, usage_not_included, insufficient_quota), so a dialect body cannot change how Codex classifies a refusal.
