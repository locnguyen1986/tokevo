package deposits_test

import (
	"testing"
	"time"

	"tokevo/billing/internal/app/deposits"
	"tokevo/billing/internal/domain/billing"
)

func TestSweepTerminatesAnExpiredSessionWithoutAWebhook(t *testing.T) {
	h := newHarness(t)
	subject := h.subject(t, 0xB601)
	res := h.create(t, subject, "op-expired", "25.00")

	h.stripe.expire(res.SessionID)

	h.advance(time.Hour)
	out := h.sweep(t, deposits.ScanFull)
	if out.Visited != 1 {
		t.Fatalf("the sweep visited %d deposits, want 1", out.Visited)
	}
	if out.Resolved != 1 {
		t.Errorf("the sweep resolved %d deposits, want 1: an expired session is a terminal verdict "+
			"the sweep must be able to reach on its own", out.Resolved)
	}

	d := h.deposit(t, res.DepositID)
	if d.PaymentStatus != billing.PaymentCancelled {
		t.Errorf("payment_status = %s, want CANCELLED", d.PaymentStatus)
	}
	if d.Nonterminal() {
		t.Error("an expired, unpaid deposit must leave the sweep")
	}
	if !d.CreditedPrincipal.IsZero() {
		t.Errorf("an expired session credited %s", d.CreditedPrincipal)
	}
	h.assertInvariants(t)

	if again := h.sweep(t, deposits.ScanFull); again.Visited != 0 {
		t.Errorf("the sweep still visits a terminal deposit (%d)", again.Visited)
	}
}

func TestSweepDoesNotTerminateAStillOpenSession(t *testing.T) {
	h := newHarness(t)
	subject := h.subject(t, 0xB602)
	res := h.create(t, subject, "op-open", "25.00")

	h.advance(time.Hour)
	h.sweep(t, deposits.ScanFull)

	d := h.deposit(t, res.DepositID)
	if d.PaymentStatus.IsTerminal() {
		t.Fatalf("an open session was driven to %s; the sweep must stay conservative", d.PaymentStatus)
	}
	if !d.Nonterminal() {
		t.Error("an open checkout must remain in the sweep")
	}

	sess := h.stripe.pay(res.SessionID)
	_ = sess
	h.advance(time.Hour)
	h.sweep(t, deposits.ScanFull)
	h.assertCreditedOnce(t, subject, res.DepositID, "25.00")
}

func TestSweepCreditsAnExpiredButPaidSession(t *testing.T) {
	h := newHarness(t)
	subject := h.subject(t, 0xB603)
	res := h.create(t, subject, "op-expired-paid", "25.00")

	h.stripe.pay(res.SessionID)
	h.stripe.expireKeepingPayment(res.SessionID)

	h.advance(time.Hour)
	h.sweep(t, deposits.ScanFull)
	h.assertCreditedOnce(t, subject, res.DepositID, "25.00")
}
