package contract

import "time"

// ImpersonationTokenIssuer is what the admin-impersonation handler needs to
// open a session on behalf of a target user. The interface lives in contract so
// the handler can depend on it without importing the package that holds the
// signing key; wire binds the adapter in core/internal/gateway/auth.
//
// An impersonation session is an access token only. It is not renewable: a
// refreshed token would carry neither the time limit nor the impersonator's
// identity.
type ImpersonationTokenIssuer interface {
	// IssueImpersonationAccessToken mints a signed access token for the
	// target user, carrying impersonator metadata in the JWT attributes
	// claim.
	IssueImpersonationAccessToken(target *AppUser, roles []string, impersonatorID, impersonatorEmail string) (string, error)

	// AccessTTL is the configured access token lifetime. Handler uses it
	// to populate the response's `expires_in` field.
	AccessTTL() time.Duration
}
