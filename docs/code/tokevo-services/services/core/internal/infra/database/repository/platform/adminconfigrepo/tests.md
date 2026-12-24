# tokevo-services/services/core/internal/infra/database/repository/platform/adminconfigrepo: tests

## repo_test.go

### `TestRetirementIsNarrowIdempotentAndFiltersUnknownRows`

- `visible, err := adminconfig.NewService(repo).List(context.Background())`: The listing now merges stored editable rows with the in-memory read-only registry (catalog metadata). The stored-row contract is unchanged: exactly one editable row survives, the retired key is gone, and the unknown row is hidden-but-retained — never returned, not even among the read-only entries.
- `fpBefore, err := repo.Fingerprint(context.Background())`: Fingerprint runs Postgres-specific SQL (md5 over string_agg); exercise it against the real database and check it moves when content changes even within one clock tick's worth of writes.
