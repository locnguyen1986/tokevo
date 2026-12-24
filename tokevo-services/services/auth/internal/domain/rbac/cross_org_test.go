package rbac

import (
	"testing"

	"tokevo/contract"
)

func orgAdminSnapshot(orgID int64) Snapshot {
	return Snapshot{
		UserID: 501,
		Permissions: map[string]map[string]bool{
			ScopeKey(contract.ScopeRef{Kind: contract.ScopeOrg, ID: orgID}): {"org.admin": true},
		},
	}
}

func TestAllowsDeniesTeamScopeForForeignOrgAdmin(t *testing.T) {
	req := contract.AuthorizationCheckRequest{
		Scope:          contract.ScopeRef{Kind: contract.ScopeTeam, ID: 7},
		OrganizationID: 42,
		Permission:     "team.admin",
	}

	if allowed, _ := Allows(orgAdminSnapshot(9), req, []string{"team.admin"}); allowed {
		t.Fatal("an admin of org 9 must not satisfy a team gate in org 42")
	}
}

func TestAllowsAllowsTeamScopeForOwningOrgAdmin(t *testing.T) {
	req := contract.AuthorizationCheckRequest{
		Scope:          contract.ScopeRef{Kind: contract.ScopeTeam, ID: 7},
		OrganizationID: 42,
		Permission:     "team.admin",
	}

	if allowed, _ := Allows(orgAdminSnapshot(42), req, []string{"team.admin"}); !allowed {
		t.Fatal("the owning org's admin must satisfy a team gate in that org")
	}
}

func TestAllowsDeniesTeamScopeForPlatformOnlyAdmin(t *testing.T) {
	snap := Snapshot{Permissions: map[string]map[string]bool{
		"platform:": {"admin.workspace.manage": true},
	}}
	req := contract.AuthorizationCheckRequest{
		Scope:          contract.ScopeRef{Kind: contract.ScopeTeam, ID: 7},
		OrganizationID: 42,
		Permission:     "team.admin",
	}

	if allowed, _ := Allows(snap, req, []string{"team.admin"}); allowed {
		t.Fatal("platform standing must not satisfy a team gate")
	}
}

func TestAllowsDeniesTeamScopeWithNoOrgContext(t *testing.T) {
	req := contract.AuthorizationCheckRequest{
		Scope:      contract.ScopeRef{Kind: contract.ScopeTeam, ID: 7},
		Permission: "team.admin",
	}

	if allowed, _ := Allows(orgAdminSnapshot(9), req, []string{"team.admin"}); allowed {
		t.Fatal("an unresolved org must not fall back to any-org admin")
	}
}

func TestAllowsDeniesOrgScopeForForeignOrgAdmin(t *testing.T) {
	req := contract.AuthorizationCheckRequest{
		Scope:          contract.ScopeRef{Kind: contract.ScopeOrg},
		OrganizationID: 42,
		Permission:     "org.admin",
	}

	if allowed, _ := Allows(orgAdminSnapshot(9), req, []string{"org.admin"}); allowed {
		t.Fatal("an admin of org 9 must not satisfy an org.admin gate bound to org 42")
	}
}

func TestPlatformAdminReachesRBACAdminSurface(t *testing.T) {
	snap := Snapshot{Permissions: map[string]map[string]bool{
		"platform:": {"admin.workspace.manage": true},
	}}
	req := contract.AuthorizationCheckRequest{
		Path:           "/v1/admin/rbac/assignments",
		Scope:          contract.ScopeRef{Kind: contract.ScopeOrg},
		OrganizationID: 42,
		Permission:     "org.admin",
	}
	if allowed, _ := Allows(snap, req, []string{"org.admin"}); !allowed {
		t.Fatal("a platform admin must still reach the RBAC administration surface")
	}
}

func TestPlatformAdminStillDeniedOnOtherOrgRoutes(t *testing.T) {
	snap := Snapshot{Permissions: map[string]map[string]bool{
		"platform:": {"admin.workspace.manage": true},
	}}
	for _, path := range []string{
		"/v1/admin/active-org/members",
		"/v1/admin/active-org/settings",
		"/v1/admin/organizations/1/rbac",
	} {
		req := contract.AuthorizationCheckRequest{
			Path:           path,
			Scope:          contract.ScopeRef{Kind: contract.ScopeOrg},
			OrganizationID: 42,
			Permission:     "org.admin",
		}
		if allowed, _ := Allows(snap, req, []string{"org.admin"}); allowed {
			t.Fatalf("%s: platform standing must not open an org-scoped route", path)
		}
	}
}
