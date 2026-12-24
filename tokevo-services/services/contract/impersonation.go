package contract

import "time"

type ImpersonationTokenIssuer interface {
	IssueImpersonationAccessToken(target *AppUser, roles []string, impersonatorID, impersonatorEmail string) (string, error)

	AccessTTL() time.Duration
}
