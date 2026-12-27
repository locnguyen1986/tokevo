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

### `PostgresRepository.Outcomes`

Usage of one outcome is grouped by its tags and key, and each group is matched to a project once, so a request with two sources of the same project is not paid twice. `pull_request` is the kind of the GitHub adapter; it is a merge only when it is accepted, because an open or merely reported pull request has the same kind.
