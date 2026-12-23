package deposits_test

import (
	"context"
	"testing"
	"time"

	"tokevo/billing/internal/app/deposits"
	"tokevo/billing/internal/domain/billing"
	"tokevo/billing/internal/domain/money"
)

// A wallet holding only lapsed credit is refused at admission, so auto top-up
// has to treat it as empty: the candidate scan selects it and the claim, which
// re-checks the threshold under the wallet lock, lets the charge through.
func TestAutoTopupRunsWhenOnlyLapsedCreditIsLeft(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	subject := h.subject(t, 0x9101)
	h.saveCard(t, subject, "lapse-card", "visa", "4242")
	h.creditedDeposit(t, subject, "lapse", "100.00")
	if _, err := h.svc.SetAutoTopup(ctx, deposits.SetAutoTopupRequest{
		SubjectID: subject, Enabled: true, Threshold: "10", Amount: "20",
	}); err != nil {
		t.Fatal(err)
	}
	if res, err := h.svc.RunAutoTopup(ctx, 30*time.Second); err != nil || res.Candidates != 0 {
		t.Fatalf("100 of live credit is not below a threshold of 10: %+v %v", res, err)
	}

	h.advance(366 * 24 * time.Hour)
	w := h.wallet(t, subject)
	available, err := w.Available()
	if err != nil {
		t.Fatal(err)
	}
	if !available.IsZero() || w.LedgerBalance != money.MustParse("100") {
		t.Fatalf("available = %s, ledger = %s; want 0 and an untouched 100", available, w.LedgerBalance)
	}
	res, err := h.svc.RunAutoTopup(ctx, 30*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if res.Candidates != 1 || res.Charged != 1 {
		t.Fatalf("auto top-up over lapsed credit = %+v, want one charge", res)
	}
	h.assertInvariants(t)
}

// writtenOffDispute gives a customer 100, spends 30 of it, writes the lapsed 70
// off and opens a chargeback for the whole payment.
func writtenOffDispute(t *testing.T, h *harness, subject, disputeID string) *fakeSession {
	t.Helper()
	depositID, sess := h.creditedDeposit(t, subject, disputeID, principal100)
	h.spend(t, subject, disputeID, "30")
	h.advance(366 * 24 * time.Hour)
	if _, err := h.store.ExpireGrant(context.Background(), billing.ExpireGrantCommand{
		SubjectID: subject, GrantID: h.lotFor(t, subject, depositID).GrantID, Now: h.now, DeferIfFrozen: true,
	}); err != nil {
		t.Fatal(err)
	}
	d := h.stripe.openDispute(sess.ID, disputeID, "needs_response", gross100Minor)
	h.deliver(t, disputeEvent("evt_"+disputeID, "charge.dispute.created", d))
	return sess
}

func decide(h *harness, disputeID string, decision billing.WriteOffDecision) (billing.SettleDisputeResult, error) {
	return h.svc.DecideWriteOff(context.Background(), billing.DisputeOpsAuditCommand{
		Action: "dispute_write_off", DisputeID: disputeID, Actor: "ops", Reason: "test",
		Detail: map[string]any{"decision": string(decision)}, Now: h.now,
	}, decision)
}

// A chargeback on written-off credit is not booked until a person has said who
// bears that part. Until then the wallet is frozen and owes nothing.
func TestAChargebackOnWrittenOffCreditWaitsForADecision(t *testing.T) {
	// 5.5 is the fee, which the platform always bears.
	for name, tc := range map[string]struct {
		decision   billing.WriteOffDecision
		debt, loss string
	}{
		"customer owes it":  {billing.WriteOffCustomerDebt, "100", "5.5"},
		"platform bears it": {billing.WriteOffPlatformLoss, "30", "75.5"},
	} {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t)
			subject := h.subject(t, 0x9102)
			writtenOffDispute(t, h, subject, "du_lapse")

			w := h.wallet(t, subject)
			assertAmount(t, "debt before the decision", w.OutstandingDebt, "0")
			if !w.Frozen() || h.disputeRow(t, "du_lapse").DebitApplied() {
				t.Fatal("the debit must wait and the wallet must be frozen")
			}
			list, err := h.store.ListDisputes(context.Background(), billing.DisputeQuery{SubjectID: subject, Now: h.now})
			if err != nil || len(list) != 1 {
				t.Fatalf("listing = %+v, %v", list, err)
			}
			assertAmount(t, "listed review amount", list[0].WriteOffReview, "70")

			// The provider's verdict does not answer the question.
			lost := h.stripe.setDisputeStatus("du_lapse", "lost")
			h.deliver(t, disputeEvent("evt_du_lapse_lost", "charge.dispute.closed", lost))
			if h.disputeRow(t, "du_lapse").DebitApplied() {
				t.Fatal("a lost dispute was booked without a decision")
			}

			if _, err := decide(h, "du_lapse", tc.decision); err != nil {
				t.Fatal(err)
			}
			d := h.disputeRow(t, "du_lapse")
			assertAmount(t, "platform loss", d.PlatformLossAmount, tc.loss)
			assertAmount(t, "debt after the decision", h.wallet(t, subject).OutstandingDebt, tc.debt)
			if got := h.countAudit(t, "dispute_write_off", "du_lapse"); got != 1 {
				t.Errorf("audit rows = %d, want 1", got)
			}
			// The answer is final.
			if _, err := decide(h, "du_lapse", tc.decision); billing.AsProtocolError(err) == nil ||
				billing.AsProtocolError(err).Code != billing.CodeDisputeNotInReview {
				t.Errorf("a second decision = %v, want %s", err, billing.CodeDisputeNotInReview)
			}
			h.assertInvariants(t)
		})
	}
}

// Winning the dispute returns the money, so nothing is left to decide.
func TestAWonDisputeOnWrittenOffCreditNeedsNoDecision(t *testing.T) {
	h := newHarness(t)
	subject := h.subject(t, 0x9103)
	writtenOffDispute(t, h, subject, "du_lapse_won")
	won := h.stripe.setDisputeStatus("du_lapse_won", "won")
	h.deliver(t, disputeEvent("evt_du_lapse_won_closed", "charge.dispute.closed", won))

	w := h.wallet(t, subject)
	assertAmount(t, "debt", w.OutstandingDebt, "0")
	if w.Frozen() {
		t.Error("a won dispute must release the wallet")
	}
	h.assertInvariants(t)
}

// A dispute the platform absorbed and then won gives back only what was debited.
func TestWinningAfterThePlatformAbsorbedRestoresOnlyTheDebit(t *testing.T) {
	h := newHarness(t)
	subject := h.subject(t, 0x9104)
	writtenOffDispute(t, h, subject, "du_absorbed")
	if _, err := decide(h, "du_absorbed", billing.WriteOffPlatformLoss); err != nil {
		t.Fatal(err)
	}
	won := h.stripe.setDisputeStatus("du_absorbed", "won")
	h.deliver(t, disputeEvent("evt_du_absorbed_won", "charge.dispute.closed", won))
	w := h.wallet(t, subject)
	assertAmount(t, "debt", w.OutstandingDebt, "0")
	assertAmount(t, "ledger balance", w.LedgerBalance, "0")
	h.assertInvariants(t)
}

// An ordinary dispute asks nobody and refuses a decision.
func TestAnOrdinaryDisputeTakesNoWriteOffDecision(t *testing.T) {
	h := newHarness(t)
	subject := h.subject(t, 0x9105)
	_, sess := h.creditedDeposit(t, subject, "plain", principal100)
	h.spend(t, subject, "plain", "30")
	d := h.stripe.openDispute(sess.ID, "du_plain", "needs_response", gross100Minor)
	h.deliver(t, disputeEvent("evt_du_plain", "charge.dispute.created", d))
	assertAmount(t, "debt", h.wallet(t, subject).OutstandingDebt, "30")
	if _, err := decide(h, "du_plain", billing.WriteOffPlatformLoss); err == nil {
		t.Fatal("a decision nobody asked for was accepted")
	}
}
