# tokevo-services/services/core/internal/domain/people/organizationinvite

## service.go

Package organizationinvite coordinates auth-owned invitations and core-owned membership grants.

### `Service.Accept`

Accept can resume a consumed invite only for its original recipient. Completion is written after all grants; an already completed link performs no grant writes.

- `if member == nil {`: Never use a recovery link to change an existing member's current role.
