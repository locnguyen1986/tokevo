# tokevo-services/services/auth/internal/domain/identity

## user.go

### `ExternalIdentity.EmailVerified`

EmailVerified reports whether the IdP vouched for Email (the OIDC email_verified claim). Only verified emails may rebind an existing user row to a new (issuer, subject) pair on login.

### `OrganizationMembership`

OrganizationMembership is one organization the user belongs to, used to render the org switcher and resolve which org is currently active.

### `OrganizationMembership.IsPersonal`

IsPersonal mirrors core's organizations.is_personal (mirrored from core): the D2 auto-provisioned personal org.
