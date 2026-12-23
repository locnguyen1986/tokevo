package mcpgrant

import (
	"errors"
	"regexp"
	"slices"
	"strings"
)

const MaxIdentityDomains = 10

var ErrIdentityDomains = errors.New("identity domains must be empty or 2 to 10 distinct domain names")

var identityDomainRe = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?(\.[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?)+$`)

func NormalizeIdentityDomains(domains []string) ([]string, error) {
	out := make([]string, 0, len(domains))
	for _, domain := range domains {
		domain = strings.TrimPrefix(strings.ToLower(strings.TrimSpace(domain)), "@")
		if len(domain) > 253 || !identityDomainRe.MatchString(domain) || slices.Contains(out, domain) {
			return nil, ErrIdentityDomains
		}
		out = append(out, domain)
	}
	if len(out) == 1 || len(out) > MaxIdentityDomains {
		return nil, ErrIdentityDomains
	}
	slices.Sort(out)
	return out, nil
}

func IdentityCandidates(email string, domains []string) []string {
	local, domain, found := strings.Cut(email, "@")
	candidates := []string{email}
	if !found || local == "" || !slices.Contains(domains, domain) {
		return candidates
	}
	for _, other := range domains {
		if other != domain {
			candidates = append(candidates, local+"@"+other)
		}
	}
	return candidates
}
