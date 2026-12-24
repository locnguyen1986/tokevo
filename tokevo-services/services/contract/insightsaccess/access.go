package insightsaccess

import (
	"slices"
	"strings"
	"unicode/utf8"
)

const (
	Endpoint           = "/v1/mcp"
	EmailHeader        = "X-Tokevo-User-Email"
	UsageRead          = "tokevo.usage.read"
	InsightsRead       = "tokevo.insights.read"
	SummariesRead      = "tokevo.insights.summaries.read"
	UsagePermission    = "org.usage_limits.manage"
	InsightsPermission = "org.admin"
	ServiceTokenPrefix = "tmcp_sa_" //nolint:gosec // G101: a token prefix, not a credential
	OwnerOrganization  = "organization"
	MaxTokenName       = 64
	AuthMethodService  = "mcp_service"
)

const ActForHeader = "X-Tokevo-Act-For"

type Grant struct {
	ID                 string   `json:"id"`
	OrganizationID     int64    `json:"organization_id"`
	Scopes             []string `json:"scopes"`
	Permissions        []string `json:"permissions"`
	Owner              string   `json:"owner,omitempty"`
	TokenName          string   `json:"token_name,omitempty"`
	ServiceAccountID   string   `json:"service_account_id,omitempty"`
	ServiceAccountName string   `json:"service_account_name,omitempty"`
	OnBehalfOf         string   `json:"on_behalf_of,omitempty"`
	RequestedAs        string   `json:"requested_as,omitempty"`
	ActingFor          string   `json:"acting_for,omitempty"`
	DelegationID       string   `json:"delegation_id,omitempty"`
	ApplicationID      string   `json:"application_id,omitempty"`
}

func (g *Grant) ByDelegation() bool {
	return g.Delegated() && g.ActingFor != "" && g.DelegationID != "" && g.ApplicationID != "" && g.RequestedAs == ""
}

func (g *Grant) ActsFor(header string) bool {
	return g.ByDelegation() && ValidAccountID(header) && header == g.ActingFor
}

func ValidAccountID(s string) bool {
	if len(s) != 36 || !strings.HasPrefix(s, "usr_") {
		return false
	}
	for _, r := range s[4:] {
		if (r < '0' || r > '9') && (r < 'a' || r > 'f') {
			return false
		}
	}
	return true
}

func IntersectScopes(a, b []string) []string {
	out := []string{}
	for _, scope := range a {
		if slices.Contains(b, scope) && !slices.Contains(out, scope) {
			out = append(out, scope)
		}
	}
	return out
}

func (g *Grant) AliasConsistent() bool {
	if g == nil || g.RequestedAs == "" {
		return true
	}
	requested, requestedDomain, ok1 := strings.Cut(g.RequestedAs, "@")
	member, memberDomain, ok2 := strings.Cut(g.OnBehalfOf, "@")
	return g.Delegated() && ok1 && ok2 && requested != "" && requested == member && requestedDomain != memberDomain &&
		g.RequestedAs == NormalizeEmail(g.RequestedAs)
}

func (g *Grant) NamedBy(email string) bool {
	email = NormalizeEmail(email)
	return g.Delegated() && email != "" && (email == g.OnBehalfOf || (g.RequestedAs != "" && email == g.RequestedAs))
}

func (g *Grant) serviceToken() bool {
	return g != nil && (g.Owner == OwnerOrganization || g.ServiceAccountID != "")
}

func (g *Grant) Service() bool { return g.serviceToken() && g.OnBehalfOf == "" }

func (g *Grant) Delegated() bool { return g.serviceToken() && g.OnBehalfOf != "" }

func (g *Grant) OrganizationOwned() bool { return g != nil && g.Owner == OwnerOrganization }

func (g *Grant) ValidOwner() bool {
	switch {
	case g == nil:
		return false
	case g.Owner == OwnerOrganization:
		return g.ServiceAccountID == "" && g.ServiceAccountName == ""
	case g.Owner != "":
		return false
	default:
		return g.TokenName == ""
	}
}

func ValidTokenName(name string) bool {
	return strings.TrimSpace(name) == name && name != "" && utf8.ValidString(name) && utf8.RuneCountInString(name) <= MaxTokenName &&
		!strings.ContainsFunc(name, func(r rune) bool { return r < 0x20 || r == 0x7f })
}

func (g *Grant) Allows(scope string) bool {
	return g != nil && g.ID != "" && g.OrganizationID > 0 && slices.Contains(g.Scopes, scope)
}

func (g *Grant) CanReadOrganization(insights bool) bool {
	permission := UsagePermission
	if insights {
		permission = InsightsPermission
	}
	return g != nil && slices.Contains(g.Permissions, permission)
}

func NormalizeEmail(email string) string {
	return strings.ToLower(strings.TrimSpace(email))
}

func ValidScopes(scopes []string) bool {
	if len(scopes) == 0 || len(scopes) > 3 {
		return false
	}
	seen := make(map[string]bool)
	for _, scope := range scopes {
		if seen[scope] || (scope != UsageRead && scope != InsightsRead && scope != SummariesRead) {
			return false
		}
		seen[scope] = true
	}
	return !seen[SummariesRead] || seen[InsightsRead]
}

func ValidServiceScopes(scopes []string) bool {
	return ValidScopes(scopes) && !slices.Contains(scopes, SummariesRead)
}

func ServicePermissions(scopes []string) []string {
	permissions := []string{}
	if slices.Contains(scopes, UsageRead) {
		permissions = append(permissions, UsagePermission)
	}
	if slices.Contains(scopes, InsightsRead) {
		permissions = append(permissions, InsightsPermission)
	}
	return permissions
}

func DelegatedPermissions(scopes, member []string) []string {
	permissions := []string{}
	for _, permission := range ServicePermissions(scopes) {
		if slices.Contains(member, permission) {
			permissions = append(permissions, permission)
		}
	}
	return permissions
}
