package postgres

import (
	"context"
	"database/sql"
	"strconv"
	"testing"
)

func TestResyncRepairsAGrantWhoseOrgDegradedToNULL(t *testing.T) {
	s := openTestStore(t)
	c := context.Background()

	owner := mustUser(t, s, "org-repair-owner", "org-repair-owner@example.invalid")
	member := mustUser(t, s, "org-repair-member", "org-repair-member@example.invalid")

	if err := s.SyncTeamOwner(c, 80, owner.ID, 950); err != nil {
		t.Fatal(err)
	}
	if err := s.SyncTeamMember(c, 80, member.ID, 950, "member"); err != nil {
		t.Fatal(err)
	}
	orgOf := func(userID int64) sql.NullInt64 {
		t.Helper()
		var got sql.NullInt64
		if err := s.db.QueryRowContext(c, `
SELECT organization_id FROM rbac_assignments
WHERE principal_kind = 'user' AND principal_id = $1 AND scope_kind = 'team' AND scope_id = 80`,
			strconv.FormatInt(userID, 10)).Scan(&got); err != nil {
			t.Fatalf("read assignment: %v", err)
		}
		return got
	}
	if got := orgOf(member.ID); got.Valid {
		t.Fatalf("organization_id = %d before the mirror row exists; want NULL", got.Int64)
	}

	org := OrgMirror{ID: 950, PublicID: "org_0000000000000950", Slug: "org-repair", Name: "R"}
	if err := s.SyncOrganizationMirror(c, org); err != nil {
		t.Fatal(err)
	}
	for _, userID := range []int64{owner.ID, member.ID} {
		if err := s.SyncMembershipMirror(c, org.ID, userID, "member"); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.SyncTeamMember(c, 80, member.ID, 950, "member"); err != nil {
		t.Fatal(err)
	}

	got := orgOf(member.ID)
	if !got.Valid || got.Int64 != 950 {
		t.Fatalf("organization_id = %+v after re-sync; want 950", got)
	}

	before, err := s.rbacVersion(c)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SyncTeamMember(c, 80, member.ID, 950, "member"); err != nil {
		t.Fatal(err)
	}
	after, err := s.rbacVersion(c)
	if err != nil {
		t.Fatal(err)
	}
	if after != before {
		t.Fatalf("an already-exact re-sync bumped the rbac version %d -> %d", before, after)
	}
}
