package contract

import "tokevo/contract/authz/headers"

func AllAuthzHeaders() []string { return headers.All() }

func LegacyIdentityHeaders() []string {
	return []string{
		"X-Auth-Method",
		"X-Principal-Id",
		"X-User-Id",
		"X-User-ID",
		"X-User-Email",
		"X-User-Subject",
		"X-User-Username",
		"X-User-Name",
		"X-Scopes",
	}
}

const ActingOrganizationHeader = "X-Tokevo-Organization-Id"

func ForwardedIdentityHeaders() []string {
	return []string{
		"X-Forwarded-User",
		"X-Forwarded-Email",
		"X-Forwarded-Groups",
	}
}
