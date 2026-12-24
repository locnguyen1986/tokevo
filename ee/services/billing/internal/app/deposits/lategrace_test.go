package deposits_test

import (
	"context"
	"testing"
	"time"

	"tokevo/billing/internal/app/deposits"
	"tokevo/billing/internal/domain/billing"
)

func TestLostSuccessAfterAnOutOfOrderFailureIsStillCredited(t *testing.T) {
	h := newHarness(t)
	subject := h.subject(t, 0xB701)
	res := h.create(t, subject, "op-lost-success", "25.00")
	sess := h.stripe.session(res.SessionID)

	h.deliver(t, paymentIntentFailedEvent("evt_ooo_failed", sess, false, res.DepositID))
	if d := h.deposit(t, res.DepositID); d.PaymentStatus != billing.PaymentFailed {
		t.Fatalf("payment_status = %s, want FAILED", d.PaymentStatus)
	}

	h.stripe.pay(res.SessionID)

	h.advance(2 * time.Hour)
	out := h.sweep(t, deposits.ScanFull)
	if out.GraceRevisits != 1 {
		t.Fatalf("the full sweep made %d grace revisits, want 1: a recently-failed, "+
			"uncredited deposit must stay visitable", out.GraceRevisits)
	}
	if out.LateSettlements != 1 {
		t.Errorf("late settlements = %d, want 1", out.LateSettlements)
	}
	h.assertCreditedOnce(t, subject, res.DepositID, "25.00")

	d := h.deposit(t, res.DepositID)
	if d.FailureCode != "" || d.FailureMessage != "" {
		t.Errorf("the credited deposit still carries %q / %q", d.FailureCode, d.FailureMessage)
	}
	if d.InTerminalGrace(h.now, billing.DefaultTerminalGrace) {
		t.Error("a credited deposit must leave the grace set")
	}
	if again := h.sweep(t, deposits.ScanFull); again.Visited != 0 {
		t.Errorf("the sweep still visits a settled deposit (%d)", again.Visited)
	}
}

func TestTheGraceWindowIsBounded(t *testing.T) {
	h := newHarness(t)
	subject := h.subject(t, 0xB702)
	res := h.create(t, subject, "op-grace-bound", "25.00")
	sess := h.stripe.session(res.SessionID)
	h.deliver(t, paymentIntentFailedEvent("evt_bound_failed", sess, false, res.DepositID))

	h.advance(6 * time.Hour)
	if out := h.sweep(t, deposits.ScanFull); out.GraceRevisits != 1 {
		t.Fatalf("inside the window the sweep made %d grace revisits, want 1", out.GraceRevisits)
	}

	h.advance(billing.DefaultTerminalGrace)
	if out := h.sweep(t, deposits.ScanFull); out.Visited != 0 {
		t.Errorf("past the grace window the sweep visited %d deposits, want 0", out.Visited)
	}
	h.stripe.pay(res.SessionID)
	h.advance(time.Hour)
	if out := h.sweep(t, deposits.ScanFull); out.Visited != 0 {
		t.Errorf("past the window a settled payment was picked up anyway (%d visited)", out.Visited)
	}
	if d := h.deposit(t, res.DepositID); !d.CreditedPrincipal.IsZero() {
		t.Errorf("credited %s past the grace window", d.CreditedPrincipal)
	}
}

func TestGraceRevisitsDoNotMoveTheAgeAlert(t *testing.T) {
	h := newHarness(t)
	subject := h.subject(t, 0xB703)

	failed := h.create(t, subject, "op-alert-failed", "25.00")
	h.deliver(t, paymentIntentFailedEvent("evt_alert_failed", h.stripe.session(failed.SessionID),
		false, failed.DepositID))
	h.advance(12 * time.Hour)
	open := h.create(t, subject, "op-alert-open", "25.00")

	out := h.sweep(t, deposits.ScanFull)
	if out.GraceRevisits != 1 {
		t.Fatalf("grace revisits = %d, want 1", out.GraceRevisits)
	}
	if out.Visited != 2 {
		t.Fatalf("visited = %d, want 2 (one nonterminal, one grace)", out.Visited)
	}
	if out.Oldest > time.Minute {
		t.Errorf("oldest nonterminal age = %s; a grace revisit must not move it", out.Oldest)
	}
	_ = open
}

func TestTheRedirectCallbackReconcilesAFailedDeposit(t *testing.T) {
	h := newHarness(t)
	subject := h.subject(t, 0xB704)
	res := h.create(t, subject, "op-callback-failed", "25.00")
	sess := h.stripe.session(res.SessionID)
	h.deliver(t, paymentIntentFailedEvent("evt_cb_failed", sess, false, res.DepositID))
	h.stripe.pay(res.SessionID)

	dep := h.deposit(t, res.DepositID)
	if !h.svc.NeedsReconcile(dep) {
		t.Fatal("a recently-failed uncredited deposit must still be reconcilable")
	}
	updated, err := h.svc.Reconcile(context.Background(), dep)
	if err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	if updated.PaymentStatus != billing.PaymentSucceeded {
		t.Errorf("payment_status = %s, want SUCCEEDED", updated.PaymentStatus)
	}
	h.assertCreditedOnce(t, subject, res.DepositID, "25.00")
}

func TestGraceRevisitsRespectTheirOwnBackoff(t *testing.T) {
	h := newHarness(t)
	subject := h.subject(t, 0xB705)
	res := h.create(t, subject, "op-grace-backoff", "25.00")
	h.deliver(t, paymentIntentFailedEvent("evt_backoff_failed",
		h.stripe.session(res.SessionID), false, res.DepositID))

	h.advance(time.Hour)
	if out := h.sweep(t, deposits.ScanFull); out.GraceRevisits != 1 {
		t.Fatalf("first grace revisit did not happen (%d)", out.GraceRevisits)
	}
	if out := h.sweep(t, deposits.ScanFull); out.Visited != 0 {
		t.Errorf("a grace row was re-read on the very next sweep (%d visited)", out.Visited)
	}
	h.advance(7 * time.Hour)
	if out := h.sweep(t, deposits.ScanFull); out.GraceRevisits != 1 {
		t.Errorf("a grace row was not revisited after its recheck interval (%d)", out.GraceRevisits)
	}
}

func TestTheGraceWindowIsDisableable(t *testing.T) {
	h := newHarness(t)
	svc := h.serviceWithGrace(t, -1)
	subject := h.subject(t, 0xB706)
	res := h.create(t, subject, "op-grace-off", "25.00")
	h.deliver(t, paymentIntentFailedEvent("evt_off_failed",
		h.stripe.session(res.SessionID), false, res.DepositID))
	h.stripe.pay(res.SessionID)

	h.advance(time.Hour)
	out, err := svc.Scan(context.Background(), deposits.ScanOptions{
		Kind: deposits.ScanFull, Limit: 100, AlertAfter: time.Hour,
	})
	if err != nil {
		t.Fatal(err)
	}
	if out.Visited != 0 {
		t.Errorf("with the window disabled the sweep visited %d deposits, want 0", out.Visited)
	}
	if d := h.deposit(t, res.DepositID); !d.CreditedPrincipal.IsZero() {
		t.Errorf("credited %s with the grace window disabled", d.CreditedPrincipal)
	}
	dep := h.deposit(t, res.DepositID)
	if svc.NeedsReconcile(dep) {
		t.Error("with the window disabled a failed deposit must not be reconcilable")
	}
}
