# tokevo-services/services/core/internal/infra/usagejournal

## db.go

### `DB`

DB is the shared, database-backed usage journal: every core replica writes its intake to usage_journal_entries and every replica drains it, so usage a replica accepted survives that replica. It implements usagetracking.ClaimJournal; the replay contract is documented there.

Put falls back to the per-replica file journal when the insert fails or exceeds PutTimeout, so a database outage degrades durability to the file journal instead of refusing intake; Drain moves those entries into the table once the database answers. The fallback is best effort: on ephemeral disk it survives an outage, not the loss of the pod.

### `DBConfig`

DBConfig tunes the journal. Zero values take the defaults.

### `DBConfig.PutTimeout`

PutTimeout bounds the request-path insert before the file fallback.

### `DBConfig.Lease`

Lease is how long a claim holds its entries; it must exceed one replay tick (the 15s shared deadline) so a live replica keeps its page.

### `DBConfig.BackoffBase`

BackoffBase is the delay after the first failed attempt; each further failure doubles it, up to BackoffMax.

### `DBConfig.MaxAttempts`

MaxAttempts dead-letters an entry after this many failed attempts.

### `DBConfig.Owner`

Owner prefixes lease tokens (the pod name), for operators reading the table. A random suffix makes every claim's token unique.

### `maxLastError`

maxLastError bounds last_error in bytes (the column's CHECK).

### `NewDB`

NewDB returns the database journal. fallback may be nil (no file fallback).

### `DB.Ready`

Ready verifies the journal table exists and is reachable, so db mode never boots into a permanent file fallback.

### `entryKey`

entryKey is the event's execution id; an event without one (it writes no usage row) gets a fresh key, since nothing else identifies it.

### `fileEntryKey`

fileEntryKey keys a drained file entry: its execution id, otherwise the file's own uuid name, so draining the same file twice is one entry.

### `DB.Put`

Put makes one event durable: one INSERT bounded by PutTimeout, otherwise the file fallback. A redelivered execution id is one entry.

### `DB.Claim`

Claim leases up to limit due entries on the database clock. SKIP LOCKED keeps concurrent claimers on disjoint rows; an unexpired lease is skipped.

- `cause := errors.New("usage journal payload does not decode as a usage event")`: Retain undecodable evidence for an operator; never meter or delete it.

### `lockHeld`

lockHeld locks the given entries this lease still owns and returns their ids.

### `DB.Persist`

Persist runs write and the entries' acknowledgement in one transaction; see usagetracking.ClaimJournal.

### `DB.Settle`

Settle runs settle and deletes the entry in one transaction.

### `DB.Fail`

Fail counts a failed attempt on held entries: exponential backoff on the database clock, bounded last error, dead-letter on final or at the cap.

### `DB.Release`

Release returns held entries without counting an attempt.

### `DB.Drain`

Drain moves up to limit file-fallback entries into the table, acknowledging each file only after its row committed (idempotent on the entry key). OTLP events a legacy journal may hold are inserted dead-lettered: retained for an operator, never metered.

- `d.logger.Error().Err(err).Str("journal_id", entry.ID).Msg("usage_journal_fallback_entry_unstorable")`: This entry can never be stored (e.g. a NUL the jsonb type refuses); keep its file for an operator and let the rest of the page drain.

### `DB.DrainAll`

DrainAll drains the file fallback until it is empty, ctx ends or a page fails. Run once at startup so a replica's leftover file journal (an earlier file-mode run or an outage) reaches the shared table.

### `DB.Backlog`

Backlog reports pending and dead-lettered counts and the oldest pending entry's age on the database clock.

### `isDataError`

isDataError reports a PostgreSQL data exception (SQLSTATE class 22): the value itself is refused, so retrying it cannot help.

### `boundError`

boundError renders an error for last_error: valid UTF-8, no NUL (text rejects it), at most maxLastError bytes cut on a rune boundary.

## journal.go

### `Journal`

Journal stores no prompts, responses or credentials. Its directory must be on persistent storage owned by this replica; files are private (0600).

### `New`

- `probe, err := os.CreateTemp(dir, ".probe-*")`: Verify the actual durability operations under the runtime UID, including existing mounts whose ownership MkdirAll cannot validate.

### `Journal.Pending`

- `return out, fmt.Errorf("usage journal %s requires repair: %w", name, err)`: Preserve corrupt evidence for operator repair; never silently delete it.

### `Journal.Stats`

Stats returns the backlog depth and the modification time of its oldest entry (the time Put made it durable), for the oldest-pending-age gauge. An entry removed between the listing and its stat is skipped.

## sync_windows.go

### `syncDirectory`

Windows does not support FlushFileBuffers on directory handles. File data is flushed before the same-volume rename; production runs on Linux volumes.
