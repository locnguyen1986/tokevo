package rbac

import (
	"testing"

	"tokevo/contract"
)

func TestOrgFallbackHonoursTheRequestedPermission(t *testing.T) {
	snap := Snapshot{Permissions: map[string]map[string]bool{
		"org:1": {"org.usage_limits.manage": true},
	}}

	req := func(orgID int64) contract.AuthorizationCheckRequest {
		return contract.AuthorizationCheckRequest{
			Scope:          contract.ScopeRef{Kind: contract.ScopeOrg},
			OrganizationID: orgID,
			Permission:     "org.usage_limits.manage",
			Path:           "/v1/admin/active-org/usage",
		}
	}

	if allowed, _ := Allows(snap, req(1), []string{"org.usage_limits.manage"}); !allowed {
		t.Error("holding the requested permission at the target org must pass")
	}

	if allowed, _ := Allows(snap, req(2), []string{"org.usage_limits.manage"}); allowed {
		t.Error("the permission is bound to org 1; org 2 must be refused")
	}

	if allowed, _ := Allows(snap, contract.AuthorizationCheckRequest{
		Scope:          contract.ScopeRef{Kind: contract.ScopeOrg},
		OrganizationID: 1,
		Permission:     "org.admin",
	}, []string{"org.admin"}); allowed {
		t.Error("org.admin is not held and must still be refused")
	}
}
