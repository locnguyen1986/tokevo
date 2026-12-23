package deposits_test

import (
	"context"
	"testing"

	"tokevo/billing/internal/domain/billing"
	"tokevo/contract/billingcontract"
)

func (h *harness) externalRefund(
	t *testing.T, depositID string, sess *fakeSession, refundID string, amountMinor int64,
) (billing.ExternalRefundResult, error) {
	t.Helper()
	dep := h.deposit(t, depositID)
	return h.store.ApplyExternalRefund(context.Background(), billing.ExternalRefundApplyCommand{
		DepositID: depositID,
		Charge: billing.ProviderChargeFacts{
			ChargeID:   sess.ChargeID,
			IntentID:   sess.PaymentIntentID,
			CustomerID: sess.CustomerID,
			Currency:   dep.Quote.Currency,
			Livemode:   sess.Livemode,
		},
		Refund: billing.ProviderRefund{
			RefundID: refundID, AmountMinor: amountMinor,
			Currency: dep.Quote.Currency, Status: "succeeded", State: billing.RefundSucceeded, Created: h.now,
		},
		Now: h.now,
	})
}

func TestAnExternalRefundReplayedAgainstADifferentDepositIsRefused(t *testing.T) {
	h := newHarness(t)
	subject := h.subject(t, 0xB4C9)
	depA, sessA := h.creditedDeposit(t, subject, "xrefa", principal100)
	depB, sessB := h.creditedDeposit(t, subject, "xrefb", principal100)

	res, err := h.externalRefund(t, depA, sessA, "re_b4c9", 5000)
	if err != nil {
		t.Fatal(err)
	}
	if !res.Applied {
		t.Fatal("the first application of a refund must apply")
	}
	assertAmount(t, "the reversal A planned", res.Plan.Reversal, "50")

	replay, err := h.externalRefund(t, depA, sessA, "re_b4c9", 5000)
	if err != nil {
		t.Fatalf("an identical retry must be absorbed as a replay: %v", err)
	}
	if !replay.Reversal.Duplicate {
		t.Error("the retry was not reported as a duplicate")
	}
	assertAmount(t, "the replay's reported reversal", replay.Plan.Reversal, "50")
	if got := h.countEffects(t, "reversal", billing.ExternalRefundSource("re_b4c9")); got != 1 {
		t.Errorf("reversal effects after the replay = %d, want 1", got)
	}

	_, err = h.externalRefund(t, depB, sessB, "re_b4c9", 5000)
	pe := billing.AsProtocolError(err)
	if pe == nil || pe.Code != "effect_semantics_conflict" {
		t.Fatalf("re_b4c9 replayed against a second deposit = %v, want effect_semantics_conflict", pe)
	}
	if pe.Alert == billingcontract.AlertNone {
		t.Error("a refund object claiming a second deposit must page: it is a provenance fault")
	}

	depBRow := h.deposit(t, depB)
	assertAmount(t, "B's refunded_total", depBRow.RefundedTotal, "0")
	assertAmount(t, "B's reversible exposure", depBRow.ReversibleExposure, "100")
	if got := h.countEffects(t, "reversal", billing.ExternalRefundSource("re_b4c9")); got != 1 {
		t.Errorf("reversal effects after the refusal = %d, want 1: a refusal writes nothing", got)
	}
	assertAmount(t, "A's refunded_total", h.deposit(t, depA).RefundedTotal, "50")
	h.assertInvariants(t)
}

func TestAProviderRevisingASettledRefundIsRefused(t *testing.T) {
	h := newHarness(t)
	subject := h.subject(t, 0xB4CA)
	depositID, sess := h.creditedDeposit(t, subject, "xrefrev", principal100)

	d := h.stripe.openDispute(sess.ID, "du_b4ca", "lost", 6000)
	h.deliver(t, disputeEvent("evt_b4ca_dispute", "charge.dispute.created", d))
	assertAmount(t, "exposure after the chargeback",
		h.deposit(t, depositID).ReversibleExposure, "40")

	first, err := h.externalRefund(t, depositID, sess, "re_b4ca", 10000)
	if err != nil {
		t.Fatal(err)
	}
	assertAmount(t, "the reversal", first.Plan.Reversal, "40")
	assertAmount(t, "the platform loss", first.Plan.PlatformLoss, "60")
	if !first.Settled {
		t.Error("the first application must report the settlement it wrote")
	}

	replay, err := h.externalRefund(t, depositID, sess, "re_b4ca", 10000)
	if err != nil {
		t.Fatalf("an identical retry must be absorbed as a replay: %v", err)
	}
	if !replay.Reversal.Duplicate {
		t.Error("the retry was not reported as a duplicate")
	}
	if replay.Settled {
		t.Error("a replay must not report itself as the call that settled the refund")
	}
	assertAmount(t, "the replay's reversal", replay.Plan.Reversal, "40")
	assertAmount(t, "the replay's platform loss", replay.Plan.PlatformLoss, "60")

	for _, revised := range []struct {
		name  string
		minor int64
	}{
		{"downward, but still above the applied reversal", 6000},
		{"downward, below the applied reversal", 3000},
		{"upward", 12000},
	} {
		_, err = h.externalRefund(t, depositID, sess, "re_b4ca", revised.minor)
		pe := billing.AsProtocolError(err)
		if pe == nil || pe.Code != "reversal_semantics_conflict" {
			t.Errorf("a %s revision = %v, want reversal_semantics_conflict", revised.name, pe)
			continue
		}
		if pe.Alert == billingcontract.AlertNone {
			t.Errorf("a %s revision must page: no retry can resolve it", revised.name)
		}
	}

	assertAmount(t, "refunded_total after the refusals",
		h.deposit(t, depositID).RefundedTotal, "40")
	if got := h.countEffects(t, "reversal", billing.ExternalRefundSource("re_b4ca")); got != 1 {
		t.Errorf("reversal effects after the refusals = %d, want 1", got)
	}
	h.assertInvariants(t)
}

func TestARefundThatReversedNothingIsStillARecordedSettlement(t *testing.T) {
	h := newHarness(t)
	subject := h.subject(t, 0xB4CB)
	depositID, sess := h.creditedDeposit(t, subject, "xrefzero", principal100)
	otherID, otherSess := h.creditedDeposit(t, subject, "xrefzero2", principal100)

	d := h.stripe.openDispute(sess.ID, "du_b4cb", "lost", 10000)
	h.deliver(t, disputeEvent("evt_b4cb_dispute", "charge.dispute.created", d))
	assertAmount(t, "exposure after the full chargeback",
		h.deposit(t, depositID).ReversibleExposure, "0")

	zero, err := h.externalRefund(t, depositID, sess, "re_b4cb", 2500)
	if err != nil {
		t.Fatal(err)
	}
	if zero.Plan.Reversal.IsPositive() {
		t.Fatalf("reversal = %s, want 0: no exposure remained", zero.Plan.Reversal)
	}
	assertAmount(t, "the platform loss", zero.Plan.PlatformLoss, "25")
	if !zero.Settled {
		t.Error("a refund that reversed nothing is still a settlement, and must say so")
	}
	if got := h.countEffects(t, "reversal", billing.ExternalRefundSource("re_b4cb")); got != 0 {
		t.Errorf("reversal effects = %d, want 0: LG-7a forbids a zero-amount row", got)
	}

	again, err := h.externalRefund(t, depositID, sess, "re_b4cb", 2500)
	if err != nil {
		t.Fatalf("a redelivery must be absorbed: %v", err)
	}
	if again.Settled {
		t.Error("a redelivery must not report itself as the settling call; the loss " +
			"counter is keyed on that and would grow with retry volume")
	}
	assertAmount(t, "the replayed platform loss", again.Plan.PlatformLoss, "25")

	_, err = h.externalRefund(t, otherID, otherSess, "re_b4cb", 2500)
	pe := billing.AsProtocolError(err)
	if pe == nil || pe.Code != "effect_semantics_conflict" {
		t.Fatalf("a fully-lost refund replayed against another deposit = %v, "+
			"want effect_semantics_conflict", pe)
	}
	_, err = h.externalRefund(t, depositID, sess, "re_b4cb", 3000)
	pe = billing.AsProtocolError(err)
	if pe == nil || pe.Code != "reversal_semantics_conflict" {
		t.Fatalf("a revised fully-lost refund = %v, want reversal_semantics_conflict", pe)
	}
	h.assertInvariants(t)
}

func TestAReconstructedSettlementIsNeverReplayAuthority(t *testing.T) {
	h := newHarness(t)
	subject := h.subject(t, 0xB4CC)
	depositID, sess := h.creditedDeposit(t, subject, "xrefrecon", principal100)

	if _, err := h.externalRefund(t, depositID, sess, "re_b4cc", 4000); err != nil {
		t.Fatal(err)
	}
	h.mustExec(t, `UPDATE external_refund_settlements
	                  SET refund_amount = reversal_amount, platform_loss = 0,
	                      reconstructed = true
	                WHERE provider_refund_id = $1`, "re_b4cc")

	_, err := h.externalRefund(t, depositID, sess, "re_b4cc", 4000)
	pe := billing.AsProtocolError(err)
	if pe == nil || pe.Code != "reversal_semantics_conflict" {
		t.Fatalf("a replay against a RECONSTRUCTED settlement whose amounts match = %v, "+
			"want reversal_semantics_conflict: a lower bound cannot certify a replay", pe)
	}
	if pe.Alert == billingcontract.AlertNone {
		t.Error("a reconstructed settlement needs a human, and must page")
	}
	_, err = h.externalRefund(t, depositID, sess, "re_b4cc", 9000)
	pe = billing.AsProtocolError(err)
	if pe == nil || pe.Code != "reversal_semantics_conflict" {
		t.Fatalf("a revision against a reconstructed settlement = %v, want "+
			"reversal_semantics_conflict", pe)
	}
	h.assertInvariants(t)
}

func TestAReversalWithNoSettlementIsRefusedRatherThanReanchored(t *testing.T) {
	h := newHarness(t)
	subject := h.subject(t, 0xB4CD)
	depositID, sess := h.creditedDeposit(t, subject, "xrefstray", principal100)

	if _, err := h.externalRefund(t, depositID, sess, "re_b4cd", 3000); err != nil {
		t.Fatal(err)
	}
	h.mustExec(t, `DELETE FROM external_refund_settlements WHERE provider_refund_id = $1`,
		"re_b4cd")

	_, err := h.externalRefund(t, depositID, sess, "re_b4cd", 3000)
	pe := billing.AsProtocolError(err)
	if pe == nil || pe.Code != billing.CodeInternal {
		t.Fatalf("a reversal effect with no settlement = %v, want an invariant refusal: "+
			"it must not be planned again", pe)
	}
	if got := h.countEffects(t, "reversal", billing.ExternalRefundSource("re_b4cd")); got != 1 {
		t.Errorf("reversal effects = %d, want 1", got)
	}
	h.assertInvariants(t)
}

func (h *harness) mustExec(t *testing.T, sql string, args ...any) {
	t.Helper()
	if _, err := h.pool(t).Exec(context.Background(), sql, args...); err != nil {
		t.Fatalf("exec %q: %v", sql, err)
	}
}
