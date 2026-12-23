package postgres

import (
	"errors"
	"strconv"
	"testing"
	"time"

	"tokevo/auth/internal/domain/rbac"
)

func TestRoleCodeStaysInStepWithoutWriterChanges(t *testing.T) {
	store := openTestStore(t)
	c := ctx()

	user := mustUser(t, store, "rolecode", "rolecode@example.com")
	roleID, err := store.systemRoleID(c, "platform", "member")
	if err != nil {
		t.Fatal(err)
	}

	if _, err := store.Assign(c, rbac.AssignInput{
		PrincipalKind: rbac.PrincipalKindUser,
		PrincipalID:   strconv.FormatInt(user.ID, 10),
		RoleID:        roleID,
		ScopeKind:     "platform",
	}); err != nil {
		t.Fatalf("assign must keep working unchanged: %v", err)
	}

	var code string
	if err := store.db.QueryRowContext(c, `
SELECT role_code FROM rbac_assignments
WHERE principal_id = $1 AND scope_kind = 'platform'`,
		strconv.FormatInt(user.ID, 10)).Scan(&code); err != nil {
		t.Fatalf("read role_code: %v", err)
	}
	if code != "platform:member" {
		t.Errorf("role_code = %q, want platform:member", code)
	}
}

func TestRecoveryRolesCannotExpire(t *testing.T) {
	store := openTestStore(t)
	c := ctx()
	user := mustUser(t, store, "expiry", "expiry@example.com")
	soon := time.Now().Add(24 * time.Hour)

	platformAdmin, err := store.systemRoleID(c, "platform", "admin")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Assign(c, rbac.AssignInput{
		PrincipalKind: rbac.PrincipalKindUser,
		PrincipalID:   strconv.FormatInt(user.ID, 10),
		RoleID:        platformAdmin,
		ScopeKind:     "platform",
		ExpiresAt:     &soon,
	}); !errors.Is(err, rbac.ErrRecoveryRoleCannotExpire) {
		t.Fatalf("expiring platform admin err = %v, want ErrRecoveryRoleCannotExpire", err)
	}

	member, err := store.systemRoleID(c, "platform", "member")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Assign(c, rbac.AssignInput{
		PrincipalKind: rbac.PrincipalKindUser,
		PrincipalID:   strconv.FormatInt(user.ID, 10),
		RoleID:        member,
		ScopeKind:     "platform",
		ExpiresAt:     &soon,
	}); err != nil {
		t.Fatalf("an expiring non-recovery role must still be allowed: %v", err)
	}
}

func TestRecoveryRoleGuardIsGrantBased(t *testing.T) {
	store := openTestStore(t)
	c := ctx()
	user := mustUser(t, store, "grantguard", "grantguard@example.com")
	soon := time.Now().Add(24 * time.Hour)

	var roleID int64
	if err := store.db.QueryRowContext(c, `
INSERT INTO rbac_role_definitions (public_id, name, display_name, scope_kind, is_system)
VALUES ($1, 'break_glass', 'Break Glass', 'platform', false) RETURNING id`,
		newRBACPublicID("role")).Scan(&roleID); err != nil {
		t.Fatalf("seed role: %v", err)
	}
	if _, err := store.db.ExecContext(c, `
INSERT INTO rbac_role_grants (role_id, permission_id)
SELECT $1, id FROM rbac_permission_catalog WHERE name = 'admin.users.manage'`, roleID); err != nil {
		t.Fatalf("grant floor permission: %v", err)
	}

	if _, err := store.Assign(c, rbac.AssignInput{
		PrincipalKind: rbac.PrincipalKindUser,
		PrincipalID:   strconv.FormatInt(user.ID, 10),
		RoleID:        roleID,
		ScopeKind:     "platform",
		ExpiresAt:     &soon,
	}); !errors.Is(err, rbac.ErrRecoveryRoleCannotExpire) {
		t.Fatalf("expiring a floor-holding role err = %v, want ErrRecoveryRoleCannotExpire", err)
	}
}

func TestReplaceRoleGrantsCannotCreateALapsingFloor(t *testing.T) {
	store := openTestStore(t)
	c := ctx()
	user := mustUser(t, store, "lapsefloor", "lapsefloor@example.com")
	soon := time.Now().Add(24 * time.Hour)

	var roleID int64
	if err := store.db.QueryRowContext(c, `
INSERT INTO rbac_role_definitions (public_id, name, display_name, scope_kind, is_system)
VALUES ($1, 'later_break_glass', 'Later Break Glass', 'platform', false) RETURNING id`,
		newRBACPublicID("role")).Scan(&roleID); err != nil {
		t.Fatalf("seed role: %v", err)
	}

	if _, err := store.Assign(c, rbac.AssignInput{
		PrincipalKind: rbac.PrincipalKindUser,
		PrincipalID:   strconv.FormatInt(user.ID, 10),
		RoleID:        roleID,
		ScopeKind:     "platform",
		ExpiresAt:     &soon,
	}); err != nil {
		t.Fatalf("expiring a non-floor role must be allowed: %v", err)
	}

	var permID int64
	if err := store.db.QueryRowContext(c,
		`SELECT id FROM rbac_permission_catalog WHERE name = 'admin.workspace.manage'`).Scan(&permID); err != nil {
		t.Fatalf("load permission: %v", err)
	}
	if err := store.ReplaceRoleGrants(c, roleID, []int64{permID}); !errors.Is(err, rbac.ErrRecoveryRoleCannotExpire) {
		t.Fatalf("granting a floor permission to a role with a live expiring assignment err = %v, want ErrRecoveryRoleCannotExpire", err)
	}

	var granted int
	if err := store.db.QueryRowContext(c,
		`SELECT count(*) FROM rbac_role_grants WHERE role_id = $1`, roleID).Scan(&granted); err != nil {
		t.Fatalf("count grants: %v", err)
	}
	if granted != 0 {
		t.Errorf("grants after refusal = %d, want 0 — the transaction did not roll back", granted)
	}
}

func TestRecoveryRoleGuardOwnerCannotExpire(t *testing.T) {
	store := openTestStore(t)
	c := ctx()
	user := mustUser(t, store, "ownerarm", "ownerarm@example.com")
	soon := time.Now().Add(24 * time.Hour)

	systemOwner, err := store.systemRoleID(c, "platform", "owner")
	if err != nil {
		t.Fatalf("load system platform owner: %v", err)
	}
	if _, err := store.Assign(c, rbac.AssignInput{
		PrincipalKind: rbac.PrincipalKindUser,
		PrincipalID:   strconv.FormatInt(user.ID, 10),
		RoleID:        systemOwner,
		ScopeKind:     "platform",
		ExpiresAt:     &soon,
	}); !errors.Is(err, rbac.ErrRecoveryRoleCannotExpire) {
		t.Fatalf("expiring the system platform owner err = %v, want ErrRecoveryRoleCannotExpire", err)
	}
}
