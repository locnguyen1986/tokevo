# tokevo-services/services/core/internal/infra/database/repository/routing/modelrouterrepo

## repo.go

Package modelrouterrepo persists domain/routing/modelrouter policies on PostgreSQL. The table (model_router_policies) is created by the schema; nothing here is auto-migrated.

### `PostgresRepository`

PostgresRepository implements modelrouter.Repository.

### `NewPostgresRepository`

NewPostgresRepository wires the repository.

### `PostgresRepository.Get`

Get implements modelrouter.Repository.

- `var rows []policyRow`: Find, not Take: "no override" is the common answer on the routing path, and Take reports it as an error gorm logs on every lookup.

### `PostgresRepository.List`

List implements modelrouter.Repository: the platform default first, then organizations by id.

### `upsertSQL`

upsertSQL writes one row, keyed on the partial unique index that matches it; %s is the conflict target. A replace advances version and keeps created_at.

### `PostgresRepository.Upsert`

Upsert implements modelrouter.Repository.

### `PostgresRepository.Delete`

Delete implements modelrouter.Repository.
