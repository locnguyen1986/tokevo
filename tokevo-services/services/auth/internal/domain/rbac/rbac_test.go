package rbac

import (
	"testing"

	"tokevo/contract"
)

func TestAllowsScopedPermission(t *testing.T) {
	snap := Snapshot{Permissions: map[string]map[string]bool{
		"team:42": {"team.view": true},
	}}
	ok, matched := Allows(snap, contract.AuthorizationCheckRequest{
		Scope:      contract.ScopeRef{Kind: contract.ScopeTeam, ID: 42},
		Permission: "team.view",
	}, []string{"team.view"})
	if !ok || matched != "team.view" {
		t.Fatalf("Allows = %v, %q", ok, matched)
	}
}

func TestOrgAdminFallbackDoesNotReachUnmodelledScopes(t *testing.T) {
	snap := Snapshot{Permissions: map[string]map[string]bool{
		"org:7": {"org.admin": true},
	}}
	ok, _ := Allows(snap, contract.AuthorizationCheckRequest{
		Scope:          contract.ScopeRef{Kind: contract.ScopeKind("unmodelled"), ID: 42},
		Permission:     "team.admin",
		OrganizationID: 7,
	}, []string{"team.admin"})
	if ok {
		t.Fatal("org admin must not authorize at an unmodelled scope kind")
	}
}

func TestAllowsOrgAdminStaticScope(t *testing.T) {
	snap := Snapshot{Permissions: map[string]map[string]bool{
		"org:1": {"org.admin": true},
	}}
	ok, matched := Allows(snap, contract.AuthorizationCheckRequest{
		Scope:          contract.ScopeRef{Kind: contract.ScopeOrg, ID: 0},
		Permission:     "org.admin",
		OrganizationID: 1,
	}, []string{"org.admin"})
	if !ok || matched != "org.admin" {
		t.Fatalf("Allows = %v, %q; expected true/org.admin", ok, matched)
	}
}

func TestDeniesCrossOrgAdminEscalation(t *testing.T) {
	snap := Snapshot{Permissions: map[string]map[string]bool{
		"org:1": {"org.admin": true},
	}}
	for _, perm := range []string{"org.admin", "org.models.manage", "org.agent_pool.manage"} {
		ok, _ := Allows(snap, contract.AuthorizationCheckRequest{
			Scope:          contract.ScopeRef{Kind: contract.ScopeOrg, ID: 0},
			Permission:     perm,
			OrganizationID: 2,
		}, []string{perm})
		if ok {
			t.Fatalf("cross-org escalation allowed for %q (admin@1 acting in active org 2)", perm)
		}
	}
}

func TestHardWall_DeniesPlatformWorkspaceAdminOnOrgRoute(t *testing.T) {
	snap := Snapshot{Permissions: map[string]map[string]bool{
		"platform:": {"admin.workspace.manage": true},
	}}
	ok, _ := Allows(snap, contract.AuthorizationCheckRequest{
		Scope:          contract.ScopeRef{Kind: contract.ScopeOrg, ID: 0},
		Permission:     "org.admin",
		OrganizationID: 2,
	}, []string{"org.admin"})
	if ok {
		t.Fatal("platform workspace-admin must not satisfy an org-scoped gate")
	}
}

func TestAllowsOrgAdminStaticScopeDenied(t *testing.T) {
	snap := Snapshot{Permissions: map[string]map[string]bool{
		"org:1": {"org.members.view": true},
	}}
	ok, _ := Allows(snap, contract.AuthorizationCheckRequest{
		Scope:      contract.ScopeRef{Kind: contract.ScopeOrg, ID: 0},
		Permission: "org.admin",
	}, []string{"org.admin"})
	if ok {
		t.Fatal("expected static-scope check to deny without org.admin grant")
	}
}

func TestHardWall_DeniesPlatformCounterpartOnOrgResource(t *testing.T) {
	snap := Snapshot{Permissions: map[string]map[string]bool{
		"platform:": {
			"admin.models.manage":    true,
			"admin.workspace.manage": true,
		},
	}}
	for _, perm := range []string{
		"org.models.manage",
	} {
		ok, _ := Allows(snap, contract.AuthorizationCheckRequest{
			Scope:      contract.ScopeRef{Kind: contract.ScopeOrg, ID: 0},
			Permission: perm,
		}, []string{perm})
		if ok {
			t.Fatalf("platform counterpart must not satisfy the org-scoped gate %q", perm)
		}
	}
}

func TestHardWall_AllowsGenuineOrgAdmin(t *testing.T) {
	snap := Snapshot{Permissions: map[string]map[string]bool{
		"org:7": {"org.admin": true},
	}}
	byActiveOrg := contract.AuthorizationCheckRequest{
		Scope:          contract.ScopeRef{Kind: contract.ScopeOrg, ID: 0},
		Permission:     "org.models.manage",
		OrganizationID: 7,
	}
	if ok, _ := Allows(snap, byActiveOrg, []string{"org.models.manage"}); !ok {
		t.Fatal("the target org's own admin must pass via the bound active org")
	}
	byScopeID := contract.AuthorizationCheckRequest{
		Scope:      contract.ScopeRef{Kind: contract.ScopeOrg, ID: 7},
		Permission: "org.models.manage",
	}
	if ok, _ := Allows(snap, byScopeID, []string{"org.models.manage"}); !ok {
		t.Fatal("the target org's own admin must pass via the resolved scope id")
	}
}

func TestHardWall_PlatformScopeUnaffected(t *testing.T) {
	snap := Snapshot{Permissions: map[string]map[string]bool{
		"platform:": {"admin.users.manage": true},
	}}
	ok, matched := Allows(snap, contract.AuthorizationCheckRequest{
		Scope:      contract.ScopeRef{Kind: contract.ScopePlatform},
		Permission: "admin.users.manage",
	}, []string{"admin.users.manage"})
	if !ok || matched != "admin.users.manage" {
		t.Fatalf("platform-scope check broke: Allows = %v, %q", ok, matched)
	}
}

func TestHardWall_UnmodelledScopeKindsDenied(t *testing.T) {
	snap := Snapshot{Permissions: map[string]map[string]bool{
		"platform:": {"admin.workspace.manage": true},
		"org:7":     {"org.admin": true},
	}}
	for _, kind := range []contract.ScopeKind{"project", "unmodelled"} {
		ok, _ := Allows(snap, contract.AuthorizationCheckRequest{
			Scope:          contract.ScopeRef{Kind: kind, ID: 3},
			Permission:     "team.admin",
			OrganizationID: 7,
		}, []string{"team.admin"})
		if ok {
			t.Fatalf("an unmodelled scope kind (%s) must never authorize", kind)
		}
	}
}

func TestDeniesOrgScopedAdminRouteWithoutAnyGrant(t *testing.T) {
	snap := Snapshot{Permissions: map[string]map[string]bool{
		"org:1": {"org.members.view": true},
	}}
	ok, _ := Allows(snap, contract.AuthorizationCheckRequest{
		Scope:      contract.ScopeRef{Kind: contract.ScopeOrg, ID: 0},
		Permission: "org.models.manage",
	}, []string{"org.models.manage"})
	if ok {
		t.Fatal("expected denial without org.models.manage, org.admin, or admin.models.manage")
	}
}
