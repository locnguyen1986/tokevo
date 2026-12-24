package postgres

import (
	"errors"
	"strconv"
	"testing"

	"tokevo/auth/internal/domain/rbac"
)

func seedOwnerAssignmentDirect(t *testing.T, store *Store, userID int64, scopeKind string, scopeID int64) {
	t.Helper()
	roleID, err := store.systemRoleID(ctx(), scopeKind, "owner")
	if err != nil {
		t.Fatalf("resolve %s owner role: %v", scopeKind, err)
	}
	if _, err := store.db.ExecContext(ctx(), `
INSERT INTO rbac_assignments (public_id, principal_kind, principal_id, role_id, scope_kind, scope_id)
VALUES ($1, 'user', $2, $3, $4, $5)`,
		newRBACPublicID("rba"), strconv.FormatInt(userID, 10), roleID, scopeKind, scopeID); err != nil {
		t.Fatalf("seed %s owner assignment: %v", scopeKind, err)
	}
}

func seedCustomRoleDirect(t *testing.T, store *Store, name, scopeKind string) int64 {
	t.Helper()
	var id int64
	if err := store.db.QueryRowContext(ctx(), `
INSERT INTO rbac_role_definitions (public_id, name, display_name, scope_kind, is_system)
VALUES ($1, $2, $3, $4, false)
RETURNING id`, newRBACPublicID("role"), name, name, scopeKind).Scan(&id); err != nil {
		t.Fatalf("seed custom role %q: %v", name, err)
	}
	return id
}

func seedScopeRoleGrantDirect(t *testing.T, store *Store, scopeKind string, scopeID, roleID int64) string {
	t.Helper()
	publicID := newRBACPublicID("rsg")
	if _, err := store.db.ExecContext(ctx(), `
INSERT INTO rbac_scope_role_grants (public_id, scope_kind, scope_id, role_id, reason)
VALUES ($1, $2, $3, $4, 'test seed')`,
		publicID, scopeKind, scopeID, roleID); err != nil {
		t.Fatalf("seed scope role grant: %v", err)
	}
	return publicID
}

func TestRoleModelIsFrozen(t *testing.T) {
	store := openTestStore(t)
	c := ctx()

	t.Run("custom role creation", func(t *testing.T) {
		_, err := store.CreateRole(c, rbac.CreateRoleInput{
			Name: "release-captain", DisplayName: "Release Captain", ScopeKind: "team",
		})
		if !errors.Is(err, rbac.ErrRoleModelFrozen) {
			t.Fatalf("CreateRole err = %v, want ErrRoleModelFrozen", err)
		}
	})

	t.Run("system role inheritance", func(t *testing.T) {
		adminID, err := store.systemRoleID(c, "team", "admin")
		if err != nil {
			t.Fatal(err)
		}
		memberID, err := store.systemRoleID(c, "team", "member")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := store.AddRoleInheritance(c, memberID, adminID); !errors.Is(err, rbac.ErrRoleModelFrozen) {
			t.Fatalf("AddRoleInheritance err = %v, want ErrRoleModelFrozen", err)
		}
	})

	t.Run("system role attached to a scope", func(t *testing.T) {
		adminID, err := store.systemRoleID(c, "team", "admin")
		if err != nil {
			t.Fatal(err)
		}
		scopeID := int64(4242)
		if _, err := store.AttachScopeRole(c, AttachScopeRoleInput{
			ScopeKind: "team", ScopeID: &scopeID, RoleID: adminID, Reason: "should be refused",
		}); !errors.Is(err, rbac.ErrRoleModelFrozen) {
			t.Fatalf("AttachScopeRole err = %v, want ErrRoleModelFrozen", err)
		}
	})

	t.Run("direct owner assignment", func(t *testing.T) {
		user := mustUser(t, store, "frozen-owner", "frozen-owner@example.com")
		for _, scope := range []string{"org", "team"} {
			roleID, err := store.systemRoleID(c, scope, "owner")
			if err != nil {
				t.Fatal(err)
			}
			scopeID := int64(4243)
			_, err = store.Assign(c, rbac.AssignInput{
				PrincipalKind: rbac.PrincipalKindUser,
				PrincipalID:   strconv.FormatInt(user.ID, 10),
				RoleID:        roleID,
				ScopeKind:     scope,
				ScopeID:       &scopeID,
			})
			if !errors.Is(err, rbac.ErrOwnerNotAssignable) {
				t.Fatalf("Assign owner at %s scope err = %v, want ErrOwnerNotAssignable", scope, err)
			}
		}
	})

	t.Run("platform assignment still works", func(t *testing.T) {
		user := mustUser(t, store, "frozen-platform", "frozen-platform@example.com")
		for _, role := range []string{"owner", "member"} {
			roleID, err := store.systemRoleID(c, "platform", role)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := store.Assign(c, rbac.AssignInput{
				PrincipalKind: rbac.PrincipalKindUser,
				PrincipalID:   strconv.FormatInt(user.ID, 10),
				RoleID:        roleID,
				ScopeKind:     "platform",
			}); err != nil {
				t.Fatalf("platform %s assign must still succeed: %v", role, err)
			}
		}
	})
}
