# tokevo-services/services/core/internal/handlers/insights/outcomes

## handler.go

Package outcomes serves the outcome reporting surface — the Tokenomics "value" link between AI spend and what it produced:

```text
POST /v1/outcomes   report an outcome (idempotent on external_id)
GET  /v1/outcomes   the reporter's own outcomes
```

The value VIEW (spend per outcome, cost per KLOC, attributed share) is not here: it is one more route of the analytics family, mounted at every scope level with that level's gate — see handlers/usage/usage handler_value.go.

### `maxReportBytes`

maxReportBytes bounds a report body. 500 execution ids at 36 bytes plus the metadata fits in a fraction of this; anything larger is not a report.

### `Handler`

Handler serves the outcome routes.

### `NewHandler`

NewHandler wires the handler.

### `actorOf`

actorOf is the reporter as the signed principal describes it. Organization, team and key are the credential's; the user is the resolved app user when the gateway stamped one, else the principal's id.

### `parseTimeParam`

parseTimeParam reads a YYYY-MM-DD or RFC 3339 query value; a date-only end bound is exclusive of the next day (the whole day is included).

## route.go

### `Route`

Route mounts the outcome reporting surface on /v1.

### `NewRoute`

NewRoute wires the route.

### `Route.RegisterRouter`

RegisterRouter separates report and verification authority at the active organization.

## runs.go

### `Route.ValidateRun`

ValidateRun validates correlation before any upstream work or money admission. The header cannot nominate another organization or reporter's run.

## runs.go

### `Route.ValidateRun`

The refusal at a budget has the error shape of both OpenAI and Anthropic, so either client shows the message. It is a 400 and not a 429: clients repeat a 429 for minutes, and a run that has no money left would hang.
