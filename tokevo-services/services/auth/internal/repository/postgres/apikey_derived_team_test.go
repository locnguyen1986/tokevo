package postgres

import (
	"context"
	"strconv"
	"testing"
	"time"

	"tokevo/auth/internal/domain/apikey"
)

func TestPersonalKeyDerivesFirstTeamWhenNoneChosen(t *testing.T) {
	s := openTestStore(t)
	c := context.Background()

	owner := mustUser(t, s, "derived-team-owner", "derived-team-owner@example.invalid")
	member := mustUser(t, s, "derived-team-member", "derived-team-member@example.invalid")
	for _, org := range []OrgMirror{
		{ID: 910, PublicID: "org_0000000000000910", Slug: "derive-a", Name: "A"},
		{ID: 911, PublicID: "org_0000000000000911", Slug: "derive-b", Name: "B"},
	} {
		if err := s.SyncOrganizationMirror(c, org); err != nil {
			t.Fatal(err)
		}
		for _, userID := range []int64{owner.ID, member.ID} {
			if err := s.SyncMembershipMirror(c, org.ID, userID, "member"); err != nil {
				t.Fatal(err)
			}
		}
	}
	for _, team := range []struct{ id, org int64 }{{30, 910}, {31, 910}, {40, 911}} {
		if err := s.SyncTeamOwner(c, team.id, owner.ID, team.org); err != nil {
			t.Fatal(err)
		}
		if err := s.SyncTeamMember(c, team.id, member.ID, team.org, "member"); err != nil {
			t.Fatal(err)
		}
	}

	secret := "sk_test_derived_team_fixture"
	key := apikey.Key{UserID: member.ID, OrganizationID: 910, Name: "Unpinned", Prefix: "sk_test", Suffix: "ture",
		Hash: apikey.Hash(secret), Kind: apikey.KindInference, Source: apikey.SourceManual,
		ExpiresAt: time.Now().Add(time.Hour), BillingSubjectID: "org_0000000000000910"}
	created, err := s.CreateAPIKey(c, key)
	if err != nil {
		t.Fatal(err)
	}
	if created.DefaultTeamID != 0 {
		t.Fatalf("derivation must not be persisted on the key: default_team_id=%d", created.DefaultTeamID)
	}
	if _, err := s.db.ExecContext(c,
		`UPDATE api_keys SET created_at = (SELECT team_derivation_cutoff FROM rbac_meta WHERE id = 1) - interval '1 day'
		 WHERE hash = $1`, apikey.Hash(secret)); err != nil {
		t.Fatal(err)
	}

	validate := func(want int64, why string) {
		t.Helper()
		identity, ok, err := s.ValidateAPIKey(c, secret)
		if err != nil || !ok {
			t.Fatalf("%s: ok=%v err=%v", why, ok, err)
		}
		if identity.TeamID != want || identity.OrganizationID != 910 {
			t.Fatalf("%s: team=%d org=%d, want team %d in org 910", why, identity.TeamID, identity.OrganizationID, want)
		}
		listed := listedKey(t, s, member.ID, created.ID)
		if listed.AttributedTeamID != want || listed.DefaultTeamID != 0 {
			t.Fatalf("%s: listing reports attributed=%d default=%d, want attributed %d and no stored team",
				why, listed.AttributedTeamID, listed.DefaultTeamID, want)
		}
	}
	validate(30, "lowest team id in the key's org")

	if err := s.SetActiveOrganization(c, member.ID, 911); err != nil {
		t.Fatal(err)
	}
	validate(30, "active org switched away")

	if err := s.SyncTeamMemberRemoval(c, 30, member.ID); err != nil {
		t.Fatal(err)
	}
	validate(31, "first team removed")
	if err := s.SyncTeamMemberRemoval(c, 31, member.ID); err != nil {
		t.Fatal(err)
	}
	validate(0, "no team left in the key's org")

	if err := s.SyncTeamMember(c, 31, member.ID, 910, "member"); err != nil {
		t.Fatal(err)
	}
	validate(31, "rejoined a team")

	if _, err := s.db.ExecContext(c,
		`UPDATE rbac_assignments SET expires_at = now() - interval '1 minute'
		 WHERE principal_id = $1 AND scope_kind = 'team' AND scope_id = 31`, strconv.FormatInt(member.ID, 10)); err != nil {
		t.Fatal(err)
	}
	validate(0, "only an expired grant remains")
}

func TestExplicitDefaultTeamOutranksDerivation(t *testing.T) {
	s := openTestStore(t)
	c := context.Background()

	owner := mustUser(t, s, "explicit-team-owner", "explicit-team-owner@example.invalid")
	member := mustUser(t, s, "explicit-team-member", "explicit-team-member@example.invalid")
	org := OrgMirror{ID: 920, PublicID: "org_0000000000000920", Slug: "explicit", Name: "E"}
	if err := s.SyncOrganizationMirror(c, org); err != nil {
		t.Fatal(err)
	}
	for _, userID := range []int64{owner.ID, member.ID} {
		if err := s.SyncMembershipMirror(c, org.ID, userID, "member"); err != nil {
			t.Fatal(err)
		}
	}
	for _, teamID := range []int64{50, 51} {
		if err := s.SyncTeamOwner(c, teamID, owner.ID, 920); err != nil {
			t.Fatal(err)
		}
		if err := s.SyncTeamMember(c, teamID, member.ID, 920, "member"); err != nil {
			t.Fatal(err)
		}
	}
	secret := "sk_test_explicit_over_derived"
	created, err := s.CreateAPIKey(c, apikey.Key{UserID: member.ID, OrganizationID: 920, DefaultTeamID: 51, Name: "Pinned",
		Prefix: "sk_test", Suffix: "ived", Hash: apikey.Hash(secret), Kind: apikey.KindInference, Source: apikey.SourceManual,
		ExpiresAt: time.Now().Add(time.Hour), BillingSubjectID: "org_0000000000000920"})
	if err != nil {
		t.Fatal(err)
	}
	if created.AttributedTeamID != 51 || created.DefaultTeamID != 51 {
		t.Fatalf("create reported attributed=%d default=%d, want 51/51", created.AttributedTeamID, created.DefaultTeamID)
	}
	if listed := listedKey(t, s, member.ID, created.ID); listed.AttributedTeamID != 51 {
		t.Fatalf("listing reported attributed team %d, want the explicit 51", listed.AttributedTeamID)
	}
	identity, ok, err := s.ValidateAPIKey(c, secret)
	if err != nil || !ok || identity.TeamID != 51 {
		t.Fatalf("explicit team lost to derivation: team=%d ok=%v err=%v", identity.TeamID, ok, err)
	}
}

func TestManagementKeyNeverDerivesATeam(t *testing.T) {
	s := openTestStore(t)
	c := context.Background()

	owner := mustUser(t, s, "mgmt-team-owner", "mgmt-team-owner@example.invalid")
	org := OrgMirror{ID: 930, PublicID: "org_0000000000000930", Slug: "mgmt", Name: "M"}
	if err := s.SyncOrganizationMirror(c, org); err != nil {
		t.Fatal(err)
	}
	if err := s.SyncMembershipMirror(c, org.ID, owner.ID, "member"); err != nil {
		t.Fatal(err)
	}
	if err := s.SyncTeamOwner(c, 60, owner.ID, 930); err != nil {
		t.Fatal(err)
	}
	secret := "sk_test_management_no_team"
	if _, err := s.CreateAPIKey(c, apikey.Key{UserID: owner.ID, OrganizationID: 930, Name: "Console",
		Prefix: "sk_test", Suffix: "team", Hash: apikey.Hash(secret), Kind: apikey.KindManagement, Source: apikey.SourceManual,
		ExpiresAt: time.Now().Add(time.Hour), BillingSubjectID: "org_0000000000000930"}); err != nil {
		t.Fatal(err)
	}
	identity, ok, err := s.ValidateAPIKey(c, secret)
	if err != nil || !ok {
		t.Fatalf("management key refused: ok=%v err=%v", ok, err)
	}
	if identity.TeamID != 0 {
		t.Fatalf("management key derived team %d", identity.TeamID)
	}
}

func TestDerivationRespectsAnExplicitDeclineAfterTheCutoff(t *testing.T) {
	s := openTestStore(t)
	c := context.Background()

	owner := mustUser(t, s, "cutoff-owner", "cutoff-owner@example.invalid")
	member := mustUser(t, s, "cutoff-member", "cutoff-member@example.invalid")
	org := OrgMirror{ID: 940, PublicID: "org_0000000000000940", Slug: "cutoff", Name: "C"}
	if err := s.SyncOrganizationMirror(c, org); err != nil {
		t.Fatal(err)
	}
	for _, userID := range []int64{owner.ID, member.ID} {
		if err := s.SyncMembershipMirror(c, org.ID, userID, "member"); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.SyncTeamOwner(c, 70, owner.ID, 940); err != nil {
		t.Fatal(err)
	}
	if err := s.SyncTeamMember(c, 70, member.ID, 940, "member"); err != nil {
		t.Fatal(err)
	}

	mint := func(secret, suffix string) {
		t.Helper()
		if _, err := s.CreateAPIKey(c, apikey.Key{UserID: member.ID, OrganizationID: 940, Name: secret,
			Prefix: "sk_test", Suffix: suffix, Hash: apikey.Hash(secret), Kind: apikey.KindInference,
			Source: apikey.SourceManual, ExpiresAt: time.Now().Add(time.Hour),
			BillingSubjectID: "org_0000000000000940"}); err != nil {
			t.Fatal(err)
		}
	}
	teamOf := func(secret string) int64 {
		t.Helper()
		identity, ok, err := s.ValidateAPIKey(c, secret)
		if err != nil || !ok {
			t.Fatalf("validate %s: ok=%v err=%v", secret, ok, err)
		}
		return identity.TeamID
	}

	mint("sk_test_after_cutoff", "tarc")
	if got := teamOf("sk_test_after_cutoff"); got != 0 {
		t.Fatalf("a post-cutoff key derived team %d; declining a team must stick", got)
	}
	attributedOf := func(secret string) int64 {
		t.Helper()
		keys, err := s.ListAPIKeys(c, member.ID, false)
		if err != nil {
			t.Fatal(err)
		}
		for _, k := range keys {
			if k.Hash == apikey.Hash(secret) {
				return k.AttributedTeamID
			}
		}
		t.Fatalf("%s not listed", secret)
		return 0
	}
	if got := attributedOf("sk_test_after_cutoff"); got != 0 {
		t.Fatalf("listing attributed a declined key to team %d", got)
	}

	mint("sk_test_before_cutoff", "tbrc")
	if _, err := s.db.ExecContext(c,
		`UPDATE api_keys SET created_at = (SELECT team_derivation_cutoff FROM rbac_meta WHERE id = 1) - interval '1 day'
		 WHERE hash = $1`, apikey.Hash("sk_test_before_cutoff")); err != nil {
		t.Fatal(err)
	}
	if got := teamOf("sk_test_before_cutoff"); got != 70 {
		t.Fatalf("a pre-cutoff key derived team %d, want 70", got)
	}
	if got := attributedOf("sk_test_before_cutoff"); got != 70 {
		t.Fatalf("listing reported attributed team %d for a derived key, want 70", got)
	}

	if _, err := s.db.ExecContext(c, `UPDATE rbac_meta SET team_derivation_cutoff = NULL WHERE id = 1`); err != nil {
		t.Fatal(err)
	}
	if got := teamOf("sk_test_after_cutoff"); got != 70 {
		t.Fatalf("with no cutoff recorded the post-cutoff key derived %d, want 70", got)
	}
	if got := attributedOf("sk_test_after_cutoff"); got != 70 {
		t.Fatalf("with no cutoff recorded the listing reported %d, want 70", got)
	}
}

func listedKey(t *testing.T, s *Store, userID int64, keyID string) apikey.Key {
	t.Helper()
	keys, err := s.ListAPIKeys(context.Background(), userID, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range keys {
		if k.ID == keyID {
			return k
		}
	}
	t.Fatalf("key %s not listed for user %d", keyID, userID)
	return apikey.Key{}
}
