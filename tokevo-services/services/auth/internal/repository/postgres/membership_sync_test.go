package postgres

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"testing"
	"time"

	"tokevo/auth/internal/domain/identity"
	"tokevo/auth/internal/domain/rbac"
)

func mustUser(t *testing.T, store *Store, subject, email string) identity.User {
	t.Helper()
	u, err := store.UpsertUser(ctx(), identity.ExternalIdentity{
		Provider: "test", Issuer: "test-idp", Subject: subject, Email: email, Username: subject,
	})
	if err != nil {
		t.Fatalf("upsert %s: %v", subject, err)
	}
	return u
}

func ctx() context.Context { return context.Background() }

// roleAtScope returns the system role name the user holds at the scope, or "".
func roleAtScope(t *testing.T, store *Store, userID int64, scopeKind string, scopeID int64) string {
	t.Helper()
	rows, err := store.db.QueryContext(ctx(), `
SELECT r.name
FROM rbac_assignments a
JOIN rbac_role_definitions r ON r.id = a.role_id
WHERE a.principal_kind = 'user' AND a.principal_id = $1
  AND a.scope_kind = $2 AND a.scope_id = $3`,
		strconv.FormatInt(userID, 10), scopeKind, scopeID)
	if err != nil {
		t.Fatalf("query role at scope: %v", err)
	}
	defer rows.Close()
	names := []string{}
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			t.Fatalf("scan role: %v", err)
		}
		names = append(names, n)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if len(names) > 1 {
		t.Fatalf("user %d holds %d roles at %s:%d, want at most 1 (replace-at-scope broken)", userID, len(names), scopeKind, scopeID)
	}
	if len(names) == 0 {
		return ""
	}
	return names[0]
}

// TestTeamMembershipSync pins the single-writer team membership semantics:
// replace-at-scope role changes, owner never demoted by member sync, owner
// floor on removal, purge on team deletion.
func TestTeamMembershipSync(t *testing.T) {
	store := openTestStore(t)
	const teamID, orgID = 42, 7

	owner := mustUser(t, store, "owner", "owner@example.com")
	member := mustUser(t, store, "member", "member@example.com")

	// Team creation seeds the owner.
	if err := store.SyncTeamOwner(ctx(), teamID, owner.ID, orgID); err != nil {
		t.Fatalf("seed owner: %v", err)
	}
	if got := roleAtScope(t, store, owner.ID, "team", teamID); got != "owner" {
		t.Fatalf("owner role = %q, want owner", got)
	}

	// Every synced member lands on the role core sent, and replace-at-scope
	// means a second sync OVERWRITES rather than accumulating.
	//
	// The two syncs must use DIFFERENT roles or this proves nothing: with the
	// same role either side, an insert-only regression that never replaced
	// anything would still leave the expected row and pass. member -> admin is
	// a real transition. (It used to be manager -> admin; when the schema retired
	// manager, substituting admin on both sides quietly removed the
	// assertion's teeth.)
	if err := store.SyncTeamMember(ctx(), teamID, member.ID, orgID, "member"); err != nil {
		t.Fatalf("add member: %v", err)
	}
	if got := roleAtScope(t, store, member.ID, "team", teamID); got != "member" {
		t.Fatalf("member role = %q, want member", got)
	}
	if err := store.SyncTeamMember(ctx(), teamID, member.ID, orgID, "admin"); err != nil {
		t.Fatalf("promote member: %v", err)
	}
	if got := roleAtScope(t, store, member.ID, "team", teamID); got != "admin" {
		t.Fatalf("member role after promote = %q, want admin — replace-at-scope did not overwrite", got)
	}
	// And exactly one assignment survives: a replace that inserted instead of
	// replacing would leave both.
	if n := assignmentCountAtScope(t, store, member.ID, "team", teamID); n != 1 {
		t.Fatalf("assignments after promote = %d, want 1 — the sync accumulated instead of replacing", n)
	}

	// Member sync never demotes the standing owner.
	if err := store.SyncTeamMember(ctx(), teamID, owner.ID, orgID, "member"); err != nil {
		t.Fatalf("member-sync owner: %v", err)
	}
	if got := roleAtScope(t, store, owner.ID, "team", teamID); got != "owner" {
		t.Fatalf("owner role after member sync = %q, want owner (must not demote)", got)
	}

	// Removing the last healthy owner violates the floor (R8).
	if err := store.SyncTeamMemberRemoval(ctx(), teamID, owner.ID); !errors.Is(err, rbac.ErrScopeOwnerFloor) {
		t.Fatalf("remove last owner err = %v, want ErrScopeOwnerFloor", err)
	}
	// Non-owners can leave freely.
	if err := store.SyncTeamMemberRemoval(ctx(), teamID, member.ID); err != nil {
		t.Fatalf("remove member: %v", err)
	}
	if got := roleAtScope(t, store, member.ID, "team", teamID); got != "" {
		t.Fatalf("member role after removal = %q, want none", got)
	}

	// Ownership replacement (transfer-style): seed a new owner, old owner can leave.
	if err := store.SyncTeamOwner(ctx(), teamID, member.ID, orgID); err != nil {
		t.Fatalf("transfer owner: %v", err)
	}
	if err := store.SyncTeamMemberRemoval(ctx(), teamID, owner.ID); err != nil {
		t.Fatalf("old owner leaves after transfer: %v", err)
	}

	// Team deletion purges the scope without floor checks.
	if err := store.PurgeScopeAssignments(ctx(), "team", teamID); err != nil {
		t.Fatalf("purge team scope: %v", err)
	}
	if got := roleAtScope(t, store, member.ID, "team", teamID); got != "" {
		t.Fatalf("role after purge = %q, want none", got)
	}

	// Platform scope is never purgeable.
	if err := store.PurgeScopeAssignments(ctx(), "platform", 1); !errors.Is(err, rbac.ErrInvalidScopeKind) {
		t.Fatalf("purge platform err = %v, want ErrInvalidScopeKind", err)
	}
}

// TestOrgMemberRemovalSync pins removal of org membership: both the
// membership mirror row and the org-scope grant disappear; the last org
// owner is floor-protected.
func TestOrgMemberRemovalSync(t *testing.T) {
	store := openTestStore(t)
	const orgID = 9

	if err := store.SyncOrganizationMirror(ctx(), OrgMirror{ID: orgID, PublicID: "org_test9", Slug: "t9", Name: "Org Nine"}); err != nil {
		t.Fatalf("sync org: %v", err)
	}
	ownerU := mustUser(t, store, "org-owner", "org-owner@example.com")
	adminU := mustUser(t, store, "org-admin", "org-admin@example.com")

	if err := store.SyncMembershipMirror(ctx(), orgID, ownerU.ID, "owner"); err != nil {
		t.Fatalf("owner membership: %v", err)
	}
	if err := store.SyncMembershipMirror(ctx(), orgID, adminU.ID, "admin"); err != nil {
		t.Fatalf("admin membership: %v", err)
	}

	// The org's only owner cannot be removed.
	if err := store.SyncOrgMemberRemoval(ctx(), orgID, ownerU.ID); !errors.Is(err, rbac.ErrScopeOwnerFloor) {
		t.Fatalf("remove last org owner err = %v, want ErrScopeOwnerFloor", err)
	}

	// A non-owner removal clears grant + membership row.
	if err := store.SyncOrgMemberRemoval(ctx(), orgID, adminU.ID); err != nil {
		t.Fatalf("remove org admin: %v", err)
	}
	if got := roleAtScope(t, store, adminU.ID, "org", orgID); got != "" {
		t.Fatalf("org role after removal = %q, want none", got)
	}
	var memberships int
	if err := store.db.QueryRowContext(ctx(), `
SELECT COUNT(*) FROM memberships WHERE organization_id = $1 AND user_id = $2`, orgID, adminU.ID).Scan(&memberships); err != nil {
		t.Fatalf("count memberships: %v", err)
	}
	if memberships != 0 {
		t.Fatalf("membership rows after removal = %d, want 0", memberships)
	}
}

// TestRemoveOwnerFloorConcurrent pins the FOR UPDATE serialization of the
// owner-floor check: two sessions concurrently removing a scope's last two
// owners must not both succeed (the unlocked two-SELECT form let each count
// the other as "remaining" and strip the scope of every owner).
func TestRemoveOwnerFloorConcurrent(t *testing.T) {
	store := openTestStore(t)
	c := ctx()

	for round := 0; round < 3; round++ {
		teamID := int64(9100 + round)
		a := mustUser(t, store, fmt.Sprintf("race-a-%d", round), fmt.Sprintf("race-a-%d@example.com", round))
		b := mustUser(t, store, fmt.Sprintf("race-b-%d", round), fmt.Sprintf("race-b-%d@example.com", round))
		if err := store.SyncTeamOwner(c, teamID, a.ID, 0); err != nil {
			t.Fatalf("seed owner a: %v", err)
		}
		// Two live owners is the state this test needs. Direct Owner
		// assignment is refused since Phase 2, but the state still occurs —
		// a transfer holds two owners between its promote and demote — so it
		// is seeded directly rather than through the refused API.
		seedOwnerAssignmentDirect(t, store, b.ID, "team", teamID)

		errs := make(chan error, 2)
		start := make(chan struct{})
		for _, uid := range []int64{a.ID, b.ID} {
			go func(userID int64) {
				<-start
				errs <- store.SyncTeamMemberRemoval(c, teamID, userID)
			}(uid)
		}
		close(start)
		var floorErrs, nilErrs int
		for i := 0; i < 2; i++ {
			switch err := <-errs; {
			case err == nil:
				nilErrs++
			case errors.Is(err, rbac.ErrScopeOwnerFloor):
				floorErrs++
			default:
				t.Fatalf("unexpected removal error: %v", err)
			}
		}
		if nilErrs != 1 || floorErrs != 1 {
			t.Fatalf("round %d: want exactly one success and one floor refusal, got %d successes / %d refusals",
				round, nilErrs, floorErrs)
		}
		var owners int
		if err := store.db.QueryRowContext(c, `
SELECT COUNT(*) FROM rbac_assignments a
JOIN rbac_role_definitions r ON r.id = a.role_id
WHERE a.scope_kind = 'team' AND a.scope_id = $1 AND r.name = 'owner'
  AND (a.expires_at IS NULL OR a.expires_at > now())`, teamID).Scan(&owners); err != nil {
			t.Fatalf("count owners: %v", err)
		}
		if owners != 1 {
			t.Fatalf("round %d: scope must keep exactly one owner, got %d", round, owners)
		}
	}
}

// assignmentCountAtScope counts a principal's live assignments at one scope.
// Replace-at-scope is only observable as a COUNT: checking the role name alone
// cannot tell a replace from an insert that happens to be read back first.
func assignmentCountAtScope(t *testing.T, store *Store, userID int64, scopeKind string, scopeID int64) int {
	t.Helper()
	var n int
	if err := store.db.QueryRowContext(ctx(), `
SELECT count(*) FROM rbac_assignments
WHERE principal_kind = 'user' AND principal_id = $1
  AND scope_kind = $2 AND scope_id = $3`,
		strconv.FormatInt(userID, 10), scopeKind, scopeID).Scan(&n); err != nil {
		t.Fatalf("count assignments at scope: %v", err)
	}
	return n
}

// An admin can hold a second role at a scope through a direct assignment, and
// an assignment can lapse. The mirrored role must still end up as the only
// live one, or a demotion leaves the old permissions in place.
func TestMemberSyncLeavesExactlyTheMirroredRole(t *testing.T) {
	store := openTestStore(t)
	const orgID, teamID = 71, 72
	if err := store.SyncOrganizationMirror(ctx(), OrgMirror{ID: orgID, PublicID: "org_0000000000000071", Slug: "exact", Name: "Exact"}); err != nil {
		t.Fatal(err)
	}
	owner := mustUser(t, store, "exact-owner", "exact-owner@example.com")
	if err := store.SyncTeamOwner(ctx(), teamID, owner.ID, orgID); err != nil {
		t.Fatal(err)
	}
	for scope, sync := range map[string]struct {
		id  int64
		run func(user int64, role string) error
	}{
		"org":  {orgID, func(user int64, role string) error { return store.SyncMembershipMirror(ctx(), orgID, user, role) }},
		"team": {teamID, func(user int64, role string) error { return store.SyncTeamMember(ctx(), teamID, user, orgID, role) }},
	} {
		t.Run(scope, func(t *testing.T) {
			u := mustUser(t, store, "exact-"+scope, "exact-"+scope+"@example.com")
			if err := sync.run(u.ID, "member"); err != nil {
				t.Fatal(err)
			}
			adminRole, err := store.systemRoleID(ctx(), scope, "admin")
			if err != nil {
				t.Fatal(err)
			}
			id, org := sync.id, int64(orgID)
			if _, err := store.Assign(ctx(), rbac.AssignInput{PrincipalKind: rbac.PrincipalKindUser, PrincipalID: strconv.FormatInt(u.ID, 10),
				RoleID: adminRole, ScopeKind: scope, ScopeID: &id, OrganizationID: &org}); err != nil {
				t.Fatal(err)
			}
			if err := sync.run(u.ID, "member"); err != nil {
				t.Fatal(err)
			}
			if got := roleAtScope(t, store, u.ID, scope, id); got != "member" {
				t.Fatalf("role after demotion = %q, want member only", got)
			}
			if _, err := store.db.ExecContext(ctx(), `UPDATE rbac_assignments SET expires_at = now() - interval '1 hour'
WHERE principal_id = $1 AND scope_kind = $2`, strconv.FormatInt(u.ID, 10), scope); err != nil {
				t.Fatal(err)
			}
			if err := sync.run(u.ID, "member"); err != nil {
				t.Fatal(err)
			}
			var live bool
			if err := store.db.QueryRowContext(ctx(), `SELECT bool_and(expires_at IS NULL) FROM rbac_assignments
WHERE principal_id = $1 AND scope_kind = $2`, strconv.FormatInt(u.ID, 10), scope).Scan(&live); err != nil || !live {
				t.Fatalf("a lapsed role counted as current: live=%v err=%v", live, err)
			}
		})
	}
}

// A member write that starts while an ownership transfer to the same person is
// committing must not take the ownership away again.
func TestMemberSyncWaitsForAnOwnershipTransfer(t *testing.T) {
	store := openTestStore(t)
	const orgID, teamID = 81, 82
	founder := mustUser(t, store, "race-founder", "race-founder@example.com")
	successor := mustUser(t, store, "race-successor", "race-successor@example.com")
	if err := store.SyncTeamOwner(ctx(), teamID, founder.ID, orgID); err != nil {
		t.Fatal(err)
	}
	if err := store.SyncTeamMember(ctx(), teamID, successor.ID, orgID, "admin"); err != nil {
		t.Fatal(err)
	}
	// The transfer pauses after writing the new owner, on this advisory lock.
	gate, err := store.db.Conn(ctx())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = gate.Close() }()
	if _, err := gate.ExecContext(ctx(), `SELECT pg_advisory_lock(8182)`); err != nil {
		t.Fatal(err)
	}
	if _, err := store.db.ExecContext(ctx(), `CREATE FUNCTION transfer_gate() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN PERFORM pg_advisory_xact_lock_shared(8182); RETURN NEW; END $$;
CREATE TRIGGER transfer_gate AFTER INSERT ON rbac_assignments FOR EACH ROW WHEN (NEW.granted_by_user_id IS NOT NULL) EXECUTE FUNCTION transfer_gate()`); err != nil {
		t.Fatal(err)
	}
	waiting := func(what string, n int) {
		t.Helper()
		for deadline := time.Now().Add(20 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
			var blocked int
			if err := gate.QueryRowContext(ctx(), `SELECT count(*) FROM pg_stat_activity
WHERE datname = current_database() AND wait_event_type = 'Lock' AND (query LIKE '%rbac_a%')`).Scan(&blocked); err != nil {
				t.Fatal(err)
			}
			if blocked >= n {
				return
			}
		}
		t.Fatalf("%s never waited", what)
	}
	transfer, sync := make(chan error, 1), make(chan error, 1)
	go func() {
		transfer <- store.TransferOwnershipInOrg(ctx(), "team", teamID, orgID, founder.ID, successor.ID, founder.ID)
	}()
	waiting("the transfer", 1)
	go func() { sync <- store.SyncTeamMember(ctx(), teamID, successor.ID, orgID, "member") }()
	waiting("the member write", 2)
	if _, err := gate.ExecContext(ctx(), `SELECT pg_advisory_unlock(8182)`); err != nil {
		t.Fatal(err)
	}
	if err := <-transfer; err != nil {
		t.Fatalf("transfer: %v", err)
	}
	if err := <-sync; err != nil {
		t.Fatalf("member write: %v", err)
	}
	if got := roleAtScope(t, store, successor.ID, "team", teamID); got != "owner" {
		t.Fatalf("role after the race = %q, want owner", got)
	}
}
