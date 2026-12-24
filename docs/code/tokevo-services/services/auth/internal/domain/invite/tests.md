# tokevo-services/services/auth/internal/domain/invite: tests

## org_invite_test.go

### `TestRole_OwnerIsNotInvitable`

- `if Role("owner").IsValid() {`: Ownership moves only through auth's atomic transfer, which promotes and demotes inside one transaction so the owner floor is never momentarily empty. An invitation that could mint a second owner would defeat that.

### `TestDefaultExpiry_IsBounded`

- `if DefaultExpiry <= 0 || DefaultExpiry > 30*24*time.Hour {`: The token is a bearer credential; an unbounded one would be a standing key to the organization.
