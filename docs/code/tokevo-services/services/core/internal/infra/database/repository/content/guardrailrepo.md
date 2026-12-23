# tokevo-services/services/core/internal/infra/database/repository/content/guardrailrepo

## repository.go

Package guardrailrepo persists guardrail policies, bindings, settings and match events (domain/content/guardrail).

### `Repository`

Repository implements guardrail.Repository.

### `NewRepository`

NewRepository wires the repository.

### `policyRow.AllowUnscreenedVoice`

AllowUnscreenedVoice is guardrail_policies.allow_unscreened_voice.

### `Repository.History`

- `AllowUnscreenedVoice bool`: AllowUnscreenedVoice is the version row's flag.

### `Repository.Stats`

- `` if err := db.Raw(`SELECT count(*) FILTER (WHERE action = 'block' AND stage = 'input') AS blocked, ``: Blocked requests are INPUT blocks: refused before admission, never sent to a provider and never charged. An output block was served (and is charged for the tokens the provider produced), so it is not one.

### `Repository.PurgeEvents`

PurgeEvents deletes events older than each organization's retention (30 days for organizations without settings).
