# tokevo-services/services/core/internal/infra/database/repository/routing/responserouterepo

## repo.go

Package responserouterepo is the Postgres store for responseroute.Route.

### `PostgresRepository`

PostgresRepository implements responseroute.Repository over response_routes.

### `NewPostgresRepository`

NewPostgresRepository creates the repository.

### `PostgresRepository.Save`

Save records a route; a repeated (id, user) is ignored rather than overwritten, so the first provider that produced an id for this caller keeps it.

- `if rt.ResponseID == "" || rt.UserID == 0 || (rt.ProviderID == 0) == (rt.OrgCredentialID == nil) {`: Exactly one owner: a provider row, or an organization's own key.

### `PostgresRepository.Find`

Find resolves a response id for one caller, (nil, nil) when unknown.

### `PostgresRepository.Prune`

Prune deletes routes created before the instant.
