# tokevo-services/services/core/internal/infra/database/repository/routing/accesspolicyrepo

## repo.go

Package accesspolicyrepo reads the access_policies table into domain/routing/accesspolicy sets. It is READ-ONLY and has one caller today: the `tokevo/auto` router, which filters its candidates through the subject's policies so it never dispatches a model an organization excluded. Direct model requests do not consult it yet; no write path exists, so the api_key containment check the schema describes stays owed by whichever change adds one.

### `PostgresRepository`

PostgresRepository loads the policies that apply to a request subject.

### `NewPostgresRepository`

NewPostgresRepository wires the repository.

### `applicableSQL`

applicableSQL selects every enabled policy on the five attach points that can apply to one request. The tenant-scoped kinds also match on the owning organization, so a policy another organization owns never narrows this one — the schema's trigger enforces that for team and user targets, and the filter covers api_key targets, which have no trigger.

### `PostgresRepository.Load`

Load implements modelrouter.AccessPolicies.
