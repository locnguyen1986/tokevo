# tokevo-services/services/core/internal/infra/database/repository/insights/insightlinkrepo

## repository.go

Package insightlinkrepo is the persistence side of the Insights reconciler (domain/insights/insightlink): bounded lookups over token_usage, client_sessions and client_telemetry_events, and one transactional writer for the link ledger and the metered rollup. It never writes token_usage.

### `insightsOptInSQL`

insightsOptInSQL mirrors clientsessionsrepo: only organizations that switched Insights on get sessions built and links recorded.

### `requestColumns`

requestColumns reads a metered row into insightlink.Request; user_id is text on token_usage and is admitted only when it is a number.

### `tickLockKey`

tickLockKey names the reconciler's deployment-wide hold. It is keyed by the schema as well, so two deployments sharing one database (or two test schemas) do not exclude each other; every replica of one deployment uses the same search_path and so the same key.

### `unlockTimeout`

unlockTimeout bounds the release, which runs even when the tick's context has already expired.

### `Repository.Exclusive`

Exclusive takes a SESSION advisory lock with pg_try_advisory_lock (never waits) on one pinned pool connection and runs the whole tick on that same connection, so the lock and the work share one backend and the tick needs one connection, not two. A transaction-scoped lock would instead hold a transaction (and its snapshot) open for the whole tick. The lock is released on the same session; if the release cannot be confirmed the connection is discarded, which ends the session and with it the lock, rather than being returned to the pool still holding it.

- `tickErr = fn(&Repository{db: pinned})`: The tick's own error is returned as it is; only a failure to pin the connection or take the lock is this method's to wrap.

### `discard`

discard marks the pinned connection bad so database/sql closes it instead of pooling it: a session that may still hold the lock must end.

### `Repository.Unlinked`

- `idBound, args := "", []any{since}`: An incremental scan (afterID > 0) adds an id bound: every partition's primary key (id, created_at) serves it, so a quiet tick reads only the rows above the floor instead of anti-joining the retention window.

### `optInFingerprintSQL`

optInFingerprintSQL names the opted-in organization set: a change (one switching Insights on, or off) makes the next tick a full scan.

### `Repository.ScanState`

ScanState reads the cursor and the frontier in one statement, so the clock, the id ceiling and the opt-in set come from one snapshot taken before the scan they bound. max(id) is one backward probe of each partition's primary key.

### `Repository.SaveScanCursor`

SaveScanCursor upserts the one cursor row.

### `Repository.Stale`

- `` err := r.db.WithContext(ctx).Raw(`SELECT `+requestColumns+`, COALESCE(l.session_row_id, '') AS prior_sessio... ``: The same opt-in as Unlinked: an organization that switched Insights off has its links left as they are (the sweep ages them out), not rebuilt.

### `rowIDSQL`

rowIDSQL is clientsessions.RowID in SQL: sha256("org|user|session_id").

### `Repository.LaunchMatches`

- `` err := r.db.WithContext(ctx).Raw(`SELECT c.id, m.id AS session_row_id ``: Scoped by organization AND user like every other tier: a person belongs to several organizations under one user id, and a request of one must never roll into a session of another. Prefer the telemetry session whose window holds the request; else the one that started closest to it (one launch can hold several sessions: /clear in Claude Code starts a new session id in the same process).

### `Repository.WindowMatches`

- `` err := r.db.WithContext(ctx).Raw(`SELECT c.id, m.id AS session_row_id ``: The most recently started telemetry session of the owner (organization, user) on that key whose window (plus slack) holds the request.

### `Repository.Apply`

Apply is the one writer: request-derived sessions first (so the links' foreign key holds), then the links, then the rollup of every touched session, then the cleanup of request-derived rows nothing points at.

- `if len(unchanged) > 0 {`: A decision that stood is not rewritten; its decision time still advances, so the oldest-decision-first rotation moves on to the next stale rows instead of re-reading these every tick.

### `apiSessionRow`

apiSessionRow is one request-derived session as upsertSessions sends it.

### `upsertSessions`

upsertSessions writes every request-derived session of a pass in one statement. The upsert widens the window and adds to the models, never narrows; a row it would leave as it is is not rewritten (the DO UPDATE WHERE), so re-evaluating requests a session already holds costs no write.

### `rollup`

rollup recomputes the metered figures of every touched session from the ledger, resets a session left without links, and drops a request-derived row nothing points at. Every touched session is recomputed (so a figure that changed under an unchanged link, such as a cost settled after the link, is still picked up), but a row is written only when a figure, the link quality or the source actually differs. Every writer that changes links — Apply and Sweep — ends with it, so client_sessions.metered_\* is always what the ledger says.

- `` if err := tx.Exec(`UPDATE client_sessions cs SET ``: A touched session that lost its last link: back to no metered figures.
- `` if err := tx.Exec(`DELETE FROM client_sessions cs ``: A request-derived row nothing points at any more says nothing.

### `Repository.Sweep`

Sweep drops the ledger rows of requests older than `before` and rolls up every session they pointed at, so a session whose evidence aged out reads as having none (and a request-derived row with nothing left is deleted) rather than keeping the figures it had the moment before the sweep.
