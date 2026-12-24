# tokevo-services/services/core/internal/infra/database/repository/people/inviterepo

## invite_repository.go

### `_`

Ensure InviteGormRepository implements invite.Repository

### `InviteGormRepository`

InviteGormRepository implements invite.Repository using GORM

### `NewInviteGormRepository`

NewInviteGormRepository creates a new invite repository

### `InviteGormRepository.Create`

Create creates a new invite request. Concurrent submissions for the same email both pass the handler's GetByEmail check, but only one wins the `uq_invite_requests_active_email` partial unique index — the loser surfaces as ErrInviteAlreadyExists so callers can return the same 409 they would on the synchronous duplicate path.

### `InviteGormRepository.GetByID`

GetByID retrieves an invite by ID

### `InviteGormRepository.GetByEmail`

GetByEmail retrieves an invite by email

### `InviteGormRepository.GetByToken`

GetByToken retrieves an invite by token

### `InviteGormRepository.Update`

Update updates an invite request

### `InviteGormRepository.Delete`

Delete removes an invite request

### `InviteGormRepository.List`

List retrieves invites with filters

- `query = query.Order("requested_at DESC")`: Apply pagination and ordering
- `invites := make([]invite.InviteRequest, len(schemas))`: Convert to domain entities

### `InviteGormRepository.CountPending`

CountPending returns the count of pending invites
