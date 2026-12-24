package postgres

import (
	"strings"
	"testing"
)

func TestServiceAccountKeyOwnership(t *testing.T) {
	store := openTestStore(t)
	c := ctx()

	if _, err := store.db.ExecContext(c, `
INSERT INTO organizations (id, public_id, slug, name) VALUES (900, 'org_0000000000000900', 'sa', 'SA Org')
ON CONFLICT (id) DO NOTHING`); err != nil {
		t.Fatalf("seed org: %v", err)
	}
	var svcID int64
	if err := store.db.QueryRowContext(c, `
INSERT INTO service_accounts (public_id, name, organization_id, team_id)
VALUES ('svc_ci', 'ci-runner', 900, 20) RETURNING id`).Scan(&svcID); err != nil {
		t.Fatalf("create service account: %v", err)
	}

	owner := mustUser(t, store, "sa-owner", "sa-owner@example.com")

	insertKey := func(hash string, userID, serviceID, teamID any) error {
		_, err := store.db.ExecContext(c, `
INSERT INTO api_keys (user_id, service_account_id, organization_id, team_id, name, prefix, suffix, hash, expires_at, billing_subject_id)
VALUES ($1, $2, 900, $3, 'k', 'sk_live_', 'zzzz', $4, now() + interval '1 year', 'org_0000000000000900')`,
			userID, serviceID, teamID, hash)
		return err
	}

	t.Run("a team key may be owned by a service account", func(t *testing.T) {
		if err := insertKey("h_team_ok", nil, svcID, 20); err != nil {
			t.Fatalf("team key should be accepted: %v", err)
		}
	})

	t.Run("a personal key may be owned by a user", func(t *testing.T) {
		if err := insertKey("h_personal_ok", owner.ID, nil, nil); err != nil {
			t.Fatalf("personal key should be accepted: %v", err)
		}
	})

	t.Run("exactly one owner", func(t *testing.T) {
		if err := insertKey("h_none", nil, nil, nil); err == nil ||
			!strings.Contains(err.Error(), "ck_api_keys_single_owner") {
			t.Fatalf("ownerless key err = %v, want ck_api_keys_single_owner", err)
		}
		if err := insertKey("h_both", owner.ID, svcID, nil); err == nil ||
			!strings.Contains(err.Error(), "ck_api_keys_single_owner") {
			t.Fatalf("dual-owner key err = %v, want ck_api_keys_single_owner", err)
		}
	})

	t.Run("a team key cannot belong to a person", func(t *testing.T) {
		if err := insertKey("h_human_team", owner.ID, nil, 20); err == nil ||
			!strings.Contains(err.Error(), "ck_api_keys_team_is_service") {
			t.Fatalf("human-owned team key err = %v, want ck_api_keys_team_is_service", err)
		}
	})

	t.Run("the container is fixed at creation", func(t *testing.T) {
		_, err := store.db.ExecContext(c, `UPDATE api_keys SET team_id = 21 WHERE hash = 'h_team_ok'`)
		if err == nil || !strings.Contains(err.Error(), "immutable") {
			t.Fatalf("moving a key's team err = %v, want the immutability trigger", err)
		}
		_, err = store.db.ExecContext(c, `UPDATE api_keys SET service_account_id = NULL WHERE hash = 'h_team_ok'`)
		if err == nil || !strings.Contains(err.Error(), "immutable") {
			t.Fatalf("detaching a key's service account err = %v, want the immutability trigger", err)
		}
	})

	t.Run("unrelated updates still work", func(t *testing.T) {
		if _, err := store.db.ExecContext(c,
			`UPDATE api_keys SET revoked_at = now(), last_used_at = now() WHERE hash = 'h_team_ok'`); err != nil {
			t.Fatalf("revoking a key must still work: %v", err)
		}
	})

	t.Run("the account's own container is fixed too", func(t *testing.T) {
		if _, err := store.db.ExecContext(c,
			`UPDATE service_accounts SET team_id = 21 WHERE id = $1`, svcID); err == nil ||
			!strings.Contains(err.Error(), "immutable") {
			t.Fatalf("moving an account's team err = %v, want the immutability trigger", err)
		}
		if _, err := store.db.ExecContext(c, `
INSERT INTO organizations (id, public_id, slug, name) VALUES (901, 'org_sa2', 'sa2', 'SA Org 2')
ON CONFLICT (id) DO NOTHING`); err != nil {
			t.Fatalf("seed second org: %v", err)
		}
		if _, err := store.db.ExecContext(c,
			`UPDATE service_accounts SET organization_id = 901 WHERE id = $1`, svcID); err == nil ||
			!strings.Contains(err.Error(), "immutable") {
			t.Fatalf("moving an account's organization err = %v, want the immutability trigger", err)
		}
		if _, err := store.db.ExecContext(c,
			`UPDATE service_accounts SET name = 'ci-runner-renamed' WHERE id = $1`, svcID); err != nil {
			t.Fatalf("renaming an account must still work: %v", err)
		}
	})

	t.Run("an org-level account names its NULL team legibly", func(t *testing.T) {
		var orgSvcID int64
		if err := store.db.QueryRowContext(c, `
INSERT INTO service_accounts (public_id, name, organization_id, team_id)
VALUES ('svc_orglevel', 'org-runner', 900, NULL) RETURNING id`).Scan(&orgSvcID); err != nil {
			t.Fatalf("create org-level service account: %v", err)
		}
		_, err := store.db.ExecContext(c,
			`UPDATE service_accounts SET team_id = 20 WHERE id = $1`, orgSvcID)
		if err == nil || !strings.Contains(err.Error(), "organization-level") {
			t.Fatalf("promoting an org-level account err = %v, want the NULL team named", err)
		}
	})
}

func TestServiceAccountKeyTeamMatchesOwner(t *testing.T) {
	store := openTestStore(t)
	c := ctx()

	if _, err := store.db.ExecContext(c, `
INSERT INTO organizations (id, public_id, slug, name) VALUES (901, 'org_0000000000000901', 'pair', 'Pair Org')
ON CONFLICT (id) DO NOTHING`); err != nil {
		t.Fatalf("seed org: %v", err)
	}
	var svcID int64
	if err := store.db.QueryRowContext(c, `
INSERT INTO service_accounts (public_id, name, organization_id, team_id)
VALUES ('svc_pair', 'pair-runner', 901, 20) RETURNING id`).Scan(&svcID); err != nil {
		t.Fatalf("create service account: %v", err)
	}

	insert := func(hash string, teamID int64) error {
		_, err := store.db.ExecContext(c, `
INSERT INTO api_keys (service_account_id, organization_id, team_id, name, prefix, suffix, hash, expires_at, billing_subject_id)
VALUES ($1, 901, $2, 'k', 'sk_live_', 'pppp', $3, now() + interval '1 year', 'org_0000000000000901')`, svcID, teamID, hash)
		return err
	}

	if err := insert("h_pair_ok", 20); err != nil {
		t.Fatalf("matching team must be accepted: %v", err)
	}
	if err := insert("h_pair_bad", 21); err == nil ||
		!strings.Contains(err.Error(), "must match its service account") {
		t.Fatalf("mismatched team err = %v, want the pairing trigger to refuse", err)
	}
}
