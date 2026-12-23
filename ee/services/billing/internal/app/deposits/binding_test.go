package deposits_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"tokevo/billing/internal/app/deposits"
	"tokevo/billing/internal/domain/billing"
)

func mintedFor(t *testing.T, h *harness, depositID string) string {
	t.Helper()
	dep := h.deposit(t, depositID)
	return h.binder(t).Sign(billing.BindingOf(dep))
}

func TestMetadataOnlyRecoveryRefusesAnUnboundObject(t *testing.T) {
	h := newHarness(t)
	subject := h.subject(t, 0xB801)
	res := h.create(t, subject, "op-unbound", "25.00")
	sess := h.stripe.session(res.SessionID)

	h.deliver(t, unboundIntentSucceededEvent("evt_unbound", "pi_foreign_001", sess, false,
		subject, res.DepositID, ""))

	if d := h.deposit(t, res.DepositID); !d.CreditedPrincipal.IsZero() {
		t.Fatalf("credited %s from a provider object with no product binding", d.CreditedPrincipal)
	}
	if state := h.inboxState(t, "evt_unbound"); state != "failed" {
		t.Errorf("inbox state = %q, want failed", state)
	}
	h.assertInvariants(t)
}

func TestMetadataOnlyRecoveryRefusesATagForDifferentTerms(t *testing.T) {
	h := newHarness(t)
	subject := h.subject(t, 0xB802)
	res := h.create(t, subject, "op-wrongterms", "25.00")
	dep := h.deposit(t, res.DepositID)
	sess := h.stripe.session(res.SessionID)

	for name, tampered := range map[string]billing.DepositBinding{
		"different gross": {
			DepositID: dep.DepositID, SubjectID: dep.SubjectID,
			GrossMinor: dep.Quote.GrossMinor + 1, QuoteVersion: dep.Quote.ScheduleID,
		},
		"different subject": {
			DepositID: dep.DepositID, SubjectID: "org_0000000000000000",
			GrossMinor: dep.Quote.GrossMinor, QuoteVersion: dep.Quote.ScheduleID,
		},
		"different quote version": {
			DepositID: dep.DepositID, SubjectID: dep.SubjectID,
			GrossMinor: dep.Quote.GrossMinor, QuoteVersion: "some-other-schedule",
		},
	} {
		tag := h.binder(t).Sign(tampered)
		eventID := "evt_tampered_" + strings.ReplaceAll(name, " ", "_")
		h.deliver(t, unboundIntentSucceededEvent(eventID, "pi_foreign_"+eventID, sess, false,
			subject, res.DepositID, tag))
		if d := h.deposit(t, res.DepositID); !d.CreditedPrincipal.IsZero() {
			t.Fatalf("%s: credited %s on a tag minted for other terms", name, d.CreditedPrincipal)
		}
		if state := h.inboxState(t, eventID); state != "failed" {
			t.Errorf("%s: inbox state = %q, want failed", name, state)
		}
	}
}

func TestMetadataOnlyRecoveryNeedsTheAccountToConfirm(t *testing.T) {
	h := newHarness(t)
	subject := h.subject(t, 0xB803)
	res := h.create(t, subject, "op-noconfirm", "25.00")
	sess := h.stripe.session(res.SessionID)

	h.deliver(t, unboundIntentSucceededEvent("evt_noconfirm", "pi_foreign_002", sess, false,
		subject, res.DepositID, mintedFor(t, h, res.DepositID)))

	if d := h.deposit(t, res.DepositID); !d.CreditedPrincipal.IsZero() {
		t.Fatalf("credited %s for a payment the configured account does not report as settled",
			d.CreditedPrincipal)
	}
	if state := h.inboxState(t, "evt_noconfirm"); state != "failed" {
		t.Errorf("inbox state = %q, want failed", state)
	}
}

func TestMetadataOnlyRecoveryCreditsALegitimateUnboundIntent(t *testing.T) {
	h := newHarness(t)
	subject := h.subject(t, 0xB804)
	h.stripe.setOmitNextSessionPaymentIntent()
	res := h.create(t, subject, "op-legit-unbound", "25.00")

	dep := h.deposit(t, res.DepositID)
	if dep.ProviderSessionID == "" {
		t.Fatal("precondition: the deposit must own a session to converge on")
	}
	if dep.ProviderPaymentID != "" {
		t.Fatalf("precondition: the intent must be unrecorded, got %q", dep.ProviderPaymentID)
	}

	h.stripe.pay(res.SessionID)
	sess := h.stripe.session(res.SessionID)
	tag := h.binder(t).Sign(billing.BindingOf(dep))

	h.deliver(t, unboundIntentSucceededEvent("evt_legit", sess.PaymentIntentID, sess, false,
		subject, res.DepositID, tag))

	h.assertCreditedOnce(t, subject, res.DepositID, "25.00")
	if state := h.inboxState(t, "evt_legit"); state != "processed" {
		t.Errorf("inbox state = %q, want processed", state)
	}
	h.deliver(t, unboundIntentSucceededEvent("evt_legit_again", sess.PaymentIntentID, sess, false,
		subject, res.DepositID, tag))
	h.assertCreditedOnce(t, subject, res.DepositID, "25.00")
}

func TestMetadataOnlyRecoveryIsRefusedWithoutASecret(t *testing.T) {
	h := newHarness(t)
	svc := h.serviceWith(t, func(c *deposits.Config) { c.BindingSecrets = nil })
	subject := h.subject(t, 0xB805)
	res := h.create(t, subject, "op-nosecret", "25.00")
	h.stripe.pay(res.SessionID)
	sess := h.stripe.session(res.SessionID)

	facts := billing.ProviderPaymentFacts{
		Provider:         billing.ProviderStripe,
		Paid:             true,
		DepositID:        res.DepositID,
		SubjectID:        subject,
		Binding:          mintedFor(t, h, res.DepositID),
		AmountTotalMinor: sess.AmountTotal,
		Currency:         "USD",
		Source:           "test:no-secret",
	}
	if _, err := svc.Credit(context.Background(), facts); err == nil {
		t.Fatal("metadata-only recovery must be refused when no binding secret is configured")
	}
	if d := h.deposit(t, res.DepositID); !d.CreditedPrincipal.IsZero() {
		t.Fatalf("credited %s with no binding secret configured", d.CreditedPrincipal)
	}

	facts.CheckoutSessionID = sess.ID
	facts.PaymentIntentID = sess.PaymentIntentID
	if _, err := svc.Credit(context.Background(), facts); err != nil {
		t.Fatalf("session-resolved settlement must still work without a binding secret: %v", err)
	}
	h.assertCreditedOnce(t, subject, res.DepositID, "25.00")
}

func TestOperatorReplayChecksCurrentProviderState(t *testing.T) {
	for _, tc := range []struct {
		name  string
		spoil func(h *harness, sessionID string)
	}{
		{"refunded", func(h *harness, id string) { h.stripe.refund(id) }},
		{"disputed", func(h *harness, id string) { h.stripe.dispute(id) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t)
			subject := h.subject(t, 0xB806)
			res := h.create(t, subject, "op-replay-"+tc.name, "25.00")
			paid := h.stripe.pay(res.SessionID)

			h.ingest(t, checkoutCompletedEvent("evt_replay_"+tc.name, paid, false))

			tc.spoil(h, res.SessionID)
			if _, err := h.store.ReplayInboxEvent(context.Background(),
				"evt_replay_"+tc.name, "oncall@tokevo.test", "", "customer says the credit is missing",
				h.now); err != nil {
				t.Fatalf("replay: %v", err)
			}

			h.drain(t)

			if d := h.deposit(t, res.DepositID); !d.CreditedPrincipal.IsZero() {
				t.Fatalf("a replay credited %s for a %s payment", d.CreditedPrincipal, tc.name)
			}
			if got := h.countEffects(t, "deposit_credit", res.DepositID); got != 0 {
				t.Errorf("deposit_credit effects = %d, want 0", got)
			}
			h.assertInvariants(t)
		})
	}
}

func TestOperatorReplayStillCreditsAGoodPayment(t *testing.T) {
	h := newHarness(t)
	subject := h.subject(t, 0xB807)
	res := h.create(t, subject, "op-replay-good", "25.00")
	paid := h.stripe.pay(res.SessionID)
	h.ingest(t, checkoutCompletedEvent("evt_replay_good", paid, false))

	if _, err := h.store.ReplayInboxEvent(context.Background(), "evt_replay_good",
		"oncall@tokevo.test", "", "re-running a stuck event", h.now); err != nil {
		t.Fatalf("replay: %v", err)
	}
	h.drain(t)

	h.assertCreditedOnce(t, subject, res.DepositID, "25.00")
	if state := h.inboxState(t, "evt_replay_good"); state != "processed" {
		t.Errorf("inbox state = %q, want processed", state)
	}
}

func TestAReadThatSeesARefundRefusesTheCredit(t *testing.T) {
	h := newHarness(t)
	subject := h.subject(t, 0xB808)
	res := h.create(t, subject, "op-sweep-refunded", "25.00")
	h.stripe.pay(res.SessionID)
	h.stripe.refund(res.SessionID)

	h.advance(time.Hour)
	out := h.sweep(t, deposits.ScanFull)
	if out.Failed != 1 {
		t.Errorf("sweep failures = %d, want 1: a refunded payment must refuse rather than credit",
			out.Failed)
	}
	if d := h.deposit(t, res.DepositID); !d.CreditedPrincipal.IsZero() {
		t.Fatalf("credited %s for a refunded payment", d.CreditedPrincipal)
	}
	h.assertInvariants(t)
}
