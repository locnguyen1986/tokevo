# tokevo-services/services/core/internal/infra/database: tests

## migrate_recovery_pg_test.go

### `migrateSchema`

migrateSchema is one throwaway schema of TOKEVO_CORE_TEST_DB_DSN, not yet migrated.

### `TestAnInterruptedFirstMigrationIsRetriedPostgres`

The first migration is one transaction: a process that dies during it leaves the version record and nothing else, and the next start applies it again.

### `TestADirtyFirstMigrationOverDataStopsPostgres`

With anything in the schema the first migration may have been applied, so nothing is guessed: the start stops and names what the operator must check.

### `TestConnectLeavesTheSharedHandleAlonePostgres`

Opening a second pool (the capture database, a tool) does not redirect the code that reads the shared handle.

## migrate_versions_test.go

### `coreLikeSet`

coreLikeSet mirrors the shape that produced the incident: a contiguous run followed by the retired gaps 000070, 000072 and 000073.

### `TestPreviousMigrationVersion_SkipsGaps`

TestPreviousMigrationVersion_SkipsGaps is the regression test for the dev outage. A migration failed at 000074, leaving the database dirty at 74. The old recovery computed 74-1 = 73 — a retired number with no file — and every boot after that died on "no migration found for version 73". The recovery must land on 000071, the newest version that actually exists below 74.

### `TestHasMigrationVersion`

- `if hasMigrationVersion(versions, 73) {`: 73 is the number dev's pointer was stuck on: recorded, but with no file.
