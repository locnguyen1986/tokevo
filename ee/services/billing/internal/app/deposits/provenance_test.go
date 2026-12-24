package deposits_test

import (
	"context"
	"testing"
	"time"

	"tokevo/billing/internal/app/deposits"
	"tokevo/billing/internal/domain/billing"
	"tokevo/billing/internal/domain/money"
)

func TestSettlementRefusesADisagreeingChargeProvenance(t *testing.T) {
	h := newHarness(t)
	subject := h.subject(t, 0xB901)
	res := h.create(t, subject, "op-provenance", "25.00")
	h.stripe.pay(res.SessionID)
	h.advance(time.Hour)
	h.sweep(t, deposits.ScanFull)
	h.assertCreditedOnce(t, subject, res.DepositID, "25.00")

	bound := h.deposit(t, res.DepositID)
	if bound.ProviderChargeID == "" || bound.ProviderSettlementID == "" {
		t.Fatalf("the sweep must bind the charge and balance transaction, got %q / %q",
			bound.ProviderChargeID, bound.ProviderSettlementID)
	}

	sess := h.stripe.session(res.SessionID)
	h.deliver(t, paymentIntentSucceededEventWithCharge("evt_other_charge", sess, false,
		subject, res.DepositID, "ch_somebody_elses"))

	h.assertCreditedOnce(t, subject, res.DepositID, "25.00")
	after := h.deposit(t, res.DepositID)
	if after.ProviderChargeID != bound.ProviderChargeID {
		t.Errorf("charge id changed from %q to %q", bound.ProviderChargeID, after.ProviderChargeID)
	}
	if state := h.inboxState(t, "evt_other_charge"); state != "failed" {
		t.Errorf("inbox state = %q, want failed: a disagreeing charge must not be swallowed", state)
	}
}

func TestANonSuccessEventNeverBindsChargeProvenance(t *testing.T) {
	h := newHarness(t)
	subject := h.subject(t, 0xB902)
	res := h.create(t, subject, "op-nobind", "25.00")
	sess := h.stripe.session(res.SessionID)

	h.deliver(t, paymentIntentFailedEvent("evt_failed_nobind", sess, false, res.DepositID))
	d := h.deposit(t, res.DepositID)
	if d.PaymentStatus != billing.PaymentFailed {
		t.Fatalf("payment_status = %s, want FAILED", d.PaymentStatus)
	}
	if d.ProviderChargeID != "" || d.ProviderSettlementID != "" {
		t.Errorf("a failure event bound charge provenance: %q / %q",
			d.ProviderChargeID, d.ProviderSettlementID)
	}
}

func TestDuplicateSettlementConfirmsTheStoredSplit(t *testing.T) {
	h := newHarness(t)
	subject := h.subject(t, 0xB903)
	ctx := context.Background()

	h.manufactureDebt(t, subject, "b903", "10.00")

	res := h.create(t, subject, "op-dup-split", "25.00")
	paid := h.stripe.pay(res.SessionID)
	h.deliver(t, checkoutCompletedEvent("evt_dup_split_1", paid, false))

	first := h.deposit(t, res.DepositID)
	if first.DebtRepaidAmount != money.MustParse("10.00") {
		t.Fatalf("debt repaid = %s, want 10.00", first.DebtRepaidAmount)
	}

	out, err := h.store.SettleDeposit(ctx, billing.SettleDepositCommand{
		DepositID: res.DepositID,
		Verified: billing.ProviderPaymentFacts{
			Paid: true, DepositID: res.DepositID, SubjectID: subject,
			AmountTotalMinor: first.Quote.GrossMinor, Currency: "USD",
			Source: "test:duplicate",
		},
	})
	if err != nil {
		t.Fatalf("duplicate settlement must succeed: %v", err)
	}
	if !out.Duplicate {
		t.Fatal("the second settlement must report itself a duplicate")
	}
	if out.DebtRepaid != money.MustParse("10.00") || out.Spendable != money.MustParse("15.00") {
		t.Errorf("duplicate reported split %s + %s, want 10.00 + 15.00",
			out.DebtRepaid, out.Spendable)
	}
	sum, err := money.Add(out.DebtRepaid, out.Spendable)
	if err != nil {
		t.Fatal(err)
	}
	if sum != first.Quote.PrincipalAmount {
		t.Errorf("split sums to %s, want the quoted principal %s", sum, first.Quote.PrincipalAmount)
	}
	if out.Deposit.CreditedPrincipal != first.Quote.PrincipalAmount {
		t.Errorf("credited principal = %s, want %s",
			out.Deposit.CreditedPrincipal, first.Quote.PrincipalAmount)
	}
	h.assertInvariants(t)
}
