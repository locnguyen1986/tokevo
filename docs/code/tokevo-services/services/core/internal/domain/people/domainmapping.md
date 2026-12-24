# tokevo-services/services/core/internal/domain/people/domainmapping

## service.go

### `Repository`

Repository defines the persistence interface for domain mappings.

### `Service`

Service provides domain operations for domain mappings.

### `NewService`

NewService creates a new domain mapping Service.

### `Service.Create`

Create validates and persists a new domain mapping. Both domains are normalized to lowercase. Duplicate source domains and circular mappings (A→B when B→A already exists) are rejected.

- `if _, err := s.repo.FindBySourceDomain(ctx, sourceDomain); err == nil {`: Check for duplicate source domain.
- `if existing, err := s.repo.FindBySourceDomain(ctx, targetDomain); err == nil {`: Check for circular mapping: reject B→A if A→B already exists.

### `Service.Delete`

Delete removes a domain mapping by ID.

### `Service.List`

List returns all domain mappings.

### `Service.FindMappedDomains`

FindMappedDomains returns all domains mapped to/from the given domain.

### `validateDomain`

validateDomain checks that a domain is non-empty, contains no @, and has a dot.
