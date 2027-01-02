# tokevo-services/services/core/internal/infra/database/repository/content/capturerepo

## browse.go

### `rowSelect`

rowSelect is the browse projection: the index row, the person and the metered cost joined from token_usage by execution id (never stored on the capture row: capture is not billing evidence).

### `where`

where builds the shared filter clause for records.

### `failedPredicate`

failedPredicate is what "failed" means everywhere: the status=error filter, its complement status=ok, and the summary's failed tile. A record with an error_class is failed even when its status is 2xx (a stream that broke after the headers went out).

### `tsQuery`

tsQuery turns free text into a prefix-matching AND query (simple config).

### `Repository.UserSessionRecords`

UserSessionRecords is SessionRecords limited to one user's records: a member's own export reads only these, even from a shared session.

### `Repository.FoldSessions`

FoldSessions upserts every session touched by records uploaded since the watermark from the full set of its records (idempotent).

### `foldSessionsSQL`

foldSessionsSQL upserts the sessions the touched query names. One with no record left is not written.

### `exportDB.domain`

- `out.Request.SubjectUserID = *e.SubjectUserID`: The subject lives in its own column, never in the request JSON a caller could have shaped: the exporter reads it from here.

### `selfExportGuardUserID`

selfExportGuardUserID is stored as the only user_ids entry of a self export's request JSON. It matches no user, so a worker from before that schema change (which ignores scope and subject_user_id) that claims the row during a rolling deploy or rollback selects no session and writes an empty dataset, instead of running it as an organization-wide export. Current code reads the subject column and drops this value (exportDB.domain).

### `exportSelect`

exportSelect is the export projection with the requester's address.

### `Repository.CreateExport`

- `` return r.db.WithContext(ctx).Exec(`INSERT INTO capture_exports (id, organization_id, format, request, stora... ``: scope and subject_user_id keep their defaults ('org', NULL).

### `Repository.CreateSelfExport`

CreateSelfExport queues a member's own export unless they already hold MaxActiveSelfExports queued or running. Two requests at once are serialized on a transaction-scoped advisory lock per (organization, member), and the count is read by a statement that starts after the lock is held, so it sees any export a previous holder committed.

### `Repository.SelfCounts`

SelfCounts counts one member's own records in [from, to) and their active exports (capture_records_org_user_time serves the record count).

### `Repository.ForeignSessionKeys`

ForeignSessionKeys returns the keys among keys in which userID wrote no record in orgID.

### `Repository.SharedSessionKeys`

SharedSessionKeys returns the keys among keys in which anyone but userID wrote a record in orgID; the same live test the self preview applies.

### `claimableExport`

claimableExport is a queued export, or a running one whose lease ran out.

### `liveOrgExport`

liveOrgExport is a running export of e's organization, other than e, whose lease still holds.

### `exportClaimCandidates`

exportClaimCandidates bounds how many organizations one claim attempt tries.

### `Repository.ClaimExport`

ClaimExport leases the oldest claimable export, never two of one organization at once.

The one-running-per-organization rule cannot be a NOT EXISTS alone: under READ COMMITTED two workers' statements can each take their snapshot before the other's claim commits, both see no running export, and both claim one (SKIP LOCKED only keeps them off the SAME row). So the claim for an organization runs under a transaction-scoped advisory lock keyed on it, and the NOT EXISTS is evaluated by a statement that starts AFTER the lock is held — a fresh snapshot, which sees any claim a previous holder committed (the lock is released only after its commit is visible). The lock is TRIED, never waited on: an organization another worker is claiming for right now is skipped, and the next candidate organization tried instead.

- `var orgs []uint`: A hint, not the rule: organizations with claimable work and no live export in this snapshot, oldest waiting first. Everything is re-checked under the lock.

### `Repository.RenewExport`

RenewExport extends a running export's lease, fenced on the exact lease the caller holds.

### `Repository.FinishExport`

FinishExport records an export's outcome, fenced on the lease the finisher holds: a worker whose lease was reclaimed writes nothing.

### `exportSessionsWhere`

exportSessionsWhere is the session selection an export request makes; the export itself and its preview share it.

- `parts := []string{"s.organization_id = ?", "s.last_at >= ?", "s.first_at < ?"}`: The folded session's window bounds every export, a member's too: a member's record in [from, to) implies the session overlaps it, so the bounds change no result and let capture_sessions_org_last prune the scan before the per-record checks below.
- `` parts = append(parts, `ARRAY(SELECT DISTINCT t FROM capture_records ct, unnest(ct.tags) AS t ``: A member's own export judges tags on the member's own records: a folded session's tags mix every writer's, which would select a shared session on someone else's tag (and let the preview reveal it). As for an organization export, the selected session is then written whole, here meaning all of the member's records in it.
- `` parts = append(parts, `EXISTS (SELECT 1 FROM capture_records cr WHERE cr.organization_id = s.organization_id ``: A member's own export: every session they wrote at least one record to inside the window, including one another person started (whose folded user_id is that first writer, not them). The window is judged on the member's records, not the folded session's, so someone else continuing a session neither selects it nor shows in the member's preview.
- `parts = append(parts, "NOT EXISTS ("+othersRecords+")")`: A member's export drops a shared session's labels (they judge other people's steps too), so only a session wholly theirs can count as resolved.

### `Repository.PreviewExport`

PreviewExport counts what ExportSessions would select in one aggregate, applying max_turns on the folded record count (the one per-trajectory filter the index can answer).

### `othersRecords`

othersRecords finds a record in session s written by anyone but the subject (the one placeholder).

### `Repository.previewSelfExport`

previewSelfExport counts a member's own export: the sessions they wrote to and, per session, only their own records with content (a step count over the folded session would include other people's; metadata-only records are counted apart, as the export leaves them out), with max_turns on that count. A shared session counts as unlabelled, as the export writes it.

### `Repository.IsMember`

IsMember reports whether userID holds a seat in orgID as a live user (a soft-deleted account keeps none).

## imports.go

### `Repository.CreateImport`

The partial unique index allows one running import per organization, across replicas.

### `Repository.InterruptStaleImports`

A replica that dies cannot end its import. Reading or creating an import ends one whose heartbeat stopped, so no sweep is needed.

### `Repository.SaveImportProgress`

It also runs once after an import was cancelled, to keep the last counts. It must not bring back `waiting_until`.

## repository.go

Package capturerepo is the Postgres store behind domain/content/capture: settings, destinations, the staging outbox, the search index and the block index. It runs on the capture pool (ProvideCaptureDB), never on settlement's.

### `Repository`

Repository implements capture.Repository.

### `New`

New builds the repository on the capture pool.

### `RecordOwnerSQL`

RecordOwnerSQL is the statement an operator runs (in core's schema) to record backend as the owner after moving the platform objects. It is an upsert keyed by the singleton id: an upgraded database whose S3 owner was only inferred from existing platform rows has no row yet, and an UPDATE would change nothing there. The mismatch log prints exactly this text, and the Postgres tests run it.

### `Repository.PlatformBackend`

PlatformBackend is the owner of the platform capture objects as a claim would settle it, without recording anything: the recorded owner; else "s3" when platform object references already exist (an upgrade, see ClaimPlatformBackend); else "" (a fresh install, nothing owned yet).

### `Repository.ClaimPlatformBackend`

ClaimPlatformBackend makes sure capture_platform_backend names an owner of the platform capture objects and returns it. When no owner is recorded it records one in a single statement: "s3" when any platform object reference already exists (an upgrade: before Tokevo Lite the platform store was S3 only, whatever its bucket is called), else configured (a fresh install). The INSERT's source is guarded by WHERE NOT EXISTS on the owner row, so once an owner is recorded no legacy scan runs on later starts; ON CONFLICT DO NOTHING plus the read-back still settle concurrent first starts on one owner.

### `Repository.UpsertSettings`

UpsertSettings saves the policy. A shorter retention also applies to the records already stored; a longer one does not extend them.

- `` return tx.Exec(`UPDATE capture_records SET expires_at = created_at + (? * interval '1 day') ``: Blocks go by the current retention, so records must not outlive it.

### `Repository.Expired`

Expired walks expired records in (expires_at, execution_id) order after the cursor (capture_records_expiry); rows are deleted separately, once their objects are gone.

### `Repository.DeleteRecords`

DeleteRecords deletes the rows and, in the same transaction, folds the sessions they belonged to again, so a session never shows a deleted record's title or totals. A session with no record left is EmptySessions' work.

### `Repository.DeleteStaged`

DeleteStaged deletes staged records by the identity their index row carries.

### `Repository.RecordsOutside`

RecordsOutside walks (uploaded_at, execution_id) downwards.

### `Repository.RemoveBlock`

RemoveBlock holds the row while the objects go. An upload that already decided to reuse the block waits for the lock and then inserts the row anew, which CompleteOutbox answers with ErrBlockGone.

### `Repository.EmptySessions`

EmptySessions walks sessions without a record in primary-key order.

### `Repository.StaleBlocks`

StaleBlocks walks stale blocks in primary-key order after the given block, so blocks kept after a failed object delete do not hide the rest.

### `Repository.RecordsInRange`

RecordsInRange walks one organization's records created in [from, to) in (created_at, execution_id) order after the cursor (capture_records_org_time). It deletes nothing: Purge deletes the objects, then DeleteRecords the rows.

- `where, args := "organization_id = ?", []any{orgID}`: The user predicate is added only when a principal is named, so a scoped purge walks capture_records_org_user_time instead of every record of the organization in the range.

### `cursorTime`

cursorTime is the keyset start: the zero cursor starts before every row.

## sync.go

### `queueSync`

Runs in the transaction that stores the record, so a stored record is either queued or was never meant to be. It reads the tags from the stored row, and it does nothing for an organization without a sync.

### `Repository.ClaimSync`

A claim moves `next_attempt_at` into the future instead of using a lock that is held, so two replicas never send the same call and a replica that dies gives its calls back after five minutes.

## rules.go

### `modelPatterns`

`_` and `%` are common in model names and mean something in LIKE, so they are escaped.

### `Repository.PreviewRules`

Reads usage and not captures, because calls that are not captured now have to be counted too. Modes are tried from the strictest to the widest, which is the same as "the rule that records least applies".

### `Repository.MeasureStorage`

Answers the organizations whose figure changed, so that only their cached policy is dropped. `COALESCE(stored_bytes, bytes / 4)`: blocks written before migration 000018 have only their plain size, and a limit must not stop an installation because of a figure that is too high.
