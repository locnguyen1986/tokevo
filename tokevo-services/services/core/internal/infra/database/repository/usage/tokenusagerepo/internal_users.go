package tokenusagerepo

import (
	"strings"

	"tokevo/contract/dbutil"
	"tokevo/core/internal/config"
	"tokevo/core/internal/domain/people/invite"
)

// internalEmailDomains returns the deployment's internal email domains, the
// same INTERNAL_EMAIL list the core RequireInternalEmail middleware reads,
// falling back to invite.InternalEmailDomains (empty by default). With nothing
// configured no address is internal.
func internalEmailDomains() []string {
	raw := ""
	if cfg := config.GetGlobal(); cfg != nil {
		raw = cfg.InternalEmailDomains
	}
	var domains []string
	for _, d := range strings.Split(raw, ",") {
		if d = strings.ToLower(strings.TrimSpace(d)); d != "" {
			domains = append(domains, d)
		}
	}
	if len(domains) == 0 {
		return invite.InternalEmailDomains
	}
	return domains
}

// internalUserPredicate builds the "internal or invited" condition used by the
// internal_only leaderboard and stats readers. It expects the query to join
// users as u, and returns an " AND (...)" fragment
// with its bind arguments. A user is internal when the email or username ends
// with @<domain> for a configured domain (case-insensitive), or invited when
// a live invite request for their email is approved. The invite is tested, not
// joined: an email can have several rows, and each would count usage again.
func internalUserPredicate(domains []string) (string, []interface{}) {
	var conds []string
	var args []interface{}
	for _, d := range domains {
		d = strings.ToLower(strings.TrimSpace(d))
		if d == "" {
			continue
		}
		pattern := "%@" + dbutil.EscapeLike(d)
		conds = append(conds, "LOWER(u.email) LIKE ?", "LOWER(u.username) LIKE ?")
		args = append(args, pattern, pattern)
	}
	conds = append(conds, "EXISTS (SELECT 1 FROM invite_requests ir WHERE LOWER(ir.email) = LOWER(u.email) AND ir.status = 'approved' AND ir.deleted_at IS NULL)")
	return " AND (" + strings.Join(conds, " OR ") + ")", args
}
