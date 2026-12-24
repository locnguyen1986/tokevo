package deposits_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"tokevo/billing/internal/app/deposits"
	"tokevo/billing/internal/domain/billing"
)

func parkedSessionlessDeposit(t *testing.T, h *harness, subject, key string) (billing.Deposit, string) {
	t.Helper()
	h.stripe.setDropNextSessionResponse()
	if _, err := h.svc.Create(context.Background(), deposits.CreateRequest{
		SubjectID: subject, ClientOpKey: key, Amount: "25.00", Currency: "USD",
	}); err == nil {
		t.Fatal("the create was supposed to lose its response")
	}
	dep := h.sessionlessDeposit(t, subject)

	lost := h.stripe.sessionForIdempotencyKey(t, billing.CheckoutIdempotencyKey(dep.DepositID))

	h.advance(48 * time.Hour)
	if out := h.sweep(t, deposits.ScanFull); out.Failed != 1 {
		t.Fatalf("the sweep reported %d failures, want 1 (the park)", out.Failed)
	}
	parked := h.deposit(t, dep.DepositID)
	if !parked.Parked() {
		t.Fatal("precondition: the deposit must be parked")
	}
	if parked.ProviderSessionID != "" {
		t.Fatal("precondition: the deposit must have no recorded session")
	}
	return parked, lost
}

func TestAParkedDepositIsRecoveredFromASuppliedSession(t *testing.T) {
	h := newHarness(t)
	subject := h.subject(t, 0xBF01)
	dep, lost := parkedSessionlessDeposit(t, h, subject, "op-candidate-ok")

	h.stripe.pay(lost)

	if _, err := h.store.RecordOperatorReconcile(context.Background(),
		billing.OperatorReconcileCommand{
			DepositID: dep.DepositID, Actor: "oncall@tokevo.test",
			Reason:             "found a paid session for this customer in the dashboard",
			CandidateSessionID: lost, Now: h.now,
		}); err != nil {
		t.Fatalf("record the operator request: %v", err)
	}
	if !h.deposit(t, dep.DepositID).Parked() {
		t.Fatal("the audited request must not un-park by itself")
	}

	out, err := h.svc.ReconcileNow(context.Background(), dep.DepositID, billing.ReconcileCandidate{SessionID: lost})
	if err != nil {
		t.Fatalf("a verified, paid session must recover the deposit: %v", err)
	}

	if out.ProviderSessionID != lost {
		t.Errorf("session id = %q, want the supplied %q", out.ProviderSessionID, lost)
	}
	if out.Parked() {
		t.Error("a recovered deposit must leave the parked state")
	}
	h.assertCreditedOnce(t, subject, dep.DepositID, "25.00")
	if n := h.countAudit(t, "deposit_reconcile", dep.DepositID); n != 1 {
		t.Errorf("audit rows = %d, want 1", n)
	}

	if again := h.sweep(t, deposits.ScanFull); again.Visited != 0 {
		t.Errorf("a recovered deposit is still swept (%d)", again.Visited)
	}
}

func TestASuppliedSessionMustProveItself(t *testing.T) {
	h := newHarness(t)
	subject := h.subject(t, 0xBF02)
	dep, lost := parkedSessionlessDeposit(t, h, subject, "op-candidate-bad")

	other := h.create(t, subject, "op-candidate-other", "25.00")
	h.stripe.pay(other.SessionID)

	for _, tc := range []struct {
		name, session, wantIn string
	}{
		{"another deposit's paid session", other.SessionID, "product binding"},
		{"a session that is not ours at all", "cs_never_existed", "provider"},
		{"the lost session, still unpaid", lost, "unsettled"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := h.svc.ReconcileNow(context.Background(), dep.DepositID, billing.ReconcileCandidate{SessionID: tc.session})
			if err == nil {
				t.Fatal("the candidate must be refused")
			}
			if !strings.Contains(strings.ToLower(err.Error()), tc.wantIn) {
				t.Errorf("the refusal should mention %q, got: %v", tc.wantIn, err)
			}
			after := h.deposit(t, dep.DepositID)
			if !after.Parked() {
				t.Error("a refused candidate must leave the deposit parked")
			}
			if after.ProviderSessionID != "" {
				t.Errorf("a refused candidate bound %q", after.ProviderSessionID)
			}
			if !after.CreditedPrincipal.IsZero() {
				t.Errorf("a refused candidate credited %s", after.CreditedPrincipal)
			}
		})
	}
	if d := h.deposit(t, other.DepositID); d.ProviderSessionID != other.SessionID {
		t.Errorf("the donor deposit lost its session: %q", d.ProviderSessionID)
	}
	h.assertInvariants(t)
}

func TestACandidateCannotOverrideABoundSession(t *testing.T) {
	h := newHarness(t)
	subject := h.subject(t, 0xBF03)
	res := h.create(t, subject, "op-candidate-override", "25.00")
	h.stripe.pay(res.SessionID)

	_, err := h.svc.ReconcileNow(context.Background(), res.DepositID, billing.ReconcileCandidate{SessionID: "cs_something_else"})
	if err == nil {
		t.Fatal("a candidate that disagrees with the bound session must be refused")
	}
	if !strings.Contains(err.Error(), "bound to") {
		t.Errorf("the refusal should name the conflict, got: %v", err)
	}
	if d := h.deposit(t, res.DepositID); !d.CreditedPrincipal.IsZero() {
		t.Errorf("the refused call credited %s", d.CreditedPrincipal)
	}

	if _, err := h.svc.ReconcileNow(context.Background(), res.DepositID, billing.ReconcileCandidate{}); err != nil {
		t.Fatalf("a bound deposit must reconcile without a candidate: %v", err)
	}
	h.assertCreditedOnce(t, subject, res.DepositID, "25.00")
}

func TestACandidateNeedsABindingSecret(t *testing.T) {
	h := newHarness(t)
	subject := h.subject(t, 0xBF04)
	dep, lost := parkedSessionlessDeposit(t, h, subject, "op-candidate-nosecret")
	h.stripe.pay(lost)

	svc := h.serviceWith(t, func(c *deposits.Config) { c.BindingSecrets = nil })
	if _, err := svc.ReconcileNow(context.Background(), dep.DepositID, billing.ReconcileCandidate{SessionID: lost}); err == nil {
		t.Fatal("without a binding secret a candidate cannot be proved and must be refused")
	}
	after := h.deposit(t, dep.DepositID)
	if !after.Parked() || after.ProviderSessionID != "" || !after.CreditedPrincipal.IsZero() {
		t.Errorf("the refusal changed state: parked=%v session=%q credited=%s",
			after.Parked(), after.ProviderSessionID, after.CreditedPrincipal)
	}
	if _, err := h.svc.ReconcileNow(context.Background(), dep.DepositID, billing.ReconcileCandidate{SessionID: lost}); err != nil {
		t.Fatalf("with the secret configured the same candidate must work: %v", err)
	}
	h.assertCreditedOnce(t, subject, dep.DepositID, "25.00")
}

func TestMixedIdentifiersAreRefused(t *testing.T) {
	h := newHarness(t)
	subject := h.subject(t, 0xBF05)
	res := h.create(t, subject, "op-mixed", "25.00")
	sess := h.stripe.pay(res.SessionID)
	dep := h.deposit(t, res.DepositID)
	if dep.ProviderPaymentID == "" {
		t.Fatal("precondition: the deposit must have a bound payment intent")
	}

	facts := billing.ProviderPaymentFacts{
		Provider:          billing.ProviderStripe,
		Paid:              true,
		DepositID:         res.DepositID,
		SubjectID:         subject,
		PaymentIntentID:   dep.ProviderPaymentID,
		CheckoutSessionID: "cs_a_foreign_products_session",
		AmountTotalMinor:  sess.AmountTotal,
		Currency:          "USD",
		Source:            "test:mixed-identifiers",
	}
	_, err := h.svc.Credit(context.Background(), facts)
	if err == nil {
		t.Fatal("facts naming two different provider objects must be refused")
	}
	pe := billing.AsProtocolError(err)
	if pe == nil || pe.Code != billing.CodeVerificationFailed {
		t.Errorf("code = %v, want a verification refusal", err)
	}
	if !pe.Terminal {
		t.Error("a contradictory set of identifiers says the same thing every time; it must be terminal")
	}
	if !strings.Contains(err.Error(), "checkout session") {
		t.Errorf("the refusal should name the conflicting object, got: %v", err)
	}
	if d := h.deposit(t, res.DepositID); !d.CreditedPrincipal.IsZero() {
		t.Fatalf("credited %s from facts that contradict themselves", d.CreditedPrincipal)
	}

	facts.CheckoutSessionID = sess.ID
	if _, err := h.svc.Credit(context.Background(), facts); err != nil {
		t.Fatalf("agreeing identifiers must credit: %v", err)
	}
	h.assertCreditedOnce(t, subject, res.DepositID, "25.00")
}

func TestMixedIdentifiersCoverEveryProviderObject(t *testing.T) {
	h := newHarness(t)
	subject := h.subject(t, 0xBF06)
	res := h.create(t, subject, "op-mixed-wide", "25.00")
	h.stripe.pay(res.SessionID)
	h.advance(time.Hour)
	h.sweep(t, deposits.ScanFull)
	h.assertCreditedOnce(t, subject, res.DepositID, "25.00")
	dep := h.deposit(t, res.DepositID)

	for name, mutate := range map[string]func(*billing.ProviderPaymentFacts){
		"charge":              func(f *billing.ProviderPaymentFacts) { f.ChargeID = "ch_foreign" },
		"balance transaction": func(f *billing.ProviderPaymentFacts) { f.BalanceTransactionID = "txn_foreign" },
		"customer":            func(f *billing.ProviderPaymentFacts) { f.CustomerID = "cus_foreign" },
	} {
		t.Run(name, func(t *testing.T) {
			facts := billing.ProviderPaymentFacts{
				Provider:          billing.ProviderStripe,
				Paid:              true,
				DepositID:         res.DepositID,
				SubjectID:         subject,
				CheckoutSessionID: dep.ProviderSessionID,
				AmountTotalMinor:  dep.Quote.GrossMinor,
				Currency:          "USD",
				Source:            "test:mixed-" + name,
			}
			mutate(&facts)
			_, err := h.svc.Credit(context.Background(), facts)
			if err == nil {
				t.Fatalf("facts naming a foreign %s must be refused", name)
			}
			if !strings.Contains(err.Error(), name) {
				t.Errorf("the refusal should name the %s, got: %v", name, err)
			}
		})
	}
	h.assertCreditedOnce(t, subject, res.DepositID, "25.00")
}
