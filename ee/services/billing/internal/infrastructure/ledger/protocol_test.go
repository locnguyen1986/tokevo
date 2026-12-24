package ledger

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"
	"time"

	"tokevo/billing/internal/domain/billing"
	"tokevo/billing/internal/domain/money"
	"tokevo/contract/billingcontract"
)

func TestConcurrentProvisioningYieldsOneWallet(t *testing.T) {
	h := newHarness(t)
	const subject = "org_00000000000000aa"
	const racers = 16

	ids := make([]string, racers)
	created := make([]bool, racers)
	errs := make([]error, racers)
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := 0; i < racers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			w, isNew, err := h.store.ProvisionWallet(context.Background(), subject)
			ids[i], created[i], errs[i] = w.WalletID, isNew, err
		}(i)
	}
	close(start)
	wg.Wait()

	creations := 0
	for i := 0; i < racers; i++ {
		if errs[i] != nil {
			t.Fatalf("racer %d failed: %v", i, errs[i])
		}
		if ids[i] != ids[0] {
			t.Fatalf("racer %d saw wallet %s, racer 0 saw %s", i, ids[i], ids[0])
		}
		if created[i] {
			creations++
		}
	}
	if creations != 1 {
		t.Fatalf("%d racers reported creating the wallet, want exactly 1", creations)
	}
	var count int
	if err := h.rawPool(t).QueryRow(context.Background(),
		`SELECT count(*) FROM wallets WHERE org_public_id = $1`, subject).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("%d wallet rows exist for %s, want 1", count, subject)
	}
}

func TestAuthorizeThenCapture(t *testing.T) {
	h := newHarness(t)
	subject := h.subject(t, 1)
	h.deposit(t, subject, "dep-1", "100", nil)
	h.assertBalances(t, subject, "100", "100", "0", "0")

	res := h.authorize(t, subject, "ce-1", "60")
	requireCode(t, res, 200, billingcontract.CodeAuthorized)
	h.assertBalances(t, subject, "100", "100", "0", "60")
	if n := h.countEffects(t, "spend_capture", "ce-1"); n != 0 {
		t.Fatalf("a hold wrote %d charge effects, want 0 (LG-3: a hold moves no money)", n)
	}

	res = h.resolve(t, "ce-1", captureEnvelope("ex-1", "55", "60", 1))
	requireCode(t, res, 200, billingcontract.CodeCaptured)
	if res.CustomerCharge != money.MustParse("55") {
		t.Fatalf("captured %s, want 55", res.CustomerCharge)
	}
	h.assertBalances(t, subject, "45", "45", "0", "0")
	if n := h.countEffects(t, "spend_capture", "ce-1"); n != 1 {
		t.Fatalf("%d charge effects for ce-1, want exactly 1 (AZ-I2)", n)
	}
	w := h.wallet(t, subject)
	if w.LifetimeSettledSpend != money.MustParse("55").String() {
		t.Fatalf("lifetime_settled_spend = %s, want 55", w.LifetimeSettledSpend)
	}
}

func TestCaptureExceedingTheCeilingIsRefused(t *testing.T) {
	h := newHarness(t)
	subject := h.subject(t, 2)
	h.deposit(t, subject, "dep-1", "100", nil)
	h.authorize(t, subject, "ce-1", "60")

	over := captureEnvelope("ex-1", "61", "60", 1)
	res := h.resolve(t, "ce-1", over)
	if res.HTTPStatus != 409 {
		t.Fatalf("capture over the ceiling = %d %s, want 409", res.HTTPStatus, res.Code)
	}
	if res.State != billingcontract.AuthorizationActive {
		t.Fatalf("a refusal moved the state to %s; AZ-6b says it must not", res.State)
	}
	if !res.Obligations.TripOverageBreaker {
		t.Fatal("a genuine ceiling overage must return the breaker obligation")
	}
	h.assertBalances(t, subject, "100", "100", "0", "60")
	if n := h.countEffects(t, "spend_capture", "ce-1"); n != 0 {
		t.Fatalf("a refused capture wrote %d effects", n)
	}
}

func TestARefusalDoesNotBumpTheWalletVersion(t *testing.T) {
	h := newHarness(t)
	subject := h.subject(t, 20)
	h.deposit(t, subject, "dep-1", "100", nil)
	h.authorize(t, subject, "ce-1", "60")
	before := h.wallet(t, subject)

	res, err := h.store.Authorize(context.Background(), billing.AuthorizeCommand{
		ChargeEventID: "ce-1", SubjectID: subject,
		MaxAmount: money.MustParse("70"), Currency: "USD", PricingVersion: "pv-1",
		OperationEpoch: fixedNow, Now: fixedNow,
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.HTTPStatus != 409 {
		t.Fatalf("expected a 409, got %d %s", res.HTTPStatus, res.Code)
	}
	after := h.wallet(t, subject)
	if after.Version != before.Version {
		t.Fatalf("a refusal bumped the wallet version from %d to %d", before.Version, after.Version)
	}
	if !after.UpdatedAt.Equal(before.UpdatedAt) {
		t.Fatalf("a refusal touched updated_at: %v -> %v", before.UpdatedAt, after.UpdatedAt)
	}

	if _, err := h.store.Resolve(context.Background(), billing.ResolveCommand{
		ChargeEventID:  "ce-1",
		Resolution:     captureEnvelope("ex-1", "61", "60", 4),
		OperationEpoch: fixedNow, Now: fixedNow,
	}); err != nil {
		t.Fatal(err)
	}
	after = h.wallet(t, subject)
	if after.Version != before.Version {
		t.Fatalf("a refused capture bumped the wallet version to %d", after.Version)
	}
	auth, err := h.store.ReadAuthorization(context.Background(), "ce-1")
	if err != nil {
		t.Fatal(err)
	}
	if auth.HighestFenceSeen != 4 {
		t.Fatalf("highest_fence_seen = %d, want 4: the fence advances on a refused fenced operation (AZ-22d)",
			auth.HighestFenceSeen)
	}
}

func TestReplayIsANoOp(t *testing.T) {
	h := newHarness(t)
	subject := h.subject(t, 3)
	h.deposit(t, subject, "dep-1", "100", nil)

	h.authorize(t, subject, "ce-1", "60")
	again := h.authorize(t, subject, "ce-1", "60")
	if again.HTTPStatus != 200 {
		t.Fatalf("an equal authorize retry = %d %s", again.HTTPStatus, again.Code)
	}
	h.assertBalances(t, subject, "100", "100", "0", "60")

	env := captureEnvelope("ex-1", "55", "60", 1)
	h.resolve(t, "ce-1", env)
	replay := h.resolve(t, "ce-1", env)
	if replay.HTTPStatus != 200 {
		t.Fatalf("an equal capture replay = %d %s", replay.HTTPStatus, replay.Code)
	}
	if replay.Code != billingcontract.CodeStoredResult && replay.Code != billingcontract.CodeCaptured {
		t.Fatalf("replay code = %s", replay.Code)
	}
	h.assertBalances(t, subject, "45", "45", "0", "0")
	if n := h.countEffects(t, "spend_capture", "ce-1"); n != 1 {
		t.Fatalf("%d charge effects after a replay, want 1", n)
	}

	h.cancel(t, "ce-tomb")
	if out := h.cancel(t, "ce-tomb"); out.HTTPStatus != 200 {
		t.Fatalf("a cancel replay = %d %s", out.HTTPStatus, out.Code)
	}
}

func TestSemanticMismatchIsRefused(t *testing.T) {
	h := newHarness(t)
	subject := h.subject(t, 4)
	h.deposit(t, subject, "dep-1", "100", nil)
	h.authorize(t, subject, "ce-1", "60")

	res, err := h.store.Authorize(context.Background(), billing.AuthorizeCommand{
		ChargeEventID:  "ce-1",
		SubjectID:      subject,
		MaxAmount:      money.MustParse("70"),
		Currency:       "USD",
		PricingVersion: "pv-1",
		OperationEpoch: fixedNow,
		Now:            fixedNow,
	})
	if err != nil {
		t.Fatal(err)
	}
	requireCode(t, res, 409, billingcontract.CodeSemanticsConflict)
	h.assertBalances(t, subject, "100", "100", "0", "60")

	h.resolve(t, "ce-1", captureEnvelope("ex-1", "55", "60", 1))
	divergent := captureEnvelope("ex-1", "56", "60", 1)
	res = h.resolve(t, "ce-1", divergent)
	requireCode(t, res, 409, billingcontract.CodeCaptureConflict)
	if n := h.countEffects(t, "spend_capture", "ce-1"); n != 1 {
		t.Fatalf("%d charge effects after a divergent retry, want 1", n)
	}
}

func TestAuthorizeCancelReordering(t *testing.T) {
	h := newHarness(t)
	subject := h.subject(t, 5)
	h.deposit(t, subject, "dep-1", "100", nil)

	h.authorize(t, subject, "ce-a", "10")
	requireCode(t, h.cancel(t, "ce-a"), 200, billingcontract.CodeCancelled)
	h.assertBalances(t, subject, "100", "100", "0", "0")

	requireCode(t, h.cancel(t, "ce-b"), 200, billingcontract.CodeCancelledTombstone)
	res := h.authorize(t, subject, "ce-b", "10")
	requireCode(t, res, 409, billingcontract.CodeAuthorizationCancelled)
	h.assertBalances(t, subject, "100", "100", "0", "0")

	auth, err := h.store.ReadAuthorization(context.Background(), "ce-b")
	if err != nil {
		t.Fatal(err)
	}
	if auth == nil || !auth.IsTombstone {
		t.Fatalf("ce-b = %+v, want a tombstone", auth)
	}
	if auth.State != billingcontract.AuthorizationCancelled {
		t.Fatalf("tombstone state = %s", auth.State)
	}
	if auth.WalletID != "" || len(auth.Allocations) != 0 {
		t.Fatalf("a tombstone must hold nothing, got wallet=%q allocations=%d", auth.WalletID, len(auth.Allocations))
	}

	h.authorize(t, subject, "ce-c", "10")
	h.cancel(t, "ce-c")
	requireCode(t, h.authorize(t, subject, "ce-c", "10"), 409, billingcontract.CodeAuthorizationCancelled)
}

func TestStrandResolution(t *testing.T) {
	h := newHarness(t)
	subject := h.subject(t, 6)
	h.deposit(t, subject, "dep-1", "100", nil)

	h.authorize(t, subject, "ce-1", "60")
	requireCode(t, h.strand(t, "ce-1"), 200, billingcontract.CodeStranded)
	h.assertBalances(t, subject, "100", "100", "0", "60")

	res, err := h.store.Cancel(context.Background(), billing.CancelCommand{
		ChargeEventID: "ce-1", CancelReason: "reaper",
		NonContactProof: "none", OperationEpoch: fixedNow, Now: fixedNow,
	})
	if err != nil {
		t.Fatal(err)
	}
	requireCode(t, res, 409, billingcontract.CodeStrandedNeedsResolution)
	h.assertBalances(t, subject, "100", "100", "0", "60")

	requireCode(t, h.resolve(t, "ce-1", captureEnvelope("ex-1", "30", "60", 1)), 200, billingcontract.CodeCaptured)
	h.assertBalances(t, subject, "70", "70", "0", "0")

	h.authorize(t, subject, "ce-2", "20")
	h.strand(t, "ce-2")
	res = h.resolve(t, "ce-2", releaseEnvelope("ex-2", "20", 1))
	requireCode(t, res, 200, billingcontract.CodeReleased)
	if !res.Obligations.RecordRealizedLoss.IsZero() {
		t.Fatalf("an evidence-free release booked %s of realized loss; AZ-25/AT-29 forbid recording the ceiling as loss",
			res.Obligations.RecordRealizedLoss)
	}
	if !res.Obligations.AlertPlatformLoss {
		t.Fatal("an evidence-free release must alert: it is the outcome that must be looked at rather than counted")
	}
	h.assertBalances(t, subject, "70", "70", "0", "0")
	if n := h.countEffects(t, "spend_capture", "ce-2"); n != 0 {
		t.Fatalf("a release wrote %d charge effects, want 0 (AZ-I3)", n)
	}
}

func TestFencedOutResolutionIsRefusedAndTheFenceAdvances(t *testing.T) {
	h := newHarness(t)
	subject := h.subject(t, 7)
	h.deposit(t, subject, "dep-1", "100", nil)
	h.authorize(t, subject, "ce-1", "60")

	requireCode(t, h.resolve(t, "ce-1", captureEnvelope("ex-1", "10", "60", 5)), 200, billingcontract.CodeCaptured)

	rel := releaseEnvelope("ex-1", "60", 9)
	res := h.resolve(t, "ce-1", rel)
	if res.HTTPStatus != 409 {
		t.Fatalf("release over a captured row = %d %s, want 409", res.HTTPStatus, res.Code)
	}
	auth, err := h.store.ReadAuthorization(context.Background(), "ce-1")
	if err != nil {
		t.Fatal(err)
	}
	if auth.HighestFenceSeen != 9 {
		t.Fatalf("highest_fence_seen = %d, want 9 durably recorded even though the operation was refused (AZ-22d)",
			auth.HighestFenceSeen)
	}

	mid := captureEnvelope("ex-1", "10", "60", 7)
	res = h.resolve(t, "ce-1", mid)
	requireCode(t, res, 409, billingcontract.CodeFencedOut)
}

func TestOutsideReplayHorizonRefusesCreationOnly(t *testing.T) {
	h := newHarness(t)
	subject := h.subject(t, 8)
	h.deposit(t, subject, "dep-1", "100", nil)
	stale := fixedNow.Add(-60 * 24 * time.Hour)

	res, err := h.store.Authorize(context.Background(), billing.AuthorizeCommand{
		ChargeEventID: "ce-stale", SubjectID: subject,
		MaxAmount: money.MustParse("10"), Currency: "USD", PricingVersion: "pv-1",
		OperationEpoch: stale, Now: fixedNow,
	})
	if err != nil {
		t.Fatal(err)
	}
	requireCode(t, res, 410, billingcontract.CodeOutsideReplayHorizon)
	if !res.NoStore {
		t.Fatal("a 410 must carry no-store (AZ-18b)")
	}

	h.authorize(t, subject, "ce-1", "60")
	env := captureEnvelope("ex-1", "10", "60", 1)
	h.resolve(t, "ce-1", env)
	replayed, err := h.store.Resolve(context.Background(), billing.ResolveCommand{
		ChargeEventID: "ce-1", Resolution: env, OperationEpoch: stale, Now: fixedNow,
	})
	if err != nil {
		t.Fatal(err)
	}
	if replayed.HTTPStatus != 200 {
		t.Fatalf("a stale replay of a settled capture = %d %s, want 200 (AZ-19)", replayed.HTTPStatus, replayed.Code)
	}
}

func TestAuthorizeRefusesOnDebtAndOnFreeze(t *testing.T) {
	h := newHarness(t)
	subject := h.subject(t, 9)
	h.deposit(t, subject, "dep-1", "100", nil)

	if _, err := h.store.ApplyReversal(context.Background(), billing.ReversalCommand{
		SubjectID: subject, DisputeID: "dsp-1", DepositID: "dep-1",
		Amount: money.MustParse("100"), IncurredAt: fixedNow, Now: fixedNow,
	}); err != nil {
		t.Fatal(err)
	}

	_, err := h.store.Authorize(context.Background(), billing.AuthorizeCommand{
		ChargeEventID: "ce-1", SubjectID: subject,
		MaxAmount: money.MustParse("1"), Currency: "USD", PricingVersion: "pv-1",
		OperationEpoch: fixedNow, Now: fixedNow,
	})
	pe := billing.AsProtocolError(err)
	if pe == nil || pe.Status != 403 {
		t.Fatalf("authorize on a frozen wallet = %v, want a 403-class freeze response", pe)
	}

	if _, err := h.store.SetFreeze(context.Background(), billing.FreezeCommand{
		SubjectID: subject, Freeze: false, Force: true,
		Actor: "test-operator", Reason: "pinning the 402-after-thaw refusal",
		Now: fixedNow,
	}); err != nil {
		t.Fatal(err)
	}
	_, err = h.store.Authorize(context.Background(), billing.AuthorizeCommand{
		ChargeEventID: "ce-2", SubjectID: subject,
		MaxAmount: money.MustParse("1"), Currency: "USD", PricingVersion: "pv-1",
		OperationEpoch: fixedNow, Now: fixedNow,
	})
	pe = billing.AsProtocolError(err)
	if pe == nil || pe.Status != 402 {
		t.Fatalf("authorize with outstanding debt = %v, want 402 insufficient_credit", pe)
	}
	if pe.Retryable {
		t.Fatal("a 402 is not retryable without funding; only a 503 carries Retry-After")
	}
}

func TestAuthorizeRefusesANonActiveSubject(t *testing.T) {
	for i, state := range []billing.SubjectState{
		billing.SubjectArchived, billing.SubjectPendingDelete,
		billing.SubjectDeleted, billing.SubjectMergedAway,
	} {
		h := newHarness(t)
		subject := h.subject(t, 200+i)
		h.deposit(t, subject, "dep-1", "100", nil)

		tombstoned := "NULL"
		if state.IsTerminal() {
			tombstoned = "now()"
		}
		mergedInto := "NULL"
		if state == billing.SubjectMergedAway {
			mergedInto = "'org_00000000000000fe'"
		}
		if _, err := h.rawPool(t).Exec(context.Background(),
			`UPDATE billing_subjects
			 SET state = $2, tombstoned_at = `+tombstoned+`,
			     merged_into_subject_id = `+mergedInto+`,
			     tombstone_reason = CASE WHEN $3 THEN 'test' ELSE NULL END
			 WHERE billing_subject_id = $1`,
			subject, string(state), state.IsTerminal()); err != nil {
			t.Fatalf("set subject state %s: %v", state, err)
		}

		_, err := h.store.Authorize(context.Background(), billing.AuthorizeCommand{
			ChargeEventID: "ce-1", SubjectID: subject,
			MaxAmount: money.MustParse("1"), Currency: "USD", PricingVersion: "pv-1",
			OperationEpoch: fixedNow, Now: fixedNow,
		})
		pe := billing.AsProtocolError(err)
		if pe == nil || pe.Code != billing.CodeSubjectNotAdmissible {
			t.Errorf("authorize against a %s subject = %v, want subject_not_admissible", state, pe)
		}
		h.assertBalances(t, subject, "100", "100", "0", "0")
	}
}

func TestInsufficientCreditIs402NotAPartialHold(t *testing.T) {
	h := newHarness(t)
	subject := h.subject(t, 10)
	h.deposit(t, subject, "dep-1", "5", nil)

	_, err := h.store.Authorize(context.Background(), billing.AuthorizeCommand{
		ChargeEventID: "ce-1", SubjectID: subject,
		MaxAmount: money.MustParse("10"), Currency: "USD", PricingVersion: "pv-1",
		OperationEpoch: fixedNow, Now: fixedNow,
	})
	pe := billing.AsProtocolError(err)
	if pe == nil || pe.Status != 402 {
		t.Fatalf("an unaffordable ceiling = %v, want 402", pe)
	}
	h.assertBalances(t, subject, "5", "5", "0", "0")
	if auth, aerr := h.store.ReadAuthorization(context.Background(), "ce-1"); aerr != nil || auth != nil {
		t.Fatalf("a refused authorize left a row: %+v (%v)", auth, aerr)
	}
}

func TestConcurrentAuthorizationsCannotOverCommit(t *testing.T) {
	h := newHarness(t)
	subject := h.subject(t, 11)
	h.deposit(t, subject, "dep-1", "100", nil)

	const racers = 20
	granted := make([]bool, racers)
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := 0; i < racers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			res, err := h.store.Authorize(context.Background(), billing.AuthorizeCommand{
				ChargeEventID:  "ce-race-" + itoa(i),
				SubjectID:      subject,
				MaxAmount:      money.MustParse("10"),
				Currency:       "USD",
				PricingVersion: "pv-1",
				OperationEpoch: fixedNow,
				Now:            fixedNow,
			})
			if err == nil && res.HTTPStatus == 200 {
				granted[i] = true
				return
			}
			pe := billing.AsProtocolError(err)
			if pe == nil || pe.Status != 402 {
				t.Errorf("racer %d: unexpected outcome %v / %d %s", i, pe, res.HTTPStatus, res.Code)
			}
		}(i)
	}
	close(start)
	wg.Wait()

	issued := 0
	for _, ok := range granted {
		if ok {
			issued++
		}
	}
	if issued != 10 {
		t.Fatalf("%d authorizations issued against 100 of credit at 10 each, want exactly 10", issued)
	}
	h.assertBalances(t, subject, "100", "100", "0", "100")
}

func TestExpiryDoesNotForgiveDebt(t *testing.T) {
	h := newHarness(t)
	subject := h.subject(t, 12)
	h.deposit(t, subject, "dep-0", "100", nil)
	h.authorize(t, subject, "ce-spend", "30")
	h.resolve(t, "ce-spend", captureEnvelope("ex-spend", "30", "30", 1))

	expires := fixedNow.Add(-time.Hour)
	if _, err := h.store.CreateGrant(context.Background(), billing.CreateGrantCommand{
		SubjectID: subject, SourceKey: "dep-3", Kind: billing.GrantPurchased,
		Amount: money.MustParse("25"), ExpiresAt: &expires,
		CountsAsPurchasedPrincipal: true,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.store.ApplyReversal(context.Background(), billing.ReversalCommand{
		SubjectID: subject, DisputeID: "dsp-1", DepositID: "dep-0",
		Amount: money.MustParse("100"), IncurredAt: fixedNow, Now: fixedNow,
	}); err != nil {
		t.Fatal(err)
	}
	before := h.wallet(t, subject)
	if before.OutstandingDebt != money.MustParse("30") {
		t.Fatalf("debt after the chargeback = %s, want 30 (LG-12: only the already-spent portion becomes debt)",
			before.OutstandingDebt)
	}

	lots := h.grantByKind(t, subject, billing.GrantPurchased)
	var expiring string
	for _, l := range lots {
		if l.SourceKey == "dep-3" {
			expiring = l.GrantID
		}
	}
	if _, err := h.store.ExpireGrant(context.Background(), billing.ExpireGrantCommand{
		SubjectID: subject, GrantID: expiring, Now: fixedNow,
	}); err != nil {
		t.Fatal(err)
	}
	after := h.wallet(t, subject)
	if after.OutstandingDebt != before.OutstandingDebt {
		t.Fatalf("expiry changed the debt from %s to %s; LG-15 forbids it",
			before.OutstandingDebt, after.OutstandingDebt)
	}
	h.assertInvariants(t, subject)
}

func TestExpiryIsIdempotent(t *testing.T) {
	h := newHarness(t)
	subject := h.subject(t, 13)
	expires := fixedNow.Add(-time.Hour)
	grant, err := h.store.CreateGrant(context.Background(), billing.CreateGrantCommand{
		SubjectID: subject, SourceKey: "promo-1", Kind: billing.GrantPromotional,
		Amount: money.MustParse("10"), ExpiresAt: &expires,
	})
	if err != nil {
		t.Fatal(err)
	}
	cmd := billing.ExpireGrantCommand{SubjectID: subject, GrantID: grant.GrantID, Now: fixedNow}
	if _, err := h.store.ExpireGrant(context.Background(), cmd); err != nil {
		t.Fatal(err)
	}
	h.assertBalances(t, subject, "0", "0", "0", "0")
	if _, err := h.store.ExpireGrant(context.Background(), cmd); err != nil {
		t.Fatalf("a repeated expiry must be a no-op, got %v", err)
	}
	h.assertBalances(t, subject, "0", "0", "0", "0")
	if n := h.countEffects(t, "expiry_debit", grant.GrantID); n != 1 {
		t.Fatalf("%d expiry effects, want 1", n)
	}
}

func TestExpiryRefusesALotWithLiveHolds(t *testing.T) {
	h := newHarness(t)
	subject := h.subject(t, 14)
	expires := fixedNow.Add(time.Hour)
	grant, err := h.store.CreateGrant(context.Background(), billing.CreateGrantCommand{
		SubjectID: subject, SourceKey: "promo-1", Kind: billing.GrantPromotional,
		Amount: money.MustParse("10"), ExpiresAt: &expires,
	})
	if err != nil {
		t.Fatal(err)
	}
	h.authorize(t, subject, "ce-1", "10")
	_, err = h.store.ExpireGrant(context.Background(), billing.ExpireGrantCommand{
		SubjectID: subject, GrantID: grant.GrantID, Now: fixedNow,
	})
	pe := billing.AsProtocolError(err)
	if pe == nil || pe.Status != 409 {
		t.Fatalf("expiring a held lot = %v, want 409", pe)
	}
	h.assertInvariants(t, subject)
}

func TestAllocationOrderIsDeterministicAgainstTheDatabase(t *testing.T) {
	h := newHarness(t)
	subject := h.subject(t, 15)
	expires := fixedNow.Add(24 * time.Hour)
	for i := 0; i < 6; i++ {
		if _, err := h.store.CreateGrant(context.Background(), billing.CreateGrantCommand{
			SubjectID: subject, SourceKey: "promo-" + itoa(i), Kind: billing.GrantPromotional,
			Amount: money.MustParse("1"), ExpiresAt: &expires,
		}); err != nil {
			t.Fatal(err)
		}
	}
	var firstPlan []string
	for round := 0; round < 6; round++ {
		res := h.authorize(t, subject, "ce-"+itoa(round), "3")
		plan := make([]string, 0, len(res.Allocations))
		for _, a := range res.Allocations {
			plan = append(plan, a.GrantID)
		}
		if round == 0 {
			firstPlan = plan
		} else {
			if len(plan) != len(firstPlan) {
				t.Fatalf("round %d plan length %d, want %d", round, len(plan), len(firstPlan))
			}
			for i := range plan {
				if plan[i] != firstPlan[i] {
					t.Fatalf("round %d allocated %v, round 0 allocated %v", round, plan, firstPlan)
				}
			}
		}
		h.cancel(t, "ce-"+itoa(round))
	}
	h.assertBalances(t, subject, "6", "6", "0", "0")
}

func TestGrantCreationIsIdempotentOnSourceKey(t *testing.T) {
	h := newHarness(t)
	subject := h.subject(t, 16)
	cmd := billing.CreateGrantCommand{
		SubjectID: subject, SourceKey: "promo-1", Kind: billing.GrantPromotional,
		Amount: money.MustParse("10"),
	}
	first, err := h.store.CreateGrant(context.Background(), cmd)
	if err != nil {
		t.Fatal(err)
	}
	again, err := h.store.CreateGrant(context.Background(), cmd)
	if err != nil {
		t.Fatalf("an equal re-create must return the stored lot: %v", err)
	}
	if again.GrantID != first.GrantID {
		t.Fatalf("a duplicate created a second lot: %s vs %s", again.GrantID, first.GrantID)
	}
	h.assertBalances(t, subject, "10", "10", "0", "0")

	divergent := cmd
	divergent.Amount = money.MustParse("11")
	if _, err := h.store.CreateGrant(context.Background(), divergent); err == nil {
		t.Fatal("a divergent lot under the same source_key must be refused")
	}
	h.assertBalances(t, subject, "10", "10", "0", "0")
}

func TestGrantReplayComparesTheWholeSpecification(t *testing.T) {
	h := newHarness(t)
	subject := h.subject(t, 61)
	soon := fixedNow.Add(24 * time.Hour)
	later := fixedNow.Add(240 * time.Hour)
	priority := 7

	base := billing.CreateGrantCommand{
		SubjectID: subject, SourceKey: "promo-terms", Kind: billing.GrantPromotional,
		Amount: money.MustParse("10"), ExpiresAt: &soon, SpendPriority: &priority,
		Provenance: map[string]any{"campaign": "spring"},
	}
	first, err := h.store.CreateGrant(context.Background(), base)
	if err != nil {
		t.Fatal(err)
	}
	if again, aerr := h.store.CreateGrant(context.Background(), base); aerr != nil {
		t.Fatalf("an equal re-create must return the stored lot: %v", aerr)
	} else if again.GrantID != first.GrantID {
		t.Fatalf("a duplicate created a second lot: %s vs %s", again.GrantID, first.GrantID)
	}

	otherPriority := 3
	for _, tc := range []struct {
		name   string
		mutate func(*billing.CreateGrantCommand)
	}{
		{"a different expiry", func(c *billing.CreateGrantCommand) { c.ExpiresAt = &later }},
		{"never expires", func(c *billing.CreateGrantCommand) { c.ExpiresAt = nil }},
		{"a different spend priority", func(c *billing.CreateGrantCommand) { c.SpendPriority = &otherPriority }},
		{"a refund window that was not there", func(c *billing.CreateGrantCommand) { c.RefundableUntil = &later }},
		{"different provenance", func(c *billing.CreateGrantCommand) {
			c.Provenance = map[string]any{"campaign": "autumn"}
		}},
		{"a link to an original lot", func(c *billing.CreateGrantCommand) { c.OriginalLotID = first.GrantID }},
		{"an extended-term marker", func(c *billing.CreateGrantCommand) { c.ExpiryExtended = true }},
	} {
		divergent := base
		tc.mutate(&divergent)
		_, derr := h.store.CreateGrant(context.Background(), divergent)
		if derr == nil {
			t.Errorf("%s under the same source_key was accepted as a replay", tc.name)
			continue
		}
		pe := billing.AsProtocolError(derr)
		if pe == nil || pe.Status != 409 || pe.Code != "grant_semantics_conflict" {
			t.Errorf("%s = %v, want 409 grant_semantics_conflict", tc.name, derr)
		}
	}

	lots, err := h.store.ListGrants(context.Background(), subject)
	if err != nil {
		t.Fatal(err)
	}
	if len(lots) != 1 {
		t.Fatalf("%d lots after the refusals, want 1", len(lots))
	}
	stored := lots[0]
	if stored.GrantID != first.GrantID {
		t.Errorf("stored lot changed identity: %s, want %s", stored.GrantID, first.GrantID)
	}
	if stored.ExpiresAt == nil || !stored.ExpiresAt.Equal(soon) {
		t.Errorf("stored expires_at = %v, want %v — a refused conflict must change nothing",
			stored.ExpiresAt, soon)
	}
	if stored.SpendPriority != priority {
		t.Errorf("stored spend_priority = %d, want %d", stored.SpendPriority, priority)
	}
	if stored.RefundableUntil != nil {
		t.Errorf("stored refundable_until = %v, want none", stored.RefundableUntil)
	}
	h.assertBalances(t, subject, "10", "10", "0", "0")
	h.assertInvariants(t, subject)
}

func TestGrantReplayComparesAtStoredFidelity(t *testing.T) {
	h := newHarness(t)
	subject := h.subject(t, 66)

	subMicro := time.Date(2026, 9, 1, 12, 0, 0, 123456500, time.UTC)
	cmd := billing.CreateGrantCommand{
		SubjectID: subject, SourceKey: "promo-precision", Kind: billing.GrantPromotional,
		Amount: money.MustParse("10"), ExpiresAt: &subMicro,
	}
	first, err := h.store.CreateGrant(context.Background(), cmd)
	if err != nil {
		t.Fatal(err)
	}
	if first.ExpiresAt != nil && first.ExpiresAt.Equal(subMicro) {
		t.Log("note: this database preserved sub-microsecond precision; the rounding case is not exercised")
	}
	again, err := h.store.CreateGrant(context.Background(), cmd)
	if err != nil {
		t.Fatalf("an identical retry with a sub-microsecond expiry was refused: %v — "+
			"the comparison must be made at the precision the database STORES", err)
	}
	if again.GrantID != first.GrantID {
		t.Fatalf("the retry created a second lot: %s vs %s", again.GrantID, first.GrantID)
	}

	shifted := subMicro.Add(time.Millisecond)
	divergent := cmd
	divergent.ExpiresAt = &shifted
	if _, derr := h.store.CreateGrant(context.Background(), divergent); derr == nil {
		t.Error("a genuinely different expiry was accepted as a replay")
	}

	provCmd := billing.CreateGrantCommand{
		SubjectID: subject, SourceKey: "promo-bignum", Kind: billing.GrantPromotional,
		Amount:     money.MustParse("10"),
		Provenance: map[string]any{"external_ref": json.Number("9007199254740992")},
	}
	if _, err := h.store.CreateGrant(context.Background(), provCmd); err != nil {
		t.Fatal(err)
	}
	if _, err := h.store.CreateGrant(context.Background(), provCmd); err != nil {
		t.Fatalf("an identical provenance retry was refused: %v", err)
	}
	collided := provCmd
	collided.Provenance = map[string]any{"external_ref": json.Number("9007199254740993")}
	if _, err := h.store.CreateGrant(context.Background(), collided); err == nil {
		t.Error("two provenance values that differ only past 2^53 compared EQUAL; " +
			"a float64 round trip collapses them and turns an LG-7 conflict into a false replay")
	}

	ordered := billing.CreateGrantCommand{
		SubjectID: subject, SourceKey: "promo-order", Kind: billing.GrantPromotional,
		Amount:     money.MustParse("10"),
		Provenance: map[string]any{"a": "1", "b": "2", "c": "3"},
	}
	if _, err := h.store.CreateGrant(context.Background(), ordered); err != nil {
		t.Fatal(err)
	}
	reordered := ordered
	reordered.Provenance = map[string]any{"c": "3", "b": "2", "a": "1"}
	if _, err := h.store.CreateGrant(context.Background(), reordered); err != nil {
		t.Errorf("a replay whose provenance keys were written in a different order was refused: %v", err)
	}
	h.assertInvariants(t, subject)
}

func TestGrantReplayComparesTheAggregateMovement(t *testing.T) {
	h := newHarness(t)
	subject := h.subject(t, 67)

	cmd := billing.CreateGrantCommand{
		SubjectID: subject, SourceKey: "purchase-1", Kind: billing.GrantPurchased,
		Amount: money.MustParse("10"), CountsAsPurchasedPrincipal: true,
	}
	if _, err := h.store.CreateGrant(context.Background(), cmd); err != nil {
		t.Fatal(err)
	}
	if w := h.wallet(t, subject); w.PurchasedPrincipal != money.MustParse("10").String() {
		t.Fatalf("purchased_principal = %s, want 10", w.PurchasedPrincipal)
	}
	if _, err := h.store.CreateGrant(context.Background(), cmd); err != nil {
		t.Fatalf("an equal retry was refused: %v", err)
	}
	if w := h.wallet(t, subject); w.PurchasedPrincipal != money.MustParse("10").String() {
		t.Fatalf("a replay moved purchased_principal to %s; it must move once", w.PurchasedPrincipal)
	}

	flipped := cmd
	flipped.CountsAsPurchasedPrincipal = false
	_, err := h.store.CreateGrant(context.Background(), flipped)
	pe := billing.AsProtocolError(err)
	if pe == nil || pe.Status != 409 || pe.Code != "grant_semantics_conflict" {
		t.Fatalf("a retry asserting a DIFFERENT aggregate movement = %v, want 409 "+
			"grant_semantics_conflict (LG-7: an unequal core is a conflict)", err)
	}
	if w := h.wallet(t, subject); w.PurchasedPrincipal != money.MustParse("10").String() {
		t.Fatalf("the refusal moved purchased_principal to %s", w.PurchasedPrincipal)
	}
	h.assertInvariants(t, subject)
}

func TestConcurrentGrantCreationUnderOneSourceKey(t *testing.T) {
	h := newHarness(t)
	subject := h.subject(t, 64)

	const racers = 12
	cmd := billing.CreateGrantCommand{
		SubjectID: subject, SourceKey: "promo-raced", Kind: billing.GrantPromotional,
		Amount: money.MustParse("10"),
	}
	ids := make([]string, racers)
	errs := make([]error, racers)
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := 0; i < racers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			g, err := h.store.CreateGrant(context.Background(), cmd)
			ids[i], errs[i] = g.GrantID, err
		}(i)
	}
	close(start)
	wg.Wait()

	for i := range errs {
		if errs[i] != nil {
			t.Fatalf("racer %d: %v — a concurrent equal create is a replay, not an error", i, errs[i])
		}
		if ids[i] != ids[0] {
			t.Fatalf("racer %d got lot %s, racer 0 got %s — one source_key named two lots",
				i, ids[i], ids[0])
		}
	}
	if n := h.countEffects(t, "deposit_credit", "promo-raced"); n != 1 {
		t.Fatalf("%d effects for one raced source_key, want 1 (LG-7)", n)
	}
	h.assertBalances(t, subject, "10", "10", "0", "0")
	h.assertInvariants(t, subject)

	other := h.subject(t, 65)
	type outcome struct {
		err error
	}
	results := make([]outcome, 2)
	wg = sync.WaitGroup{}
	start = make(chan struct{})
	for i, subj := range []string{subject, other} {
		wg.Add(1)
		go func(i int, subj string) {
			defer wg.Done()
			<-start
			_, err := h.store.CreateGrant(context.Background(), billing.CreateGrantCommand{
				SubjectID: subj, SourceKey: "promo-crosswallet",
				Kind: billing.GrantPromotional, Amount: money.MustParse("5"),
			})
			results[i] = outcome{err}
		}(i, subj)
	}
	close(start)
	wg.Wait()

	winners, refused := 0, 0
	for _, r := range results {
		switch r.err {
		case nil:
			winners++
		default:
			pe := billing.AsProtocolError(r.err)
			if pe == nil || pe.Status != 409 || pe.Code != "grant_semantics_conflict" {
				t.Fatalf("the losing side got %v, want 409 grant_semantics_conflict "+
					"(an opaque ErrInternal is the bug this replaces)", r.err)
			}
			refused++
		}
	}
	if winners != 1 || refused != 1 {
		t.Fatalf("%d winners and %d refusals, want exactly one of each", winners, refused)
	}
	if n := h.countEffects(t, "deposit_credit", "promo-crosswallet"); n != 1 {
		t.Fatalf("%d effects for the cross-wallet source_key, want 1", n)
	}
	h.assertInvariants(t, subject)
	h.assertInvariants(t, other)
}

func TestExpiryDefersToARefundReservation(t *testing.T) {
	h := newHarness(t)
	subject := h.subject(t, 62)
	expires := fixedNow.Add(-time.Hour)
	grant, err := h.store.CreateGrant(context.Background(), billing.CreateGrantCommand{
		SubjectID: subject, SourceKey: "promo-reserved", Kind: billing.GrantPromotional,
		Amount: money.MustParse("10"), ExpiresAt: &expires,
	})
	if err != nil {
		t.Fatal(err)
	}

	setReservation := func(state, reservedRefunds string) {
		t.Helper()
		if _, err := h.rawPool(t).Exec(context.Background(),
			`UPDATE credit_grants SET refund_reservation_state = $2 WHERE grant_id = $1`,
			grant.GrantID, state); err != nil {
			t.Fatal(err)
		}
		if _, err := h.rawPool(t).Exec(context.Background(),
			`UPDATE wallets SET reserved_refunds = $2::numeric WHERE org_public_id = $1`,
			subject, reservedRefunds); err != nil {
			t.Fatal(err)
		}
	}
	setReservation("REFUND_PENDING", "10")

	cmd := billing.ExpireGrantCommand{SubjectID: subject, GrantID: grant.GrantID, Now: fixedNow}
	_, err = h.store.ExpireGrant(context.Background(), cmd)
	pe := billing.AsProtocolError(err)
	if pe == nil || pe.Status != 409 {
		t.Fatalf("expiring a REFUND_PENDING lot = %v, want 409", err)
	}

	if n := h.countEffects(t, "expiry_debit", grant.GrantID); n != 0 {
		t.Fatalf("%d expiry effects while deferred, want 0: a recorded deferral burns the "+
			"('expiry_debit', grant_id) key and the remainder can never expire", n)
	}
	h.assertBalances(t, subject, "10", "10", "0", "0")
	h.assertInvariants(t, subject)

	setReservation("NONE", "0")
	if _, err := h.store.ExpireGrant(context.Background(), cmd); err != nil {
		t.Fatalf("expiry after the reservation cleared: %v", err)
	}
	h.assertBalances(t, subject, "0", "0", "0", "0")
	if n := h.countEffects(t, "expiry_debit", grant.GrantID); n != 1 {
		t.Fatalf("%d expiry effects after the reservation cleared, want 1", n)
	}
	h.assertInvariants(t, subject)
}

func TestStatusReadTakesNoRowLock(t *testing.T) {
	h := newHarness(t)
	subject := h.subject(t, 63)
	h.deposit(t, subject, "dep-1", "100", nil)
	h.authorize(t, subject, "ce-lock", "10")

	pool := h.rawPool(t)
	tx, err := pool.Begin(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	if _, err := tx.Exec(context.Background(),
		`SELECT 1 FROM credit_authorizations WHERE charge_event_id = $1 FOR UPDATE`, "ce-lock"); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	auth, err := h.store.ReadAuthorization(ctx, "ce-lock")
	if err != nil {
		t.Fatalf("status read blocked behind an in-flight money mutation: %v", err)
	}
	if auth == nil || auth.State != billingcontract.AuthorizationActive {
		t.Fatalf("status read returned %+v, want the ACTIVE row", auth)
	}
	if len(auth.Allocations) == 0 {
		t.Error("status read lost the allocations the handler renders as `held`")
	}
}

func TestResolutionMustMatchTheAuthorizationsUnitAndPriceBook(t *testing.T) {
	for _, tc := range []struct {
		name   string
		mutate func(*billing.Resolution)
	}{
		{"currency", func(r *billing.Resolution) { r.Currency = "EUR" }},
		{"pricing version", func(r *billing.Resolution) { r.PricingVersion = "pv-2" }},
	} {
		h := newHarness(t)
		subject := h.subject(t, 40)
		h.deposit(t, subject, "dep-1", "100", nil)
		h.authorize(t, subject, "ce-1", "60")

		env := captureEnvelope("ex-1", "55", "60", 1)
		tc.mutate(&env)
		res := h.resolve(t, "ce-1", env)
		if res.HTTPStatus != 409 {
			t.Errorf("%s mismatch = %d %s, want 409", tc.name, res.HTTPStatus, res.Code)
		}
		if res.State != billingcontract.AuthorizationActive {
			t.Errorf("%s mismatch moved the state to %s", tc.name, res.State)
		}
		if n := h.countEffects(t, "spend_capture", "ce-1"); n != 0 {
			t.Errorf("%s mismatch wrote %d charge effects", tc.name, n)
		}
		h.assertBalances(t, subject, "100", "100", "0", "60")
	}
}

func TestARefusedResolutionReturnsNoObligations(t *testing.T) {
	h := newHarness(t)
	subject := h.subject(t, 41)
	h.deposit(t, subject, "dep-1", "100", nil)
	h.authorize(t, subject, "ce-1", "10")

	env := billing.Resolution{
		Kind:                    billingcontract.ResolutionCapture,
		ExecutionID:             "ex-1",
		Currency:                "USD",
		PricingVersion:          "pv-1",
		SettlementPolicyVersion: "sp-1",
		RatedActualKnown:        true,
		RatedActual:             money.MustParse("25"),
		CustomerCharge:          money.MustParse("20"),
		AuthorizedAmount:        money.MustParse("20"),
		LossKind:                billingcontract.LossRealized,
		LossAmount:              money.MustParse("5"),
		FenceToken:              1,
		OccurredAt:              fixedNow,
	}
	res := h.resolve(t, "ce-1", env)
	if res.HTTPStatus != 409 {
		t.Fatalf("status = %d %s, want 409", res.HTTPStatus, res.Code)
	}
	if res.Code != billingcontract.CodeCaptureExceedsAuthorized {
		t.Fatalf("code = %s, want capture_exceeds_authorization: an overcharge is primarily an "+
			"overcharge, and that is the code the breaker keys on", res.Code)
	}
	if res.Obligations.Any() {
		t.Fatalf("a refused settlement returned obligations %+v; nothing was discharged, so nothing is owed",
			res.Obligations)
	}
	h.assertBalances(t, subject, "100", "100", "0", "10")
}

func TestZeroChargeCaptureIsRefusedAndReleaseIsTheAnswer(t *testing.T) {
	h := newHarness(t)
	subject := h.subject(t, 42)
	h.deposit(t, subject, "dep-1", "100", nil)
	h.authorize(t, subject, "ce-1", "10")

	zero := captureEnvelope("ex-1", "0", "10", 1)
	res := h.resolve(t, "ce-1", zero)
	if res.HTTPStatus != 422 || res.Code != billingcontract.CodeNoncanonicalPayload {
		t.Fatalf("a zero-charge capture = %d %s, want 422 noncanonical_payload", res.HTTPStatus, res.Code)
	}
	h.assertBalances(t, subject, "100", "100", "0", "10")

	free := billing.Resolution{
		Kind:                    billingcontract.ResolutionRelease,
		ExecutionID:             "ex-1",
		Currency:                "USD",
		PricingVersion:          "pv-1",
		SettlementPolicyVersion: "sp-1",
		ReleaseReason:           "provider reported a free interaction",
		EvidenceKind:            billingcontract.EvidenceAuthoritative,
		RatedActualKnown:        true,
		RatedActual:             money.Zero,
		AuthorizedAmount:        money.MustParse("10"),
		LossKind:                billingcontract.LossNone,
		FenceToken:              1,
		OccurredAt:              fixedNow,
	}
	requireCode(t, h.resolve(t, "ce-1", free), 200, billingcontract.CodeReleased)
	h.assertBalances(t, subject, "100", "100", "0", "0")
	if n := h.countEffects(t, "spend_capture", "ce-1"); n != 0 {
		t.Fatalf("%d charge effects for a free interaction, want 0 (AZ-I3)", n)
	}
}

func TestOneChargeEffectPerChargeEvent(t *testing.T) {
	h := newHarness(t)
	subject := h.subject(t, 43)
	h.deposit(t, subject, "dep-1", "100", nil)
	h.authorize(t, subject, "ce-1", "60")
	h.resolve(t, "ce-1", captureEnvelope("ex-1", "10", "60", 1))
	w := h.wallet(t, subject)

	_, err := h.rawPool(t).Exec(context.Background(), `
INSERT INTO ledger_effects (effect_id, wallet_id, org_public_id, effect_type, source_id, amount, linked_charge_event_id)
VALUES (gen_random_uuid(), $1, $2, 'spend_capture', 'a-different-source-id', -10, 'ce-1')`,
		w.WalletID, subject)
	if err == nil {
		t.Fatal("a second primary charge effect for one charge_event_id must be refused (AZ-I2)")
	}
}

func TestAnEffectWithNoLotFailsClosed(t *testing.T) {
	h := newHarness(t)
	subject := h.subject(t, 30)
	w := h.wallet(t, subject)

	if _, err := h.rawPool(t).Exec(context.Background(), `
INSERT INTO ledger_effects (effect_id, wallet_id, org_public_id, effect_type, source_id, amount)
VALUES (gen_random_uuid(), $1, $2, 'deposit_credit', 'orphan-1', 5)`,
		w.WalletID, subject); err != nil {
		t.Fatalf("plant orphan effect: %v", err)
	}

	_, err := h.store.CreateGrant(context.Background(), billing.CreateGrantCommand{
		SubjectID: subject, SourceKey: "orphan-1", Kind: billing.GrantPromotional,
		Amount: money.MustParse("5"),
	})
	pe := billing.AsProtocolError(err)
	if pe == nil || pe.Rule != "LG-20a" {
		t.Fatalf("creating a lot over an orphaned effect = %v, want an LG-20a invariant failure", pe)
	}
	if !errors.Is(err, billing.ErrInvariantViolation) {
		t.Fatal("the failure must wrap ErrInvariantViolation so a reconciliation job can find it")
	}
	lots, lerr := h.store.ListGrants(context.Background(), subject)
	if lerr != nil {
		t.Fatal(lerr)
	}
	if len(lots) != 0 {
		t.Fatalf("%d lots exist, want 0: the refusal must not have created one", len(lots))
	}
}

func TestNonRefundableKindsRefuseARefundWindow(t *testing.T) {
	h := newHarness(t)
	subject := h.subject(t, 17)
	until := fixedNow.Add(24 * time.Hour)
	for _, kind := range []billing.GrantKind{
		billing.GrantCorrectionCredit, billing.GrantDebtRepaymentRestoration,
		billing.GrantMergeTransfer, billing.GrantManualCredit,
	} {
		_, err := h.store.CreateGrant(context.Background(), billing.CreateGrantCommand{
			SubjectID: subject, SourceKey: "x-" + string(kind), Kind: kind,
			Amount: money.MustParse("1"), RefundableUntil: &until,
		})
		if err == nil {
			t.Errorf("%s accepted a refund window", kind)
		}
	}
}
