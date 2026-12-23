# tokevo-services/services/core/internal/infra/database/repository/people/domainmappingrepo

## repo.go

### `PostgresRepository`

PostgresRepository implements domainmapping.Repository using GORM.

### `NewDomainMappingRepository`

NewDomainMappingRepository creates a new domain mapping repository.

### `_`

Compile-time interface check.

### `PostgresRepository.getDB`

getDB returns the underlying GORM database connection, respecting transactions.

### `PostgresRepository.Create`

Create persists a new domain mapping to the database.

### `PostgresRepository.Delete`

Delete permanently removes a domain mapping by its internal ID.

### `PostgresRepository.List`

List returns all domain mappings ordered by ID.

### `PostgresRepository.FindBySourceDomain`

FindBySourceDomain retrieves a domain mapping by its source domain.

### `PostgresRepository.FindMappedDomains`

FindMappedDomains returns the domains mapped to/from the given domain. For each row where source_domain = domain, it returns target_domain, and vice versa.
