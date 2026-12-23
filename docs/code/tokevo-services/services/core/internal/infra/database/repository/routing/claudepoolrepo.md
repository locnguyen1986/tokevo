# tokevo-services/services/core/internal/infra/database/repository/routing/claudepoolrepo

## repo.go

Package claudepoolrepo persists domain/routing/claudepool on PostgreSQL. The tables (claude_pool_org_settings, claude_pool_credentials) and the two token_usage columns it reads are created by the schema; nothing here is auto-migrated.

### `PostgresRepository`

PostgresRepository implements claudepool.Repository.

### `NewPostgresRepository`

NewPostgresRepository wires the repository.

### `PostgresRepository.GetOrgSettings`

GetOrgSettings implements claudepool.Repository.

### `PostgresRepository.UpsertOrgSettings`

UpsertOrgSettings implements claudepool.Repository.

### `PostgresRepository.ListCredentials`

ListCredentials implements claudepool.Repository.

### `PostgresRepository.ListSelectable`

ListSelectable implements claudepool.Repository: active rows, the caller's own first, then least recently used.

### `PostgresRepository.GetCredential`

GetCredential implements claudepool.Repository.

### `PostgresRepository.CreateCredential`

CreateCredential implements claudepool.Repository.

### `PostgresRepository.SetStatus`

SetStatus implements claudepool.Repository.

- `res := r.db.WithContext(ctx).Model(&credentialRow{}).`: The terminal guard is in the statement: a resume that raced a revoke matches zero rows instead of resurrecting the credential.

### `PostgresRepository.MarkRateLimited`

MarkRateLimited implements claudepool.Repository: the row and every active sibling on the same account fingerprint.

### `PostgresRepository.MarkInvalid`

MarkInvalid implements claudepool.Repository.

### `PostgresRepository.RecordUse`

RecordUse implements claudepool.Repository.

### `PostgresRepository.ListForRekey`

ListForRekey implements claudepool.Repository.

### `PostgresRepository.UpdateCiphertext`

UpdateCiphertext implements claudepool.Repository.

### `PostgresRepository.PooledUsageSince`

PooledUsageSince implements claudepool.Repository against token_usage.
