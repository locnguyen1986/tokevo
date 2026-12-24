package postgres

import (
	"errors"
	"strconv"
	"testing"

	"tokevo/auth/internal/domain/rbac"
)

func TestScopeRoleGrantsAndSnapshot(t *testing.T) {
	store := openTestStore(t)
	c := ctx()

	alice := mustUser(t, store, "srg-alice", "srg-alice@example.com")
	bob := mustUser(t, store, "srg-bob", "srg-bob@example.com")

	snap, _, err := store.PermissionSnapshot(c, strconv.FormatInt(alice.ID, 10))
	if err != nil {
		t.Fatalf("baseline snapshot: %v", err)
	}
	if !snap.Permissions["platform:"]["platform.organization.view"] {
		t.Fatalf("new user must hold the platform Member baseline; got %+v", snap.Permissions)
	}

	if err := store.SyncTeamOwner(c, 77, bob.ID, 0); err != nil {
		t.Fatalf("seed owner: %v", err)
	}
	if err := store.SyncTeamMember(c, 77, alice.ID, 0, "member"); err != nil {
		t.Fatalf("add alice: %v", err)
	}

	adminRoleID, err := store.systemRoleID(c, "team", "admin")
	if err != nil {
		t.Fatalf("resolve team admin role: %v", err)
	}
	scopeID := int64(77)
	grantPublicID := seedScopeRoleGrantDirect(t, store, "team", scopeID, adminRoleID)

	snap, _, err = store.PermissionSnapshot(c, strconv.FormatInt(alice.ID, 10))
	if err != nil {
		t.Fatalf("snapshot after grant: %v", err)
	}
	if !snap.Permissions["team:77"]["team.admin"] {
		t.Fatalf("team member must inherit the entity-attached admin grant; got %+v", snap.Permissions["team:77"])
	}

	outsider := mustUser(t, store, "srg-outsider", "srg-outsider@example.com")
	snap, _, err = store.PermissionSnapshot(c, strconv.FormatInt(outsider.ID, 10))
	if err != nil {
		t.Fatalf("outsider snapshot: %v", err)
	}
	if snap.Permissions["team:77"] != nil {
		t.Fatalf("outsider must not inherit scoped grants; got %+v", snap.Permissions["team:77"])
	}

	orgRoleID, err := store.systemRoleID(c, "org", "admin")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.AttachScopeRole(c, AttachScopeRoleInput{
		ScopeKind: "team", ScopeID: &scopeID, RoleID: orgRoleID,
	}); !errors.Is(err, rbac.ErrInvalidScopeKind) {
		t.Fatalf("mismatched role scope err = %v, want ErrInvalidScopeKind", err)
	}

	if err := store.DetachScopeRole(c, grantPublicID); err != nil {
		t.Fatalf("detach: %v", err)
	}
	snap, _, err = store.PermissionSnapshot(c, strconv.FormatInt(alice.ID, 10))
	if err != nil {
		t.Fatalf("snapshot after detach: %v", err)
	}
	if snap.Permissions["team:77"]["team.admin"] {
		t.Fatalf("detached grant must stop applying")
	}
	if err := store.DetachScopeRole(c, grantPublicID); !errors.Is(err, rbac.ErrAssignmentNotFound) {
		t.Fatalf("double detach err = %v, want ErrAssignmentNotFound", err)
	}
}

func TestSweepExpiredGrantsOwnerFloor(t *testing.T) {
	store := openTestStore(t)
	c := ctx()

	carol := mustUser(t, store, "sweep-carol", "sweep-carol@example.com")
	dave := mustUser(t, store, "sweep-dave", "sweep-dave@example.com")
	erin := mustUser(t, store, "sweep-erin", "sweep-erin@example.com")

	const teamID = int64(501)
	if err := store.SyncTeamOwner(c, teamID, carol.ID, 0); err != nil {
		t.Fatalf("seed owner: %v", err)
	}
	if err := store.SyncTeamMember(c, teamID, dave.ID, 0, "member"); err != nil {
		t.Fatalf("seed member: %v", err)
	}

	if _, err := store.db.ExecContext(c, `
UPDATE rbac_assignments SET expires_at = now() - interval '1 hour'
WHERE principal_kind = 'user' AND principal_id IN ($1, $2)
  AND scope_kind = 'team' AND scope_id = $3`,
		strconv.FormatInt(carol.ID, 10), strconv.FormatInt(dave.ID, 10), teamID); err != nil {
		t.Fatalf("expire assignments: %v", err)
	}

	swept, skipped, err := store.SweepExpiredGrants(c)
	if err != nil {
		t.Fatalf("sweep: %v", err)
	}
	if swept < 1 {
		t.Fatalf("sweep must remove dave's expired manager assignment; swept = %d", swept)
	}
	if skipped != 1 {
		t.Fatalf("sweep must keep carol's last-owner assignment; skipped = %d", skipped)
	}
	var carolRows int
	if err := store.db.QueryRowContext(c, `
SELECT COUNT(*) FROM rbac_assignments
WHERE principal_kind = 'user' AND principal_id = $1 AND scope_kind = 'team' AND scope_id = $2`,
		strconv.FormatInt(carol.ID, 10), teamID).Scan(&carolRows); err != nil {
		t.Fatalf("count carol rows: %v", err)
	}
	if carolRows != 1 {
		t.Fatalf("carol's expired owner row must survive the sweep; rows = %d", carolRows)
	}

	seedOwnerAssignmentDirect(t, store, erin.ID, "team", teamID)

	swept, skipped, err = store.SweepExpiredGrants(c)
	if err != nil {
		t.Fatalf("second sweep: %v", err)
	}
	if swept != 1 || skipped != 0 {
		t.Fatalf("with another live owner the expired owner row must sweep; swept = %d skipped = %d", swept, skipped)
	}
}
