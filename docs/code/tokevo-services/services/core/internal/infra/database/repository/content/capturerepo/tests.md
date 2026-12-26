# tokevo-services/services/core/internal/infra/database/repository/content/capturerepo: tests

## browse_pg_test.go

### `TestClaimExportOnePerOrganizationUnderConcurrencyPostgres`

Many workers claiming at once start at most one export per organization, and a busy organization does not starve the others.

- `for {`: Sequentially, every organization is served: none waits behind org 1.

### `TestExportLeaseFencingPostgres`

A lease is a fencing token: once reclaimed, the old holder can neither renew nor finish, and the new holder can.

- `` require.NoError(t, db.Exec(`UPDATE capture_exports SET lease_until = now() - interval '1 second' WHERE id =... ``: The first worker stalls; its lease runs out and a second one reclaims.

### `TestPreviewExportAggregatePostgres`

The preview aggregate counts exactly what ExportSessions selects (plus max_turns on the folded record count), session_keys included.

## imports_pg_test.go

### `TestImportNeverWritesTheKeyPostgres`

Searches every table of the schema for the key, while the import runs and after it was cancelled and interrupted.

## platform_backend_pg_test.go

### `TestClaimPlatformBackendFreshInstall`

- `platformRecord(t, repo, "e_org", capture.DestinationOrg, "their-bucket")`: Org-destination rows are no evidence of a platform owner.
- `got, err = repo.ClaimPlatformBackend(ctx, "s3")`: Later claims keep the recorded owner.
- `` require.Error(t, repo.db.Exec(`UPDATE capture_platform_backend SET backend = 'gcs'`).Error) ``: The table admits only the two backends and a single row.

### `TestClaimPlatformBackendUpgradeBucketNamedLocal`

An S3 bucket may be literally called "local": an upgrade's existing platform records are S3's whatever the bucket name.

- `got, err := repo.PlatformBackend(context.Background())`: The read-only answer already says s3, and records nothing.

### `TestClaimPlatformBackendUpgradeExportOnly`

An upgrade whose only platform reference is a finished export.

### `TestClaimPlatformBackendConcurrent`

Concurrent first claims with different backends settle on one owner.

### `TestRecordOwnerSQLMovesLegacyDatabase`

The documented move, run for real: a legacy database (platform rows, no owner row, so the owner is inferred as s3) moved to local disk with the exact statement the mismatch log prints, then admitted as local. The same statement also replaces an existing row.

- `` res := repo.db.Exec(`UPDATE capture_platform_backend SET backend = 'local', recorded_at = now()`) ``: A plain UPDATE would change nothing here.
- `require.NoError(t, repo.db.Exec(RecordOwnerSQL("local")).Error)`: The documented upsert records the new owner.
- `got, err = repo.PlatformBackend(ctx)`: Admission of the new backend: the pre-check and the claim both say local.
- `require.NoError(t, repo.db.Exec(RecordOwnerSQL("s3")).Error)`: Moving back replaces the existing row.

## purge_pg_test.go

### `memStore`

memStore is a bucket in memory.

### `memStore.failGet`

- `failGet  string`: a Get whose key contains it fails

### `memStore.failDrop`

- `failDrop string`: a Delete whose key contains it fails

### `memStore.text`

text is every stored object decoded and joined.

### `memFactory`

memFactory holds the platform bucket and, when set, the organization's.

### `captureStack.stage`

stage builds one record of a conversation and puts it in the outbox. Each prompt is one user message, the last one new.

### `TestPurgeRemovesAPersonsContentOnlyPostgres`

A purge of one person removes every trace of what they sent, and nothing another record still needs.

### `TestPurgeKeepsRecordsWhoseBlocksAreUnresolvedPostgres`

A purge that cannot tell whether a block is still used keeps the record that leads to it, so repeating the purge finishes the work.

### `TestRetentionRemovesEmptySessionsPostgres`

The normal retention pass removes sessions that outlived their records, manifest first, and keeps a row whose manifest could not be deleted.

- `` require.NoError(t, c.repo.db.Exec(`DELETE FROM capture_records WHERE execution_id = 'a1'`).Error) ``: The state retention used to leave: the record gone, the session not.

### `TestLoweringRetentionAppliesToStoredRecordsPostgres`

A shorter retention applies to the records already stored, so no record outlives the blocks it needs; a longer one extends nothing.

### `TestAnUploadNoticesADeletedBlockPostgres`

An upload that skipped a block because the bucket had it does not complete when that block was deleted meanwhile; the retry stores it again.

### `TestExportReadsEachRecordsBucketPostgres`

An export reads each record from the bucket it was written to, writes to the current one, and counts a record whose prompt blocks are missing.
