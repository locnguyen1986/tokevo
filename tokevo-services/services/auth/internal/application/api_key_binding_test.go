package application

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"tokevo/auth/internal/domain/apikey"
	"tokevo/auth/internal/domain/identity"
	"tokevo/auth/internal/domain/orgprovisioning"
	authpostgres "tokevo/auth/internal/repository/postgres"
	"tokevo/contract/billingcontract"
)

func bindingService(repo *fakeAPIKeyRepo) *APIKeyService {
	return NewAPIKeyService(repo, APIKeyConfig{DefaultTTL: time.Hour, MaxTTL: time.Hour, KeyPrefix: "sk_test"})
}

func provisioningService(repo *fakeAPIKeyRepo) *APIKeyService {
	return NewAPIKeyService(repo, APIKeyConfig{
		DefaultTTL: time.Hour, MaxTTL: time.Hour, KeyPrefix: "sk_test",
		ProvisioningEnabled: true,
	})
}

func TestZeroOrgMintIsRefusedWhenProvisioningIsNotWired(t *testing.T) {
	ctx := context.Background()
	repo := newFakeAPIKeyRepo()

	_, err := bindingService(repo).Create(ctx, CreateAPIKeyInput{User: identity.User{ID: 7}, Name: "first"})
	if !errors.Is(err, ErrOrgProvisioningNotWired) {
		t.Fatalf("err = %v, want ErrOrgProvisioningNotWired", err)
	}
	if len(repo.created) != 0 {
		t.Errorf("refused mint persisted %d keys", len(repo.created))
	}
	if len(repo.intents) != 0 {
		t.Errorf("refused mint created %d intents", len(repo.intents))
	}

	bound := newFakeAPIKeyRepo().withOrg(7, 31, "org_000000000000a001")
	if _, err := bindingService(bound).Create(ctx, CreateAPIKeyInput{User: identity.User{ID: 7}, Name: "k"}); err != nil {
		t.Fatalf("a caller with an org must not be gated: %v", err)
	}
}

func TestMintResolvesExactlyOneOrg(t *testing.T) {
	ctx := context.Background()

	t.Run("sole org defaults", func(t *testing.T) {
		repo := newFakeAPIKeyRepo().withOrg(7, 31, "org_000000000000a001")
		created, err := bindingService(repo).Create(ctx, CreateAPIKeyInput{
			User: identity.User{ID: 7}, Name: "k",
		})
		if err != nil {
			t.Fatalf("create: %v", err)
		}
		if created.Key.OrganizationID != 31 || created.Key.BillingSubjectID != "org_000000000000a001" {
			t.Fatalf("key = org %d subject %q, want the sole org",
				created.Key.OrganizationID, created.Key.BillingSubjectID)
		}
		if created.Intent != nil {
			t.Error("a bound mint must not create a provisioning intent")
		}
	})

	t.Run("active org wins over the membership list", func(t *testing.T) {
		repo := newFakeAPIKeyRepo().
			withOrg(7, 31, "org_000000000000a001").
			withOrg(7, 32, "org_000000000000a002")
		created, err := bindingService(repo).Create(ctx, CreateAPIKeyInput{
			User: identity.User{ID: 7, ActiveOrganizationID: 32}, Name: "k",
		})
		if err != nil {
			t.Fatalf("create: %v", err)
		}
		if created.Key.OrganizationID != 32 {
			t.Fatalf("key org = %d, want the caller's active org 32", created.Key.OrganizationID)
		}
	})

	t.Run("explicit org wins over the active org", func(t *testing.T) {
		repo := newFakeAPIKeyRepo().
			withOrg(7, 31, "org_000000000000a001").
			withOrg(7, 32, "org_000000000000a002")
		created, err := bindingService(repo).Create(ctx, CreateAPIKeyInput{
			User: identity.User{ID: 7, ActiveOrganizationID: 32}, Name: "k", OrganizationID: 31,
		})
		if err != nil {
			t.Fatalf("create: %v", err)
		}
		if created.Key.OrganizationID != 31 {
			t.Fatalf("key org = %d, want the explicitly requested 31", created.Key.OrganizationID)
		}
	})

	t.Run("multi-org with no active org must specify", func(t *testing.T) {
		repo := newFakeAPIKeyRepo().
			withOrg(7, 31, "org_000000000000a001").
			withOrg(7, 32, "org_000000000000a002")
		_, err := bindingService(repo).Create(ctx, CreateAPIKeyInput{
			User: identity.User{ID: 7}, Name: "k",
		})
		if !errors.Is(err, apikey.ErrOrganizationRequired) {
			t.Fatalf("err = %v, want ErrOrganizationRequired", err)
		}
		if len(repo.created) != 0 {
			t.Errorf("refused mint persisted %d keys", len(repo.created))
		}
		if len(repo.intents) != 0 {
			t.Errorf("refused mint created %d intents", len(repo.intents))
		}
	})

	t.Run("non-member org is refused", func(t *testing.T) {
		repo := newFakeAPIKeyRepo().withOrg(7, 31, "org_000000000000a001")
		_, err := bindingService(repo).Create(ctx, CreateAPIKeyInput{
			User: identity.User{ID: 7}, Name: "k", OrganizationID: 99,
		})
		if !errors.Is(err, apikey.ErrNotOrgMember) {
			t.Fatalf("err = %v, want ErrNotOrgMember", err)
		}
		if len(repo.created) != 0 {
			t.Errorf("refused mint persisted %d keys", len(repo.created))
		}
	})

	t.Run("stale active org falls through to the membership list", func(t *testing.T) {
		repo := newFakeAPIKeyRepo().withOrg(7, 31, "org_000000000000a001")
		created, err := bindingService(repo).Create(ctx, CreateAPIKeyInput{
			User: identity.User{ID: 7, ActiveOrganizationID: 404}, Name: "k",
		})
		if err != nil {
			t.Fatalf("create: %v", err)
		}
		if created.Key.OrganizationID != 31 {
			t.Fatalf("key org = %d, want the surviving membership 31", created.Key.OrganizationID)
		}
	})

	t.Run("unmirrored org is a retryable refusal", func(t *testing.T) {
		repo := newFakeAPIKeyRepo()
		repo.orgs[7] = []identity.OrganizationMembership{{ID: 31}}
		_, err := bindingService(repo).Create(ctx, CreateAPIKeyInput{
			User: identity.User{ID: 7}, Name: "k",
		})
		if !errors.Is(err, authpostgres.ErrOrgSubjectUnresolved) {
			t.Fatalf("err = %v, want ErrOrgSubjectUnresolved", err)
		}
	})
}

func TestZeroOrgMintCreatesIntentAndParksTheKey(t *testing.T) {
	ctx := context.Background()
	repo := newFakeAPIKeyRepo()
	svc := provisioningService(repo)

	created, err := svc.Create(ctx, CreateAPIKeyInput{User: identity.User{ID: 7}, Name: "first"})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if created.Secret == "" {
		t.Error("a parked key must still return its secret — the credential is real, just not yet usable")
	}
	if created.Intent == nil {
		t.Fatal("zero-org mint must report the provisioning intent so the caller can explain the 503")
	}
	if created.Intent.State != billingcontract.ProvisioningRequested {
		t.Errorf("intent state = %q, want REQUESTED", created.Intent.State)
	}
	if !created.Key.Unbound() {
		t.Error("a parked key must have no payer")
	}
	state := created.Key.BindingState()
	if state != billingcontract.BindingPendingOrg {
		t.Errorf("binding state = %q, want pending_org", state)
	}
	if billingcontract.BindingAdmitsFreeInference(state) {
		t.Error("a pending_org key must not be admitted even on free models (PP-2)")
	}

	second, err := svc.Create(ctx, CreateAPIKeyInput{User: identity.User{ID: 7}, Name: "second"})
	if err != nil {
		t.Fatalf("second create: %v", err)
	}
	if second.Intent == nil || second.Intent.ID != created.Intent.ID {
		t.Fatalf("second key intent = %v, want the same intent as the first", second.Intent)
	}
	if len(repo.intents) != 1 {
		t.Fatalf("repo holds %d intents, want exactly 1 per user (PP-4)", len(repo.intents))
	}
}

func TestActivatedIntentBindsSubsequentMintsImmediately(t *testing.T) {
	ctx := context.Background()
	repo := newFakeAPIKeyRepo()
	svc := provisioningService(repo)
	provisioning := NewOrgProvisioningService(repo, time.Hour)

	first, err := svc.Create(ctx, CreateAPIKeyInput{User: identity.User{ID: 7}, Name: "first"})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	intentID := first.Intent.ID

	for _, step := range []orgprovisioning.Transition{
		{State: billingcontract.ProvisioningCore, OrganizationID: 55, BillingSubjectID: "org_000000000000b001"},
		{State: billingcontract.ProvisioningBoth},
		{State: billingcontract.ProvisioningActive},
	} {
		if _, err := provisioning.Transition(ctx, intentID, step); err != nil {
			t.Fatalf("transition to %s: %v", step.State, err)
		}
	}

	bound, ok, err := repo.FindAPIKeyByID(ctx, first.Key.ID)
	if err != nil || !ok {
		t.Fatalf("find first key = (%v, %v)", ok, err)
	}
	if bound.BillingSubjectID != "org_000000000000b001" {
		t.Fatalf("activated key subject = %q", bound.BillingSubjectID)
	}

	repo.withOrg(7, 55, "org_000000000000b001")

	second, err := svc.Create(ctx, CreateAPIKeyInput{User: identity.User{ID: 7}, Name: "second"})
	if err != nil {
		t.Fatalf("second create: %v", err)
	}
	if second.Key.Unbound() {
		t.Fatal("a mint after activation must bind immediately, not park behind a finished intent")
	}
	if second.Key.BillingSubjectID != "org_000000000000b001" {
		t.Fatalf("second key subject = %q", second.Key.BillingSubjectID)
	}
	if second.Intent != nil {
		t.Error("a mint after activation must not touch the provisioning path at all")
	}
	if len(repo.intents) != 1 {
		t.Fatalf("repo holds %d intents, want 1", len(repo.intents))
	}
}

func TestActiveIntentMintRevalidatesOwnerView(t *testing.T) {
	ctx := context.Background()
	const (
		orgID   = int64(55)
		subject = "org_000000000000e001"
	)

	newActivated := func() *fakeAPIKeyRepo {
		repo := newFakeAPIKeyRepo()
		repo.subjects[orgID] = subject
		repo.intents["intent-active"] = orgprovisioning.Intent{
			ID:               "intent-active",
			OwnerUserID:      7,
			State:            billingcontract.ProvisioningActive,
			OrganizationID:   orgID,
			BillingSubjectID: subject,
			DeadlineAt:       time.Now().Add(time.Hour),
			StateVersion:     4,
		}
		return repo
	}

	t.Run("the shortcut binds through the verifying insert", func(t *testing.T) {
		repo := newActivated()
		repo.withOwnerView(7, orgID, subject)
		created, err := provisioningService(repo).Create(ctx, CreateAPIKeyInput{
			User: identity.User{ID: 7}, Name: "k",
		})
		if err != nil {
			t.Fatalf("create: %v", err)
		}
		if len(repo.ownerViewChecks) != 1 {
			t.Fatalf("owner-view revalidations = %d, want exactly 1 (the shortcut must not mint through the plain INSERT)",
				len(repo.ownerViewChecks))
		}
		if got := repo.ownerViewChecks[0]; got != (ownerViewCheck{OrgID: orgID, UserID: 7, Subject: subject}) {
			t.Errorf("revalidated %+v, want the ACTIVE intent's org/owner/subject", got)
		}
		if created.Key.BillingSubjectID != subject || created.Key.OrganizationID != orgID {
			t.Errorf("key = org %d subject %q, want the activated pair",
				created.Key.OrganizationID, created.Key.BillingSubjectID)
		}
		if created.Key.ProvisioningIntentID != "" {
			t.Errorf("bound key carries intent %q; the shape is forbidden", created.Key.ProvisioningIntentID)
		}
		if created.Intent != nil {
			t.Error("a bound key must not report a provisioning intent")
		}
		if len(repo.intents) != 1 {
			t.Errorf("repo holds %d intents, want the original 1", len(repo.intents))
		}
	})

	t.Run("the ordinary sole-org path does not revalidate", func(t *testing.T) {
		repo := newActivated()
		repo.withOrg(7, orgID, subject)
		if _, err := provisioningService(repo).Create(ctx, CreateAPIKeyInput{
			User: identity.User{ID: 7}, Name: "k",
		}); err != nil {
			t.Fatalf("create: %v", err)
		}
		if len(repo.ownerViewChecks) != 0 {
			t.Errorf("sole-org mint performed %d owner-view revalidation(s); it locks nothing and needs none",
				len(repo.ownerViewChecks))
		}
	})

	t.Run("broken view mints nothing", func(t *testing.T) {
		repo := newActivated()
		_, err := provisioningService(repo).Create(ctx, CreateAPIKeyInput{
			User: identity.User{ID: 7}, Name: "k",
		})
		if !errors.Is(err, orgprovisioning.ErrReadBackIncomplete) {
			t.Fatalf("err = %v, want ErrReadBackIncomplete", err)
		}
		if len(repo.ownerViewChecks) != 1 {
			t.Errorf("owner-view revalidations = %d, want 1", len(repo.ownerViewChecks))
		}
		if len(repo.created) != 0 {
			t.Errorf("refused mint persisted %d key(s)", len(repo.created))
		}
		if len(repo.intents) != 1 {
			t.Errorf("repo holds %d intents, want the original 1", len(repo.intents))
		}
	})

	t.Run("revoked grant propagates verbatim", func(t *testing.T) {
		repo := newActivated()
		repo.withOwnerView(7, orgID, subject)
		repo.ownerViewBroken = fmt.Errorf("%w: owner grant revoked", orgprovisioning.ErrReadBackIncomplete)
		_, err := provisioningService(repo).Create(ctx, CreateAPIKeyInput{
			User: identity.User{ID: 7}, Name: "k",
		})
		if !errors.Is(err, orgprovisioning.ErrReadBackIncomplete) {
			t.Fatalf("err = %v, want ErrReadBackIncomplete", err)
		}
		if len(repo.created) != 0 {
			t.Errorf("refused mint persisted %d key(s)", len(repo.created))
		}
	})
}

func TestUnboundKeyMutationRequiresBindingFirst(t *testing.T) {
	ctx := context.Background()
	user := identity.User{ID: 7}

	newLegacy := func() (*APIKeyService, *fakeAPIKeyRepo, string) {
		repo := newFakeAPIKeyRepo().withOrg(7, 31, "org_000000000000a001")
		key := repo.seedLegacyKey(7, "legacy")
		return bindingService(repo), repo, key.ID
	}

	t.Run("disable is permitted", func(t *testing.T) {
		svc, _, keyID := newLegacy()
		disabled, err := svc.SetDisabled(ctx, user, keyID, true)
		if err != nil {
			t.Fatalf("disabling an unbound key must be permitted: %v", err)
		}
		if disabled.DisabledAt == nil {
			t.Fatal("key was not disabled")
		}
	})

	t.Run("re-enable is refused until bound", func(t *testing.T) {
		svc, _, keyID := newLegacy()
		if _, err := svc.SetDisabled(ctx, user, keyID, true); err != nil {
			t.Fatalf("disable: %v", err)
		}
		if _, err := svc.SetDisabled(ctx, user, keyID, false); !errors.Is(err, apikey.ErrBindingRequired) {
			t.Fatalf("re-enable err = %v, want ErrBindingRequired", err)
		}
		if _, err := svc.Bind(ctx, user, keyID, 31); err != nil {
			t.Fatalf("bind: %v", err)
		}
		if _, err := svc.SetDisabled(ctx, user, keyID, false); err != nil {
			t.Fatalf("re-enable after binding: %v", err)
		}
	})

	t.Run("revoke is permitted", func(t *testing.T) {
		svc, _, keyID := newLegacy()
		if err := svc.Revoke(ctx, user, keyID); err != nil {
			t.Fatalf("revoking an unbound key must be permitted: %v", err)
		}
	})

	t.Run("delete is permitted after revocation", func(t *testing.T) {
		svc, _, keyID := newLegacy()
		if err := svc.Revoke(ctx, user, keyID); err != nil {
			t.Fatalf("revoke: %v", err)
		}
		if err := svc.Delete(ctx, user, keyID); err != nil {
			t.Fatalf("deleting a revoked unbound key must be permitted: %v", err)
		}
	})

	t.Run("bind then mutate", func(t *testing.T) {
		svc, _, keyID := newLegacy()
		bound, err := svc.Bind(ctx, user, keyID, 31)
		if err != nil {
			t.Fatalf("bind: %v", err)
		}
		if bound.BillingSubjectID != "org_000000000000a001" {
			t.Fatalf("bound subject = %q", bound.BillingSubjectID)
		}
		if bound.Unbound() {
			t.Fatal("bound key still reports unbound")
		}
		if _, err := svc.SetDisabled(ctx, user, keyID, true); err != nil {
			t.Fatalf("disable after binding: %v", err)
		}
	})
}

func TestBindIsNotAMoveOperation(t *testing.T) {
	ctx := context.Background()
	user := identity.User{ID: 7}
	repo := newFakeAPIKeyRepo().
		withOrg(7, 31, "org_000000000000a001").
		withOrg(7, 32, "org_000000000000a002")
	svc := bindingService(repo)

	created, err := svc.Create(ctx, CreateAPIKeyInput{User: user, Name: "k", OrganizationID: 31})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	for _, target := range []int64{32, 31} {
		if _, err := svc.Bind(ctx, user, created.Key.ID, target); !errors.Is(err, apikey.ErrBindingImmutable) {
			t.Errorf("bind bound key to org %d: err = %v, want ErrBindingImmutable", target, err)
		}
	}

	legacy := repo.seedLegacyKey(7, "legacy")
	if _, err := svc.Bind(ctx, user, legacy.ID, 999); !errors.Is(err, apikey.ErrNotOrgMember) {
		t.Errorf("bind to non-member org: err = %v, want ErrNotOrgMember", err)
	}
	pendingRepo := newFakeAPIKeyRepo()
	pendingSvc := provisioningService(pendingRepo)
	pending, err := pendingSvc.Create(ctx, CreateAPIKeyInput{User: user, Name: "pending"})
	if err != nil {
		t.Fatalf("create pending: %v", err)
	}
	if _, err := pendingSvc.Bind(ctx, user, pending.Key.ID, 31); !errors.Is(err, apikey.ErrOrgProvisioningPending) {
		t.Errorf("bind pending key: err = %v, want ErrOrgProvisioningPending", err)
	}
}

func TestBindingDeadlineIsOptional(t *testing.T) {
	repo := newFakeAPIKeyRepo()
	if got := bindingService(repo).BindingDeadline(); got != nil {
		t.Errorf("default binding deadline = %v, want nil", got)
	}
	deadline := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	svc := NewAPIKeyService(repo, APIKeyConfig{DefaultTTL: time.Hour, BindingDeadline: &deadline})
	got := svc.BindingDeadline()
	if got == nil || !got.Equal(deadline) {
		t.Fatalf("configured deadline = %v, want %v", got, deadline)
	}
	*got = got.Add(time.Hour)
	if again := svc.BindingDeadline(); !again.Equal(deadline) {
		t.Error("BindingDeadline leaked a pointer into the service config")
	}
}

func TestProvisioningTransitionIdempotency(t *testing.T) {
	ctx := context.Background()
	repo := newFakeAPIKeyRepo()
	svc := provisioningService(repo)
	provisioning := NewOrgProvisioningService(repo, time.Hour)

	created, err := svc.Create(ctx, CreateAPIKeyInput{User: identity.User{ID: 7}, Name: "k"})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	id := created.Intent.ID

	first, err := provisioning.Transition(ctx, id, orgprovisioning.Transition{
		State: billingcontract.ProvisioningCore, OrganizationID: 55, BillingSubjectID: "org_000000000000b001",
	})
	if err != nil {
		t.Fatalf("first transition: %v", err)
	}

	repeat, err := provisioning.Transition(ctx, id, orgprovisioning.Transition{
		State: billingcontract.ProvisioningCore, OrganizationID: 55, BillingSubjectID: "org_000000000000b001",
	})
	if err != nil {
		t.Fatalf("same-state redelivery must be a no-op, got: %v", err)
	}
	if repeat.StateVersion != first.StateVersion {
		t.Errorf("redelivery advanced the version: %d -> %d", first.StateVersion, repeat.StateVersion)
	}

	if _, err := provisioning.Transition(ctx, id, orgprovisioning.Transition{
		ExpectedVersion: first.StateVersion - 1,
		State:           billingcontract.ProvisioningBoth,
	}); !errors.Is(err, orgprovisioning.ErrVersionConflict) {
		t.Errorf("stale-version transition: err = %v, want ErrVersionConflict", err)
	}

	if _, err := provisioning.Transition(ctx, id, orgprovisioning.Transition{
		State: billingcontract.ProvisioningCore, OrganizationID: 56, BillingSubjectID: "org_000000000000b002",
	}); !errors.Is(err, orgprovisioning.ErrSubjectMismatch) {
		t.Errorf("divergent redelivery: err = %v, want ErrSubjectMismatch", err)
	}

	if _, err := provisioning.Transition(ctx, id, orgprovisioning.Transition{
		State: billingcontract.ProvisioningActive,
	}); !errors.Is(err, billingcontract.ErrProvisioningNotPermitted) {
		t.Errorf("PROVISIONED_CORE -> ACTIVE: err = %v, want ErrProvisioningNotPermitted", err)
	}
}

func TestProvisioningReadBackIsEnforcedPerStep(t *testing.T) {
	ctx := context.Background()

	newIntent := func(t *testing.T) (*OrgProvisioningService, string) {
		t.Helper()
		repo := newFakeAPIKeyRepo()
		created, err := provisioningService(repo).Create(ctx, CreateAPIKeyInput{User: identity.User{ID: 7}, Name: "k"})
		if err != nil {
			t.Fatalf("create: %v", err)
		}
		return NewOrgProvisioningService(repo, time.Hour), created.Intent.ID
	}

	t.Run("PROVISIONED_CORE requires the minted subject", func(t *testing.T) {
		provisioning, id := newIntent(t)
		if _, err := provisioning.Transition(ctx, id, orgprovisioning.Transition{
			State: billingcontract.ProvisioningCore,
		}); !errors.Is(err, orgprovisioning.ErrSubjectRequired) {
			t.Fatalf("err = %v, want ErrSubjectRequired", err)
		}
	})

	t.Run("PROVISIONED_CORE does not require the numeric org", func(t *testing.T) {
		provisioning, id := newIntent(t)
		if _, err := provisioning.Transition(ctx, id, orgprovisioning.Transition{
			State: billingcontract.ProvisioningCore, BillingSubjectID: "org_000000000000b001",
		}); err != nil {
			t.Fatalf("subject-only PROVISIONED_CORE must be accepted: %v", err)
		}
	})

	t.Run("PROVISIONED_BOTH requires the confirmed auth mirror", func(t *testing.T) {
		provisioning, id := newIntent(t)
		if _, err := provisioning.Transition(ctx, id, orgprovisioning.Transition{
			State: billingcontract.ProvisioningCore, BillingSubjectID: "org_000000000000b001",
		}); err != nil {
			t.Fatalf("to PROVISIONED_CORE: %v", err)
		}
		if _, err := provisioning.Transition(ctx, id, orgprovisioning.Transition{
			State: billingcontract.ProvisioningBoth,
		}); !errors.Is(err, orgprovisioning.ErrSubjectRequired) {
			t.Fatalf("err = %v, want ErrSubjectRequired", err)
		}
		if _, err := provisioning.Transition(ctx, id, orgprovisioning.Transition{
			State: billingcontract.ProvisioningBoth, OrganizationID: 55,
		}); err != nil {
			t.Fatalf("PROVISIONED_BOTH with the mirror id must be accepted: %v", err)
		}
	})

	t.Run("a malformed subject is refused outright", func(t *testing.T) {
		for _, bad := range []string{" ", "42", "org_", "org_ZZZZZZZZZZZZZZZZ", "org_000000000000b001x"} {
			provisioning, id := newIntent(t)
			if _, err := provisioning.Transition(ctx, id, orgprovisioning.Transition{
				State: billingcontract.ProvisioningCore, BillingSubjectID: bad,
			}); !errors.Is(err, orgprovisioning.ErrSubjectMalformed) && !errors.Is(err, orgprovisioning.ErrSubjectRequired) {
				t.Errorf("subject %q: err = %v, want a malformed/required refusal", bad, err)
			}
		}
	})
}

func TestProvisioningDeadlineRevokesParkedKeys(t *testing.T) {
	ctx := context.Background()
	repo := newFakeAPIKeyRepo()
	svc := provisioningService(repo)
	provisioning := NewOrgProvisioningService(repo, time.Hour)

	created, err := svc.Create(ctx, CreateAPIKeyInput{User: identity.User{ID: 7}, Name: "k"})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	expired := repo.intents[created.Intent.ID]
	expired.DeadlineAt = time.Now().UTC().Add(-time.Minute)
	repo.intents[expired.ID] = expired

	closed, err := provisioning.SweepExpired(ctx, time.Now().UTC())
	if err != nil {
		t.Fatalf("SweepExpired: %v", err)
	}
	if len(closed) != 1 || closed[0].State != billingcontract.ProvisioningFailed {
		t.Fatalf("sweep closed %+v, want one FAILED intent", closed)
	}
	if closed[0].FailureReason != billingcontract.ReasonTimeout {
		t.Errorf("reason = %q, want timeout", closed[0].FailureReason)
	}
	key, ok, err := repo.FindAPIKeyByID(ctx, created.Key.ID)
	if err != nil || !ok {
		t.Fatalf("find key = (%v, %v)", ok, err)
	}
	if key.RevokedAt == nil {
		t.Error("a timed-out intent must revoke its keys (PP-5), not leave them pending forever")
	}
}
