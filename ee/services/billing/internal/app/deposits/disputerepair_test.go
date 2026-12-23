package deposits_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"tokevo/billing/internal/domain/billing"
	"tokevo/billing/internal/domain/money"
)

func TestAnAuditedOverrideSurvivesARedeliveredDisputeEvent(t *testing.T) {
	h := newHarness(t)
	subject := h.subject(t, 0xB4D1)
	_, sess := h.creditedDeposit(t, subject, "override", principal100)

	d := h.stripe.openDispute(sess.ID, "du_b4d1", "needs_response", gross100Minor)
	h.deliver(t, disputeEvent("evt_b4d1_created", "charge.dispute.created", d))
	if !h.wallet(t, subject).Frozen() {
		t.Fatal("the dispute must freeze the wallet before the override can be tested")
	}

	if _, err := h.store.SetFreeze(context.Background(), billing.FreezeCommand{
		SubjectID: subject, Freeze: false, Force: true,
		Actor: "ops:alice", Reason: "known-good customer; chargeback is being contested",
		Now: h.now,
	}); err != nil {
		t.Fatalf("audited freeze override: %v", err)
	}
	if h.wallet(t, subject).Frozen() {
		t.Fatal("an audited override must thaw the wallet")
	}

	h.deliver(t, disputeEvent("evt_b4d1_redelivered", "charge.dispute.updated", d))
	h.advance(2 * time.Hour)
	if _, err := h.svc.SweepDisputes(context.Background(), time.Hour, 100); err != nil {
		t.Fatalf("dispute sweep: %v", err)
	}
	w := h.wallet(t, subject)
	if w.Frozen() {
		t.Errorf("a redelivery re-froze a wallet an operator had deliberately thawed (reason %q)",
			w.FrozenReason)
	}
	if holds := h.freezeHolds(t, subject); len(holds) != 0 {
		t.Errorf("active freeze holds = %d, want 0: the override released them", len(holds))
	}
	if got := h.countEffects(t, "reversal", "du_b4d1"); got != 1 {
		t.Errorf("reversal effects = %d, want 1: an override must not undo the debit", got)
	}

	_, sessB := h.creditedDeposit(t, subject, "override2", principal100)
	dB := h.stripe.openDispute(sessB.ID, "du_b4d1_b", "needs_response", gross100Minor)
	h.deliver(t, disputeEvent("evt_b4d1_b", "charge.dispute.created", dB))
	if !h.wallet(t, subject).Frozen() {
		t.Error("an override on one dispute must not exempt the wallet from the next one")
	}
	if holds := h.freezeHolds(t, subject); len(holds) != 1 || holds[0].Key != "du_b4d1_b" {
		t.Errorf("active holds = %+v, want exactly the new dispute's", holds)
	}
	h.assertInvariants(t)
}

func TestAnOverriddenInquiryThatEscalatesFreezesAgain(t *testing.T) {
	h := newHarness(t)
	subject := h.subject(t, 0xB4D6)
	_, sess := h.creditedDeposit(t, subject, "escalate", principal100)

	inquiry := h.stripe.openDispute(sess.ID, "du_b4d6", "warning_needs_response", gross100Minor)
	h.deliver(t, disputeEvent("evt_b4d6_inquiry", "charge.dispute.created", inquiry))
	if got := h.countEffects(t, "reversal", "du_b4d6"); got != 0 {
		t.Fatalf("an inquiry withdrew %d reversals; it must withdraw nothing", got)
	}

	if _, err := h.store.SetFreeze(context.Background(), billing.FreezeCommand{
		SubjectID: subject, Freeze: false, Force: true,
		Actor: "ops:bob", Reason: "inquiry only; no funds withdrawn",
		Now: h.now,
	}); err != nil {
		t.Fatalf("audited freeze override: %v", err)
	}
	h.deliver(t, disputeEvent("evt_b4d6_again", "charge.dispute.updated", inquiry))
	if h.wallet(t, subject).Frozen() {
		t.Error("an inquiry redelivery must not re-freeze past the override")
	}

	h.advance(time.Hour)
	escalated := h.stripe.setDisputeStatus("du_b4d6", "needs_response")
	h.deliver(t, disputeEvent("evt_b4d6_escalated", "charge.dispute.updated", escalated))

	w := h.wallet(t, subject)
	if !w.Frozen() {
		t.Error("an escalation that withdraws funds must freeze again: the override was " +
			"granted when nothing had been taken")
	}
	if w.FrozenReason != "dispute du_b4d6" {
		t.Errorf("frozen_reason = %q, want the escalated dispute", w.FrozenReason)
	}
	if got := h.countEffects(t, "reversal", "du_b4d6"); got != 1 {
		t.Errorf("reversal effects after escalation = %d, want 1", got)
	}
	h.deliver(t, disputeEvent("evt_b4d6_escalated_again", "charge.dispute.updated", escalated))
	if !h.wallet(t, subject).Frozen() {
		t.Error("a superseded override must stay superseded")
	}
	h.assertInvariants(t)
}

func TestTheSweepClosesADisputeWhoseClosureEventWasLost(t *testing.T) {
	h := newHarness(t)
	subject := h.subject(t, 0xB4D2)
	depositID, sess := h.creditedDeposit(t, subject, "lostclose", principal100)
	h.spend(t, subject, "b4d2", "40")

	d := h.stripe.openDispute(sess.ID, "du_b4d2", "needs_response", gross100Minor)
	h.deliver(t, disputeEvent("evt_b4d2_created", "charge.dispute.created", d))
	if !h.wallet(t, subject).Frozen() {
		t.Fatal("the dispute must freeze the wallet")
	}

	h.stripe.setDisputeStatus("du_b4d2", "won")

	if _, err := h.svc.SweepDisputes(context.Background(), 24*time.Hour, 100); err != nil {
		t.Fatalf("dispute sweep: %v", err)
	}
	if h.disputeRow(t, "du_b4d2").State != billing.DisputeNeedsResponse {
		t.Error("a young dispute must not be re-read by the sweep")
	}

	h.advance(48 * time.Hour)
	open, err := h.svc.SweepDisputes(context.Background(), 24*time.Hour, 100)
	if err != nil {
		t.Fatalf("dispute sweep: %v", err)
	}
	if open != 0 {
		t.Errorf("open disputes after the repair = %d, want 0 — the gauge must describe "+
			"the world after the sweep, not before it", open)
	}
	row := h.disputeRow(t, "du_b4d2")
	if row.State != billing.DisputeWon {
		t.Errorf("dispute state = %s, want WON", row.State)
	}
	if !row.Compensated() {
		t.Error("the repair must compensate the reversal, exactly as the lost event would have")
	}
	w := h.wallet(t, subject)
	if w.Frozen() {
		t.Errorf("the wallet is still frozen (%q) after its only dispute was found closed",
			w.FrozenReason)
	}
	assertAmount(t, "ledger balance", w.LedgerBalance, "60")
	assertAmount(t, "outstanding debt", w.OutstandingDebt, "0")
	assertAmount(t, "restored exposure", h.deposit(t, depositID).ReversibleExposure, principal100)
	h.assertInvariants(t)
}

func TestTheSweepFindsAnEscalationNobodyToldUsAbout(t *testing.T) {
	h := newHarness(t)
	subject := h.subject(t, 0xB4D9)
	depositID, sess := h.creditedDeposit(t, subject, "escalated", principal100)

	inquiry := h.stripe.openDispute(sess.ID, "du_b4d9", "warning_needs_response", gross100Minor)
	h.deliver(t, disputeEvent("evt_b4d9_inquiry", "charge.dispute.created", inquiry))
	closed := h.stripe.setDisputeStatus("du_b4d9", "warning_closed")
	h.deliver(t, disputeEvent("evt_b4d9_closed", "charge.dispute.closed", closed))
	if h.wallet(t, subject).Frozen() {
		t.Fatal("a closed inquiry must release its freeze")
	}
	if h.disputeRow(t, "du_b4d9").State != billing.DisputeWarningClosed {
		t.Fatalf("state = %s, want WARNING_CLOSED", h.disputeRow(t, "du_b4d9").State)
	}

	h.stripe.setDisputeStatus("du_b4d9", "needs_response")
	h.advance(48 * time.Hour)
	if _, err := h.svc.SweepDisputes(context.Background(), 24*time.Hour, 100); err != nil {
		t.Fatalf("dispute sweep: %v", err)
	}

	row := h.disputeRow(t, "du_b4d9")
	if row.State != billing.DisputeNeedsResponse {
		t.Errorf("state after the sweep = %s, want NEEDS_RESPONSE: the escalation was missed", row.State)
	}
	if !row.DebitApplied() {
		t.Error("the escalation withdrew funds, so the sweep owed a debit")
	}
	if got := h.countEffects(t, "reversal", "du_b4d9"); got != 1 {
		t.Errorf("reversal effects = %d, want 1", got)
	}
	if !h.wallet(t, subject).Frozen() {
		t.Error("a live chargeback must freeze the wallet, whichever path discovered it")
	}
	assertAmount(t, "exposure", h.deposit(t, depositID).ReversibleExposure, "0")
	if got := h.countAudit(t, "dispute_sweep_settled", "du_b4d9"); got != 1 {
		t.Errorf("sweep audit rows = %d, want 1", got)
	}
	h.assertInvariants(t)
}

func TestTheSweepRotatesThroughMoreDisputesThanItsCapAllows(t *testing.T) {
	h := newHarness(t)
	subject := h.subject(t, 0xB4DA)
	ids := []string{"du_b4da_a", "du_b4da_b", "du_b4da_c"}
	for _, id := range ids {
		_, sess := h.creditedDeposit(t, subject, "rot"+id[len(id)-1:], principal100)
		d := h.stripe.openDispute(sess.ID, id, "needs_response", gross100Minor)
		h.deliver(t, disputeEvent("evt_b4da_"+id, "charge.dispute.created", d))
	}
	h.stripe.setDisputeStatus("du_b4da_c", "won")
	h.advance(48 * time.Hour)

	if _, err := h.svc.SweepDisputes(context.Background(), 24*time.Hour, 2); err != nil {
		t.Fatalf("first sweep: %v", err)
	}
	if got := h.disputeRow(t, "du_b4da_c").State; got != billing.DisputeNeedsResponse {
		t.Fatalf("dispute c = %s after one batch of two, want it still unvisited", got)
	}

	if _, err := h.svc.SweepDisputes(context.Background(), 24*time.Hour, 2); err != nil {
		t.Fatalf("second sweep: %v", err)
	}
	if got := h.disputeRow(t, "du_b4da_c").State; got != billing.DisputeWon {
		t.Errorf("dispute c = %s after two batches, want WON: the batch did not rotate past "+
			"the two disputes that never change", got)
	}
	if !h.wallet(t, subject).Frozen() {
		t.Error("two disputes are still open, so the wallet must still be held")
	}
	if holds := h.freezeHolds(t, subject); len(holds) != 2 {
		t.Errorf("active freeze holds = %d, want 2", len(holds))
	}
	h.assertInvariants(t)
}

func TestARefundEventWithNoChargeResolvesThroughItsPaymentIntent(t *testing.T) {
	h := newHarness(t)
	subject := h.subject(t, 0xB4D3)
	_, sess := h.creditedDeposit(t, subject, "nocharge", principal100)

	r := h.stripe.refundCharge(sess.ID, "re_b4d3", gross100Minor, "succeeded")
	h.deliver(t, refundUpdatedEventWithoutCharge("evt_b4d3", r, sess.PaymentIntentID))

	if state := h.inboxState(t, "evt_b4d3"); state != "processed" {
		t.Errorf("inbox state = %q, want processed", state)
	}
	assertAmount(t, "ledger balance after the refund", h.wallet(t, subject).LedgerBalance, "0")
	if got := h.countEffects(t, "reversal", billing.ExternalRefundSource("re_b4d3")); got != 1 {
		t.Errorf("reversal effects = %d, want exactly 1", got)
	}
	h.assertInvariants(t)
}

func TestAThinRefundPayloadIsPlacedByAskingTheProvider(t *testing.T) {
	for _, tc := range []struct {
		name       string
		hideCharge bool
	}{
		{"the provider knows the charge", false},
		{"only the payment intent survives", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t)
			subject := h.subject(t, 0xB4D4)
			_, sess := h.creditedDeposit(t, subject, "thin", principal100)

			r := h.stripe.refundCharge(sess.ID, "re_b4d4", gross100Minor, "succeeded")
			h.stripe.hideRefundCharge(tc.hideCharge)
			h.deliver(t, refundUpdatedEventWithoutCharge("evt_b4d4", r, ""))

			if state := h.inboxState(t, "evt_b4d4"); state != "processed" {
				t.Errorf("inbox state = %q, want processed", state)
			}
			assertAmount(t, "ledger balance", h.wallet(t, subject).LedgerBalance, "0")
			if got := h.countEffects(t, "reversal", billing.ExternalRefundSource("re_b4d4")); got != 1 {
				t.Errorf("reversal effects = %d, want exactly 1", got)
			}
			h.assertInvariants(t)
		})
	}
}

func TestARefundTheProviderCannotPlaceEitherIsRefused(t *testing.T) {
	h := newHarness(t)
	subject := h.subject(t, 0xB4DB)
	h.creditedDeposit(t, subject, "unplaceable", principal100)
	before := h.wallet(t, subject)

	orphan := h.stripe.plantOrphanRefund("re_b4db", "ch_nobody_owns", gross100Minor)
	h.deliver(t, refundUpdatedEventWithoutCharge("evt_b4db", orphan, ""))

	if state := h.inboxState(t, "evt_b4db"); state != "failed" {
		t.Errorf("inbox state = %q, want failed: an unresolvable withdrawal is not 'handled'", state)
	}
	if got := h.countEffects(t, "reversal", billing.ExternalRefundSource("re_b4db")); got != 0 {
		t.Errorf("reversal effects = %d, want 0", got)
	}
	if after := h.wallet(t, subject); after.LedgerBalance != before.LedgerBalance {
		t.Errorf("ledger balance moved from %s to %s on an unresolvable refund",
			before.LedgerBalance, after.LedgerBalance)
	}
	h.assertInvariants(t)
}

func TestARefundTheResolvedChargeDoesNotOwnIsRefused(t *testing.T) {
	h := newHarness(t)
	subject := h.subject(t, 0xB4D7)
	_, sess := h.creditedDeposit(t, subject, "sibling", principal100)
	before := h.wallet(t, subject)

	orphan := &fakeRefund{
		ID: "re_b4d7_sibling", ChargeID: "ch_sibling_not_ours",
		AmountMinor: gross100Minor, Currency: "USD", Status: "succeeded",
	}
	h.deliver(t, refundUpdatedEventWithoutCharge("evt_b4d7", orphan, sess.PaymentIntentID))

	if state := h.inboxState(t, "evt_b4d7"); state != "failed" {
		t.Errorf("inbox state = %q, want failed", state)
	}
	if got := h.countEffects(t, "reversal", billing.ExternalRefundSource(orphan.ID)); got != 0 {
		t.Errorf("reversal effects = %d, want 0", got)
	}
	if after := h.wallet(t, subject); after.LedgerBalance != before.LedgerBalance {
		t.Errorf("ledger balance moved from %s to %s on a refund the charge does not own",
			before.LedgerBalance, after.LedgerBalance)
	}
	h.assertInvariants(t)
}

func TestTheRecordedRefundOutcomeCoversEveryRefundOnTheCharge(t *testing.T) {
	h := newHarness(t)
	subject := h.subject(t, 0xB4D5)
	_, sess := h.creditedDeposit(t, subject, "several", principal100)

	h.stripe.refundCharge(sess.ID, "re_b4d5a", 9000, "succeeded")
	h.stripe.refundCharge(sess.ID, "re_b4d5b", 1550, "succeeded")
	h.deliver(t, chargeRefundedEvent("evt_b4d5", sess, false, nil))

	detail := h.eventOutcome(t, "evt_b4d5")
	for _, id := range []string{"re_b4d5a", "re_b4d5b"} {
		if !strings.Contains(detail.detail, id) {
			t.Errorf("the recorded detail %q does not mention refund %s", detail.detail, id)
		}
	}
	if detail.outcome != string(billing.OutcomeExternalRefundReversed) {
		t.Errorf("recorded outcome = %q, want %q: a reversal happened and outranks every "+
			"other disposition on the charge",
			detail.outcome, billing.OutcomeExternalRefundReversed)
	}
	if got := h.settlementCommand(t, "evt_b4d5"); got == "" {
		t.Error("an event that reversed money must name its economic effect")
	}
	assertAmount(t, "ledger balance", h.wallet(t, subject).LedgerBalance, "0")

	_, sessB := h.creditedDeposit(t, subject, "pendingonly", principal100)
	h.stripe.refundCharge(sessB.ID, "re_b4d5c", gross100Minor, "pending")
	h.deliver(t, chargeRefundedEvent("evt_b4d5_pending", sessB, false, nil))

	after := h.eventOutcome(t, "evt_b4d5_pending")
	if after.outcome != string(billing.OutcomeRefundNotSettled) {
		t.Errorf("recorded outcome = %q, want %q", after.outcome, billing.OutcomeRefundNotSettled)
	}
	if cmd := h.settlementCommand(t, "evt_b4d5_pending"); cmd != "" {
		t.Errorf("settlement command = %q, want empty: no reversal effect exists for an "+
			"auditor to find", cmd)
	}
	if got := h.countEffects(t, "reversal", billing.ExternalRefundSource("re_b4d5c")); got != 0 {
		t.Errorf("reversal effects for a pending refund = %d, want 0", got)
	}
	assertAmount(t, "the second deposit's credit is untouched",
		h.wallet(t, subject).LedgerBalance, principal100)
	h.assertInvariants(t)
}

func TestASecondDisputeWaitsForTheFirstVerdict(t *testing.T) {
	h := newHarness(t)
	subject := h.subject(t, 0xB4DD)
	depositID, sess := h.creditedDeposit(t, subject, "twodisputes", principal100)

	h.stripe.refundCharge(sess.ID, "re_b4dd", 4000, "succeeded")
	h.deliver(t, chargeRefundedEvent("evt_b4dd_refund", sess, false, nil))
	assertAmount(t, "exposure after the partial refund",
		h.deposit(t, depositID).ReversibleExposure, "60")

	dA := h.stripe.openDispute(sess.ID, "du_b4dd_a", "needs_response", 6000)
	h.deliver(t, disputeEvent("evt_b4dd_a", "charge.dispute.created", dA))
	assertAmount(t, "exposure after dispute A", h.deposit(t, depositID).ReversibleExposure, "0")

	dB := h.stripe.openDispute(sess.ID, "du_b4dd_b", "needs_response", 4500)
	h.deliver(t, disputeEvent("evt_b4dd_b", "charge.dispute.created", dB))

	rowB := h.disputeRow(t, "du_b4dd_b")
	if rowB.DebitApplied() {
		t.Fatal("dispute B's debit must wait: dispute A might give the exposure back")
	}
	assertAmount(t, "B's platform loss must not be booked yet", rowB.PlatformLossAmount, "0")
	if got := h.countEffects(t, "reversal", "du_b4dd_b"); got != 0 {
		t.Errorf("reversal effects for B = %d, want 0 while it waits", got)
	}
	if !h.wallet(t, subject).Frozen() {
		t.Fatal("a dispute whose debit is deferred must still freeze the wallet")
	}
	if holds := h.freezeHolds(t, subject); len(holds) != 2 {
		t.Errorf("active freeze holds = %d, want 2", len(holds))
	}

	wonA := h.stripe.setDisputeStatus("du_b4dd_a", "won")
	h.deliver(t, disputeEvent("evt_b4dd_a_won", "charge.dispute.closed", wonA))
	h.advance(48 * time.Hour)
	if _, err := h.svc.SweepDisputes(context.Background(), 24*time.Hour, 25); err != nil {
		t.Fatalf("dispute sweep: %v", err)
	}

	rowB = h.disputeRow(t, "du_b4dd_b")
	if !rowB.DebitApplied() {
		t.Fatal("B's debit must land once A's verdict exists")
	}
	assertAmount(t, "B's debited amount", rowB.DebitedAmount, "45")
	assertAmount(t, "B's platform loss", rowB.PlatformLossAmount, "0")
	w := h.wallet(t, subject)
	assertAmount(t, "ledger balance", w.LedgerBalance, "15")
	assertAmount(t, "outstanding debt", w.OutstandingDebt, "45")
	restitution := money.Amount(0)
	for _, g := range h.grants(t, subject) {
		if strings.HasPrefix(g.SourceKey, "compensation:du_b4dd_a:") {
			restitution = g.Remaining
		}
	}
	assertAmount(t, "the restitution lot is untouched", restitution, "60")
	h.assertInvariants(t)
}

func TestADeferredDebitSurvivesItsOwnDisputeClosingFirst(t *testing.T) {
	h := newHarness(t)
	subject := h.subject(t, 0xB4DE)
	depositID, sess := h.creditedDeposit(t, subject, "deferclose", principal100)

	dA := h.stripe.openDispute(sess.ID, "du_b4de_a", "needs_response", gross100Minor)
	h.deliver(t, disputeEvent("evt_b4de_a", "charge.dispute.created", dA))
	dB := h.stripe.openDispute(sess.ID, "du_b4de_b", "needs_response", 3000)
	h.deliver(t, disputeEvent("evt_b4de_b", "charge.dispute.created", dB))
	if h.disputeRow(t, "du_b4de_b").DebitApplied() {
		t.Fatal("B's debit must be deferred behind A")
	}

	lostB := h.stripe.setDisputeStatus("du_b4de_b", "lost")
	h.deliver(t, disputeEvent("evt_b4de_b_lost", "charge.dispute.closed", lostB))
	rowB := h.disputeRow(t, "du_b4de_b")
	if rowB.State != billing.DisputeLost {
		t.Fatalf("B state = %s, want LOST", rowB.State)
	}
	if rowB.DebitApplied() {
		t.Fatal("B's debit is still waiting on A: it must not be decided yet")
	}
	if holds := h.freezeHolds(t, subject); len(holds) != 2 {
		t.Errorf("active freeze holds = %d, want 2: a closed dispute with an unaccounted "+
			"withdrawal still holds the wallet", len(holds))
	}

	wonA := h.stripe.setDisputeStatus("du_b4de_a", "won")
	h.deliver(t, disputeEvent("evt_b4de_a_won", "charge.dispute.closed", wonA))
	if !h.wallet(t, subject).Frozen() {
		t.Error("the wallet thawed while a chargeback's withdrawal was still unaccounted for")
	}

	h.advance(48 * time.Hour)
	if _, err := h.svc.SweepDisputes(context.Background(), 24*time.Hour, 25); err != nil {
		t.Fatalf("dispute sweep: %v", err)
	}
	rowB = h.disputeRow(t, "du_b4de_b")
	if !rowB.DebitApplied() {
		t.Fatal("B's debit must land once A's verdict exists; otherwise its withdrawal " +
			"is money that left with no ledger record")
	}
	assertAmount(t, "B's debited amount", rowB.DebitedAmount, "30")
	if got := h.countEffects(t, "reversal", "du_b4de_b"); got != 1 {
		t.Errorf("reversal effects for B = %d, want 1", got)
	}
	if h.wallet(t, subject).Frozen() {
		t.Error("every withdrawal is accounted for and every dispute is closed; the wallet " +
			"must thaw")
	}
	if holds := h.freezeHolds(t, subject); len(holds) != 0 {
		t.Errorf("active freeze holds = %d, want 0", len(holds))
	}
	assertAmount(t, "ledger balance", h.wallet(t, subject).LedgerBalance, "70")
	assertAmount(t, "exposure", h.deposit(t, depositID).ReversibleExposure, "70")
	h.assertInvariants(t)
}

func TestAPartialRefundEnumerationIsNotActedOn(t *testing.T) {
	h := newHarness(t)
	subject := h.subject(t, 0xB4DC)
	_, sess := h.creditedDeposit(t, subject, "pages", principal100)
	for _, r := range []struct {
		id     string
		amount int64
	}{{"re_b4dc_a", 4000}, {"re_b4dc_b", 4000}, {"re_b4dc_c", 2550}} {
		h.stripe.refundCharge(sess.ID, r.id, r.amount, "succeeded")
	}

	h.stripe.failRefundEnumerationAfter(2)
	h.deliver(t, chargeRefundedEvent("evt_b4dc", sess, false, nil))

	if state := h.inboxState(t, "evt_b4dc"); state != "failed" {
		t.Errorf("inbox state = %q, want failed: a partial refund list is not a refund list", state)
	}
	for _, id := range []string{"re_b4dc_a", "re_b4dc_b", "re_b4dc_c"} {
		if got := h.countEffects(t, "reversal", billing.ExternalRefundSource(id)); got != 0 {
			t.Errorf("reversal effects for %s = %d, want 0: nothing may be reversed from a "+
				"partial snapshot", id, got)
		}
	}
	assertAmount(t, "ledger balance", h.wallet(t, subject).LedgerBalance, principal100)

	h.stripe.failRefundEnumerationAfter(0)
	h.advance(20 * time.Minute)
	h.drain(t)
	for _, id := range []string{"re_b4dc_a", "re_b4dc_b", "re_b4dc_c"} {
		if got := h.countEffects(t, "reversal", billing.ExternalRefundSource(id)); got != 1 {
			t.Errorf("reversal effects for %s = %d, want 1", id, got)
		}
	}
	if pages := h.stripe.refundPagesServed(); pages < 2 {
		t.Errorf("refund list pages served = %d, want more than one: the enumeration did not page",
			pages)
	}
	assertAmount(t, "ledger balance after all three refunds",
		h.wallet(t, subject).LedgerBalance, "0")
	h.assertInvariants(t)
}

func TestARefundIsHeldUntilTheDisputeHoldingItsExposureCloses(t *testing.T) {
	for _, tc := range []struct {
		name, verdict, wantBalance string
		wantEffects                int
	}{
		{"won", "won", "0", 1},
		{"lost", "lost", "0", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t)
			subject := h.subject(t, 0xB4D8)
			depositID, sess := h.creditedDeposit(t, subject, "held", principal100)

			d := h.stripe.openDispute(sess.ID, "du_b4d8", "needs_response", gross100Minor)
			h.deliver(t, disputeEvent("evt_b4d8_created", "charge.dispute.created", d))
			assertAmount(t, "exposure after the chargeback",
				h.deposit(t, depositID).ReversibleExposure, "0")

			h.stripe.refundCharge(sess.ID, "re_b4d8", gross100Minor, "succeeded")
			h.deliver(t, chargeRefundedEvent("evt_b4d8_refund", sess, false, nil))
			if state := h.inboxState(t, "evt_b4d8_refund"); state != "failed" {
				t.Fatalf("inbox state = %q, want failed: an undecidable refund is not handled", state)
			}
			if got := h.countEffects(t, "reversal", billing.ExternalRefundSource("re_b4d8")); got != 0 {
				t.Fatalf("reversal effects while the dispute is open = %d, want 0", got)
			}

			h.advance(2 * time.Hour)
			closed := h.stripe.setDisputeStatus("du_b4d8", tc.verdict)
			h.deliver(t, disputeEvent("evt_b4d8_closed", "charge.dispute.closed", closed))
			h.advance(2 * time.Hour)
			h.drain(t)

			if state := h.inboxState(t, "evt_b4d8_refund"); state != "processed" {
				t.Errorf("inbox state after the verdict = %q, want processed", state)
			}
			if got := h.countEffects(t, "reversal", billing.ExternalRefundSource("re_b4d8")); got != tc.wantEffects {
				t.Errorf("reversal effects for the refund = %d, want %d", got, tc.wantEffects)
			}
			assertAmount(t, "ledger balance", h.wallet(t, subject).LedgerBalance, tc.wantBalance)
			h.assertInvariants(t)
		})
	}
}
