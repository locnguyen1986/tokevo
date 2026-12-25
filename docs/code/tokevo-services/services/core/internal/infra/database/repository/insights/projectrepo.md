# tokevo-services/services/core/internal/infra/database/repository/insights/projectrepo

## repository.go

### `PostgresRepository.change`

Changes to the projects of one organization wait for each other. The check that names the project which already has a source can then not be overtaken by another change.

## costs.go

### `cellsSQL`

Requests are first grouped by tags, key and model, because matching a few thousand groups is much cheaper than matching each request. The `UNION` (not `UNION ALL`) makes a request that matches several sources of a project count once.

### `outcomeLookback`

An outcome comes after the work that led to it. Requests up to 31 days before the window are searched, which keeps the read to a few partitions.

### `PostgresRepository.Teams`

The team is the one recorded on the request, from its API key.
