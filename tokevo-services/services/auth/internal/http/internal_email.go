package httpapi

import (
	"strings"

	"tokevo/contract/serviceruntime"
)

func isInternalEmail(email string) bool {
	return emailInDomains(email, internalEmailDomains())
}

func internalEmailDomains() []string {
	return splitDomains(serviceruntime.Env("INTERNAL_EMAIL", ""))
}

func splitDomains(raw string) []string {
	parts := strings.Split(raw, ",")
	domains := make([]string, 0, len(parts))
	for _, d := range parts {
		if d = strings.ToLower(strings.TrimSpace(d)); d != "" {
			domains = append(domains, d)
		}
	}
	return domains
}

func emailInDomains(email string, domains []string) bool {
	email = strings.ToLower(strings.TrimSpace(email))
	if email == "" {
		return false
	}
	for _, d := range domains {
		if d != "" && strings.HasSuffix(email, "@"+d) {
			return true
		}
	}
	return false
}
