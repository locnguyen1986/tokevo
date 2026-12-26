package postgres

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"

	"tokevo/auth/internal/domain/apikey"
	"tokevo/auth/internal/domain/orgprovisioning"
	"tokevo/contract/billingcontract"
)

func seedOrgWithPublicID(t *testing.T, store *Store, publicID, name string) int64 {
	t.Helper()
	var id int64
	if err := store.db.QueryRowContext(context.Background(), `
INSERT INTO organizations (public_id, name) VALUES ($1, $2) RETURNING id`,
		publicID, name).Scan(&id); err != nil {
		t.Fatalf("seed org %s: %v", publicID, err)
	}
	return id
}

func seedOwnerView(t *testing.T, store *Store, orgID, userID int64) {
	t.Helper()
	ctx := context.Background()
	if _, err := store.db.ExecContext(ctx, `
INSERT INTO memberships (organization_id, user_id, role_name, status, created_at, updated_at)
VALUES ($1, $2, 'owner', 'active', now(), now())
ON CONFLICT (organization_id, user_id) DO UPDATE SET role_name = 'owner', status = 'active'`,
		orgID, userID); err != nil {
		t.Fatalf("seed owner membership: %v", err)
	}
	var roleID int64
	if err := store.db.QueryRowContext(ctx, `
SELECT id FROM rbac_role_definitions
WHERE scope_kind = 'org' AND name = 'owner'
ORDER BY COALESCE(is_system, false) DESC, id ASC
LIMIT 1`).Scan(&roleID); err != nil {
		t.Fatalf("resolve org/owner role: %v", err)
	}
	if _, err := store.db.ExecContext(ctx, `
INSERT INTO rbac_assignments (public_id, principal_kind, principal_id, role_id, scope_kind, scope_id, organization_id)
VALUES ($1, 'user', $2, $3, 'org', $4, $4)`,
		newRBACPublicID("rba"), strconv.FormatInt(userID, 10), roleID, orgID); err != nil {
		t.Fatalf("seed owner rbac assignment: %v", err)
	}
}

func seedBoundKey(t *testing.T, store *Store, userID, orgID int64, subject, raw string) string {
	t.Helper()
	var id string
	insert := func() error {
		return store.db.QueryRowContext(context.Background(), `
INSERT INTO api_keys (user_id, organization_id, billing_subject_id, name, prefix, suffix, hash, source, expires_at)
VALUES ($1, NULLIF($2, 0), NULLIF($3, ''), 'bind-test', 'sk_test', 'tail', $4, 'manual', now() + interval '1 hour')
RETURNING id::text`, userID, orgID, subject, hashAPIKey(raw)).Scan(&id)
	}
	if subject == "" {
		insertBypassingBindingGuard(t, store, insert)
		return id
	}
	if err := insert(); err != nil {
		t.Fatalf("seed bound key: %v", err)
	}
	return id
}

func TestOrgDeleteIsRefusedUntilKeysAreRevoked(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()
	uid := seedUser(t, store, "uuid-bind-1", "bind@example.com")
	orgID := seedOrgWithPublicID(t, store, "org_00000000000000f1", "Bind Co")
	keyID := seedBoundKey(t, store, uid, orgID, "org_00000000000000f1", "sk_test_bound_1")

	if _, err := store.db.ExecContext(ctx, `DELETE FROM organizations WHERE id = $1`, orgID); err == nil {
		t.Fatal("deleting an org with a live bound key must be refused by the FK")
	}

	key, ok, err := store.FindAPIKeyByID(ctx, keyID)
	if err != nil || !ok {
		t.Fatalf("FindAPIKeyByID = (%v, %v)", ok, err)
	}
	if key.OrganizationID != orgID || key.BillingSubjectID != "org_00000000000000f1" {
		t.Fatalf("key lost its binding after a refused delete: org=%d subject=%q",
			key.OrganizationID, key.BillingSubjectID)
	}

	if live, err := store.CountLiveAPIKeysForOrganization(ctx, orgID); err != nil || live != 1 {
		t.Fatalf("CountLiveAPIKeysForOrganization = (%d, %v), want (1, nil)", live, err)
	}

	revoked, err := store.RevokeAPIKeysForOrganization(ctx, orgID)
	if err != nil || revoked != 1 {
		t.Fatalf("RevokeAPIKeysForOrganization = (%d, %v), want (1, nil)", revoked, err)
	}
	if again, err := store.RevokeAPIKeysForOrganization(ctx, orgID); err != nil || again != 0 {
		t.Fatalf("second revoke = (%d, %v), want (0, nil)", again, err)
	}
	if live, err := store.CountLiveAPIKeysForOrganization(ctx, orgID); err != nil || live != 0 {
		t.Fatalf("live keys after revoke = (%d, %v), want (0, nil)", live, err)
	}

	revokedKey, _, err := store.FindAPIKeyByID(ctx, keyID)
	if err != nil {
		t.Fatalf("re-read revoked key: %v", err)
	}
	if revokedKey.RevokedAt == nil {
		t.Fatal("key was not revoked")
	}
	if revokedKey.OrganizationID != orgID {
		t.Fatalf("revoked key lost its binding: org=%d", revokedKey.OrganizationID)
	}

	var perKey int
	if err := store.db.QueryRowContext(ctx, `
SELECT count(*) FROM rbac_audit_log
WHERE action = 'api_keys.revoked' AND target_kind = 'org' AND target_id = $1
  AND after->>'api_key_id' = $2
  AND after->>'reason' = 'organization_deleted'`, orgID, keyID).Scan(&perKey); err != nil {
		t.Fatalf("count per-key revocation audit rows: %v", err)
	}
	if perKey != 1 {
		t.Fatalf("per-key revocation audit rows for key %s = %d, want 1", keyID, perKey)
	}
	var summary int
	if err := store.db.QueryRowContext(ctx, `
SELECT count(*) FROM rbac_audit_log
WHERE action = 'api_keys.org_revoked' AND target_id = $1`, orgID).Scan(&summary); err != nil {
		t.Fatalf("count summary audit rows: %v", err)
	}
	if summary != 1 {
		t.Fatalf("summary audit rows = %d, want exactly 1 (the idempotent second revoke must not add one)", summary)
	}

	if _, err := store.db.ExecContext(ctx, `DELETE FROM api_keys WHERE id::text = $1`, keyID); err != nil {
		t.Fatalf("hard-delete revoked key: %v", err)
	}
	if _, err := store.db.ExecContext(ctx, `DELETE FROM organizations WHERE id = $1`, orgID); err != nil {
		t.Fatalf("delete org after revocation: %v", err)
	}
}

func TestAPIKeyBindingIsImmutable(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()
	uid := seedUser(t, store, "uuid-immutable-1", "immutable@example.com")
	orgA := seedOrgWithPublicID(t, store, "org_0000000000000a01", "Org A")
	orgB := seedOrgWithPublicID(t, store, "org_0000000000000b01", "Org B")
	keyID := seedBoundKey(t, store, uid, orgA, "org_0000000000000a01", "sk_test_immutable")

	if _, err := store.db.ExecContext(ctx,
		`UPDATE api_keys SET organization_id = $2 WHERE id::text = $1`, keyID, orgB); err == nil {
		t.Error("re-pointing a bound key to another org must be refused")
	}
	if _, err := store.db.ExecContext(ctx,
		`UPDATE api_keys SET organization_id = NULL WHERE id::text = $1`, keyID); err == nil {
		t.Error("un-binding a bound key must be refused")
	}
	if _, err := store.db.ExecContext(ctx,
		`UPDATE api_keys SET billing_subject_id = $2 WHERE id::text = $1`, keyID, "org_0000000000000b01"); err == nil {
		t.Error("re-pointing a bound key's billing subject must be refused")
	}
	if _, err := store.db.ExecContext(ctx,
		`UPDATE api_keys SET organization_id = $2, billing_subject_id = $3 WHERE id::text = $1`,
		keyID, orgA, "org_0000000000000a01"); err != nil {
		t.Errorf("re-writing the same binding must be permitted: %v", err)
	}
	if _, ok, err := store.SetAPIKeyDisabled(ctx, keyID, true); err != nil || !ok {
		t.Errorf("disabling a bound key must still work: (ok=%v, err=%v)", ok, err)
	}

	unboundID := seedBoundKey(t, store, uid, 0, "", "sk_test_unbound_bind")
	bound, ok, err := store.BindAPIKey(ctx, unboundID, orgB, "org_0000000000000b01")
	if err != nil || !ok {
		t.Fatalf("BindAPIKey on an unbound key = (%v, %v)", ok, err)
	}
	if bound.OrganizationID != orgB || bound.BillingSubjectID != "org_0000000000000b01" {
		t.Fatalf("bound key = org %d subject %q", bound.OrganizationID, bound.BillingSubjectID)
	}
	if _, ok, err := store.BindAPIKey(ctx, unboundID, orgA, "org_0000000000000a01"); ok || err != nil {
		t.Fatalf("second BindAPIKey = (ok=%v, err=%v), want (false, nil)", ok, err)
	}
}

func TestUnboundKeyCannotBeCreated(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()
	uid := seedUser(t, store, "uuid-pb4-1", "pb4@example.com")

	_, err := store.db.ExecContext(ctx, `
INSERT INTO api_keys (user_id, name, prefix, suffix, hash, source, expires_at)
VALUES ($1, 'unbound', 'sk_test', 'tail', $2, 'manual', now() + interval '1 hour')`,
		uid, hashAPIKey("sk_test_pb4_unbound"))
	if err == nil {
		t.Fatal("inserting a key with neither a billing subject nor a provisioning intent must be refused (PB-4)")
	}

	intent, err := store.EnsureLiveProvisioningIntent(ctx, uid, time.Now().UTC().Add(time.Hour))
	if err != nil {
		t.Fatalf("ensure intent: %v", err)
	}
	if _, err := store.db.ExecContext(ctx, `
INSERT INTO api_keys (user_id, name, prefix, suffix, hash, source, expires_at, provisioning_intent_id)
VALUES ($1, 'pending', 'sk_test', 'tail', $2, 'manual', now() + interval '1 hour', $3::uuid)`,
		uid, hashAPIKey("sk_test_pb4_pending"), intent.ID); err != nil {
		t.Errorf("a key with a provisioning intent must be permitted: %v", err)
	}
}

func activateIntent(t *testing.T, store *Store, intent orgprovisioning.Intent, orgID int64, subject string) orgprovisioning.Intent {
	t.Helper()
	ctx := context.Background()
	seedOwnerView(t, store, orgID, intent.OwnerUserID)
	current := intent
	for _, step := range []orgprovisioning.Transition{
		{State: billingcontract.ProvisioningCore, BillingSubjectID: subject},
		{State: billingcontract.ProvisioningBoth, OrganizationID: orgID},
		{State: billingcontract.ProvisioningActive},
	} {
		step.ExpectedVersion = current.StateVersion
		if err := orgprovisioning.Validate(current, step); err != nil {
			t.Fatalf("validate %s: %v", step.State, err)
		}
		next := orgprovisioning.Merge(current, step, time.Now().UTC(), time.Time{})
		updated, ok, err := store.TransitionProvisioningIntent(ctx, current.ID, next, current.StateVersion)
		if err != nil || !ok {
			t.Fatalf("transition to %s = (%v, %v)", step.State, ok, err)
		}
		current = updated
	}
	return current
}

func insertUnboundKeyReferencing(store *Store, userID int64, intentID, raw string) error {
	_, err := store.db.ExecContext(context.Background(), `
INSERT INTO api_keys (user_id, name, prefix, suffix, hash, source, expires_at, provisioning_intent_id)
VALUES ($1, 'race', 'sk_test', 'tail', $2, 'manual', now() + interval '1 hour', $3::uuid)`,
		userID, hashAPIKey(raw), intentID)
	return err
}

func TestUnboundKeyRequiresItsOwnLiveIntent(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()
	owner := seedUser(t, store, "uuid-ownintent-1", "ownintent@example.com")
	stranger := seedUser(t, store, "uuid-ownintent-2", "ownintent2@example.com")
	orgID := seedOrgWithPublicID(t, store, "org_0000000000003a01", "Own Intent")

	intent, err := store.EnsureLiveProvisioningIntent(ctx, owner, time.Now().UTC().Add(time.Hour))
	if err != nil {
		t.Fatalf("ensure intent: %v", err)
	}

	if err := insertUnboundKeyReferencing(store, owner, intent.ID, "sk_test_own_live"); err != nil {
		t.Fatalf("own live intent must be accepted: %v", err)
	}

	if err := insertUnboundKeyReferencing(store, stranger, intent.ID, "sk_test_foreign"); err == nil {
		t.Error("an unbound key referencing another user's intent must be refused")
	}

	if err := insertUnboundKeyReferencing(store, owner, "00000000-0000-0000-0000-000000000000", "sk_test_ghost"); err == nil {
		t.Error("an unbound key referencing a non-existent intent must be refused")
	}

	activated := activateIntent(t, store, intent, orgID, "org_0000000000003a01")
	if activated.State != billingcontract.ProvisioningActive {
		t.Fatalf("intent state = %q, want ACTIVE", activated.State)
	}
	if err := insertUnboundKeyReferencing(store, owner, intent.ID, "sk_test_after_active"); err == nil {
		t.Error("an unbound key referencing an ACTIVE intent must be refused")
	}

	terminalOwner := seedUser(t, store, "uuid-ownintent-3", "ownintent3@example.com")
	terminal, err := store.EnsureLiveProvisioningIntent(ctx, terminalOwner, time.Now().UTC().Add(-time.Minute))
	if err != nil {
		t.Fatalf("ensure terminal intent: %v", err)
	}
	if _, err := store.ExpireProvisioningIntents(ctx, time.Now().UTC(), 0); err != nil {
		t.Fatalf("expire: %v", err)
	}
	if err := insertUnboundKeyReferencing(store, terminalOwner, terminal.ID, "sk_test_after_failed"); err == nil {
		t.Error("an unbound key referencing a FAILED intent must be refused")
	}
}

func insertBoundKeyReferencing(store *Store, userID, orgID int64, subject, intentID, raw string) error {
	_, err := store.db.ExecContext(context.Background(), `
INSERT INTO api_keys (user_id, organization_id, billing_subject_id, name, prefix, suffix, hash, source, expires_at, provisioning_intent_id)
VALUES ($1, $2, $3, 'bound-intent', 'sk_test', 'tail', $4, 'manual', now() + interval '1 hour', $5::uuid)`,
		userID, orgID, subject, hashAPIKey(raw), intentID)
	return err
}

func TestBoundKeyWithIntentIsRefused(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()
	uid := seedUser(t, store, "uuid-boundintent-1", "boundintent@example.com")
	orgID := seedOrgWithPublicID(t, store, "org_0000000000009a01", "Bound Intent")
	other := seedOrgWithPublicID(t, store, "org_0000000000009b01", "Other Payer")

	intent, err := store.EnsureLiveProvisioningIntent(ctx, uid, time.Now().UTC().Add(time.Hour))
	if err != nil {
		t.Fatalf("ensure intent: %v", err)
	}

	if err := insertBoundKeyReferencing(store, uid, other, "org_0000000000009b01", intent.ID, "sk_test_bi_live"); err == nil {
		t.Error("a key carrying both an intent and a binding must be refused while the intent is live")
	}
	if err := insertBoundKeyReferencing(store, uid, orgID, "org_0000000000009a01", intent.ID, "sk_test_bi_same"); err == nil {
		t.Error("a key carrying both an intent and its own org must still be refused")
	}
	if _, err := store.db.ExecContext(ctx, `
INSERT INTO api_keys (user_id, organization_id, name, prefix, suffix, hash, source, expires_at, provisioning_intent_id)
VALUES ($1, $2, 'org-only', 'sk_test', 'tail', $3, 'manual', now() + interval '1 hour', $4::uuid)`,
		uid, orgID, hashAPIKey("sk_test_bi_orgonly"), intent.ID); err == nil {
		t.Error("a key carrying an intent plus an organization_id must be refused")
	}

	activated := activateIntent(t, store, intent, orgID, "org_0000000000009a01")
	if activated.State != billingcontract.ProvisioningActive {
		t.Fatalf("intent state = %q, want ACTIVE", activated.State)
	}
	if err := insertBoundKeyReferencing(store, uid, other, "org_0000000000009b01", intent.ID, "sk_test_bi_post"); err == nil {
		t.Fatal("a wrong-payer key carrying the activated intent must be refused after activation")
	}
	var wrong int
	if err := store.db.QueryRowContext(ctx, `
SELECT count(*) FROM api_keys
WHERE provisioning_intent_id = $1::uuid AND billing_subject_id IS DISTINCT FROM $2`,
		intent.ID, "org_0000000000009a01").Scan(&wrong); err != nil {
		t.Fatalf("count wrong-payer keys: %v", err)
	}
	if wrong != 0 {
		t.Errorf("%d key(s) of the activated intent carry a foreign payer", wrong)
	}
}

func TestBoundKeyWithIntentRefusedDuringActivation(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()
	uid := seedUser(t, store, "uuid-bi-race-1", "birace@example.com")
	orgID := seedOrgWithPublicID(t, store, "org_000000000000aa01", "BI Race")
	other := seedOrgWithPublicID(t, store, "org_000000000000ab01", "BI Other")
	seedOwnerView(t, store, orgID, uid)

	intent, err := store.EnsureLiveProvisioningIntent(ctx, uid, time.Now().UTC().Add(time.Hour))
	if err != nil {
		t.Fatalf("ensure intent: %v", err)
	}

	tx, err := store.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatalf("begin activation tx: %v", err)
	}
	if _, err := tx.ExecContext(ctx, `
UPDATE org_provisioning_intents
SET state = 'ACTIVE', organization_id = $2, billing_subject_id = $3,
    activated_at = now(), state_version = state_version + 1, updated_at = now()
WHERE id = $1::uuid`, intent.ID, orgID, "org_000000000000aa01"); err != nil {
		_ = tx.Rollback()
		t.Fatalf("hold activation: %v", err)
	}

	insertErr := make(chan error, 1)
	go func() {
		insertErr <- insertBoundKeyReferencing(store, uid, other, "org_000000000000ab01", intent.ID, "sk_test_bi_concurrent")
	}()

	select {
	case err := <-insertErr:
		if err == nil {
			_ = tx.Rollback()
			t.Fatal("a bound+intent key must be refused even while activation is in flight")
		}
	case <-time.After(2 * time.Second):
		_ = tx.Rollback()
		t.Fatal("the insert blocked; the forbidden shape should be rejected before the intent lock is taken")
	}
	if err := tx.Commit(); err != nil {
		t.Fatalf("commit activation: %v", err)
	}
}

func TestCreateActivateRaceIsSerialized(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()
	uid := seedUser(t, store, "uuid-race-1", "race@example.com")
	orgID := seedOrgWithPublicID(t, store, "org_0000000000004a01", "Race Co")
	seedOwnerView(t, store, orgID, uid)

	intent, err := store.EnsureLiveProvisioningIntent(ctx, uid, time.Now().UTC().Add(time.Hour))
	if err != nil {
		t.Fatalf("ensure intent: %v", err)
	}

	tx, err := store.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatalf("begin activation tx: %v", err)
	}
	if _, err := tx.ExecContext(ctx, `
UPDATE org_provisioning_intents
SET state = 'ACTIVE', organization_id = $2, billing_subject_id = $3,
    activated_at = now(), state_version = state_version + 1, updated_at = now()
WHERE id = $1::uuid`, intent.ID, orgID, "org_0000000000004a01"); err != nil {
		_ = tx.Rollback()
		t.Fatalf("hold activation: %v", err)
	}

	insertErr := make(chan error, 1)
	go func() {
		insertErr <- insertUnboundKeyReferencing(store, uid, intent.ID, "sk_test_race_insert")
	}()

	select {
	case err := <-insertErr:
		_ = tx.Rollback()
		t.Fatalf("insert completed while activation held the intent lock (err=%v); it must block", err)
	case <-time.After(300 * time.Millisecond):
	}

	if err := tx.Commit(); err != nil {
		t.Fatalf("commit activation: %v", err)
	}

	select {
	case err := <-insertErr:
		if err == nil {
			t.Fatal("after activation committed, the unbound insert must be refused — otherwise the key is never bound")
		}
	case <-time.After(10 * time.Second):
		t.Fatal("insert did not complete after the activation lock was released")
	}
}

func TestNullToNonNullIntentAttachIsRefused(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()
	uid := seedUser(t, store, "uuid-attach-1", "attach@example.com")
	orgA := seedOrgWithPublicID(t, store, "org_0000000000005a01", "Attach A")
	keyID := seedBoundKey(t, store, uid, orgA, "org_0000000000005a01", "sk_test_attach_bound")

	victim := seedUser(t, store, "uuid-attach-2", "attach2@example.com")
	intent, err := store.EnsureLiveProvisioningIntent(ctx, victim, time.Now().UTC().Add(time.Hour))
	if err != nil {
		t.Fatalf("ensure intent: %v", err)
	}

	if _, err := store.db.ExecContext(ctx,
		`UPDATE api_keys SET provisioning_intent_id = $2::uuid WHERE id = $1::uuid`,
		keyID, intent.ID); err == nil {
		t.Error("attaching an already-bound key to an intent must be refused (the link is insert-only)")
	}

	legacyID := seedBoundKey(t, store, uid, 0, "", "sk_test_attach_legacy")
	if _, err := store.db.ExecContext(ctx,
		`UPDATE api_keys SET provisioning_intent_id = $2::uuid WHERE id = $1::uuid`,
		legacyID, intent.ID); err == nil {
		t.Error("attaching a legacy unbound key to an intent must be refused")
	}
}

func TestActivationCatchesWrongPayerKey(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()
	uid := seedUser(t, store, "uuid-wrongpayer-1", "wrongpayer@example.com")
	target := seedOrgWithPublicID(t, store, "org_0000000000006a01", "Target")
	other := seedOrgWithPublicID(t, store, "org_0000000000006b01", "Other")
	seedOwnerView(t, store, target, uid)

	intent, err := store.EnsureLiveProvisioningIntent(ctx, uid, time.Now().UTC().Add(time.Hour))
	if err != nil {
		t.Fatalf("ensure intent: %v", err)
	}
	if _, err := store.CreateAPIKey(ctx, apikey.Key{
		UserID: uid, Name: "pending", Prefix: "sk_test", Suffix: "tail",
		Hash: apikey.Hash("sk_test_wrongpayer_pending"), Source: "manual",
		ExpiresAt:            time.Now().UTC().Add(time.Hour),
		ProvisioningIntentID: intent.ID,
	}); err != nil {
		t.Fatalf("create pending key: %v", err)
	}
	insertBypassingBindingGuard(t, store, func() error {
		_, err := store.db.ExecContext(ctx, `
INSERT INTO api_keys (user_id, organization_id, billing_subject_id, name, prefix, suffix, hash, source, expires_at, provisioning_intent_id)
VALUES ($1, $2, $3, 'wrong', 'sk_test', 'tail', $4, 'manual', now() + interval '1 hour', $5::uuid)`,
			uid, other, "org_0000000000006b01", hashAPIKey("sk_test_wrongpayer_bad"), intent.ID)
		return err
	})

	current := intent
	for _, step := range []orgprovisioning.Transition{
		{State: billingcontract.ProvisioningCore, BillingSubjectID: "org_0000000000006a01"},
		{State: billingcontract.ProvisioningBoth, OrganizationID: target},
	} {
		step.ExpectedVersion = current.StateVersion
		next := orgprovisioning.Merge(current, step, time.Now().UTC(), time.Time{})
		updated, ok, err := store.TransitionProvisioningIntent(ctx, current.ID, next, current.StateVersion)
		if err != nil || !ok {
			t.Fatalf("transition to %s = (%v, %v)", step.State, ok, err)
		}
		current = updated
	}

	step := orgprovisioning.Transition{ExpectedVersion: current.StateVersion, State: billingcontract.ProvisioningActive}
	next := orgprovisioning.Merge(current, step, time.Now().UTC(), time.Time{})
	_, _, err = store.TransitionProvisioningIntent(ctx, current.ID, next, current.StateVersion)
	if !errors.Is(err, orgprovisioning.ErrKeyBindingInconsistent) {
		t.Fatalf("activation with a wrong-payer key: err = %v, want ErrKeyBindingInconsistent", err)
	}
	reread, _, rerr := store.FindProvisioningIntent(ctx, current.ID)
	if rerr != nil {
		t.Fatalf("re-read intent: %v", rerr)
	}
	if reread.State != billingcontract.ProvisioningBoth {
		t.Errorf("intent state = %q, want PROVISIONED_BOTH (the aborted activation must roll back)", reread.State)
	}
}

func TestRevivalRacesConcurrentProgression(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()
	uid := seedUser(t, store, "uuid-revrace-1", "revrace@example.com")
	orgID := seedOrgWithPublicID(t, store, "org_0000000000007a01", "Revive Race")

	intent, err := store.EnsureLiveProvisioningIntent(ctx, uid, time.Now().UTC().Add(time.Hour))
	if err != nil {
		t.Fatalf("ensure intent: %v", err)
	}
	current := intent
	for _, step := range []orgprovisioning.Transition{
		{State: billingcontract.ProvisioningCore, BillingSubjectID: "org_0000000000007a01", OrganizationID: orgID},
		{State: billingcontract.ProvisioningFailed, Reason: billingcontract.ReasonCoreInsert},
	} {
		step.ExpectedVersion = current.StateVersion
		next := orgprovisioning.Merge(current, step, time.Now().UTC(), time.Time{})
		updated, ok, err := store.TransitionProvisioningIntent(ctx, current.ID, next, current.StateVersion)
		if err != nil || !ok {
			t.Fatalf("transition to %s = (%v, %v)", step.State, ok, err)
		}
		current = updated
	}

	tx, err := store.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatalf("begin progression tx: %v", err)
	}
	if _, err := tx.ExecContext(ctx, `
UPDATE org_provisioning_intents
SET state = 'ACTIVE', failure_reason = NULL, activated_at = now(),
    state_version = state_version + 1, updated_at = now()
WHERE id = $1::uuid`, intent.ID); err != nil {
		_ = tx.Rollback()
		t.Fatalf("hold progression: %v", err)
	}

	type result struct {
		intent orgprovisioning.Intent
		err    error
	}
	revived := make(chan result, 1)
	go func() {
		got, err := store.EnsureLiveProvisioningIntent(ctx, uid, time.Now().UTC().Add(time.Hour))
		revived <- result{got, err}
	}()

	select {
	case r := <-revived:
		_ = tx.Rollback()
		t.Fatalf("revival completed while the intent was locked (intent=%q err=%v); it must block", r.intent.ID, r.err)
	case <-time.After(300 * time.Millisecond):
	}

	if err := tx.Commit(); err != nil {
		t.Fatalf("commit progression: %v", err)
	}

	var r result
	select {
	case r = <-revived:
	case <-time.After(10 * time.Second):
		t.Fatal("revival did not complete after the lock was released")
	}
	if r.err != nil {
		t.Fatalf("revival after progression: %v", r.err)
	}

	final, _, err := store.FindProvisioningIntent(ctx, intent.ID)
	if err != nil {
		t.Fatalf("re-read intent: %v", err)
	}
	if final.State != billingcontract.ProvisioningActive {
		t.Fatalf("the progressed intent was clobbered: state = %q, want ACTIVE", final.State)
	}
	if final.OrganizationID != orgID {
		t.Errorf("progressed intent lost its org: %d, want %d", final.OrganizationID, orgID)
	}

	if r.intent.ID != intent.ID {
		t.Errorf("a rival intent %q was created; want the existing org-bearing intent %q", r.intent.ID, intent.ID)
	}
	var intents int
	if err := store.db.QueryRowContext(ctx,
		`SELECT count(*) FROM org_provisioning_intents WHERE owner_user_id = $1`, uid).Scan(&intents); err != nil {
		t.Fatalf("count intents: %v", err)
	}
	if intents != 1 {
		t.Errorf("user has %d intents, want exactly 1", intents)
	}
	if r.intent.OrganizationID != orgID || r.intent.BillingSubjectID != "org_0000000000007a01" {
		t.Errorf("returned intent = org %d subject %q, want the activated org/subject",
			r.intent.OrganizationID, r.intent.BillingSubjectID)
	}
}

func TestConcurrentRevivalsBumpStateVersionOnce(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()
	uid := seedUser(t, store, "uuid-revonce-1", "revonce@example.com")
	orgID := seedOrgWithPublicID(t, store, "org_0000000000007b01", "Revive Once")

	intent, err := store.EnsureLiveProvisioningIntent(ctx, uid, time.Now().UTC().Add(time.Hour))
	if err != nil {
		t.Fatalf("ensure intent: %v", err)
	}
	current := intent
	for _, step := range []orgprovisioning.Transition{
		{State: billingcontract.ProvisioningCore, BillingSubjectID: "org_0000000000007b01", OrganizationID: orgID},
		{State: billingcontract.ProvisioningFailed, Reason: billingcontract.ReasonCoreInsert},
	} {
		step.ExpectedVersion = current.StateVersion
		next := orgprovisioning.Merge(current, step, time.Now().UTC(), time.Time{})
		updated, ok, err := store.TransitionProvisioningIntent(ctx, current.ID, next, current.StateVersion)
		if err != nil || !ok {
			t.Fatalf("transition to %s = (%v, %v)", step.State, ok, err)
		}
		current = updated
	}
	baseline := current.StateVersion

	winnerDeadline := time.Now().UTC().Add(3 * time.Hour).Truncate(time.Microsecond)
	loserDeadline := time.Now().UTC().Add(9 * time.Hour).Truncate(time.Microsecond)

	tx, err := store.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatalf("begin winning revival tx: %v", err)
	}
	defer func() { _ = tx.Rollback() }()
	var winnerPID int
	if err := tx.QueryRowContext(ctx, `SELECT pg_backend_pid()`).Scan(&winnerPID); err != nil {
		_ = tx.Rollback()
		t.Fatalf("read winner backend pid: %v", err)
	}
	res, err := tx.ExecContext(ctx, `
UPDATE org_provisioning_intents
SET state = 'REQUESTED',
    failure_reason = NULL,
    deadline_at = $2,
    state_version = state_version + 1,
    updated_at = now()
WHERE id = $1::uuid`, intent.ID, winnerDeadline)
	if err != nil {
		_ = tx.Rollback()
		t.Fatalf("hold winning revival: %v", err)
	}
	if affected, err := res.RowsAffected(); err != nil || affected != 1 {
		_ = tx.Rollback()
		t.Fatalf("winning revival affected (%d, %v) rows, want exactly 1 — the setup did not lock the intended row", affected, err)
	}

	loserCtx, cancelLoser := context.WithCancel(ctx)
	defer cancelLoser()

	type result struct {
		intent orgprovisioning.Intent
		err    error
	}
	loser := make(chan result, 1)
	go func() {
		got, err := store.EnsureLiveProvisioningIntent(loserCtx, uid, loserDeadline)
		loser <- result{got, err}
	}()

	waitUntilBlockedBy(t, store, winnerPID)

	select {
	case r := <-loser:
		_ = tx.Rollback()
		t.Fatalf("the second reviver completed while the row was locked (intent=%q err=%v); it must block", r.intent.ID, r.err)
	default:
	}

	if err := tx.Commit(); err != nil {
		t.Fatalf("commit winning revival: %v", err)
	}

	var r result
	select {
	case r = <-loser:
	case <-time.After(10 * time.Second):
		t.Fatal("the second reviver did not complete after the lock was released")
	}
	if r.err != nil {
		t.Fatalf("second reviver: %v", r.err)
	}

	final, found, err := store.FindProvisioningIntent(ctx, intent.ID)
	if err != nil || !found {
		t.Fatalf("re-read intent = (%v, %v)", found, err)
	}

	if final.StateVersion != baseline+1 {
		t.Errorf("state_version = %d, want %d (exactly ONE of the two revivals may bump it; %d means the loser re-applied the write)",
			final.StateVersion, baseline+1, baseline+2)
	}
	if skew := absDuration(final.DeadlineAt.UTC().Sub(winnerDeadline)); skew > time.Millisecond {
		t.Errorf("deadline_at = %s, want the winner's %s (the loser's was %s; last-writer-wins means the CAS did not hold)",
			final.DeadlineAt.UTC(), winnerDeadline, loserDeadline)
	}
	if final.State != billingcontract.ProvisioningRequested {
		t.Errorf("state = %q, want REQUESTED", final.State)
	}
	if final.OrganizationID != orgID {
		t.Errorf("intent lost its org: %d, want %d", final.OrganizationID, orgID)
	}

	if r.intent.ID != intent.ID {
		t.Errorf("the loser returned intent %q, want the existing org-bearing intent %q", r.intent.ID, intent.ID)
	}
	if r.intent.StateVersion != final.StateVersion {
		t.Errorf("the loser observed state_version %d, want the durable %d", r.intent.StateVersion, final.StateVersion)
	}
	if r.intent.State != final.State {
		t.Errorf("the loser observed state %q, want the durable %q", r.intent.State, final.State)
	}
	if r.intent.OrganizationID != final.OrganizationID {
		t.Errorf("the loser observed org %d, want the durable %d", r.intent.OrganizationID, final.OrganizationID)
	}
	if skew := absDuration(r.intent.DeadlineAt.UTC().Sub(final.DeadlineAt.UTC())); skew > time.Millisecond {
		t.Errorf("the loser observed deadline_at %s, want the durable %s", r.intent.DeadlineAt.UTC(), final.DeadlineAt.UTC())
	}
	var intents int
	if err := store.db.QueryRowContext(ctx,
		`SELECT count(*) FROM org_provisioning_intents WHERE owner_user_id = $1`, uid).Scan(&intents); err != nil {
		t.Fatalf("count intents: %v", err)
	}
	if intents != 1 {
		t.Errorf("user has %d intents, want exactly 1", intents)
	}
}

func absDuration(d time.Duration) time.Duration {
	if d < 0 {
		return -d
	}
	return d
}

func waitUntilBlockedBy(t *testing.T, store *Store, blockerPID int) {
	t.Helper()
	ctx := context.Background()
	deadline := time.Now().Add(10 * time.Second)
	for {
		var blocked int
		if err := store.db.QueryRowContext(ctx, `
SELECT count(*)
FROM pg_stat_activity
WHERE pid <> pg_backend_pid()
  AND $1 = ANY(pg_blocking_pids(pid))`, blockerPID).Scan(&blocked); err != nil {
			t.Fatalf("probe pg_blocking_pids: %v", err)
		}
		if blocked > 0 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("no backend ever blocked on the held row lock; the racing statement was never reached, so this test would prove nothing")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestActiveIntentBindsInsteadOfParkingAKey(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()
	uid := seedUser(t, store, "uuid-activebind-1", "activebind@example.com")
	orgID := seedOrgWithPublicID(t, store, "org_000000000000ba01", "Active Bind")

	intent, err := store.EnsureLiveProvisioningIntent(ctx, uid, time.Now().UTC().Add(time.Hour))
	if err != nil {
		t.Fatalf("ensure intent: %v", err)
	}
	activated := activateIntent(t, store, intent, orgID, "org_000000000000ba01")

	again, err := store.EnsureLiveProvisioningIntent(ctx, uid, time.Now().UTC().Add(time.Hour))
	if err != nil {
		t.Fatalf("ensure after activation: %v", err)
	}
	if again.ID != activated.ID {
		t.Fatalf("returned intent %q, want the activated intent %q (no rival)", again.ID, activated.ID)
	}
	if again.State != billingcontract.ProvisioningActive {
		t.Errorf("returned state = %q, want ACTIVE (the caller binds to its org)", again.State)
	}
	if again.OrganizationID != orgID || again.BillingSubjectID != "org_000000000000ba01" {
		t.Errorf("returned intent = org %d subject %q, want the activated pair",
			again.OrganizationID, again.BillingSubjectID)
	}
	var intents int
	if err := store.db.QueryRowContext(ctx,
		`SELECT count(*) FROM org_provisioning_intents WHERE owner_user_id = $1`, uid).Scan(&intents); err != nil {
		t.Fatalf("count intents: %v", err)
	}
	if intents != 1 {
		t.Errorf("user has %d intents, want exactly 1", intents)
	}
}

func TestActivationRequiresOwnerMembershipAndGrant(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()

	toBoth := func(t *testing.T, uid, orgID int64, subject string) orgprovisioning.Intent {
		t.Helper()
		intent, err := store.EnsureLiveProvisioningIntent(ctx, uid, time.Now().UTC().Add(time.Hour))
		if err != nil {
			t.Fatalf("ensure intent: %v", err)
		}
		current := intent
		for _, step := range []orgprovisioning.Transition{
			{State: billingcontract.ProvisioningCore, BillingSubjectID: subject},
			{State: billingcontract.ProvisioningBoth, OrganizationID: orgID},
		} {
			step.ExpectedVersion = current.StateVersion
			next := orgprovisioning.Merge(current, step, time.Now().UTC(), time.Time{})
			updated, ok, err := store.TransitionProvisioningIntent(ctx, current.ID, next, current.StateVersion)
			if err != nil || !ok {
				t.Fatalf("transition to %s = (%v, %v)", step.State, ok, err)
			}
			current = updated
		}
		return current
	}
	activate := func(intent orgprovisioning.Intent) error {
		step := orgprovisioning.Transition{ExpectedVersion: intent.StateVersion, State: billingcontract.ProvisioningActive}
		next := orgprovisioning.Merge(intent, step, time.Now().UTC(), time.Time{})
		_, _, err := store.TransitionProvisioningIntent(ctx, intent.ID, next, intent.StateVersion)
		return err
	}

	t.Run("no membership and no grant", func(t *testing.T) {
		uid := seedUser(t, store, "uuid-readback-1", "readback1@example.com")
		orgID := seedOrgWithPublicID(t, store, "org_0000000000008a01", "No View")
		if err := activate(toBoth(t, uid, orgID, "org_0000000000008a01")); !errors.Is(err, orgprovisioning.ErrReadBackIncomplete) {
			t.Fatalf("err = %v, want ErrReadBackIncomplete", err)
		}
	})

	t.Run("membership without the owner grant", func(t *testing.T) {
		uid := seedUser(t, store, "uuid-readback-2", "readback2@example.com")
		orgID := seedOrgWithPublicID(t, store, "org_0000000000008b01", "Membership Only")
		if _, err := store.db.ExecContext(ctx, `
INSERT INTO memberships (organization_id, user_id, role_name, status, created_at, updated_at)
VALUES ($1, $2, 'owner', 'active', now(), now())`, orgID, uid); err != nil {
			t.Fatalf("seed membership: %v", err)
		}
		if err := activate(toBoth(t, uid, orgID, "org_0000000000008b01")); !errors.Is(err, orgprovisioning.ErrReadBackIncomplete) {
			t.Fatalf("err = %v, want ErrReadBackIncomplete", err)
		}
	})

	t.Run("archived org", func(t *testing.T) {
		uid := seedUser(t, store, "uuid-readback-3", "readback3@example.com")
		orgID := seedOrgWithPublicID(t, store, "org_0000000000008c01", "Archived")
		seedOwnerView(t, store, orgID, uid)
		intent := toBoth(t, uid, orgID, "org_0000000000008c01")
		if _, err := store.db.ExecContext(ctx,
			`UPDATE organizations SET archived_at = now() WHERE id = $1`, orgID); err != nil {
			t.Fatalf("archive org: %v", err)
		}
		if err := activate(intent); !errors.Is(err, orgprovisioning.ErrReadBackIncomplete) {
			t.Fatalf("err = %v, want ErrReadBackIncomplete", err)
		}
	})

	t.Run("complete view activates", func(t *testing.T) {
		uid := seedUser(t, store, "uuid-readback-4", "readback4@example.com")
		orgID := seedOrgWithPublicID(t, store, "org_0000000000008d01", "Complete")
		seedOwnerView(t, store, orgID, uid)
		if err := activate(toBoth(t, uid, orgID, "org_0000000000008d01")); err != nil {
			t.Fatalf("a complete auth view must activate: %v", err)
		}
	})
}

func boundMintKey(userID, orgID int64, subject, raw string) apikey.Key {
	return apikey.Key{
		UserID: userID, OrganizationID: orgID, Name: "bound-mint",
		Prefix: "sk_test", Suffix: "tail", Hash: apikey.Hash(raw), Source: "manual",
		ExpiresAt:        time.Now().UTC().Add(time.Hour),
		BillingSubjectID: subject,
	}
}

func countUserAPIKeys(t *testing.T, store *Store, userID int64) int {
	t.Helper()
	var keys int
	if err := store.db.QueryRowContext(context.Background(),
		`SELECT count(*) FROM api_keys WHERE user_id = $1`, userID).Scan(&keys); err != nil {
		t.Fatalf("count api keys: %v", err)
	}
	return keys
}

func TestBoundMintVerifiesOwnerViewInItsInsertTransaction(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()

	newActivated := func(t *testing.T, tag, subject string) (int64, int64) {
		t.Helper()
		uid := seedUser(t, store, "uuid-ownerview-"+tag, "ownerview"+tag+"@example.com")
		orgID := seedOrgWithPublicID(t, store, subject, "Owner View "+tag)
		intent, err := store.EnsureLiveProvisioningIntent(ctx, uid, time.Now().UTC().Add(time.Hour))
		if err != nil {
			t.Fatalf("ensure intent: %v", err)
		}
		activateIntent(t, store, intent, orgID, subject)
		return uid, orgID
	}
	refused := func(t *testing.T, uid, orgID int64, subject, raw string, want error) {
		t.Helper()
		before := countUserAPIKeys(t, store, uid)
		_, err := store.CreateAPIKeyVerifyingOwnerView(ctx, boundMintKey(uid, orgID, subject, raw))
		if !errors.Is(err, want) {
			t.Fatalf("err = %v, want %v", err, want)
		}
		if after := countUserAPIKeys(t, store, uid); after != before {
			t.Errorf("a refused mint wrote %d key row(s)", after-before)
		}
	}

	t.Run("complete view mints a bound key", func(t *testing.T) {
		uid, orgID := newActivated(t, "ok", "org_000000000000ca01")
		created, err := store.CreateAPIKeyVerifyingOwnerView(ctx,
			boundMintKey(uid, orgID, "org_000000000000ca01", "sk_test_ownerview_ok"))
		if err != nil {
			t.Fatalf("a complete owner view must mint: %v", err)
		}
		if created.OrganizationID != orgID || created.BillingSubjectID != "org_000000000000ca01" {
			t.Errorf("minted key = org %d subject %q, want the activated pair",
				created.OrganizationID, created.BillingSubjectID)
		}
		if created.ProvisioningIntentID != "" {
			t.Errorf("bound key carries intent %q; the shape is forbidden", created.ProvisioningIntentID)
		}
	})

	t.Run("removed membership", func(t *testing.T) {
		uid, orgID := newActivated(t, "nomember", "org_000000000000cb01")
		if _, err := store.db.ExecContext(ctx,
			`UPDATE memberships SET deleted_at = now() WHERE organization_id = $1 AND user_id = $2`,
			orgID, uid); err != nil {
			t.Fatalf("remove membership: %v", err)
		}
		refused(t, uid, orgID, "org_000000000000cb01", "sk_test_ownerview_nomember",
			orgprovisioning.ErrReadBackIncomplete)
	})

	t.Run("downgraded membership", func(t *testing.T) {
		uid, orgID := newActivated(t, "downgrade", "org_000000000000cc01")
		if _, err := store.db.ExecContext(ctx,
			`UPDATE memberships SET role_name = 'member' WHERE organization_id = $1 AND user_id = $2`,
			orgID, uid); err != nil {
			t.Fatalf("downgrade membership: %v", err)
		}
		refused(t, uid, orgID, "org_000000000000cc01", "sk_test_ownerview_downgrade",
			orgprovisioning.ErrReadBackIncomplete)
	})

	t.Run("archived org", func(t *testing.T) {
		uid, orgID := newActivated(t, "archived", "org_000000000000cd01")
		if _, err := store.db.ExecContext(ctx,
			`UPDATE organizations SET archived_at = now() WHERE id = $1`, orgID); err != nil {
			t.Fatalf("archive org: %v", err)
		}
		refused(t, uid, orgID, "org_000000000000cd01", "sk_test_ownerview_archived",
			orgprovisioning.ErrReadBackIncomplete)
	})

	t.Run("revoked owner grant", func(t *testing.T) {
		uid, orgID := newActivated(t, "nogrant", "org_000000000000ce01")
		if _, err := store.db.ExecContext(ctx,
			`DELETE FROM rbac_assignments WHERE scope_kind = 'org' AND scope_id = $1 AND principal_id = $2`,
			orgID, strconv.FormatInt(uid, 10)); err != nil {
			t.Fatalf("revoke grant: %v", err)
		}
		refused(t, uid, orgID, "org_000000000000ce01", "sk_test_ownerview_nogrant",
			orgprovisioning.ErrReadBackIncomplete)
	})

	t.Run("diverged public id", func(t *testing.T) {
		uid, orgID := newActivated(t, "diverged", "org_000000000000cf01")
		refused(t, uid, orgID, "org_00000000000fffff", "sk_test_ownerview_diverged",
			orgprovisioning.ErrSubjectMismatch)
	})
}

func waitForBlockedAPIKeyInsert(t *testing.T, store *Store) {
	t.Helper()
	ctx := context.Background()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		var waiting int
		if err := store.db.QueryRowContext(ctx, `
SELECT count(*) FROM pg_locks
WHERE NOT granted AND locktype = 'relation' AND relation = 'api_keys'::regclass`).Scan(&waiting); err != nil {
			t.Fatalf("poll pg_locks: %v", err)
		}
		if waiting > 0 {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("the mint never reached its INSERT; it should be blocked on the api_keys table lock")
}

func waitForBlockedStatement(t *testing.T, store *Store, fragment string) {
	t.Helper()
	ctx := context.Background()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		var blocked int
		if err := store.db.QueryRowContext(ctx, `
SELECT count(*) FROM pg_stat_activity
WHERE datname = current_database()
  AND backend_type = 'client backend'
  AND pid <> pg_backend_pid()
  AND state = 'active'
  AND wait_event_type = 'Lock'
  AND query LIKE '%' || $1 || '%'`, fragment).Scan(&blocked); err != nil {
			t.Fatalf("poll pg_stat_activity: %v", err)
		}
		if blocked > 0 {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("no backend is blocked on a lock while running a statement containing %q", fragment)
}

func TestOwnerViewCannotBeInvalidatedBetweenReadBackAndInsert(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()

	newActivated := func(t *testing.T, tag, subject string) (int64, int64) {
		t.Helper()
		uid := seedUser(t, store, "uuid-window-"+tag, "window"+tag+"@example.com")
		orgID := seedOrgWithPublicID(t, store, subject, "Window "+tag)
		intent, err := store.EnsureLiveProvisioningIntent(ctx, uid, time.Now().UTC().Add(time.Hour))
		if err != nil {
			t.Fatalf("ensure intent: %v", err)
		}
		activateIntent(t, store, intent, orgID, subject)
		return uid, orgID
	}

	invalidators := []struct {
		name       string
		subject    string
		waitingOn  string
		invalidate func(orgID, userID int64) error
		restore    func() error
	}{
		{"owner grant revoked", "org_000000000000d101", "DELETE FROM rbac_assignments", func(orgID, userID int64) error {
			_, err := store.db.ExecContext(ctx,
				`DELETE FROM rbac_assignments WHERE scope_kind = 'org' AND scope_id = $1 AND principal_id = $2`,
				orgID, strconv.FormatInt(userID, 10))
			return err
		}, nil},
		{"membership removed", "org_000000000000d201", "UPDATE memberships", func(orgID, userID int64) error {
			_, err := store.db.ExecContext(ctx,
				`UPDATE memberships SET deleted_at = now() WHERE organization_id = $1 AND user_id = $2`,
				orgID, userID)
			return err
		}, nil},
		{"org/owner role definition renamed", "org_000000000000d301", "UPDATE rbac_role_definitions",
			func(int64, int64) error {
				_, err := store.db.ExecContext(ctx,
					`UPDATE rbac_role_definitions SET name = 'owner_renamed', updated_at = now()
					 WHERE scope_kind = 'org' AND name = 'owner'`)
				return err
			},
			func() error {
				_, err := store.db.ExecContext(ctx,
					`UPDATE rbac_role_definitions SET name = 'owner', updated_at = now()
					 WHERE scope_kind = 'org' AND name = 'owner_renamed'`)
				return err
			}},
	}
	for i, invalidator := range invalidators {
		invalidator := invalidator
		t.Run("an invalidation after the read-back waits for the commit: "+invalidator.name, func(t *testing.T) {
			subject := invalidator.subject
			uid, orgID := newActivated(t, strconv.Itoa(i), subject)

			hold, err := store.db.BeginTx(ctx, nil)
			if err != nil {
				t.Fatalf("begin table-lock tx: %v", err)
			}
			t.Cleanup(func() { _ = hold.Rollback() })
			if _, err := hold.ExecContext(ctx, `LOCK TABLE api_keys IN EXCLUSIVE MODE`); err != nil {
				t.Fatalf("lock api_keys: %v", err)
			}
			if invalidator.restore != nil {
				t.Cleanup(func() {
					if err := invalidator.restore(); err != nil {
						t.Errorf("restore %s: %v", invalidator.name, err)
					}
				})
			}

			type mint struct {
				key apikey.Key
				err error
			}
			minted := make(chan mint, 1)
			go func() {
				key, err := store.CreateAPIKeyVerifyingOwnerView(ctx,
					boundMintKey(uid, orgID, subject, "sk_test_window_"+strconv.Itoa(i)))
				minted <- mint{key, err}
			}()
			waitForBlockedAPIKeyInsert(t, store)

			invalidated := make(chan error, 1)
			go func() { invalidated <- invalidator.invalidate(orgID, uid) }()
			waitForBlockedStatement(t, store, invalidator.waitingOn)
			select {
			case err := <-invalidated:
				_ = hold.Rollback()
				t.Fatalf("%s completed while the mint held its read-back locks (err=%v); it must wait for the commit",
					invalidator.name, err)
			default:
			}

			if err := hold.Rollback(); err != nil {
				t.Fatalf("release table lock: %v", err)
			}
			var got mint
			select {
			case got = <-minted:
			case <-time.After(10 * time.Second):
				t.Fatal("the mint did not complete after the table lock was released")
			}
			if got.err != nil {
				t.Fatalf("mint after the lock was released: %v", got.err)
			}
			if got.key.OrganizationID != orgID || got.key.BillingSubjectID != subject {
				t.Errorf("minted key = org %d subject %q, want the verified pair",
					got.key.OrganizationID, got.key.BillingSubjectID)
			}
			select {
			case err := <-invalidated:
				if err != nil {
					t.Fatalf("invalidation after the mint committed: %v", err)
				}
			case <-time.After(10 * time.Second):
				t.Fatal("the invalidation never completed after the mint committed")
			}
		})
	}

	t.Run("an invalidation that commits first refuses the mint", func(t *testing.T) {
		subject := "org_000000000000d901"
		uid, orgID := newActivated(t, "first", subject)

		hold, err := store.db.BeginTx(ctx, nil)
		if err != nil {
			t.Fatalf("begin archive tx: %v", err)
		}
		t.Cleanup(func() { _ = hold.Rollback() })
		if _, err := hold.ExecContext(ctx,
			`UPDATE organizations SET archived_at = now() WHERE id = $1`, orgID); err != nil {
			t.Fatalf("hold archive: %v", err)
		}

		refusal := make(chan error, 1)
		go func() {
			_, err := store.CreateAPIKeyVerifyingOwnerView(ctx,
				boundMintKey(uid, orgID, subject, "sk_test_window_archived"))
			refusal <- err
		}()
		waitForBlockedStatement(t, store, "FROM organizations")
		select {
		case err := <-refusal:
			_ = hold.Rollback()
			t.Fatalf("the mint completed while the archive was uncommitted (err=%v); its read-back must block on it", err)
		default:
		}
		if err := hold.Commit(); err != nil {
			t.Fatalf("commit archive: %v", err)
		}
		select {
		case err := <-refusal:
			if !errors.Is(err, orgprovisioning.ErrReadBackIncomplete) {
				t.Fatalf("err = %v, want ErrReadBackIncomplete", err)
			}
		case <-time.After(10 * time.Second):
			t.Fatal("the mint did not complete after the archive committed")
		}
		if keys := countUserAPIKeys(t, store, uid); keys != 0 {
			t.Errorf("the refused mint left %d key row(s) bound to an archived org", keys)
		}
	})
}

func TestRivalIntentIsRefusedByTheDatabaseAnchor(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()
	uid := seedUser(t, store, "uuid-anchor-race-1", "anchorrace@example.com")

	tx, err := store.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatalf("begin rival tx: %v", err)
	}
	t.Cleanup(func() { _ = tx.Rollback() })
	var rivalID string
	if err := tx.QueryRowContext(ctx, `
INSERT INTO org_provisioning_intents (owner_user_id, state, deadline_at)
VALUES ($1, 'REQUESTED', now() + interval '1 hour') RETURNING id::text`, uid).Scan(&rivalID); err != nil {
		t.Fatalf("insert rival: %v", err)
	}

	type result struct {
		intent orgprovisioning.Intent
		err    error
	}
	ensured := make(chan result, 1)
	go func() {
		got, err := store.EnsureLiveProvisioningIntent(ctx, uid, time.Now().UTC().Add(time.Hour))
		ensured <- result{got, err}
	}()

	waitForBlockedStatement(t, store, "INSERT INTO org_provisioning_intents")
	select {
	case r := <-ensured:
		_ = tx.Rollback()
		t.Fatalf("ensure completed while the rival insert was uncommitted (intent=%q err=%v); the anchor must serialize it",
			r.intent.ID, r.err)
	default:
	}

	if err := tx.Commit(); err != nil {
		t.Fatalf("commit rival: %v", err)
	}

	var r result
	select {
	case r = <-ensured:
	case <-time.After(10 * time.Second):
		t.Fatal("ensure did not complete after the rival committed")
	}
	if r.err != nil {
		t.Fatalf("ensure after rival: %v", r.err)
	}
	if r.intent.ID != rivalID {
		t.Errorf("ensure returned %q, want the committed winner %q", r.intent.ID, rivalID)
	}
	var intents int
	if err := store.db.QueryRowContext(ctx,
		`SELECT count(*) FROM org_provisioning_intents WHERE owner_user_id = $1`, uid).Scan(&intents); err != nil {
		t.Fatalf("count intents: %v", err)
	}
	if intents != 1 {
		t.Errorf("user has %d intents, want exactly 1", intents)
	}
}

func TestOrgLessLiveRivalCannotCoexistWithAnOrgBearingIntent(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()
	uid := seedUser(t, store, "uuid-coexist-1", "coexist@example.com")
	orgID := seedOrgWithPublicID(t, store, "org_000000000000da01", "Coexist")

	intent, err := store.EnsureLiveProvisioningIntent(ctx, uid, time.Now().UTC().Add(time.Hour))
	if err != nil {
		t.Fatalf("ensure intent: %v", err)
	}
	activated := activateIntent(t, store, intent, orgID, "org_000000000000da01")
	if activated.State != billingcontract.ProvisioningActive {
		t.Fatalf("intent state = %q, want ACTIVE", activated.State)
	}

	if _, err := store.db.ExecContext(ctx, `
INSERT INTO org_provisioning_intents (owner_user_id, state, deadline_at)
VALUES ($1, 'REQUESTED', now() + interval '1 hour')`, uid); err == nil {
		t.Error("an org-less LIVE rival must not coexist with an ACTIVE org-bearing intent")
	}

	other := seedUser(t, store, "uuid-coexist-2", "coexist2@example.com")
	if _, err := store.db.ExecContext(ctx, `
INSERT INTO org_provisioning_intents (owner_user_id, state, deadline_at, failure_reason)
VALUES ($1, 'FAILED', now() - interval '1 minute', 'core_insert')`, other); err != nil {
		t.Fatalf("a terminal org-less intent must remain insertable: %v", err)
	}
	if _, err := store.db.ExecContext(ctx, `
INSERT INTO org_provisioning_intents (owner_user_id, state, deadline_at)
VALUES ($1, 'REQUESTED', now() + interval '1 hour')`, other); err != nil {
		t.Fatalf("a fresh intent after an org-less failure must be permitted: %v", err)
	}
}

func TestAnchorConflictsAllConvergeIdentically(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()

	t.Run("an ACTIVE org-bearing winner is converged on, not conflicted with", func(t *testing.T) {
		uid := seedUser(t, store, "uuid-conv-active-1", "convactive@example.com")
		orgID := seedOrgWithPublicID(t, store, "org_000000000000ea01", "Converge Active")

		tx, err := store.db.BeginTx(ctx, nil)
		if err != nil {
			t.Fatalf("begin winner tx: %v", err)
		}
		t.Cleanup(func() { _ = tx.Rollback() })
		var winnerID string
		if err := tx.QueryRowContext(ctx, `
INSERT INTO org_provisioning_intents
  (owner_user_id, state, organization_id, billing_subject_id, deadline_at, activated_at)
VALUES ($1, 'ACTIVE', $2, $3, now() + interval '1 hour', now())
RETURNING id::text`, uid, orgID, "org_000000000000ea01").Scan(&winnerID); err != nil {
			_ = tx.Rollback()
			t.Fatalf("insert ACTIVE winner: %v", err)
		}

		type result struct {
			intent orgprovisioning.Intent
			err    error
		}
		ensured := make(chan result, 1)
		go func() {
			got, err := store.EnsureLiveProvisioningIntent(ctx, uid, time.Now().UTC().Add(time.Hour))
			ensured <- result{got, err}
		}()

		waitForBlockedStatement(t, store, "INSERT INTO org_provisioning_intents")
		select {
		case r := <-ensured:
			_ = tx.Rollback()
			t.Fatalf("ensure completed while the ACTIVE winner was uncommitted (intent=%q err=%v)", r.intent.ID, r.err)
		default:
		}
		if err := tx.Commit(); err != nil {
			t.Fatalf("commit winner: %v", err)
		}

		var r result
		select {
		case r = <-ensured:
		case <-time.After(10 * time.Second):
			t.Fatal("ensure did not complete after the winner committed")
		}
		if r.err != nil {
			t.Fatalf("ensure after the ACTIVE winner committed: %v", r.err)
		}
		if r.intent.ID != winnerID {
			t.Fatalf("ensure returned %q, want the ACTIVE winner %q", r.intent.ID, winnerID)
		}
		if r.intent.State != billingcontract.ProvisioningActive ||
			r.intent.OrganizationID != orgID || r.intent.BillingSubjectID != "org_000000000000ea01" {
			t.Errorf("converged intent = %q org %d subject %q, want the activated triple",
				r.intent.State, r.intent.OrganizationID, r.intent.BillingSubjectID)
		}
		var intents int
		if err := store.db.QueryRowContext(ctx,
			`SELECT count(*) FROM org_provisioning_intents WHERE owner_user_id = $1`, uid).Scan(&intents); err != nil {
			t.Fatalf("count intents: %v", err)
		}
		if intents != 1 {
			t.Errorf("user has %d intents, want exactly 1", intents)
		}
		if keys := countUserAPIKeys(t, store, uid); keys != 0 {
			t.Errorf("%d key(s) were minted against the losing insert", keys)
		}
		if err := insertUnboundKeyReferencing(store, uid, winnerID, "sk_test_conv_dead"); err == nil {
			t.Error("a pending key attached to the ACTIVE winner must be refused")
		}
	})

	t.Run("a transition refused by the anchor reports a conflict, not a 500", func(t *testing.T) {
		uid := seedUser(t, store, "uuid-conv-retry-1", "convretry@example.com")
		var terminalID string
		if err := store.db.QueryRowContext(ctx, `
INSERT INTO org_provisioning_intents (owner_user_id, state, failure_reason, deadline_at)
VALUES ($1, 'FAILED', 'core_insert', now() + interval '1 hour')
RETURNING id::text`, uid).Scan(&terminalID); err != nil {
			t.Fatalf("seed terminal intent: %v", err)
		}
		live, err := store.EnsureLiveProvisioningIntent(ctx, uid, time.Now().UTC().Add(time.Hour))
		if err != nil {
			t.Fatalf("ensure live intent: %v", err)
		}

		terminal, ok, err := store.FindProvisioningIntent(ctx, terminalID)
		if err != nil || !ok {
			t.Fatalf("find terminal intent = (%v, %v)", ok, err)
		}
		step := orgprovisioning.Transition{
			ExpectedVersion: terminal.StateVersion,
			State:           billingcontract.ProvisioningRequested,
		}
		next := orgprovisioning.Merge(terminal, step, time.Now().UTC(), time.Now().UTC().Add(time.Hour))
		_, _, err = store.TransitionProvisioningIntent(ctx, terminalID, next, terminal.StateVersion)
		if !errors.Is(err, orgprovisioning.ErrVersionConflict) {
			t.Fatalf("retry of a terminal intent behind a live one: err = %v, want ErrVersionConflict", err)
		}
		if !strings.Contains(err.Error(), live.ID) {
			t.Errorf("conflict %q does not name the anchored intent %q", err, live.ID)
		}
		reread, _, rerr := store.FindProvisioningIntent(ctx, terminalID)
		if rerr != nil {
			t.Fatalf("re-read terminal intent: %v", rerr)
		}
		if reread.State != billingcontract.ProvisioningFailed || reread.StateVersion != terminal.StateVersion {
			t.Errorf("terminal intent moved to %q v%d despite the refusal", reread.State, reread.StateVersion)
		}
	})
}

func TestBindingPairAndShapeAreEnforced(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()
	uid := seedUser(t, store, "uuid-pair-1", "pair@example.com")
	orgID := seedOrgWithPublicID(t, store, "org_0000000000000f01", "Pair Co")

	for _, tc := range []struct {
		name    string
		org     any
		subject any
	}{
		{"subject without an org", nil, "org_0000000000000f01"},
		{"org without a subject", orgID, nil},
		{"whitespace subject", orgID, "   "},
		{"malformed subject", orgID, "not-an-org-id"},
		{"uppercase subject", orgID, "org_0000000000000F01"},
		{"short subject", orgID, "org_0000000000000f0"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := store.db.ExecContext(ctx, `
INSERT INTO api_keys (user_id, organization_id, billing_subject_id, name, prefix, suffix, hash, source, expires_at)
VALUES ($1, $2, $3, 'pair', 'sk_test', 'tail', $4, 'manual', now() + interval '1 hour')`,
				uid, tc.org, tc.subject, hashAPIKey("sk_test_pair_"+tc.name))
			if err == nil {
				t.Errorf("%s must be refused by the binding-pair constraint", tc.name)
			}
		})
	}

	if _, err := store.db.ExecContext(ctx, `
INSERT INTO api_keys (user_id, organization_id, billing_subject_id, name, prefix, suffix, hash, source, expires_at)
VALUES ($1, $2, $3, 'pair-ok', 'sk_test', 'tail', $4, 'manual', now() + interval '1 hour')`,
		uid, orgID, "org_0000000000000f01", hashAPIKey("sk_test_pair_ok")); err != nil {
		t.Errorf("a well-formed binding pair must be accepted: %v", err)
	}
}

func TestProvisioningIntentLinkIsImmutable(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()
	uid := seedUser(t, store, "uuid-intentlink-1", "intentlink@example.com")

	first, err := store.EnsureLiveProvisioningIntent(ctx, uid, time.Now().UTC().Add(time.Hour))
	if err != nil {
		t.Fatalf("ensure intent: %v", err)
	}
	created, err := store.CreateAPIKey(ctx, apikey.Key{
		UserID: uid, Name: "linked", Prefix: "sk_test", Suffix: "tail",
		Hash: apikey.Hash("sk_test_intent_link"), Source: "manual",
		ExpiresAt:            time.Now().UTC().Add(time.Hour),
		ProvisioningIntentID: first.ID,
	})
	if err != nil {
		t.Fatalf("create key: %v", err)
	}
	otherUID := seedUser(t, store, "uuid-intentlink-2", "intentlink2@example.com")
	second, err := store.EnsureLiveProvisioningIntent(ctx, otherUID, time.Now().UTC().Add(time.Hour))
	if err != nil {
		t.Fatalf("ensure second intent: %v", err)
	}

	if _, err := store.db.ExecContext(ctx,
		`UPDATE api_keys SET provisioning_intent_id = $2::uuid WHERE id = $1::uuid`,
		created.ID, second.ID); err == nil {
		t.Error("re-pointing a key's provisioning intent must be refused")
	}
	if _, err := store.db.ExecContext(ctx,
		`UPDATE api_keys SET provisioning_intent_id = NULL WHERE id = $1::uuid`, created.ID); err == nil {
		t.Error("clearing a key's provisioning intent must be refused")
	}
}

func TestOnePersonalOrgPerUserIsDurable(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()
	uid := seedUser(t, store, "uuid-onepersonal-1", "onepersonal@example.com")
	orgA := seedOrgWithPublicID(t, store, "org_0000000000001a01", "Personal A")
	orgB := seedOrgWithPublicID(t, store, "org_0000000000001b01", "Personal B")

	intent, err := store.EnsureLiveProvisioningIntent(ctx, uid, time.Now().UTC().Add(time.Hour))
	if err != nil {
		t.Fatalf("ensure intent: %v", err)
	}
	current := intent
	for _, step := range []orgprovisioning.Transition{
		{State: billingcontract.ProvisioningCore, BillingSubjectID: "org_0000000000001a01", OrganizationID: orgA},
		{State: billingcontract.ProvisioningFailed, Reason: billingcontract.ReasonAuthPermanent},
	} {
		step.ExpectedVersion = current.StateVersion
		if err := orgprovisioning.Validate(current, step); err != nil {
			t.Fatalf("validate %s: %v", step.State, err)
		}
		next := orgprovisioning.Merge(current, step, time.Now().UTC(), time.Time{})
		updated, ok, err := store.TransitionProvisioningIntent(ctx, current.ID, next, current.StateVersion)
		if err != nil || !ok {
			t.Fatalf("transition to %s = (%v, %v)", step.State, ok, err)
		}
		current = updated
	}

	revived, err := store.EnsureLiveProvisioningIntent(ctx, uid, time.Now().UTC().Add(time.Hour))
	if err != nil {
		t.Fatalf("ensure after failure: %v", err)
	}
	if revived.ID != intent.ID {
		t.Fatalf("a new intent %q was created; want the org-bearing intent %q revived", revived.ID, intent.ID)
	}
	if revived.State != billingcontract.ProvisioningRequested {
		t.Errorf("revived state = %q, want REQUESTED", revived.State)
	}
	if revived.OrganizationID != orgA {
		t.Errorf("revival lost the org: %d, want %d (PP-6 reuses the same org row)", revived.OrganizationID, orgA)
	}
	if revived.FailureReason != billingcontract.ReasonNone {
		t.Errorf("revived intent still carries reason %q", revived.FailureReason)
	}
	if !revived.DeadlineAt.After(time.Now().UTC()) {
		t.Errorf("revived deadline %v is not in the future", revived.DeadlineAt)
	}

	var rivalID string
	if err := store.db.QueryRowContext(ctx, `
INSERT INTO org_provisioning_intents (owner_user_id, state, deadline_at, failure_reason)
VALUES ($1, 'FAILED', now() + interval '1 hour', 'core_insert') RETURNING id::text`, uid).Scan(&rivalID); err != nil {
		t.Fatalf("seed rival intent: %v", err)
	}
	if _, err := store.db.ExecContext(ctx,
		`UPDATE org_provisioning_intents SET organization_id = $2, billing_subject_id = $3 WHERE id = $1::uuid`,
		rivalID, orgB, "org_0000000000001b01"); err == nil {
		t.Error("a second org-bearing intent for one user must be refused (durable one-personal-org anchor)")
	}
}

func TestActivationVerifiesSubjectAgainstTheMirror(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()
	uid := seedUser(t, store, "uuid-divergence-1", "divergence@example.com")
	orgID := seedOrgWithPublicID(t, store, "org_0000000000002a01", "Real Org")

	intent, err := store.EnsureLiveProvisioningIntent(ctx, uid, time.Now().UTC().Add(time.Hour))
	if err != nil {
		t.Fatalf("ensure intent: %v", err)
	}
	current := intent
	for _, step := range []orgprovisioning.Transition{
		{State: billingcontract.ProvisioningCore, BillingSubjectID: "org_00000000000fffff"},
		{State: billingcontract.ProvisioningBoth, OrganizationID: orgID},
	} {
		step.ExpectedVersion = current.StateVersion
		if err := orgprovisioning.Validate(current, step); err != nil {
			t.Fatalf("validate %s: %v", step.State, err)
		}
		next := orgprovisioning.Merge(current, step, time.Now().UTC(), time.Time{})
		updated, ok, err := store.TransitionProvisioningIntent(ctx, current.ID, next, current.StateVersion)
		if err != nil || !ok {
			t.Fatalf("transition to %s = (%v, %v)", step.State, ok, err)
		}
		current = updated
	}

	step := orgprovisioning.Transition{ExpectedVersion: current.StateVersion, State: billingcontract.ProvisioningActive}
	next := orgprovisioning.Merge(current, step, time.Now().UTC(), time.Time{})
	if _, _, err := store.TransitionProvisioningIntent(ctx, current.ID, next, current.StateVersion); !errors.Is(err, orgprovisioning.ErrSubjectMismatch) {
		t.Fatalf("activation with a divergent subject: err = %v, want ErrSubjectMismatch", err)
	}
	reread, ok, err := store.FindProvisioningIntent(ctx, current.ID)
	if err != nil || !ok {
		t.Fatalf("re-read intent = (%v, %v)", ok, err)
	}
	if reread.State != billingcontract.ProvisioningBoth {
		t.Errorf("intent state = %q, want PROVISIONED_BOTH (the failed activation must roll back)", reread.State)
	}
}

func TestValidateAPIKeyResolvesPayerIndependentlyOfScope(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()
	uid := seedUser(t, store, "uuid-payer-1", "payer@example.com")
	orgID := seedOrgWithPublicID(t, store, "org_0000000000000c01", "Payer Co")
	if _, err := store.db.ExecContext(ctx,
		`INSERT INTO memberships (organization_id, user_id, role_name, status) VALUES ($1, $2, 'owner', 'active')`,
		orgID, uid); err != nil {
		t.Fatalf("seed membership: %v", err)
	}
	if err := store.SetActiveOrganization(ctx, uid, orgID); err != nil {
		t.Fatalf("set active org: %v", err)
	}

	const floatingRaw = "sk_test_floating_payer"
	seedBoundKey(t, store, uid, 0, "", floatingRaw)
	ident, ok, err := store.ValidateAPIKey(ctx, floatingRaw)
	if err != nil || !ok {
		t.Fatalf("floating key: ValidateAPIKey = (%v, %v)", ok, err)
	}
	if ident.OrganizationID != orgID {
		t.Fatalf("floating key organization_id = %d, want %d (the owner's active org)", ident.OrganizationID, orgID)
	}
	if ident.BillingSubjectID != "" {
		t.Fatalf("floating key billing subject = %q, want empty (unbound ⇒ free-models-only)", ident.BillingSubjectID)
	}

	const boundRaw = "sk_test_bound_payer"
	seedBoundKey(t, store, uid, orgID, "org_0000000000000c01", boundRaw)
	boundIdent, ok, err := store.ValidateAPIKey(ctx, boundRaw)
	if err != nil || !ok {
		t.Fatalf("bound key: ValidateAPIKey = (%v, %v)", ok, err)
	}
	if boundIdent.BillingSubjectID != "org_0000000000000c01" {
		t.Fatalf("bound key billing subject = %q", boundIdent.BillingSubjectID)
	}
}

func TestSessionBillingSubjectRequiresLiveMembership(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()

	t.Run("active member resolves the payer", func(t *testing.T) {
		uid := seedUser(t, store, "uuid-sess-ok", "sess-ok@example.com")
		orgID := seedOrgWithPublicID(t, store, "org_0000000000000d01", "Session Co")
		seedMembership(t, store, orgID, uid, "active")
		if err := store.SetActiveOrganization(ctx, uid, orgID); err != nil {
			t.Fatalf("set active org: %v", err)
		}
		subject, err := store.sessionBillingSubject(ctx, uid, orgID)
		if err != nil {
			t.Fatalf("sessionBillingSubject: %v", err)
		}
		if subject != "org_0000000000000d01" {
			t.Fatalf("subject = %q, want org_0000000000000d01", subject)
		}
	})

	t.Run("removed membership drops the payer", func(t *testing.T) {
		uid := seedUser(t, store, "uuid-sess-gone", "sess-gone@example.com")
		orgID := seedOrgWithPublicID(t, store, "org_0000000000000d02", "Ex Member Co")
		seedMembership(t, store, orgID, uid, "active")
		if err := store.SetActiveOrganization(ctx, uid, orgID); err != nil {
			t.Fatalf("set active org: %v", err)
		}
		if _, err := store.db.ExecContext(ctx,
			`UPDATE memberships SET deleted_at = now() WHERE organization_id = $1 AND user_id = $2`,
			orgID, uid); err != nil {
			t.Fatalf("soft-delete membership: %v", err)
		}
		subject, err := store.sessionBillingSubject(ctx, uid, orgID)
		if err != nil {
			t.Fatalf("sessionBillingSubject: %v", err)
		}
		if subject != "" {
			t.Fatalf("subject = %q, want empty: a former member must not keep charging the org", subject)
		}
	})

	t.Run("inactive membership drops the payer", func(t *testing.T) {
		uid := seedUser(t, store, "uuid-sess-inactive", "sess-inactive@example.com")
		orgID := seedOrgWithPublicID(t, store, "org_0000000000000d03", "Suspended Member Co")
		seedMembership(t, store, orgID, uid, "invited")
		subject, err := store.sessionBillingSubject(ctx, uid, orgID)
		if err != nil {
			t.Fatalf("sessionBillingSubject: %v", err)
		}
		if subject != "" {
			t.Fatalf("subject = %q, want empty for a non-active membership", subject)
		}
	})

	t.Run("archived org drops the payer", func(t *testing.T) {
		uid := seedUser(t, store, "uuid-sess-archived", "sess-archived@example.com")
		orgID := seedOrgWithPublicID(t, store, "org_0000000000000d04", "Archived Co")
		seedMembership(t, store, orgID, uid, "active")
		if _, err := store.db.ExecContext(ctx,
			`UPDATE organizations SET archived_at = now() WHERE id = $1`, orgID); err != nil {
			t.Fatalf("archive org: %v", err)
		}
		subject, err := store.sessionBillingSubject(ctx, uid, orgID)
		if err != nil {
			t.Fatalf("sessionBillingSubject: %v", err)
		}
		if subject != "" {
			t.Fatalf("subject = %q, want empty: an archived org refuses admission (§1.3)", subject)
		}
	})

	t.Run("no active org is unbound, not an error", func(t *testing.T) {
		uid := seedUser(t, store, "uuid-sess-orgless", "sess-orgless@example.com")
		subject, err := store.sessionBillingSubject(ctx, uid, 0)
		if err != nil {
			t.Fatalf("sessionBillingSubject: %v", err)
		}
		if subject != "" {
			t.Fatalf("subject = %q, want empty", subject)
		}
	})

	t.Run("the HMAC projection agrees", func(t *testing.T) {
		uid := seedUser(t, store, "uuid-sess-hmac", "sess-hmac@example.com")
		orgID := seedOrgWithPublicID(t, store, "org_0000000000000d05", "Hmac Co")
		seedMembership(t, store, orgID, uid, "active")
		if err := store.SetActiveOrganization(ctx, uid, orgID); err != nil {
			t.Fatalf("set active org: %v", err)
		}
		ident, err := store.findUserForToken(ctx, "", strconv.FormatInt(uid, 10), "")
		if err != nil {
			t.Fatalf("findUserForToken: %v", err)
		}
		viaHelper, err := store.sessionBillingSubject(ctx, uid, orgID)
		if err != nil {
			t.Fatalf("sessionBillingSubject: %v", err)
		}
		if ident.BillingSubjectID != viaHelper {
			t.Fatalf("HMAC projection = %q, helper = %q: the two session payer rules have drifted",
				ident.BillingSubjectID, viaHelper)
		}
		if _, err := store.db.ExecContext(ctx,
			`UPDATE memberships SET deleted_at = now() WHERE organization_id = $1 AND user_id = $2`,
			orgID, uid); err != nil {
			t.Fatalf("soft-delete membership: %v", err)
		}
		after, err := store.findUserForToken(ctx, "", strconv.FormatInt(uid, 10), "")
		if err != nil {
			t.Fatalf("findUserForToken after removal: %v", err)
		}
		if after.BillingSubjectID != "" {
			t.Fatalf("HMAC projection kept the payer (%q) after the membership was removed", after.BillingSubjectID)
		}
	})
}

func TestPendingProvisioningKeyIsRefusedDistinctly(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()
	uid := seedUser(t, store, "uuid-pending-1", "pending@example.com")

	intent, err := store.EnsureLiveProvisioningIntent(ctx, uid, time.Now().UTC().Add(15*time.Minute))
	if err != nil {
		t.Fatalf("EnsureLiveProvisioningIntent: %v", err)
	}
	if intent.State != billingcontract.ProvisioningRequested {
		t.Fatalf("new intent state = %q, want REQUESTED", intent.State)
	}
	again, err := store.EnsureLiveProvisioningIntent(ctx, uid, time.Now().UTC().Add(15*time.Minute))
	if err != nil {
		t.Fatalf("second EnsureLiveProvisioningIntent: %v", err)
	}
	if again.ID != intent.ID {
		t.Fatalf("second intent id = %q, want the same intent %q", again.ID, intent.ID)
	}

	const raw = "sk_test_pending_org"
	created, err := store.CreateAPIKey(ctx, apikey.Key{
		UserID: uid, Name: "pending", Prefix: "sk_test", Suffix: "tail",
		Hash: apikey.Hash(raw), Source: "manual",
		ExpiresAt:            time.Now().UTC().Add(time.Hour),
		ProvisioningIntentID: intent.ID,
	})
	if err != nil {
		t.Fatalf("create pending key: %v", err)
	}
	if got := created.BindingState(); got != billingcontract.BindingPendingOrg {
		t.Fatalf("binding state = %q, want pending_org", got)
	}
	if created.ProvisioningState != string(billingcontract.ProvisioningRequested) {
		t.Fatalf("INSERT..RETURNING provisioning_state = %q, want REQUESTED", created.ProvisioningState)
	}
	if created.ProvisioningIntentID != intent.ID {
		t.Fatalf("INSERT..RETURNING intent id = %q, want %q", created.ProvisioningIntentID, intent.ID)
	}
	fetched, _, err := store.FindAPIKeyByID(ctx, created.ID)
	if err != nil {
		t.Fatalf("find pending key: %v", err)
	}
	if fetched.ProvisioningState != string(billingcontract.ProvisioningRequested) {
		t.Fatalf("SELECT provisioning_state = %q, want REQUESTED", fetched.ProvisioningState)
	}
	listed, err := store.ListAPIKeys(ctx, uid, true)
	if err != nil || len(listed) != 1 {
		t.Fatalf("ListAPIKeys = (%d keys, %v)", len(listed), err)
	}
	if listed[0].ProvisioningState != string(billingcontract.ProvisioningRequested) {
		t.Fatalf("LIST provisioning_state = %q, want REQUESTED", listed[0].ProvisioningState)
	}

	if _, ok, err := store.ValidateAPIKey(ctx, raw); ok || !errors.Is(err, apikey.ErrOrgProvisioningPending) {
		t.Fatalf("pending key: ValidateAPIKey = (ok=%v, err=%v), want ErrOrgProvisioningPending", ok, err)
	}
	if used := lastUsedAt(t, store, created.ID); used != nil {
		t.Fatalf("refused pending attempt stamped last_used_at = %v", used)
	}
}

func TestDisabledPendingKeyStillBindsAndRevokes(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()

	pendingKey := func(t *testing.T, uid int64, intentID, raw string) apikey.Key {
		t.Helper()
		key, err := store.CreateAPIKey(ctx, apikey.Key{
			UserID: uid, Name: "pending-disabled", Prefix: "sk_test", Suffix: "tail",
			Hash: apikey.Hash(raw), Source: "manual",
			ExpiresAt:            time.Now().UTC().Add(time.Hour),
			ProvisioningIntentID: intentID,
		})
		if err != nil {
			t.Fatalf("create pending key: %v", err)
		}
		disabled, ok, err := store.SetAPIKeyDisabled(ctx, key.ID, true)
		if err != nil || !ok {
			t.Fatalf("disable pending key = (%v, %v)", ok, err)
		}
		if disabled.DisabledAt == nil {
			t.Fatal("disable did not set disabled_at on the pending key")
		}
		return disabled
	}

	t.Run("activation binds it and leaves it off", func(t *testing.T) {
		uid := seedUser(t, store, "uuid-disabled-pending-1", "disabledpending1@example.com")
		orgID := seedOrgWithPublicID(t, store, "org_000000000000fa01", "Disabled Pending")
		intent, err := store.EnsureLiveProvisioningIntent(ctx, uid, time.Now().UTC().Add(time.Hour))
		if err != nil {
			t.Fatalf("ensure intent: %v", err)
		}
		key := pendingKey(t, uid, intent.ID, "sk_test_disabled_pending_bind")

		activateIntent(t, store, intent, orgID, "org_000000000000fa01")

		bound, ok, err := store.FindAPIKeyByID(ctx, key.ID)
		if err != nil || !ok {
			t.Fatalf("re-read key = (%v, %v)", ok, err)
		}
		if bound.OrganizationID != orgID || bound.BillingSubjectID != "org_000000000000fa01" {
			t.Errorf("disabled pending key = org %d subject %q, want the activated pair",
				bound.OrganizationID, bound.BillingSubjectID)
		}
		if bound.DisabledAt == nil {
			t.Error("activation re-enabled a key its owner had switched off")
		}
		if bound.RevokedAt != nil {
			t.Error("activation revoked a disabled key instead of binding it")
		}
	})

	t.Run("a closed intent revokes it", func(t *testing.T) {
		uid := seedUser(t, store, "uuid-disabled-pending-2", "disabledpending2@example.com")
		intent, err := store.EnsureLiveProvisioningIntent(ctx, uid, time.Now().UTC().Add(-time.Minute))
		if err != nil {
			t.Fatalf("ensure intent: %v", err)
		}
		key := pendingKey(t, uid, intent.ID, "sk_test_disabled_pending_revoke")

		if _, err := store.ExpireProvisioningIntents(ctx, time.Now().UTC(), 0); err != nil {
			t.Fatalf("expire: %v", err)
		}
		closed, ok, err := store.FindAPIKeyByID(ctx, key.ID)
		if err != nil || !ok {
			t.Fatalf("re-read key = (%v, %v)", ok, err)
		}
		if closed.RevokedAt == nil {
			t.Error("the timed-out intent left its disabled key live (PP-7a must not skip disabled keys)")
		}
	})
}

func TestProvisioningActivationBindsKeysAtomically(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()
	uid := seedUser(t, store, "uuid-activate-1", "activate@example.com")
	orgID := seedOrgWithPublicID(t, store, "org_0000000000000d01", "Personal")
	seedOwnerView(t, store, orgID, uid)

	intent, err := store.EnsureLiveProvisioningIntent(ctx, uid, time.Now().UTC().Add(15*time.Minute))
	if err != nil {
		t.Fatalf("ensure intent: %v", err)
	}
	const raw = "sk_test_activate"
	created, err := store.CreateAPIKey(ctx, apikey.Key{
		UserID: uid, Name: "activate", Prefix: "sk_test", Suffix: "tail",
		Hash: apikey.Hash(raw), Source: "manual",
		ExpiresAt:            time.Now().UTC().Add(time.Hour),
		ProvisioningIntentID: intent.ID,
	})
	if err != nil {
		t.Fatalf("create key: %v", err)
	}

	current := intent
	for _, step := range []orgprovisioning.Transition{
		{State: billingcontract.ProvisioningCore, OrganizationID: orgID, BillingSubjectID: "org_0000000000000d01"},
		{State: billingcontract.ProvisioningBoth},
		{State: billingcontract.ProvisioningActive},
	} {
		step.ExpectedVersion = current.StateVersion
		if err := orgprovisioning.Validate(current, step); err != nil {
			t.Fatalf("validate %s: %v", step.State, err)
		}
		next := orgprovisioning.Merge(current, step, time.Now().UTC(), time.Time{})
		updated, ok, err := store.TransitionProvisioningIntent(ctx, current.ID, next, current.StateVersion)
		if err != nil || !ok {
			t.Fatalf("transition to %s = (%v, %v)", step.State, ok, err)
		}
		if updated.StateVersion != current.StateVersion+1 {
			t.Fatalf("state_version did not advance: %d -> %d", current.StateVersion, updated.StateVersion)
		}
		current = updated
	}
	if current.ActivatedAt == nil {
		t.Error("activated_at was not stamped")
	}

	bound, _, err := store.FindAPIKeyByID(ctx, created.ID)
	if err != nil {
		t.Fatalf("re-read key: %v", err)
	}
	if bound.OrganizationID != orgID || bound.BillingSubjectID != "org_0000000000000d01" {
		t.Fatalf("activated key not bound: org=%d subject=%q", bound.OrganizationID, bound.BillingSubjectID)
	}
	if got := bound.BindingState(); got != billingcontract.BindingBound {
		t.Fatalf("binding state = %q, want bound", got)
	}
	ident, ok, err := store.ValidateAPIKey(ctx, raw)
	if err != nil || !ok {
		t.Fatalf("activated key: ValidateAPIKey = (%v, %v)", ok, err)
	}
	if ident.BillingSubjectID != "org_0000000000000d01" {
		t.Fatalf("activated key billing subject = %q", ident.BillingSubjectID)
	}

	stale := orgprovisioning.Merge(current, orgprovisioning.Transition{State: billingcontract.ProvisioningActive}, time.Now().UTC(), time.Time{})
	if _, ok, err := store.TransitionProvisioningIntent(ctx, current.ID, stale, current.StateVersion-1); ok || err != nil {
		t.Fatalf("stale-version transition = (ok=%v, err=%v), want (false, nil)", ok, err)
	}
}

func TestProvisioningFailureRevokesKeys(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()

	t.Run("blocked revokes the key", func(t *testing.T) {
		uid := seedUser(t, store, "uuid-blocked-1", "blocked@example.com")
		orgID := seedOrgWithPublicID(t, store, "org_0000000000000e01", "Blocked")
		intent, err := store.EnsureLiveProvisioningIntent(ctx, uid, time.Now().UTC().Add(15*time.Minute))
		if err != nil {
			t.Fatalf("ensure intent: %v", err)
		}
		const raw = "sk_test_blocked"
		created, err := store.CreateAPIKey(ctx, apikey.Key{
			UserID: uid, Name: "blocked", Prefix: "sk_test", Suffix: "tail",
			Hash: apikey.Hash(raw), Source: "manual",
			ExpiresAt:            time.Now().UTC().Add(time.Hour),
			ProvisioningIntentID: intent.ID,
		})
		if err != nil {
			t.Fatalf("create key: %v", err)
		}
		current := intent
		for _, step := range []orgprovisioning.Transition{
			{State: billingcontract.ProvisioningCore, OrganizationID: orgID, BillingSubjectID: "org_0000000000000e01"},
			{State: billingcontract.ProvisioningBoth},
			{State: billingcontract.ProvisioningBlocked, Reason: billingcontract.ReasonSubjectNotAdmissible},
		} {
			step.ExpectedVersion = current.StateVersion
			if err := orgprovisioning.Validate(current, step); err != nil {
				t.Fatalf("validate %s: %v", step.State, err)
			}
			next := orgprovisioning.Merge(current, step, time.Now().UTC(), time.Time{})
			updated, ok, err := store.TransitionProvisioningIntent(ctx, current.ID, next, current.StateVersion)
			if err != nil || !ok {
				t.Fatalf("transition to %s = (%v, %v)", step.State, ok, err)
			}
			current = updated
		}
		key, _, err := store.FindAPIKeyByID(ctx, created.ID)
		if err != nil {
			t.Fatalf("re-read key: %v", err)
		}
		if key.RevokedAt == nil {
			t.Error("a BLOCKED intent must revoke its keys (PP-7a) — a permanently-403 key is worse than none")
		}
		var audited int
		if err := store.db.QueryRowContext(ctx, `
SELECT count(*) FROM rbac_audit_log
WHERE action = 'api_keys.revoked'
  AND after->>'api_key_id' = $1
  AND after->>'reason' = $2`, created.ID,
			"provisioning_"+string(billingcontract.ReasonSubjectNotAdmissible)).Scan(&audited); err != nil {
			t.Fatalf("count per-key provisioning revocation audit rows: %v", err)
		}
		if audited != 1 {
			t.Errorf("per-key audit rows for the BLOCKED intent's key = %d, want 1", audited)
		}
	})

	t.Run("a retryable failure keeps the key", func(t *testing.T) {
		uid := seedUser(t, store, "uuid-retryable-1", "retryable@example.com")
		intent, err := store.EnsureLiveProvisioningIntent(ctx, uid, time.Now().UTC().Add(15*time.Minute))
		if err != nil {
			t.Fatalf("ensure intent: %v", err)
		}
		created, err := store.CreateAPIKey(ctx, apikey.Key{
			UserID: uid, Name: "retryable", Prefix: "sk_test", Suffix: "tail",
			Hash: apikey.Hash("sk_test_retryable"), Source: "manual",
			ExpiresAt:            time.Now().UTC().Add(time.Hour),
			ProvisioningIntentID: intent.ID,
		})
		if err != nil {
			t.Fatalf("create key: %v", err)
		}
		req := orgprovisioning.Transition{
			ExpectedVersion: intent.StateVersion,
			State:           billingcontract.ProvisioningFailed,
			Reason:          billingcontract.ReasonCoreInsert,
		}
		if err := orgprovisioning.Validate(intent, req); err != nil {
			t.Fatalf("validate: %v", err)
		}
		next := orgprovisioning.Merge(intent, req, time.Now().UTC(), time.Time{})
		if _, ok, err := store.TransitionProvisioningIntent(ctx, intent.ID, next, intent.StateVersion); err != nil || !ok {
			t.Fatalf("transition = (%v, %v)", ok, err)
		}
		key, _, err := store.FindAPIKeyByID(ctx, created.ID)
		if err != nil {
			t.Fatalf("re-read key: %v", err)
		}
		if key.RevokedAt != nil {
			t.Error("FAILED(core_insert) must NOT revoke — PP-6 allows an operator retry that revives this key")
		}
	})

	t.Run("deadline revokes the key and fails the intent", func(t *testing.T) {
		uid := seedUser(t, store, "uuid-timeout-1", "timeout@example.com")
		intent, err := store.EnsureLiveProvisioningIntent(ctx, uid, time.Now().UTC().Add(-time.Minute))
		if err != nil {
			t.Fatalf("ensure intent: %v", err)
		}
		const raw = "sk_test_timeout"
		created, err := store.CreateAPIKey(ctx, apikey.Key{
			UserID: uid, Name: "timeout", Prefix: "sk_test", Suffix: "tail",
			Hash: apikey.Hash(raw), Source: "manual",
			ExpiresAt:            time.Now().UTC().Add(time.Hour),
			ProvisioningIntentID: intent.ID,
		})
		if err != nil {
			t.Fatalf("create key: %v", err)
		}
		closed, err := store.ExpireProvisioningIntents(ctx, time.Now().UTC(), 0)
		if err != nil {
			t.Fatalf("ExpireProvisioningIntents: %v", err)
		}
		var found bool
		for _, c := range closed {
			if c.ID == intent.ID {
				found = true
				if c.State != billingcontract.ProvisioningFailed {
					t.Errorf("timed-out intent state = %q, want FAILED", c.State)
				}
				if c.FailureReason != billingcontract.ReasonTimeout {
					t.Errorf("timed-out intent reason = %q, want timeout", c.FailureReason)
				}
			}
		}
		if !found {
			t.Fatalf("expired intent %q was not closed by the sweep", intent.ID)
		}
		key, _, err := store.FindAPIKeyByID(ctx, created.ID)
		if err != nil {
			t.Fatalf("re-read key: %v", err)
		}
		if key.RevokedAt == nil {
			t.Error("a timed-out intent must revoke its keys (PP-5: not silently left pending)")
		}
		uid2 := seedUser(t, store, "uuid-timeout-2", "timeout2@example.com")
		intent2, err := store.EnsureLiveProvisioningIntent(ctx, uid2, time.Now().UTC().Add(-time.Minute))
		if err != nil {
			t.Fatalf("ensure second intent: %v", err)
		}
		created2, err := store.CreateAPIKey(ctx, apikey.Key{
			UserID: uid2, Name: "timeout-direct", Prefix: "sk_test", Suffix: "tail",
			Hash: apikey.Hash("sk_test_timeout_direct"), Source: "manual",
			ExpiresAt:            time.Now().UTC().Add(time.Hour),
			ProvisioningIntentID: intent2.ID,
		})
		if err != nil {
			t.Fatalf("create second key: %v", err)
		}
		req := orgprovisioning.Transition{
			ExpectedVersion: intent2.StateVersion,
			State:           billingcontract.ProvisioningFailed,
			Reason:          billingcontract.ReasonTimeout,
		}
		next := orgprovisioning.Merge(intent2, req, time.Now().UTC(), time.Time{})
		if _, ok, err := store.TransitionProvisioningIntent(ctx, intent2.ID, next, intent2.StateVersion); err != nil || !ok {
			t.Fatalf("direct timeout transition = (%v, %v)", ok, err)
		}
		direct, _, err := store.FindAPIKeyByID(ctx, created2.ID)
		if err != nil {
			t.Fatalf("re-read direct key: %v", err)
		}
		if direct.RevokedAt == nil {
			t.Error("FAILED(timeout) must revoke inside the transition, not in a separate statement the reaper adds")
		}
		if _, ok, err := store.ValidateAPIKey(ctx, raw); ok || err == nil {
			t.Fatalf("timed-out key still resolves: ok=%v err=%v", ok, err)
		}
		if again, err := store.ExpireProvisioningIntents(ctx, time.Now().UTC(), 0); err != nil {
			t.Fatalf("second sweep: %v", err)
		} else {
			for _, c := range again {
				if c.ID == intent.ID {
					t.Error("sweep re-closed an already-failed intent")
				}
			}
		}
	})
}

func TestUnboundAPIKeyCountsSplitLegacyFromPostCutover(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()
	uid := seedUser(t, store, "uuid-counts-1", "counts@example.com")

	var cutover time.Time
	if err := store.db.QueryRowContext(ctx,
		`SELECT legacy_cutover_at FROM api_key_binding_policy WHERE id = 1`).Scan(&cutover); err != nil {
		t.Fatalf("read binding policy: %v", err)
	}
	if cutover.IsZero() {
		t.Fatal("migration 000015 must seed the binding-policy watermark row")
	}

	legacyID := seedBoundKey(t, store, uid, 0, "", "sk_test_legacy_count")
	if _, err := store.db.ExecContext(ctx,
		`UPDATE api_keys SET created_at = $2 WHERE id::text = $1`, legacyID, cutover.Add(-time.Hour)); err != nil {
		t.Fatalf("backdate legacy key: %v", err)
	}
	seedBoundKey(t, store, uid, 0, "", "sk_test_post_cutover_count")

	legacy, post, err := store.UnboundAPIKeyCounts(ctx)
	if err != nil {
		t.Fatalf("UnboundAPIKeyCounts: %v", err)
	}
	if legacy != 1 {
		t.Errorf("legacy unbound count = %d, want 1", legacy)
	}
	if post != 1 {
		t.Errorf("post-cutover unbound count = %d, want 1", post)
	}

	intent, err := store.EnsureLiveProvisioningIntent(ctx, uid, time.Now().UTC().Add(15*time.Minute))
	if err != nil {
		t.Fatalf("ensure intent: %v", err)
	}
	if _, err := store.CreateAPIKey(ctx, apikey.Key{
		UserID: uid, Name: "pending-count", Prefix: "sk_test", Suffix: "tail",
		Hash: apikey.Hash("sk_test_pending_count"), Source: "manual",
		ExpiresAt:            time.Now().UTC().Add(time.Hour),
		ProvisioningIntentID: intent.ID,
	}); err != nil {
		t.Fatalf("create pending key: %v", err)
	}
	legacyAfter, postAfter, err := store.UnboundAPIKeyCounts(ctx)
	if err != nil {
		t.Fatalf("UnboundAPIKeyCounts after pending: %v", err)
	}
	if legacyAfter != legacy || postAfter != post {
		t.Errorf("a pending_org key moved the unbound counts: (%d,%d) -> (%d,%d)",
			legacy, post, legacyAfter, postAfter)
	}
}

func TestRevokeOrganizationKeysCoversAgentKeys(t *testing.T) {
	store := openTestStore(t)
	const subject = "org_00000000000000fa"
	uid := seedUser(t, store, "uuid-agent-key", "agent-key@example.com")
	orgID := seedOrgWithPublicID(t, store, subject, "Agent Co")
	seedBoundKey(t, store, uid, orgID, subject, "sk_test_agent_co")
	if _, err := store.db.ExecContext(ctx(), `
WITH agent AS (INSERT INTO service_accounts (public_id, name, organization_id) VALUES ('svc_revoke', 'ci-runner', $1) RETURNING id)
INSERT INTO api_keys (service_account_id, organization_id, name, prefix, suffix, hash, expires_at, billing_subject_id)
SELECT id, $1, 'k', 'sk_test', 'tail', 'agent-key-hash', now() + interval '1 hour', $2 FROM agent`, orgID, subject); err != nil {
		t.Fatal(err)
	}
	if n, err := store.RevokeAPIKeysForOrganization(ctx(), orgID); err != nil || n != 2 {
		t.Fatalf("revoked %d, %v; want both keys", n, err)
	}
}

func TestAPIKeyIdentityCarriesEmailVerification(t *testing.T) {
	store := openTestStore(t)
	const subject = "org_00000000000000fb"
	orgID := seedOrgWithPublicID(t, store, subject, "Verified Co")
	for _, verified := range []bool{true, false} {
		raw := "sk_test_verified_" + strconv.FormatBool(verified)
		uid := seedUser(t, store, raw, raw+"@example.com")
		if _, err := store.db.ExecContext(ctx(), `UPDATE users SET email_verified = $2 WHERE id = $1`, uid, verified); err != nil {
			t.Fatal(err)
		}
		seedMembership(t, store, orgID, uid, "active")
		seedBoundKey(t, store, uid, orgID, subject, raw)
		got, ok, err := store.ValidateAPIKey(ctx(), raw)
		if err != nil || !ok || got.EmailVerified != verified {
			t.Fatalf("verified=%v: identity %v, ok=%v, err=%v", verified, got.EmailVerified, ok, err)
		}
	}
}
