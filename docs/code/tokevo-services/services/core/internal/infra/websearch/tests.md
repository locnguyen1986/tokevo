# tokevo-services/services/core/internal/infra/websearch: tests

## adapters_test.go

### `recorder`

recorder is a fake provider: it records the last request and answers with a fixed status and body.

### `exaSearchAnswer`

exaSearchAnswer is trimmed from a live answer (2026-11-16).

### `TestSerper_OutOfCreditsIsOurs`

- `` rec := &recorder{status: 400, answer: `{"message":"Not enough credits","statusCode":400}`} ``: Serper's answer to an exhausted balance, observed live 2026-11-16.

### `TestClientsDoNotFollowARedirectWithTheKey`

A redirect is an answer, not an address to send the key to.
