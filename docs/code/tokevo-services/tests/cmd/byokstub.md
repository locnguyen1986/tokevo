# tokevo-services/tests/cmd/byokstub

## main.go

Command byokstub is a deterministic fake of the Anthropic and OpenAI APIs for bring-your-own-key runs (compose.dev.yml): core's TOKEVO_BYOK_ENDPOINT_OVERRIDES points both kinds at it, so an organization can add "its own" key, route real requests through it and watch the key fail, without a real provider account.

Keys:

- sk-ant-test-good…, sk-proj-test-good…  succeed with fixed usage
- sk-ant-test-revoked…, sk-proj-test-revoked…  answer 401
- sk-…-test-ratelimited…  answer 429;  sk-…-test-5xx…  answer 500

A model id starting "retired-" answers 404 in the provider's shape, as a retired model does.

Responses created with store (the default) can be retrieved and deleted at /responses/{id} by the same key only.

Models: claude-fable-5 answers 403 for every organization key (the "your plan does not include this model" case); a key containing "-platform" — the one a local platform provider is pointed here with — may use it, so Tokevo can serve the model the organization's key cannot. POST /_stub/revoke {"key": "..."} makes a good key answer 401 from then on, and POST /_stub/reset forgets every revocation.

Usage: go run ./cmd/byokstub -addr :9877

### `probeLatency`

probeLatency is the fixed delay of the model list, the call a key test makes.

### `keyOf`

keyOf reads the caller's key in either provider's shape and says which API it is speaking.

### `authorize`

authorize answers the key's failure, or returns false when the key may proceed.

### `handleModels`

- `time.Sleep(probeLatency)`: a key test that reads "0 ms" looks broken in a screenshot

### `stored`

stored holds the Responses objects created with store (the default), per key: like OpenAI, a stored response is visible only to the account that made it.

### `decode`

- `if anthropic {`: A model the account no longer has: each provider's own 404 shape.

### `handleStoredResponse`

handleStoredResponse is GET and DELETE /responses/{id}: the stored object, for the key that created it only.

### `sse`

sse writes one event stream. Only the Chat Completions dialect terminates with "data: [DONE]"; Anthropic and Responses streams end on their own event.
