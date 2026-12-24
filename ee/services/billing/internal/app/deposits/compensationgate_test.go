package deposits_test

import (
	"context"
	"strings"
	"testing"

	"tokevo/billing/internal/domain/billing"
	"tokevo/billing/internal/domain/money"
	"tokevo/billing/internal/infrastructure/ledger"
)

func TestAnExternalRefundIsNeverCompensated(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	subject := h.subject(t, 0xB4D1)
	depositID, sess := h.creditedDeposit(t, subject, "norefundcomp", principal100)

	h.stripe.refundCharge(sess.ID, "re_b4d1", gross100Minor, "succeeded")
	h.deliver(t, chargeRefundedEvent("evt_b4d1", sess, false, nil))
	assertAmount(t, "ledger balance after the refund", h.wallet(t, subject).LedgerBalance, "0")

	_, err := h.store.CompensateReversal(ctx, ledger.CompensateReversalCommand{
		SubjectID: subject,
		DisputeID: billing.ExternalRefundSource("re_b4d1"),
		Now:       h.now,
	})
	if err == nil {
		t.Fatal("compensating an external refund must be refused")
	}
	if pe := billing.AsProtocolError(err); pe == nil || pe.Code != "refund_not_compensable" {
		t.Errorf("error = %v, want refund_not_compensable", err)
	}
	assertAmount(t, "ledger balance", h.wallet(t, subject).LedgerBalance, "0")
	assertAmount(t, "the deposit's refunded total", h.deposit(t, depositID).RefundedTotal, principal100)
	if got := h.countEffects(t, "reversal_compensation",
		billing.ExternalRefundSource("re_b4d1")); got != 0 {
		t.Errorf("compensation effects = %d, want 0", got)
	}
	h.assertInvariants(t)
}

func TestALostDisputeIsNeverCompensated(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	subject := h.subject(t, 0xB4D2)
	_, sess := h.creditedDeposit(t, subject, "lostcomp", principal100)
	h.spend(t, subject, "b4d2", "40")

	d := h.stripe.openDispute(sess.ID, "du_b4d2", "needs_response", gross100Minor)
	h.deliver(t, disputeEvent("evt_b4d2", "charge.dispute.created", d))
	lost := h.stripe.setDisputeStatus("du_b4d2", "lost")
	h.deliver(t, disputeEvent("evt_b4d2_lost", "charge.dispute.closed", lost))

	before := h.wallet(t, subject)
	assertAmount(t, "debt after losing", before.OutstandingDebt, "40")

	_, err := h.store.CompensateReversal(ctx, ledger.CompensateReversalCommand{
		SubjectID: subject, DisputeID: "du_b4d2", Now: h.now,
	})
	if err == nil {
		t.Fatal("compensating a LOST dispute must be refused")
	}
	if pe := billing.AsProtocolError(err); pe == nil || pe.Code != "dispute_not_compensable" {
		t.Errorf("error = %v, want dispute_not_compensable", err)
	}
	after := h.wallet(t, subject)
	assertAmount(t, "outstanding debt", after.OutstandingDebt, "40")
	assertAmount(t, "ledger balance", after.LedgerBalance, "-40")
	if got := h.countEffects(t, "reversal_compensation", "du_b4d2"); got != 0 {
		t.Errorf("compensation effects = %d, want 0", got)
	}
	h.assertInvariants(t)
}

func TestAReplayedReversalDoesNotRefreezeACompensatedDispute(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	subject := h.subject(t, 0xB4D3)
	depositID, sess := h.creditedDeposit(t, subject, "refreeze", principal100)

	d := h.stripe.openDispute(sess.ID, "du_b4d3", "needs_response", gross100Minor)
	h.deliver(t, disputeEvent("evt_b4d3", "charge.dispute.created", d))
	won := h.stripe.setDisputeStatus("du_b4d3", "won")
	h.deliver(t, disputeEvent("evt_b4d3_won", "charge.dispute.closed", won))
	if h.wallet(t, subject).Frozen() {
		t.Fatal("the won dispute must have thawed the wallet")
	}

	res, err := h.store.ApplyReversal(ctx, billing.ReversalCommand{
		SubjectID: subject, DisputeID: "du_b4d3", DepositID: depositID,
		Amount: money.MustParse(principal100), IncurredAt: h.now, Now: h.now,
	})
	if err != nil {
		t.Fatalf("a replayed reversal must be a no-op, not an error: %v", err)
	}
	if !res.Duplicate {
		t.Fatal("the replay must be recognised as a duplicate")
	}
	if h.wallet(t, subject).Frozen() {
		t.Error("a replayed reversal must not re-freeze a wallet whose dispute was compensated")
	}
	if holds := h.freezeHolds(t, subject); len(holds) != 0 {
		t.Errorf("active freeze holds = %d, want 0", len(holds))
	}
	assertAmount(t, "ledger balance", h.wallet(t, subject).LedgerBalance, principal100)
	h.assertInvariants(t)
}

func TestAManualFreezeIsScopedToItsWallet(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	first := h.subject(t, 0xB4D4)
	second := h.subject(t, 0xB4D5)

	for _, subject := range []string{first, second} {
		if _, err := h.store.SetFreeze(ctx, billing.FreezeCommand{
			SubjectID: subject, Freeze: true,
			Reason: "fraud review", Actor: "risk@tokevo.test", Now: h.now,
		}); err != nil {
			t.Fatalf("manually freezing %s: %v", subject, err)
		}
		if !h.wallet(t, subject).Frozen() {
			t.Fatalf("wallet %s must be frozen", subject)
		}
	}
	if _, err := h.store.SetFreeze(ctx, billing.FreezeCommand{
		SubjectID: first, Freeze: false,
		Reason: "review cleared", Actor: "risk@tokevo.test", Now: h.now,
	}); err != nil {
		t.Fatal(err)
	}
	if h.wallet(t, first).Frozen() {
		t.Error("the first wallet must be thawed")
	}
	if !h.wallet(t, second).Frozen() {
		t.Error("releasing one wallet's manual hold must not release another's")
	}
	h.assertInvariants(t)
}

func TestTheGenericFreezeVerbRefusesADisputeKind(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	subject := h.subject(t, 0xB4D6)

	_, err := h.store.AcquireFreezeHold(ctx, billing.AcquireFreezeHoldCommand{
		SubjectID: subject, Kind: billing.FreezeHoldDispute,
		Key: "du_someone_elses", Reason: "trying to claim a dispute", Now: h.now,
	})
	if err == nil {
		t.Fatal("the generic verb must refuse a dispute hold")
	}
	if !strings.Contains(err.Error(), "dispute settlement") {
		t.Errorf("the refusal should say where dispute holds come from, got: %v", err)
	}
	if h.wallet(t, subject).Frozen() {
		t.Error("the refused acquire must not have frozen the wallet")
	}
	if holds := h.freezeHolds(t, subject); len(holds) != 0 {
		t.Errorf("active freeze holds = %d, want 0", len(holds))
	}
}

func TestAnUnknownReversalOriginIsRefused(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	subject := h.subject(t, 0xB4D7)
	depositID, _ := h.creditedDeposit(t, subject, "origin", principal100)

	_, err := h.store.ApplyReversal(ctx, billing.ReversalCommand{
		SubjectID: subject, DisputeID: "du_b4d7", DepositID: depositID,
		Amount: money.MustParse("10"), IncurredAt: h.now, Now: h.now,
		Origin: billing.ReversalOrigin("externl_refund"),
	})
	if err == nil {
		t.Fatal("an unknown reversal origin must be refused")
	}
	if got := h.countEffects(t, "reversal", "du_b4d7"); got != 0 {
		t.Errorf("reversal effects = %d, want 0", got)
	}
	if h.wallet(t, subject).Frozen() {
		t.Error("the refused reversal must not have frozen the wallet")
	}
	assertAmount(t, "ledger balance", h.wallet(t, subject).LedgerBalance, principal100)
	h.assertInvariants(t)
}
