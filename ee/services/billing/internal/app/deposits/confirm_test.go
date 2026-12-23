package deposits_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"tokevo/billing/internal/app/deposits"
	"tokevo/billing/internal/domain/billing"
)

func TestABackloggedPaidEventIsConfirmedBeforeCrediting(t *testing.T) {
	h := newHarness(t)
	subject := h.subject(t, 0xBD01)
	res := h.create(t, subject, "op-backlog", "25.00")
	paid := h.stripe.pay(res.SessionID)

	h.ingest(t, checkoutCompletedEvent("evt_backlog", paid, false))
	h.stripe.refund(res.SessionID)
	h.drain(t)

	if d := h.deposit(t, res.DepositID); !d.CreditedPrincipal.IsZero() {
		t.Fatalf("credited %s from a stored payload for money that had been refunded",
			d.CreditedPrincipal)
	}
	if got := h.countEffects(t, "deposit_credit", res.DepositID); got != 0 {
		t.Errorf("deposit_credit effects = %d, want 0", got)
	}
	if state := h.inboxState(t, "evt_backlog"); state != "failed" {
		t.Errorf("inbox state = %q, want failed", state)
	}
	h.assertInvariants(t)
}

func TestAPaidEventNeverCreatesAPayableSession(t *testing.T) {
	h := newHarness(t)
	subject := h.subject(t, 0xBD02)
	depositID := crashedCreate(t, h, subject, "op-nocreate")

	_, sessionsBefore, _ := h.stripe.counts()
	dep := h.deposit(t, depositID)
	tag := h.binder(t).Sign(billing.BindingOf(dep))
	h.deliver(t, unboundIntentSucceededEvent("evt_nocreate", "pi_nocreate_001",
		&fakeSession{AmountTotal: dep.Quote.GrossMinor, Currency: "USD"},
		false, subject, depositID, tag))

	_, sessionsAfter, _ := h.stripe.counts()
	if sessionsAfter != sessionsBefore {
		t.Fatalf("an event asserting a payment created %d checkout session(s)",
			sessionsAfter-sessionsBefore)
	}
	after := h.deposit(t, depositID)
	if after.ProviderSessionID != "" {
		t.Errorf("a session was bound from a paid claim: %q", after.ProviderSessionID)
	}
	if !after.CreditedPrincipal.IsZero() {
		t.Errorf("credited %s with no confirmable provider object", after.CreditedPrincipal)
	}
	if state := h.inboxState(t, "evt_nocreate"); state != "failed" {
		t.Errorf("inbox state = %q, want failed", state)
	}
}

func TestMetadataCannotPoisonAStatus(t *testing.T) {
	h := newHarness(t)
	subject := h.subject(t, 0xBD03)
	res := h.create(t, subject, "op-poison", "25.00")
	before := h.deposit(t, res.DepositID)

	h.deliver(t, paymentIntentFailedEventWithIntent("evt_poison", "pi_foreign_poison",
		res.DepositID, subject, "", before.Quote.GrossMinor))

	after := h.deposit(t, res.DepositID)
	if after.PaymentStatus != before.PaymentStatus {
		t.Fatalf("a metadata-only failure event moved the status %s -> %s",
			before.PaymentStatus, after.PaymentStatus)
	}
	if after.FailureCode != "" {
		t.Errorf("a foreign event stamped the failure code %q", after.FailureCode)
	}
	if after.ProviderPaymentID == "pi_foreign_poison" {
		t.Error("a foreign event bound its own payment intent to our deposit")
	}
	if state := h.inboxState(t, "evt_poison"); state != "failed" {
		t.Errorf("inbox state = %q, want failed", state)
	}

	tag := h.binder(t).Sign(billing.BindingOf(before))
	h.deliver(t, paymentIntentFailedEventWithIntent("evt_poison_bound", "pi_foreign_poison2",
		res.DepositID, subject, tag, before.Quote.GrossMinor))
	bound := h.deposit(t, res.DepositID)
	if bound.PaymentStatus != before.PaymentStatus {
		t.Errorf("a bound-but-foreign event moved the status: %s -> %s",
			before.PaymentStatus, bound.PaymentStatus)
	}
	if state := h.inboxState(t, "evt_poison_bound"); state != "failed" {
		t.Errorf("inbox state = %q, want failed: a valid tag on somebody else's object is "+
			"still somebody else's object", state)
	}

	h.deliver(t, paymentIntentFailedEvent("evt_poison_real",
		h.stripe.session(res.SessionID), false, res.DepositID))
	real := h.deposit(t, res.DepositID)
	if real.PaymentStatus != billing.PaymentFailed {
		t.Errorf("payment_status = %s, want FAILED for the deposit's own intent", real.PaymentStatus)
	}
	if real.FailureCode == "" {
		t.Error("a legitimate failure must still record the provider's decline code")
	}
}

func TestMetadataOnlyClaimNeedsAStoredProviderObject(t *testing.T) {
	h := newHarness(t)
	subject := h.subject(t, 0xBD04)
	depositID := crashedCreate(t, h, subject, "op-noconverge")
	dep := h.deposit(t, depositID)
	tag := h.binder(t).Sign(billing.BindingOf(dep))

	_, _, readsBefore := h.stripe.counts()
	facts := billing.ProviderPaymentFacts{
		Provider:          billing.ProviderStripe,
		Paid:              true,
		DepositID:         depositID,
		SubjectID:         subject,
		Binding:           tag,
		AmountTotalMinor:  dep.Quote.GrossMinor,
		Currency:          "USD",
		CheckoutSessionID: "cs_someone_elses_product",
		Source:            "test:copied-tag",
	}
	if _, err := h.svc.Credit(context.Background(), facts); err == nil {
		t.Fatal("a metadata-only claim naming somebody else's session must be refused")
	}
	if _, _, readsAfter := h.stripe.counts(); readsAfter != readsBefore {
		t.Errorf("the provider was read %d time(s) for an object this deposit does not own",
			readsAfter-readsBefore)
	}
	if d := h.deposit(t, depositID); !d.CreditedPrincipal.IsZero() {
		t.Fatalf("credited %s from a session this deposit does not own", d.CreditedPrincipal)
	}
	if d := h.deposit(t, depositID); d.ProviderSessionID != "" {
		t.Errorf("bound a foreign session: %q", d.ProviderSessionID)
	}
}

func TestTheSettlementCommandIsRecordedOnlyWhenCredited(t *testing.T) {
	h := newHarness(t)
	subject := h.subject(t, 0xBD05)
	res := h.create(t, subject, "op-command", "25.00")

	h.deliver(t, paymentIntentSucceededEvent("evt_unconfirmed",
		h.stripe.session(res.SessionID), false, subject, res.DepositID))
	if cmd := h.settlementCommand(t, "evt_unconfirmed"); cmd != "" {
		t.Errorf("settlement command = %q for an event that credited nothing", cmd)
	}
	if state := h.inboxState(t, "evt_unconfirmed"); state != "failed" {
		t.Errorf("inbox state = %q, want failed", state)
	}

	paid := h.stripe.pay(res.SessionID)
	h.deliver(t, paymentIntentSucceededEvent("evt_confirmed", paid, false, subject, res.DepositID))
	h.assertCreditedOnce(t, subject, res.DepositID, "25.00")
	if cmd := h.settlementCommand(t, "evt_confirmed"); cmd != "deposit:"+res.DepositID+":credit" {
		t.Errorf("settlement command = %q, want the deposit credit command", cmd)
	}
}

func TestGraceExpiredPaymentIsRecoverableByAnOperator(t *testing.T) {
	h := newHarness(t)
	subject := h.subject(t, 0xBD06)
	res := h.create(t, subject, "op-grace-recover", "25.00")
	h.deliver(t, paymentIntentFailedEvent("evt_grace_recover_failed",
		h.stripe.session(res.SessionID), false, res.DepositID))

	h.stripe.pay(res.SessionID)
	h.advance(billing.DefaultTerminalGrace + time.Hour)
	if out := h.sweep(t, deposits.ScanFull); out.Visited != 0 {
		t.Fatalf("the sweep visited %d deposits past the grace window", out.Visited)
	}
	if d := h.deposit(t, res.DepositID); !d.CreditedPrincipal.IsZero() {
		t.Fatal("precondition: the deposit must still be uncredited here")
	}

	if _, err := h.store.RecordOperatorReconcile(context.Background(),
		billing.OperatorReconcileCommand{
			DepositID: res.DepositID, Actor: "oncall@tokevo.test",
			Reason: "customer says they paid on Friday", Now: h.now,
		}); err != nil {
		t.Fatalf("record operator reconcile: %v", err)
	}
	if _, err := h.svc.ReconcileNow(context.Background(), res.DepositID, billing.ReconcileCandidate{}); err != nil {
		t.Fatalf("operator reconcile: %v", err)
	}
	h.assertCreditedOnce(t, subject, res.DepositID, "25.00")

	if n := h.countAudit(t, "deposit_reconcile", res.DepositID); n != 1 {
		t.Errorf("deposit_reconcile audit rows = %d, want 1", n)
	}
}

func TestAnOperatorReconcileCannotCreate(t *testing.T) {
	h := newHarness(t)
	subject := h.subject(t, 0xBD07)
	depositID := crashedCreate(t, h, subject, "op-opnocreate")
	_, sessionsBefore, _ := h.stripe.counts()

	_, err := h.svc.ReconcileNow(context.Background(), depositID, billing.ReconcileCandidate{})
	if err == nil {
		t.Fatal("an operator re-read of a session-less deposit must refuse rather than create")
	}
	if pe := billing.AsProtocolError(err); pe == nil || pe.Code != billing.CodeOperatorReview {
		t.Errorf("code = %v, want %s", err, billing.CodeOperatorReview)
	}
	if !strings.Contains(err.Error(), "checkout_session_id") {
		t.Errorf("the refusal must tell the operator what to supply, got: %v", err)
	}
	_, sessionsAfter, _ := h.stripe.counts()
	if sessionsAfter != sessionsBefore {
		t.Errorf("the operator re-read created %d session(s)", sessionsAfter-sessionsBefore)
	}
}

func TestVerificationRefusesAMismatchedPayment(t *testing.T) {
	h := newHarness(t)
	subject := h.subject(t, 0xB309)
	res := h.create(t, subject, "op-verify", "25.00")
	sess := h.stripe.pay(res.SessionID)
	d := h.deposit(t, res.DepositID)

	facts := func() billing.ProviderPaymentFacts {
		return billing.ProviderPaymentFacts{
			Provider:          billing.ProviderStripe,
			Paid:              true,
			DepositID:         res.DepositID,
			SubjectID:         subject,
			AmountTotalMinor:  d.Quote.GrossMinor,
			Currency:          "USD",
			Livemode:          false,
			CheckoutSessionID: sess.ID,
			Source:            "test",
		}
	}
	if _, err := h.svc.Credit(context.Background(), facts()); err != nil {
		t.Fatalf("the matching facts must credit: %v", err)
	}
	h.assertCreditedOnce(t, subject, res.DepositID, "25.00")

	mutations := map[string]func(*fakeSession){
		"one cent short": func(s *fakeSession) { s.AmountTotal-- },
		"one cent over":  func(s *fakeSession) { s.AmountTotal++ },
		"wrong currency": func(s *fakeSession) { s.Currency = "EUR" },
		"wrong livemode": func(s *fakeSession) { s.Livemode = true },
		"another org": func(s *fakeSession) {
			next := map[string]string{}
			for k, v := range s.Metadata {
				next[k] = v
			}
			next["tokevo_billing_subject_id"] = "org_00000000deadbeef"
			s.Metadata = next
		},
	}
	for name, mutate := range mutations {
		t.Run(name, func(t *testing.T) {
			snapshot := h.stripe.tamper(sess.ID, mutate)
			defer h.stripe.restoreSession(sess.ID, snapshot)

			_, err := h.svc.Credit(context.Background(), facts())
			if err == nil {
				t.Fatal("expected the verification to refuse")
			}
			pe := billing.AsProtocolError(err)
			if pe.Code != billing.CodeVerificationFailed {
				t.Errorf("code = %q, want a verification refusal", pe.Code)
			}
			if !pe.Terminal {
				t.Error("a mismatched payment will say the same thing on every read; it must be terminal")
			}
		})
	}

	contradictions := map[string]func(*fakeSession){
		"refunded with no refund object": func(s *fakeSession) { s.AmountRefunded = s.AmountTotal },
		"disputed with no dispute":       func(s *fakeSession) { s.Disputed = true },
	}
	for name, mutate := range contradictions {
		t.Run(name, func(t *testing.T) {
			snapshot := h.stripe.tamper(sess.ID, mutate)
			defer h.stripe.restoreSession(sess.ID, snapshot)

			_, err := h.svc.Credit(context.Background(), facts())
			if err == nil {
				t.Fatal("a self-contradictory provider view must be refused")
			}
			pe := billing.AsProtocolError(err)
			if pe.Code != billing.CodeVerificationFailed {
				t.Errorf("code = %q, want a verification refusal", pe.Code)
			}
			if !pe.Retryable {
				t.Error("a reversal object can lag its charge; the refusal must be retryable")
			}
		})
	}

	t.Run("another session", func(t *testing.T) {
		f := facts()
		f.CheckoutSessionID = "cs_someone_else"
		if _, err := h.svc.Credit(context.Background(), f); err == nil {
			t.Fatal("a claim naming an unknown session must be refused")
		}
	})

	h.assertCreditedOnce(t, subject, res.DepositID, "25.00")
}
