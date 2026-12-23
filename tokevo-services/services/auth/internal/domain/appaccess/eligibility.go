package appaccess

import "time"

const (
	ResultAllow   = "allow"
	ResultDeny    = "deny"
	ResultUnknown = "unknown"
)

const (
	ReasonAccountSuspended       = "account_suspended"
	ReasonSSORequired            = "sso_required"
	ReasonSSODomainMismatch      = "sso_domain_mismatch"
	ReasonNotMember              = "not_a_member"
	ReasonOrganizationArchived   = "organization_archived"
	ReasonApplicationNotEnabled  = "application_not_enabled"
	ReasonOrganizationUnresolved = "organization_unresolved"
)

type OrganizationFacts struct {
	OrganizationID   int64
	OrganizationPub  string
	OrganizationName string
	Personal         bool
	Archived         bool
	MembershipID     int64
	Role             string
	Roles            []string
	ApplicationOn    bool
}

type Decision struct {
	Result      string    `json:"result"`
	Reason      string    `json:"reason,omitempty"`
	Revision    string    `json:"revision"`
	EvaluatedAt time.Time `json:"evaluated_at"`
	ValidUntil  time.Time `json:"valid_until"`
}

func Decide(f OrganizationFacts) (string, string) {
	switch {
	case f.MembershipID == 0:
		return ResultDeny, ReasonNotMember
	case f.Archived:
		return ResultDeny, ReasonOrganizationArchived
	case !f.ApplicationOn:
		return ResultDeny, ReasonApplicationNotEnabled
	default:
		return ResultAllow, ""
	}
}

func ValidUntil(now time.Time, ttl time.Duration, tokenExpiry time.Time) time.Time {
	until := now.Add(ttl)
	if !tokenExpiry.IsZero() && tokenExpiry.Before(until) {
		until = tokenExpiry
	}
	return until
}
