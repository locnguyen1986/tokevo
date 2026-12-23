# tokevo-services/services/core/internal/infra/database/repository/insights/clienttelemetryrepo

## repository.go

### `Repository.Store`

Store persists a batch of sanitized events and folds the ACCEPTED ones into the client_sessions projection, in one transaction so a session row never runs ahead of the events it summarises.

Acceptance is decided by the event insert: ON CONFLICT DO NOTHING RETURNING id yields exactly the rows this call stored, so a replayed export (same fingerprints) folds nothing and the counters cannot double count.

- `var accepted []string`: One PostgreSQL statement is atomic, including constraint failures. The service's 2,000-record cap keeps parameters below PostgreSQL's 65,535 limit.

### `upsertSessions`

upsertSessions applies one batch's deltas: counters add, the window widens, a blank attribute fills and a set one is kept, models union. A row the reconciler built from requests alone (source 'api') that now receives telemetry under the same session id becomes 'mixed': both sides met.

### `promptCaptureChunk`

promptCaptureChunk bounds one capture INSERT. Six parameters per row keeps a full 2,000-record export far below PostgreSQL's 65,535-parameter limit.

### `capturePrompts`

capturePrompts stores the prompt text of ACCEPTED user_prompt events whose organization opted into summaries (the service already blanked the text otherwise) in client_prompt_captures, keyed by the event so a replay writes nothing. It runs after upsertSessions so the session row the capture references exists in this transaction. A session that already has a summary is marked as having pending prompts so the summariser revisits it.

Captures are inserted in bounded multi-row statements; RETURNING yields the session of each row actually stored, so conflicts still count nothing. Pending counters are bumped in sorted session order so concurrent ingests lock summary rows in one order.

### `MaxSamplesPerClientSignal`

MaxSamplesPerClientSignal bounds telemetry_vocabulary_samples per client and signal: enough to list a client's whole vocabulary, small enough that a misconfigured exporter cannot fill the table with random names.

### `Repository.RecordSamples`

RecordSamples implements clienttelemetry.SampleRecorder: a name seen again bumps its count; a new name is admitted only under the per-client bound. Best-effort by contract — the caller ignores the error.
