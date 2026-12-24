package ledger

import (
	"context"
	"math/rand"
	"sync"
	"testing"
	"time"

	"tokevo/billing/internal/domain/billing"
	"tokevo/billing/internal/domain/money"
	"tokevo/contract/billingcontract"
)

func TestExample1PartialSpendChargeback(t *testing.T) {
	h := newHarness(t)
	subject := h.subject(t, 101)

	h.deposit(t, subject, "dep-1", "100", nil)
	h.assertBalances(t, subject, "100", "100", "0", "0")

	h.authorize(t, subject, "ce-1", "30")
	h.resolve(t, "ce-1", captureEnvelope("ex-1", "30", "30", 1))
	h.assertBalances(t, subject, "70", "70", "0", "0")

	res, err := h.store.ApplyReversal(context.Background(), billing.ReversalCommand{
		SubjectID: subject, DisputeID: "dsp-1", DepositID: "dep-1",
		Amount: money.MustParse("100"), IncurredAt: fixedNow, Now: fixedNow,
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.Revoked != money.MustParse("70") {
		t.Fatalf("revoked %s, want 70 (the deposit's own unspent value)", res.Revoked)
	}
	if res.DebtCreated != money.MustParse("30") {
		t.Fatalf("debt created %s, want 30 (only the already-spent portion)", res.DebtCreated)
	}
	h.assertBalances(t, subject, "-30", "0", "30", "0")

	w := h.wallet(t, subject)
	if !w.Frozen() {
		t.Fatal("a chargeback must freeze the wallet")
	}
	if w.FreezeEpoch == 0 {
		t.Fatal("a freeze must bump freeze_epoch (AZ-34), or outstanding status leases stay valid")
	}
	avail, _ := w.Available()
	if !avail.IsZero() {
		t.Fatalf("available = %s, want 0", avail)
	}
}

func TestExample2DepositAfterDebt(t *testing.T) {
	h := newHarness(t)
	subject := h.subject(t, 102)
	h.deposit(t, subject, "dep-1", "100", nil)
	h.authorize(t, subject, "ce-1", "30")
	h.resolve(t, "ce-1", captureEnvelope("ex-1", "30", "30", 1))
	if _, err := h.store.ApplyReversal(context.Background(), billing.ReversalCommand{
		SubjectID: subject, DisputeID: "dsp-1", DepositID: "dep-1",
		Amount: money.MustParse("100"), IncurredAt: fixedNow, Now: fixedNow,
	}); err != nil {
		t.Fatal(err)
	}
	h.assertBalances(t, subject, "-30", "0", "30", "0")

	refundable := fixedNow.Add(24 * time.Hour)
	res := h.deposit(t, subject, "dep-2", "50", &refundable)
	if res.DebtRepaid != money.MustParse("30") || res.Spendable != money.MustParse("20") {
		t.Fatalf("split = %s / %s, want 30 / 20", res.DebtRepaid, res.Spendable)
	}
	h.assertBalances(t, subject, "20", "20", "0", "0")

	if n := h.countEffects(t, "debt_repayment", "dep-2"); n != 1 {
		t.Fatalf("%d debt_repayment effects for dep-2, want 1", n)
	}
	if n := h.countEffects(t, "deposit_credit", "dep-2"); n != 1 {
		t.Fatalf("%d deposit_credit effects for dep-2, want 1", n)
	}

	lots := h.grantByKind(t, subject, billing.GrantPurchased)
	var dep2Lot billing.Grant
	for _, l := range lots {
		if l.SourceKey == "dep-2" {
			dep2Lot = l
		}
	}
	if dep2Lot.GrantID == "" {
		t.Fatal("no lot for dep-2")
	}
	failed := billing.CheckRefundEligibility(billing.RefundRequest{
		Now:                     fixedNow,
		Lot:                     dep2Lot,
		RequestedAmount:         dep2Lot.Remaining,
		DepositDebtRepaidAmount: res.DebtRepaid,
	})
	if !containsString(failed, billingcontract.RefundR8NoDebtRepayment) {
		t.Fatalf("dep-2 must be refund-ineligible (LG-23), failed conditions = %v", failed)
	}

	if w := h.wallet(t, subject); w.PurchasedPrincipal != money.MustParse("150").String() {
		t.Fatalf("purchased_principal = %s, want 150", w.PurchasedPrincipal)
	}
}

func TestDebtOnlyDepositReplayDoesNotMintCredit(t *testing.T) {
	h := newHarness(t)
	subject := h.subject(t, 120)

	h.deposit(t, subject, "dep-1", "100", nil)
	h.authorize(t, subject, "ce-1", "100")
	h.resolve(t, "ce-1", captureEnvelope("ex-1", "100", "100", 1))
	if _, err := h.store.ApplyReversal(context.Background(), billing.ReversalCommand{
		SubjectID: subject, DisputeID: "dsp-1", DepositID: "dep-1",
		Amount: money.MustParse("100"), IncurredAt: fixedNow, Now: fixedNow,
	}); err != nil {
		t.Fatal(err)
	}
	h.assertBalances(t, subject, "-100", "0", "100", "0")

	cmd := CreditDepositCommand{
		SubjectID: subject, DepositID: "dep-2",
		Principal: money.MustParse("100"), Now: fixedNow,
	}
	first, err := h.store.CreditDeposit(context.Background(), cmd)
	if err != nil {
		t.Fatal(err)
	}
	if first.DebtRepaid != money.MustParse("100") || !first.Spendable.IsZero() {
		t.Fatalf("first delivery split = %s / %s, want 100 / 0", first.DebtRepaid, first.Spendable)
	}
	h.assertBalances(t, subject, "0", "0", "0", "0")

	replay, err := h.store.CreditDeposit(context.Background(), cmd)
	if err != nil {
		t.Fatal(err)
	}
	if !replay.Duplicate {
		t.Fatal("the retry must report itself as a duplicate")
	}
	if replay.DebtRepaid != money.MustParse("100") || !replay.Spendable.IsZero() {
		t.Fatalf("the retry reported a DIFFERENT split (%s / %s); it must answer with the stored one",
			replay.DebtRepaid, replay.Spendable)
	}
	h.assertBalances(t, subject, "0", "0", "0", "0")
	if n := h.countEffects(t, "deposit_credit", "dep-2"); n != 0 {
		t.Fatalf("%d deposit_credit effects for a debt-only deposit, want 0", n)
	}
	if lots := h.grantByKind(t, subject, billing.GrantPurchased); len(lots) != 1 {
		t.Fatalf("%d purchased lots exist, want 1 (only dep-1's, now empty)", len(lots))
	}
	if w := h.wallet(t, subject); w.PurchasedPrincipal != money.MustParse("200").String() {
		t.Fatalf("purchased_principal = %s, want 200 (100 + 100, counted once)", w.PurchasedPrincipal)
	}
}

func TestCompensationIsBoundToItsOwnWallet(t *testing.T) {
	h := newHarness(t)
	victim := h.subject(t, 121)
	attacker := h.subject(t, 122)

	h.deposit(t, victim, "dep-1", "100", nil)
	if _, err := h.store.ApplyReversal(context.Background(), billing.ReversalCommand{
		SubjectID: victim, DisputeID: "dsp-1", DepositID: "dep-1",
		Amount: money.MustParse("100"), IncurredAt: fixedNow, Now: fixedNow,
	}); err != nil {
		t.Fatal(err)
	}
	before := h.wallet(t, attacker)

	_, err := h.store.CompensateReversal(context.Background(), CompensateReversalCommand{
		SubjectID: attacker, DisputeID: "dsp-1", Now: fixedNow,
	})
	pe := billing.AsProtocolError(err)
	if pe == nil || pe.Code != "unknown_reversal" {
		t.Fatalf("compensating another subject's dispute = %v, want unknown_reversal", pe)
	}
	after := h.wallet(t, attacker)
	if after.LedgerBalance != before.LedgerBalance || after.GrantRemainingTotal != before.GrantRemainingTotal {
		t.Fatalf("the attacker's wallet moved from %s/%s to %s/%s",
			before.LedgerBalance, before.GrantRemainingTotal,
			after.LedgerBalance, after.GrantRemainingTotal)
	}
	h.assertInvariants(t, attacker)
	h.assertInvariants(t, victim)

	if _, err := h.store.CompensateReversal(context.Background(), CompensateReversalCommand{
		SubjectID: victim, DisputeID: "dsp-1", Now: fixedNow,
	}); err != nil {
		t.Fatalf("the owning subject must still be able to compensate: %v", err)
	}
	h.assertBalances(t, victim, "100", "100", "0", "0")
}

func TestReversalDoesNotRevokeARestitutionLot(t *testing.T) {
	h := newHarness(t)
	subject := h.subject(t, 123)

	h.deposit(t, subject, "dep-1", "100", nil)
	h.authorize(t, subject, "ce-1", "100")
	h.resolve(t, "ce-1", captureEnvelope("ex-1", "100", "100", 1))
	if _, err := h.store.ApplyReversal(context.Background(), billing.ReversalCommand{
		SubjectID: subject, DisputeID: "dsp-1", DepositID: "dep-1",
		Amount: money.MustParse("100"), IncurredAt: fixedNow, Now: fixedNow,
	}); err != nil {
		t.Fatal(err)
	}
	depExpiry := fixedNow.Add(90 * 24 * time.Hour)
	if _, err := h.store.CreditDeposit(context.Background(), CreditDepositCommand{
		SubjectID: subject, DepositID: "dep-2", Principal: money.MustParse("100"),
		ExpiresAt: &depExpiry, Now: fixedNow,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.store.CompensateReversal(context.Background(), CompensateReversalCommand{
		SubjectID: subject, DisputeID: "dsp-1", Now: fixedNow,
	}); err != nil {
		t.Fatal(err)
	}
	restitutions := h.grantByKind(t, subject, billing.GrantDebtRepaymentRestoration)
	if len(restitutions) != 1 || restitutions[0].Remaining != money.MustParse("100") {
		t.Fatalf("restitution lots = %+v, want one of 100", restitutions)
	}

	if _, err := h.store.ApplyReversal(context.Background(), billing.ReversalCommand{
		SubjectID: subject, DisputeID: "dsp-2", DepositID: "dep-2",
		Amount: money.MustParse("100"), IncurredAt: fixedNow.Add(time.Hour), Now: fixedNow,
	}); err != nil {
		t.Fatal(err)
	}
	restitutions = h.grantByKind(t, subject, billing.GrantDebtRepaymentRestoration)
	if len(restitutions) != 1 {
		t.Fatalf("%d restitution lots after the second reversal", len(restitutions))
	}
	if restitutions[0].RevocationAllocations.IsPositive() {
		t.Fatalf("the restitution lot was revoked by %s; LG-12 scopes a reversal to the deposit's OWN lots",
			restitutions[0].RevocationAllocations)
	}
	h.assertInvariants(t, subject)
}

func TestReversalReplayWithADifferentIncurredAtIsRefused(t *testing.T) {
	h := newHarness(t)
	subject := h.subject(t, 124)
	h.deposit(t, subject, "dep-1", "100", nil)
	h.authorize(t, subject, "ce-1", "60")
	h.resolve(t, "ce-1", captureEnvelope("ex-1", "60", "60", 1))

	apply := func(incurredAt time.Time) error {
		_, err := h.store.ApplyReversal(context.Background(), billing.ReversalCommand{
			SubjectID: subject, DisputeID: "dsp-1", DepositID: "dep-1",
			Amount: money.MustParse("100"), IncurredAt: incurredAt, Now: fixedNow,
		})
		return err
	}
	if err := apply(fixedNow); err != nil {
		t.Fatal(err)
	}
	if err := apply(fixedNow); err != nil {
		t.Fatalf("an identical retry must be a no-op: %v", err)
	}
	err := apply(fixedNow.Add(48 * time.Hour))
	pe := billing.AsProtocolError(err)
	if pe == nil || pe.Code != "reversal_semantics_conflict" {
		t.Fatalf("a retry with a different incurred_at = %v, want reversal_semantics_conflict", pe)
	}
	h.assertInvariants(t, subject)
}

func TestExample3aDisputeWonBeforeRepayment(t *testing.T) {
	h := newHarness(t)
	subject := h.subject(t, 103)
	h.deposit(t, subject, "dep-1", "100", nil)
	h.authorize(t, subject, "ce-1", "30")
	h.resolve(t, "ce-1", captureEnvelope("ex-1", "30", "30", 1))
	if _, err := h.store.ApplyReversal(context.Background(), billing.ReversalCommand{
		SubjectID: subject, DisputeID: "dsp-1", DepositID: "dep-1",
		Amount: money.MustParse("100"), IncurredAt: fixedNow, Now: fixedNow,
	}); err != nil {
		t.Fatal(err)
	}

	res, err := h.store.CompensateReversal(context.Background(), CompensateReversalCommand{
		SubjectID: subject, DisputeID: "dsp-1", Now: fixedNow,
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.RestoredInPlace != money.MustParse("70") {
		t.Fatalf("restored in place = %s, want the EXACT revocation of 70 (LG-I9)", res.RestoredInPlace)
	}
	if res.DebtReduced != money.MustParse("30") {
		t.Fatalf("debt reduced = %s, want 30", res.DebtReduced)
	}
	if len(res.Restitutions) != 0 {
		t.Fatalf("nothing was repaid, so no restitution grant is owed; got %d", len(res.Restitutions))
	}
	h.assertBalances(t, subject, "70", "70", "0", "0")
	if w := h.wallet(t, subject); w.Frozen() {
		t.Fatal("a won dispute must clear the freeze")
	}
	if n := h.countEffects(t, "reversal_compensation", "dsp-1"); n != 1 {
		t.Fatalf("%d compensation effects, want 1", n)
	}
}

func TestExample3bDisputeWonAfterRepayment(t *testing.T) {
	h := newHarness(t)
	subject := h.subject(t, 104)
	h.deposit(t, subject, "dep-1", "100", nil)
	h.authorize(t, subject, "ce-1", "30")
	h.resolve(t, "ce-1", captureEnvelope("ex-1", "30", "30", 1))
	if _, err := h.store.ApplyReversal(context.Background(), billing.ReversalCommand{
		SubjectID: subject, DisputeID: "dsp-1", DepositID: "dep-1",
		Amount: money.MustParse("100"), IncurredAt: fixedNow, Now: fixedNow,
	}); err != nil {
		t.Fatal(err)
	}
	depExpiry := fixedNow.Add(90 * 24 * time.Hour)
	if _, err := h.store.CreditDeposit(context.Background(), CreditDepositCommand{
		SubjectID: subject, DepositID: "dep-2", Principal: money.MustParse("50"),
		ExpiresAt: &depExpiry, Now: fixedNow,
	}); err != nil {
		t.Fatal(err)
	}
	h.assertBalances(t, subject, "20", "20", "0", "0")

	res, err := h.store.CompensateReversal(context.Background(), CompensateReversalCommand{
		SubjectID: subject, DisputeID: "dsp-1", Now: fixedNow,
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.RestoredInPlace != money.MustParse("70") {
		t.Fatalf("restored in place = %s, want 70", res.RestoredInPlace)
	}
	if !res.DebtReduced.IsZero() {
		t.Fatalf("debt reduced = %s, want 0: the obligation was already repaid, so reducing it again would drive the account negative", res.DebtReduced)
	}
	if len(res.Restitutions) != 1 {
		t.Fatalf("%d restitution grants, want exactly one per repayment record (LG-13 step 4)", len(res.Restitutions))
	}
	h.assertBalances(t, subject, "120", "120", "0", "0")

	restitutions := h.grantByKind(t, subject, billing.GrantDebtRepaymentRestoration)
	if len(restitutions) != 1 {
		t.Fatalf("%d restitution lots", len(restitutions))
	}
	r := restitutions[0]
	if r.Original != money.MustParse("30") {
		t.Fatalf("restitution amount = %s, want the repaid 30", r.Original)
	}
	if r.RefundableUntil != nil {
		t.Fatal("a restitution is not an unused purchase, so the 24h window must not apply (LG-13)")
	}
	if r.ExpiresAt == nil || !r.ExpiresAt.Equal(depExpiry) {
		t.Fatalf("restitution expires_at = %v, want the repaying deposit's snapshotted %v", r.ExpiresAt, depExpiry)
	}
	if r.ExpiryExtended {
		t.Fatal("a future term is preserved exactly, so it must not be marked extended")
	}
	for _, key := range []string{"dispute_id", "obligation_id", "deposit_id"} {
		if _, ok := r.Provenance[key]; !ok {
			t.Errorf("the restitution provenance triple is missing %q (LG-13c)", key)
		}
	}
}

func TestRestitutionWithAnElapsedTermIsExtended(t *testing.T) {
	h := newHarness(t)
	subject := h.subject(t, 105)
	h.deposit(t, subject, "dep-1", "100", nil)
	h.authorize(t, subject, "ce-1", "30")
	h.resolve(t, "ce-1", captureEnvelope("ex-1", "30", "30", 1))
	if _, err := h.store.ApplyReversal(context.Background(), billing.ReversalCommand{
		SubjectID: subject, DisputeID: "dsp-1", DepositID: "dep-1",
		Amount: money.MustParse("100"), IncurredAt: fixedNow, Now: fixedNow,
	}); err != nil {
		t.Fatal(err)
	}
	elapsed := fixedNow.Add(-time.Hour)
	if _, err := h.store.CreditDeposit(context.Background(), CreditDepositCommand{
		SubjectID: subject, DepositID: "dep-2", Principal: money.MustParse("30"),
		ExpiresAt: &elapsed, Now: fixedNow,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.store.CompensateReversal(context.Background(), CompensateReversalCommand{
		SubjectID: subject, DisputeID: "dsp-1", Now: fixedNow,
	}); err != nil {
		t.Fatal(err)
	}
	lots := h.grantByKind(t, subject, billing.GrantDebtRepaymentRestoration)
	if len(lots) != 1 {
		t.Fatalf("%d restitution lots", len(lots))
	}
	r := lots[0]
	if !r.ExpiryExtended {
		t.Fatal("an already-elapsed term must be replaced AND recorded as extended (LG-13a)")
	}
	if r.ExpiresAt == nil || !r.ExpiresAt.After(fixedNow) {
		t.Fatalf("restitution expires_at = %v, want a future instant (LG-13d)", r.ExpiresAt)
	}
}

func TestCompensationIsIdempotent(t *testing.T) {
	h := newHarness(t)
	subject := h.subject(t, 106)
	h.deposit(t, subject, "dep-1", "100", nil)
	if _, err := h.store.ApplyReversal(context.Background(), billing.ReversalCommand{
		SubjectID: subject, DisputeID: "dsp-1", DepositID: "dep-1",
		Amount: money.MustParse("100"), IncurredAt: fixedNow, Now: fixedNow,
	}); err != nil {
		t.Fatal(err)
	}
	cmd := CompensateReversalCommand{SubjectID: subject, DisputeID: "dsp-1", Now: fixedNow}
	if _, err := h.store.CompensateReversal(context.Background(), cmd); err != nil {
		t.Fatal(err)
	}
	h.assertBalances(t, subject, "100", "100", "0", "0")
	again, err := h.store.CompensateReversal(context.Background(), cmd)
	if err != nil {
		t.Fatal(err)
	}
	if !again.Duplicate {
		t.Fatal("a repeated compensation must report itself as a duplicate")
	}
	h.assertBalances(t, subject, "100", "100", "0", "0")
}

func TestExample5DownwardCorrectionRestoresTheOriginalLots(t *testing.T) {
	h := newHarness(t)
	subject := h.subject(t, 107)
	earlier := fixedNow.Add(24 * time.Hour)
	later := fixedNow.Add(48 * time.Hour)
	if _, err := h.store.CreditDeposit(context.Background(), CreditDepositCommand{
		SubjectID: subject, DepositID: "dep-4", Principal: money.MustParse("40"),
		ExpiresAt: &earlier, Now: fixedNow,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.store.CreditDeposit(context.Background(), CreditDepositCommand{
		SubjectID: subject, DepositID: "dep-5", Principal: money.MustParse("100"),
		ExpiresAt: &later, Now: fixedNow,
	}); err != nil {
		t.Fatal(err)
	}
	h.assertBalances(t, subject, "140", "140", "0", "0")

	res := h.authorize(t, subject, "ce-9", "60")
	if len(res.Allocations) != 2 {
		t.Fatalf("allocations = %+v, want two lots", res.Allocations)
	}
	if res.Allocations[0].Amount != money.MustParse("40") || res.Allocations[1].Amount != money.MustParse("20") {
		t.Fatalf("hold split = %s / %s, want 40 / 20", res.Allocations[0].Amount, res.Allocations[1].Amount)
	}
	h.assertBalances(t, subject, "140", "140", "0", "60")
	w := h.wallet(t, subject)
	avail, _ := w.Available()
	if avail != money.MustParse("80") {
		t.Fatalf("available = %s, want 80", avail)
	}

	h.resolve(t, "ce-9", captureEnvelope("ex-9", "55", "60", 1))
	h.assertBalances(t, subject, "85", "85", "0", "0")

	out, err := h.store.ApplyLateEvidence(context.Background(), billing.LateEvidenceCommand{
		Evidence: billing.LateEvidence{
			EvidenceID:    "ev-1",
			ExecutionID:   "ex-9",
			ChargeEventID: "ce-9",
			RevisedRated:  money.MustParse("35"),
			LossKind:      billingcontract.LossNone,
			LossAmount:    money.Zero,
		},
		Now: fixedNow,
	})
	if err != nil {
		t.Fatal(err)
	}
	if out.Outcome.HTTPStatus != 200 {
		t.Fatalf("late evidence = %d %s: %s", out.Outcome.HTTPStatus, out.Outcome.Code, out.Outcome.Problem)
	}
	if out.Result.Obligations.IssueCustomerCredit != money.MustParse("20") {
		t.Fatalf("customer credit = %s, want 20", out.Result.Obligations.IssueCustomerCredit)
	}
	if out.CreditEffectID == "" {
		t.Fatal("the credit obligation must be DISCHARGED as a linked effect, not merely returned")
	}
	h.assertBalances(t, subject, "105", "105", "0", "0")

	for _, lot := range h.grantByKind(t, subject, billing.GrantPurchased) {
		switch lot.SourceKey {
		case "dep-5":
			if lot.Remaining != money.MustParse("100") {
				t.Errorf("g6 remaining = %s, want its original 100", lot.Remaining)
			}
			if lot.Restorations != money.MustParse("15") {
				t.Errorf("g6 restorations = %s, want 15 (refilled FIRST, reverse of the spend)", lot.Restorations)
			}
		case "dep-4":
			if lot.Remaining != money.MustParse("5") {
				t.Errorf("g5 remaining = %s, want 5", lot.Remaining)
			}
			if lot.Restorations != money.MustParse("5") {
				t.Errorf("g5 restorations = %s, want 5", lot.Restorations)
			}
		}
	}
	if lots := h.grantByKind(t, subject, billing.GrantCorrectionCredit); len(lots) != 0 {
		t.Fatalf("%d replacement lots created, want 0 while the originals are available", len(lots))
	}
}

func TestLateEvidenceOnACappedSettlement(t *testing.T) {
	h := newHarness(t)
	subject := h.subject(t, 108)
	h.deposit(t, subject, "dep-1", "200", nil)
	h.authorize(t, subject, "ce-1", "60")

	capped := billing.Resolution{
		Kind:                    billingcontract.ResolutionCapture,
		ExecutionID:             "ex-1",
		Currency:                "USD",
		PricingVersion:          "pv-1",
		SettlementPolicyVersion: "sp-1",
		RatedActualKnown:        true,
		RatedActual:             money.MustParse("80"),
		CustomerCharge:          money.MustParse("60"),
		AuthorizedAmount:        money.MustParse("60"),
		LossKind:                billingcontract.LossRealized,
		LossAmount:              money.MustParse("20"),
		FenceToken:              1,
	}
	res := h.resolve(t, "ce-1", capped)
	requireCode(t, res, 200, billingcontract.CodeCaptured)
	if !res.Obligations.TripOverageBreaker {
		t.Fatal("a capped capture must return the breaker obligation")
	}
	if res.Obligations.RecordRealizedLoss != money.MustParse("20") {
		t.Fatalf("realized loss = %s, want 20", res.Obligations.RecordRealizedLoss)
	}
	h.assertBalances(t, subject, "140", "140", "0", "0")

	out, err := h.store.ApplyLateEvidence(context.Background(), billing.LateEvidenceCommand{
		Evidence: billing.LateEvidence{
			EvidenceID: "ev-70", ExecutionID: "ex-1", ChargeEventID: "ce-1",
			RevisedRated: money.MustParse("70"),
			LossKind:     billingcontract.LossRealized,
			LossAmount:   money.MustParse("10"),
		},
		Now: fixedNow,
	})
	if err != nil {
		t.Fatal(err)
	}
	if out.Outcome.HTTPStatus != 200 {
		t.Fatalf("revision to 70 = %d %s: %s", out.Outcome.HTTPStatus, out.Outcome.Code, out.Outcome.Problem)
	}
	if out.Result.Obligations.ReduceBookedLoss != money.MustParse("10") {
		t.Fatalf("ReduceBookedLoss = %s, want 10", out.Result.Obligations.ReduceBookedLoss)
	}
	if !out.Result.Obligations.RecordRealizedLoss.IsZero() {
		t.Fatal("AT-37e: the two loss obligations are mutually exclusive on one record")
	}
	if !out.Result.Obligations.IssueCustomerCredit.IsZero() {
		t.Fatal("the customer already paid less than the corrected cost, so nothing is owed back (AT-37d)")
	}
	h.assertBalances(t, subject, "140", "140", "0", "0")

	out, err = h.store.ApplyLateEvidence(context.Background(), billing.LateEvidenceCommand{
		Evidence: billing.LateEvidence{
			EvidenceID: "ev-45", ExecutionID: "ex-1", ChargeEventID: "ce-1",
			RevisedRated: money.MustParse("45"),
			LossKind:     billingcontract.LossNone,
			LossAmount:   money.Zero,
		},
		Now: fixedNow,
	})
	if err != nil {
		t.Fatal(err)
	}
	if out.Outcome.HTTPStatus != 200 {
		t.Fatalf("revision to 45 = %d %s: %s", out.Outcome.HTTPStatus, out.Outcome.Code, out.Outcome.Problem)
	}
	if out.Result.Obligations.IssueCustomerCredit != money.MustParse("15") {
		t.Fatalf("customer credit = %s, want 15", out.Result.Obligations.IssueCustomerCredit)
	}
	if out.Result.Obligations.ReduceBookedLoss != money.MustParse("10") {
		t.Fatalf("ReduceBookedLoss = %s, want 10 (the delta from the CURRENT booked figure)", out.Result.Obligations.ReduceBookedLoss)
	}
	h.assertBalances(t, subject, "155", "155", "0", "0")

	out, err = h.store.ApplyLateEvidence(context.Background(), billing.LateEvidenceCommand{
		Evidence: billing.LateEvidence{
			EvidenceID: "ev-70b", ExecutionID: "ex-1", ChargeEventID: "ce-1",
			RevisedRated: money.MustParse("70"),
			LossKind:     billingcontract.LossRealized,
			LossAmount:   money.MustParse("25"),
		},
		Now: fixedNow,
	})
	if err != nil {
		t.Fatal(err)
	}
	if out.Outcome.HTTPStatus != 200 {
		t.Fatalf("later upward revision = %d %s: %s", out.Outcome.HTTPStatus, out.Outcome.Code, out.Outcome.Problem)
	}
	if !out.Result.Obligations.IssueCustomerCredit.IsZero() {
		t.Fatalf("a later upward revision moved the credit by %s; AT-37c forbids clawing it back",
			out.Result.Obligations.IssueCustomerCredit)
	}
	if out.Result.CumulativeCredit != money.MustParse("15") {
		t.Fatalf("cumulative credit = %s, want the issued 15 held", out.Result.CumulativeCredit)
	}
	if out.Result.Obligations.RecordRealizedLoss != money.MustParse("25") {
		t.Fatalf("realized loss delta = %s, want 25", out.Result.Obligations.RecordRealizedLoss)
	}
	h.assertBalances(t, subject, "155", "155", "0", "0")
}

func TestLateEvidenceReplayChangesNothing(t *testing.T) {
	h := newHarness(t)
	subject := h.subject(t, 109)
	h.deposit(t, subject, "dep-1", "200", nil)
	h.authorize(t, subject, "ce-1", "60")
	h.resolve(t, "ce-1", captureEnvelope("ex-1", "55", "60", 1))

	ev1 := billing.LateEvidence{
		EvidenceID: "ev-1", ExecutionID: "ex-1", ChargeEventID: "ce-1",
		RevisedRated: money.MustParse("45"),
		LossKind:     billingcontract.LossNone, LossAmount: money.Zero,
	}
	ev2 := billing.LateEvidence{
		EvidenceID: "ev-2", ExecutionID: "ex-1", ChargeEventID: "ce-1",
		RevisedRated: money.MustParse("35"),
		LossKind:     billingcontract.LossNone, LossAmount: money.Zero,
	}
	apply := func(ev billing.LateEvidence) billing.LateEvidenceCommandResult {
		out, err := h.store.ApplyLateEvidence(context.Background(),
			billing.LateEvidenceCommand{Evidence: ev, Now: fixedNow})
		if err != nil {
			t.Fatal(err)
		}
		if out.Outcome.HTTPStatus != 200 {
			t.Fatalf("evidence %s = %d %s: %s", ev.EvidenceID, out.Outcome.HTTPStatus, out.Outcome.Code, out.Outcome.Problem)
		}
		return out
	}
	apply(ev1)
	apply(ev2)
	before := h.wallet(t, subject)

	replay, err := h.store.ApplyLateEvidence(context.Background(),
		billing.LateEvidenceCommand{Evidence: ev1, Now: fixedNow})
	if err != nil {
		t.Fatal(err)
	}
	if replay.Outcome.Code != billingcontract.CodeEvidenceStored {
		t.Fatalf("a replay = %s, want the stored result", replay.Outcome.Code)
	}
	after := h.wallet(t, subject)
	if after.LedgerBalance != before.LedgerBalance {
		t.Fatalf("a replay moved the balance from %s to %s; AT-37j rule 1 says it changes NOTHING",
			before.LedgerBalance, after.LedgerBalance)
	}
	h.assertInvariants(t, subject)
}

func TestLateEvidenceDivergentUnderAReusedKeyIsRefused(t *testing.T) {
	h := newHarness(t)
	subject := h.subject(t, 110)
	h.deposit(t, subject, "dep-1", "200", nil)
	h.authorize(t, subject, "ce-1", "60")
	h.resolve(t, "ce-1", captureEnvelope("ex-1", "55", "60", 1))

	base := billing.LateEvidence{
		EvidenceID: "ev-1", ExecutionID: "ex-1", ChargeEventID: "ce-1",
		RevisedRated: money.MustParse("45"),
		LossKind:     billingcontract.LossNone, LossAmount: money.Zero,
	}
	if out, err := h.store.ApplyLateEvidence(context.Background(),
		billing.LateEvidenceCommand{Evidence: base, Now: fixedNow}); err != nil || out.Outcome.HTTPStatus != 200 {
		t.Fatalf("first application: %v / %+v", err, out.Outcome)
	}
	before := h.wallet(t, subject)

	divergent := base
	divergent.RevisedRated = money.MustParse("40")
	out, err := h.store.ApplyLateEvidence(context.Background(),
		billing.LateEvidenceCommand{Evidence: divergent, Now: fixedNow})
	if err != nil {
		t.Fatal(err)
	}
	if out.Outcome.HTTPStatus != 409 || out.Outcome.Code != billingcontract.CodeEvidenceConflict {
		t.Fatalf("a divergent resubmission = %d %s, want 409 late_evidence_conflict", out.Outcome.HTTPStatus, out.Outcome.Code)
	}
	if h.wallet(t, subject).LedgerBalance != before.LedgerBalance {
		t.Fatal("a refused correction must move nothing")
	}
}

func TestLateEvidenceIsRefusedWithoutASettledCapture(t *testing.T) {
	h := newHarness(t)
	subject := h.subject(t, 111)
	h.deposit(t, subject, "dep-1", "100", nil)
	h.authorize(t, subject, "ce-1", "60")
	h.resolve(t, "ce-1", releaseEnvelope("ex-1", "60", 1))

	_, err := h.store.ApplyLateEvidence(context.Background(), billing.LateEvidenceCommand{
		Evidence: billing.LateEvidence{
			EvidenceID: "ev-1", ExecutionID: "ex-1", ChargeEventID: "ce-1",
			RevisedRated: money.MustParse("10"),
			LossKind:     billingcontract.LossRealized, LossAmount: money.MustParse("10"),
		},
		Now: fixedNow,
	})
	pe := billing.AsProtocolError(err)
	if pe == nil || pe.Status != 422 {
		t.Fatalf("late evidence against a released authorization = %v, want 422", pe)
	}
}

func TestEquationsHoldUnderConcurrentOperations(t *testing.T) {
	if testing.Short() {
		t.Skip("concurrency property test is not -short")
	}
	h := newHarness(t)
	subject := h.subject(t, 112)
	h.deposit(t, subject, "dep-seed", "1000", nil)

	const workers = 8
	const opsPerWorker = 25
	var wg sync.WaitGroup
	for wkr := 0; wkr < workers; wkr++ {
		wg.Add(1)
		go func(wkr int) {
			defer wg.Done()
			rng := rand.New(rand.NewSource(int64(wkr) + 1))
			ctx := context.Background()
			for op := 0; op < opsPerWorker; op++ {
				ce := "ce-" + itoa(wkr) + "-" + itoa(op)
				switch rng.Intn(6) {
				case 0:
					_, _ = h.store.CreditDeposit(ctx, CreditDepositCommand{
						SubjectID: subject, DepositID: "dep-" + ce,
						Principal: money.MustParse("7"), Now: fixedNow,
					})
				case 1, 2:
					res, err := h.store.Authorize(ctx, billing.AuthorizeCommand{
						ChargeEventID: ce, SubjectID: subject,
						MaxAmount: money.MustParse("4"), Currency: "USD", PricingVersion: "pv-1",
						OperationEpoch: fixedNow, Now: fixedNow,
					})
					if err != nil || res.HTTPStatus != 200 {
						continue
					}
					_, _ = h.store.Resolve(ctx, billing.ResolveCommand{
						ChargeEventID:  ce,
						Resolution:     captureEnvelope("ex-"+ce, "3", "4", 1),
						OperationEpoch: fixedNow, Now: fixedNow,
					})
				case 3:
					res, err := h.store.Authorize(ctx, billing.AuthorizeCommand{
						ChargeEventID: ce, SubjectID: subject,
						MaxAmount: money.MustParse("4"), Currency: "USD", PricingVersion: "pv-1",
						OperationEpoch: fixedNow, Now: fixedNow,
					})
					if err != nil || res.HTTPStatus != 200 {
						continue
					}
					_, _ = h.store.Resolve(ctx, billing.ResolveCommand{
						ChargeEventID:  ce,
						Resolution:     releaseEnvelope("ex-"+ce, "4", 1),
						OperationEpoch: fixedNow, Now: fixedNow,
					})
				case 4:
					if rng.Intn(2) == 0 {
						_, _ = h.store.Cancel(ctx, billing.CancelCommand{
							ChargeEventID: ce, CancelReason: "race",
							NonContactProof: "never dispatched",
							OperationEpoch:  fixedNow, Now: fixedNow,
						})
					}
					_, _ = h.store.Authorize(ctx, billing.AuthorizeCommand{
						ChargeEventID: ce, SubjectID: subject,
						MaxAmount: money.MustParse("4"), Currency: "USD", PricingVersion: "pv-1",
						OperationEpoch: fixedNow, Now: fixedNow,
					})
					_, _ = h.store.Cancel(ctx, billing.CancelCommand{
						ChargeEventID: ce, CancelReason: "race",
						NonContactProof: "never dispatched",
						OperationEpoch:  fixedNow, Now: fixedNow,
					})
				case 5:
					res, err := h.store.Authorize(ctx, billing.AuthorizeCommand{
						ChargeEventID: ce, SubjectID: subject,
						MaxAmount: money.MustParse("2"), Currency: "USD", PricingVersion: "pv-1",
						OperationEpoch: fixedNow, Now: fixedNow,
					})
					if err != nil || res.HTTPStatus != 200 {
						continue
					}
					_, _ = h.store.Strand(ctx, billing.StrandCommand{
						ChargeEventID: ce, StrandReason: "unknown",
						OperationEpoch: fixedNow, Now: fixedNow,
					})
				}
			}
		}(wkr)
	}
	wg.Wait()

	h.assertInvariants(t, subject)

	w := h.wallet(t, subject)
	if w.LifetimeSettledSpend == "" || w.LifetimeSettledSpend == money.Zero.String() {
		t.Fatal("no capture landed; the property test exercised nothing")
	}
	if w.ReservedAuthorizations.IsNegative() {
		t.Fatalf("reserved went negative: %s", w.ReservedAuthorizations)
	}
}

func containsString(xs []string, want string) bool {
	for _, x := range xs {
		if x == want {
			return true
		}
	}
	return false
}
