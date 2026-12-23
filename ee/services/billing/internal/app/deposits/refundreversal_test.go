package deposits_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"tokevo/billing/internal/domain/billing"
	"tokevo/billing/internal/domain/money"
)

func TestADashboardRefundReversesWithoutFreezing(t *testing.T) {
	h := newHarness(t)
	subject := h.subject(t, 0xB4B1)
	depositID, sess := h.creditedDeposit(t, subject, "dash", principal100)

	r := h.stripe.refundCharge(sess.ID, "re_b4b1", gross100Minor, "succeeded")
	h.deliver(t, chargeRefundedEvent("evt_b4b1", sess, false, nil))

	w := h.wallet(t, subject)
	assertAmount(t, "ledger balance", w.LedgerBalance, "0")
	assertAmount(t, "outstanding debt", w.OutstandingDebt, "0")
	if w.Frozen() {
		t.Error("a refund we caused is a decision, not a dispute; it must not freeze")
	}
	if holds := h.freezeHolds(t, subject); len(holds) != 0 {
		t.Errorf("active freeze holds = %d, want 0", len(holds))
	}

	dep := h.deposit(t, depositID)
	assertAmount(t, "refunded_total", dep.RefundedTotal, principal100)
	assertAmount(t, "reversible exposure", dep.ReversibleExposure, "0")
	if dep.DisplayStatus() != "refunded" {
		t.Errorf("display status = %q, want refunded", dep.DisplayStatus())
	}
	if got := h.countEffects(t, "reversal", billing.ExternalRefundSource(r.ID)); got != 1 {
		t.Errorf("reversal effects for %s = %d, want 1", r.ID, got)
	}
	if cmd := h.settlementCommand(t, "evt_b4b1"); cmd != billing.ExternalRefundCommand(sess.ChargeID) {
		t.Errorf("settlement command = %q, want the external-refund command", cmd)
	}

	h.deliver(t, chargeRefundUpdatedEvent("evt_b4b1_updated", r))
	h.ingest(t, chargeRefundedEvent("evt_b4b1", sess, false, nil))
	h.drain(t)
	if got := h.countEffects(t, "reversal", billing.ExternalRefundSource(r.ID)); got != 1 {
		t.Errorf("reversal effects after both notifications = %d, want exactly 1", got)
	}
	assertAmount(t, "refunded_total after both notifications",
		h.deposit(t, depositID).RefundedTotal, principal100)
	assertAmount(t, "ledger balance after both notifications",
		h.wallet(t, subject).LedgerBalance, "0")
	h.assertInvariants(t)
}

func TestARefundOnSpentCreditCreatesDebt(t *testing.T) {
	h := newHarness(t)
	subject := h.subject(t, 0xB4B2)
	_, sess := h.creditedDeposit(t, subject, "spentref", principal100)
	h.spend(t, subject, "b4b2", "80")

	h.stripe.refundCharge(sess.ID, "re_b4b2", gross100Minor, "succeeded")
	h.deliver(t, chargeRefundedEvent("evt_b4b2", sess, false, nil))

	w := h.wallet(t, subject)
	assertAmount(t, "outstanding debt", w.OutstandingDebt, "80")
	assertAmount(t, "ledger balance", w.LedgerBalance, "-80")
	if w.Frozen() {
		t.Error("a refund must not freeze even when it creates debt")
	}
	_, err := h.store.Authorize(context.Background(), billing.AuthorizeCommand{
		ChargeEventID: "b4b2-blocked", SubjectID: subject, MaxAmount: money.MustParse("1"),
		Currency: "USD", PricingVersion: "pv-1", OperationEpoch: h.now, Now: h.now,
	})
	if pe := billing.AsProtocolError(err); pe == nil || pe.Status != 402 {
		t.Errorf("admission with refund-created debt = %v, want 402", pe)
	}
	h.assertInvariants(t)
}

func TestARefundThenADisputeOnOneChargeIsNotDoubleCounted(t *testing.T) {
	h := newHarness(t)
	subject := h.subject(t, 0xB4B3)
	depositID, sess := h.creditedDeposit(t, subject, "both", principal100)

	h.stripe.refundCharge(sess.ID, "re_b4b3", gross100Minor, "succeeded")
	h.deliver(t, chargeRefundedEvent("evt_b4b3_refund", sess, false, nil))
	assertAmount(t, "ledger balance after the refund", h.wallet(t, subject).LedgerBalance, "0")

	d := h.stripe.openDispute(sess.ID, "du_b4b3", "needs_response", gross100Minor)
	h.deliver(t, disputeEvent("evt_b4b3_dispute", "charge.dispute.created", d))

	w := h.wallet(t, subject)
	assertAmount(t, "ledger balance", w.LedgerBalance, "0")
	assertAmount(t, "outstanding debt", w.OutstandingDebt, "0")
	if !w.Frozen() {
		t.Error("the dispute still freezes: money is in dispute even if we have none left to take")
	}

	dis := h.disputeRow(t, "du_b4b3")
	if !dis.DebitApplied() {
		t.Error("the debit DECISION must be recorded even when it takes nothing")
	}
	assertAmount(t, "debited amount", dis.DebitedAmount, "0")
	assertAmount(t, "realized platform loss", dis.PlatformLossAmount, "105.50")
	if got := h.countEffects(t, "reversal", "du_b4b3"); got != 0 {
		t.Errorf("reversal effects for the second withdrawal = %d, want 0", got)
	}

	dep := h.deposit(t, depositID)
	assertAmount(t, "refunded_total", dep.RefundedTotal, principal100)
	assertAmount(t, "reversed_total", dep.ReversedTotal, "0")
	assertAmount(t, "exposure", dep.ReversibleExposure, "0")
	h.assertInvariants(t)
}

func TestAPendingRefundIsNotReversedUntilItSettles(t *testing.T) {
	h := newHarness(t)
	subject := h.subject(t, 0xB4B4)
	_, sess := h.creditedDeposit(t, subject, "pending", principal100)

	r := h.stripe.refundCharge(sess.ID, "re_b4b4", gross100Minor, "pending")
	h.deliver(t, chargeRefundedEvent("evt_b4b4_created", sess, false, nil))
	assertAmount(t, "ledger balance while the refund is pending",
		h.wallet(t, subject).LedgerBalance, principal100)
	if got := h.countEffects(t, "reversal", billing.ExternalRefundSource(r.ID)); got != 0 {
		t.Fatalf("reversal effects for a pending refund = %d, want 0", got)
	}

	settled := h.stripe.refundCharge(sess.ID, "re_b4b4_settled", gross100Minor, "succeeded")
	h.deliver(t, chargeRefundUpdatedEvent("evt_b4b4_settled", settled))
	assertAmount(t, "ledger balance after it settles", h.wallet(t, subject).LedgerBalance, "0")
	h.assertInvariants(t)
}

func TestRefundsThatCannotBeEnumeratedAreRefused(t *testing.T) {
	h := newHarness(t)
	subject := h.subject(t, 0xB4B5)
	_, sess := h.creditedDeposit(t, subject, "trunc", principal100)
	h.stripe.refundCharge(sess.ID, "re_b4b5a", 1000, "succeeded")
	h.stripe.refundCharge(sess.ID, "re_b4b5b", 500, "succeeded")
	h.stripe.failRefundEnumeration(true)

	h.deliver(t, chargeRefundedEvent("evt_b4b5", sess, false, nil))
	if state := h.inboxState(t, "evt_b4b5"); state != "failed" {
		t.Errorf("inbox state = %q, want failed", state)
	}
	assertAmount(t, "ledger balance", h.wallet(t, subject).LedgerBalance, principal100)

	h.stripe.failRefundEnumeration(false)
	h.advance(20 * time.Minute)
	h.drain(t)
	assertAmount(t, "ledger balance after both refunds",
		h.wallet(t, subject).LedgerBalance, "85")
	for _, id := range []string{"re_b4b5a", "re_b4b5b"} {
		if got := h.countEffects(t, "reversal", billing.ExternalRefundSource(id)); got != 1 {
			t.Errorf("reversal effects for %s = %d, want 1", id, got)
		}
	}
	h.assertInvariants(t)
}

func TestTheB3ReversalGateIsNowIdempotent(t *testing.T) {
	h := newHarness(t)
	subject := h.subject(t, 0xB4B6)
	depositID, sess := h.creditedDeposit(t, subject, "gate", principal100)

	h.stripe.refundCharge(sess.ID, "re_b4b6", gross100Minor, "succeeded")
	h.deliver(t, paymentIntentSucceededEvent("evt_gate_pi", sess, false, subject, depositID))

	if state := h.inboxState(t, "evt_gate_pi"); state != "processed" {
		t.Errorf("inbox state = %q, want processed: the modelled case must not page", state)
	}
	assertAmount(t, "ledger balance", h.wallet(t, subject).LedgerBalance, "0")
	assertAmount(t, "refunded_total", h.deposit(t, depositID).RefundedTotal, principal100)
	if got := h.countEffects(t, "reversal", billing.ExternalRefundSource("re_b4b6")); got != 1 {
		t.Fatalf("reversal effects = %d, want 1", got)
	}
	if got := h.countEffects(t, "deposit_credit", depositID); got != 1 {
		t.Errorf("deposit_credit effects = %d, want exactly 1", got)
	}

	res, err := h.svc.Credit(context.Background(), billing.ProviderPaymentFacts{
		Provider: billing.ProviderStripe,
		Paid:     true, DepositID: depositID, SubjectID: subject,
		AmountTotalMinor: gross100Minor, Currency: "USD", CheckoutSessionID: sess.ID,
		Source: "test:replay",
	})
	if err != nil {
		t.Fatalf("re-running the settlement command on a reversed deposit must not fail: %v", err)
	}
	if !res.Skipped {
		t.Error("a reversed deposit must not be re-credited")
	}
	if !strings.Contains(res.Reason, "re_b4b6") {
		t.Errorf("reason = %q, want it to name the reversal it found", res.Reason)
	}

	before := h.wallet(t, subject)
	if _, err := h.svc.ReconcileNow(context.Background(), depositID, billing.ReconcileCandidate{}); err != nil {
		t.Fatalf("an operator re-read of a reversed deposit must not fail: %v", err)
	}
	after := h.wallet(t, subject)
	if after.LedgerBalance != before.LedgerBalance {
		t.Errorf("a second replay moved the balance from %s to %s",
			before.LedgerBalance, after.LedgerBalance)
	}
	if got := h.countEffects(t, "reversal", billing.ExternalRefundSource("re_b4b6")); got != 1 {
		t.Errorf("reversal effects after the second pass = %d, want 1", got)
	}

	snapshot := h.stripe.tamper(sess.ID, func(s *fakeSession) { s.AmountTotal += 100 })
	defer h.stripe.restoreSession(sess.ID, snapshot)
	_, tamperErr := h.svc.Credit(context.Background(), billing.ProviderPaymentFacts{
		Provider: billing.ProviderStripe,
		Paid:     true, DepositID: depositID, SubjectID: subject,
		AmountTotalMinor: gross100Minor, Currency: "USD", CheckoutSessionID: sess.ID,
		Source: "test",
	})
	pe := billing.AsProtocolError(tamperErr)
	if pe == nil || !pe.Terminal {
		t.Errorf("a quote disagreement = %v, want a terminal refusal", pe)
	}
	h.assertInvariants(t)
}

func TestTheGateRelaxationSettlesADisputeItDiscovers(t *testing.T) {
	h := newHarness(t)
	subject := h.subject(t, 0xB4B7)
	depositID, sess := h.creditedDeposit(t, subject, "gatedis", principal100)
	h.spend(t, subject, "b4b7", "25")

	h.stripe.openDispute(sess.ID, "du_b4b7", "needs_response", gross100Minor)
	h.deliver(t, paymentIntentSucceededEvent("evt_gatedis_pi", sess, false, subject, depositID))

	if state := h.inboxState(t, "evt_gatedis_pi"); state != "processed" {
		t.Errorf("inbox state = %q, want processed", state)
	}
	dis := h.disputeRow(t, "du_b4b7")
	if dis.State != billing.DisputeNeedsResponse {
		t.Errorf("dispute state = %s, want NEEDS_RESPONSE", dis.State)
	}
	assertAmount(t, "debited", dis.DebitedAmount, principal100)
	w := h.wallet(t, subject)
	assertAmount(t, "outstanding debt", w.OutstandingDebt, "25")
	if !w.Frozen() {
		t.Error("a dispute discovered by the replay must still freeze the wallet")
	}
	assertAmount(t, "reversed_total", h.deposit(t, depositID).ReversedTotal, principal100)
	h.assertInvariants(t)
}

func TestAnOperatorCanCloseADisputeTheWebhookMissed(t *testing.T) {
	h := newHarness(t)
	subject := h.subject(t, 0xB4B8)
	_, sess := h.creditedDeposit(t, subject, "manual", principal100)
	d := h.stripe.openDispute(sess.ID, "du_b4b8", "needs_response", gross100Minor)
	h.deliver(t, disputeEvent("evt_b4b8", "charge.dispute.created", d))

	if _, err := h.svc.CloseDisputeManually(context.Background(), "du_b4b8",
		"operator@tokevo.test", "customer emailed us"); err == nil {
		t.Fatal("closing an open dispute must be refused")
	} else if pe := billing.AsProtocolError(err); pe == nil || pe.Code != billing.CodeDisputeNotTerminal {
		t.Errorf("error = %v, want dispute_not_terminal", err)
	}
	if !h.wallet(t, subject).Frozen() {
		t.Error("the refused close must leave the freeze in place")
	}

	h.stripe.setDisputeStatus("du_b4b8", "won")
	res, err := h.svc.CloseDisputeManually(context.Background(), "du_b4b8",
		"operator@tokevo.test", "provider shows it won; the webhook never arrived")
	if err != nil {
		t.Fatalf("manual close: %v", err)
	}
	if !res.Compensated {
		t.Error("a won dispute's manual close must compensate the reversal")
	}
	if h.wallet(t, subject).Frozen() {
		t.Error("the wallet must be thawed")
	}
	assertAmount(t, "ledger balance", h.wallet(t, subject).LedgerBalance, principal100)
	h.assertInvariants(t)
}

func TestAProviderFailureOnTheDisputeReadIsRetryable(t *testing.T) {
	h := newHarness(t)
	subject := h.subject(t, 0xB4B9)
	_, sess := h.creditedDeposit(t, subject, "provfail", principal100)
	d := h.stripe.openDispute(sess.ID, "du_b4b9", "needs_response", gross100Minor)

	h.stripe.failDisputeReads(true)
	h.deliver(t, disputeEvent("evt_b4b9", "charge.dispute.created", d))
	if state := h.inboxState(t, "evt_b4b9"); state != "failed" {
		t.Fatalf("inbox state = %q, want failed", state)
	}
	if _, err := h.store.ReadDispute(context.Background(), "du_b4b9"); err == nil {
		t.Error("a dispute we could not read must not be recorded")
	}
	assertAmount(t, "ledger balance", h.wallet(t, subject).LedgerBalance, principal100)

	h.stripe.failDisputeReads(false)
	h.advance(20 * time.Minute)
	h.drain(t)
	assertAmount(t, "ledger balance after the retry", h.wallet(t, subject).LedgerBalance, "0")
	if !h.wallet(t, subject).Frozen() {
		t.Error("the retry must apply the freeze the first attempt could not")
	}
	h.assertInvariants(t)
}

func TestOneBlockedRefundDoesNotStarveTheRestOfTheCharge(t *testing.T) {
	h := newHarness(t)
	subject := h.subject(t, 0xB4B7)
	depositID, sess := h.creditedDeposit(t, subject, "batch", principal100)

	d := h.stripe.openDispute(sess.ID, "du_b4b7", "needs_response", 6000)
	h.deliver(t, disputeEvent("evt_b4b7_dispute", "charge.dispute.created", d))
	assertAmount(t, "exposure after the partial chargeback",
		h.deposit(t, depositID).ReversibleExposure, "40")

	h.stripe.refundCharge(sess.ID, "re_b4b7_a_blocked", 5000, "succeeded")
	h.stripe.refundCharge(sess.ID, "re_b4b7_b_small", 1000, "succeeded")
	h.deliver(t, chargeRefundedEvent("evt_b4b7_refund", sess, false, nil))

	if state := h.inboxState(t, "evt_b4b7_refund"); state != "failed" {
		t.Fatalf("inbox state = %q, want failed: one refund is still undecidable", state)
	}
	if got := h.countEffects(t, "reversal",
		billing.ExternalRefundSource("re_b4b7_b_small")); got != 1 {
		t.Errorf("reversal effects for the small refund = %d, want 1: a refund the "+
			"undisputed exposure covers must not wait behind a blocked sibling", got)
	}
	if got := h.countEffects(t, "reversal",
		billing.ExternalRefundSource("re_b4b7_a_blocked")); got != 0 {
		t.Errorf("reversal effects for the blocked refund = %d, want 0", got)
	}
	assertAmount(t, "exposure after the decidable refund",
		h.deposit(t, depositID).ReversibleExposure, "30")
	assertAmount(t, "refunded_total after the decidable refund",
		h.deposit(t, depositID).RefundedTotal, "10")
	h.assertInvariants(t)

	h.advance(2 * time.Hour)
	closed := h.stripe.setDisputeStatus("du_b4b7", "won")
	h.deliver(t, disputeEvent("evt_b4b7_closed", "charge.dispute.closed", closed))
	h.advance(2 * time.Hour)
	h.drain(t)

	if state := h.inboxState(t, "evt_b4b7_refund"); state != "processed" {
		t.Errorf("inbox state after the verdict = %q, want processed", state)
	}
	for _, want := range []struct{ id, amount string }{
		{"re_b4b7_a_blocked", "-50"},
		{"re_b4b7_b_small", "-10"},
	} {
		source := billing.ExternalRefundSource(want.id)
		if got := h.countEffects(t, "reversal", source); got != 1 {
			t.Errorf("reversal effects for %s = %d, want exactly 1", want.id, got)
			continue
		}
		got, ok := h.effectAmount(t, "reversal", source)
		if !ok {
			t.Errorf("no reversal effect for %s", want.id)
			continue
		}
		assertAmount(t, "the reversal effect for "+want.id, got, want.amount)
	}
	w := h.wallet(t, subject)
	assertAmount(t, "ledger balance", w.LedgerBalance, "40")
	assertAmount(t, "outstanding debt", w.OutstandingDebt, "0")
	dep := h.deposit(t, depositID)
	assertAmount(t, "refunded_total", dep.RefundedTotal, "60")
	assertAmount(t, "reversible exposure", dep.ReversibleExposure, "40")
	h.assertInvariants(t)
}

func TestABlockedRefundStillAbortsOnAnUntrustworthySnapshot(t *testing.T) {
	h := newHarness(t)
	subject := h.subject(t, 0xB4B8)
	depositID, sess := h.creditedDeposit(t, subject, "abort", principal100)

	h.stripe.refundCharge(sess.ID, "re_b4b8_a", 1000, "succeeded")
	h.stripe.refundCharge(sess.ID, "re_b4b8_b", 1000, "succeeded")
	consistent := h.stripe.tamper(sess.ID, func(s *fakeSession) { s.AmountRefunded += 500 })

	h.deliver(t, chargeRefundedEvent("evt_b4b8", sess, false, nil))
	if state := h.inboxState(t, "evt_b4b8"); state != "failed" {
		t.Fatalf("inbox state = %q, want failed", state)
	}
	for _, id := range []string{"re_b4b8_a", "re_b4b8_b"} {
		if got := h.countEffects(t, "reversal", billing.ExternalRefundSource(id)); got != 0 {
			t.Errorf("reversal effects for %s = %d, want 0: an inconsistent snapshot "+
				"reverses nothing at all", id, got)
		}
	}
	assertAmount(t, "ledger balance", h.wallet(t, subject).LedgerBalance, principal100)
	assertAmount(t, "refunded_total", h.deposit(t, depositID).RefundedTotal, "0")

	h.stripe.restoreSession(sess.ID, consistent)
	h.advance(20 * time.Minute)
	h.drain(t)
	for _, id := range []string{"re_b4b8_a", "re_b4b8_b"} {
		if got := h.countEffects(t, "reversal", billing.ExternalRefundSource(id)); got != 1 {
			t.Errorf("reversal effects for %s = %d, want 1", id, got)
		}
	}
	assertAmount(t, "ledger balance after the retry", h.wallet(t, subject).LedgerBalance, "80")
	h.assertInvariants(t)
}

func TestARetryAfterCompensationStillRepairsRestoredExposure(t *testing.T) {
	h := newHarness(t)
	subject := h.subject(t, 0xB4E1)
	_, sess := h.creditedDeposit(t, subject, "repair", principal100)

	d := h.stripe.openDispute(sess.ID, "du_b4e1", "needs_response", gross100Minor)
	h.deliver(t, disputeEvent("evt_b4e1_open", "charge.dispute.created", d))
	h.stripe.refundCharge(sess.ID, "re_b4e1", gross100Minor, "succeeded")

	h.stripe.failNextChargeRead = true
	closed := h.stripe.setDisputeStatus("du_b4e1", "won")
	h.deliver(t, disputeEvent("evt_b4e1_won", "charge.dispute.closed", closed))

	if got := h.disputeRow(t, "du_b4e1"); !got.Compensated() {
		t.Fatalf("dispute compensated_at is unset; the test's premise needs the "+
			"compensation to have committed (state=%s)", got.State)
	}

	h.advance(2 * time.Hour)
	h.deliver(t, disputeEvent("evt_b4e1_won_again", "charge.dispute.closed", closed))
	h.drain(t)

	if got := h.countEffects(t, "reversal", billing.ExternalRefundSource("re_b4e1")); got != 1 {
		t.Errorf("reversal effects for the dashboard refund = %d, want 1: a retry after "+
			"the compensation must still repair the restored exposure, or the customer "+
			"keeps both the credit and the refunded money", got)
	}
	h.assertInvariants(t)
}
