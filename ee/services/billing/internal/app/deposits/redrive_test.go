package deposits_test

import (
	"context"
	"testing"
	"time"

	"tokevo/billing/internal/app/deposits"
	"tokevo/billing/internal/domain/billing"
)

func crashedCreate(t *testing.T, h *harness, subject, key string) string {
	t.Helper()
	h.stripe.setFailNextSessionCreate()
	_, err := h.svc.Create(context.Background(), deposits.CreateRequest{
		SubjectID: subject, ClientOpKey: key, Amount: "25.00", Currency: "USD",
	})
	if err == nil {
		t.Fatal("the create was supposed to fail at the provider")
	}
	deps, lerr := h.store.ListNonterminalDeposits(context.Background(),
		billing.DepositSweepQuery{Limit: 10, Now: h.now})
	if lerr != nil {
		t.Fatal(lerr)
	}
	for _, d := range deps {
		if d.SubjectID == subject && d.ProviderSessionID == "" {
			return d.DepositID
		}
	}
	t.Fatal("no session-less deposit was left behind by the crashed create")
	return ""
}

func TestACrashedCreateIsRedrivenInsideTheWindow(t *testing.T) {
	h := newHarness(t)
	subject := h.subject(t, 0xBC01)
	depositID := crashedCreate(t, h, subject, "op-redrive-ok")

	h.advance(time.Hour)
	out := h.sweep(t, deposits.ScanFull)
	if out.Failed != 0 {
		t.Fatalf("the sweep failed %d deposits; a re-drive inside the window must succeed", out.Failed)
	}
	d := h.deposit(t, depositID)
	if d.ProviderSessionID == "" {
		t.Fatal("the sweep must re-drive a session-less deposit inside the window")
	}
	h.stripe.pay(d.ProviderSessionID)
	h.advance(time.Hour)
	h.sweep(t, deposits.ScanFull)
	h.assertCreditedOnce(t, subject, depositID, "25.00")
}

func TestACrashedCreatePastTheWindowIsParked(t *testing.T) {
	h := newHarness(t)
	subject := h.subject(t, 0xBC02)
	depositID := crashedCreate(t, h, subject, "op-redrive-late")

	h.advance(48 * time.Hour)
	out := h.sweep(t, deposits.ScanFull)
	if out.Failed != 1 {
		t.Fatalf("the sweep reported %d failures, want 1: an unsafe re-drive must be refused",
			out.Failed)
	}
	d := h.deposit(t, depositID)
	if d.ProviderSessionID != "" {
		t.Fatalf("a session was created past the idempotency window: %q", d.ProviderSessionID)
	}
	if d.LastError == "" {
		t.Error("a parked deposit must record why the machine stopped")
	}
	if !d.Nonterminal() {
		t.Error("parking must not invent a terminal provider verdict")
	}
	if !d.CreditedPrincipal.IsZero() {
		t.Errorf("credited %s for a deposit that never had a session", d.CreditedPrincipal)
	}

	_, err := h.svc.Create(context.Background(), deposits.CreateRequest{
		SubjectID: subject, ClientOpKey: "op-redrive-late", Amount: "25.00", Currency: "USD",
	})
	if err == nil {
		t.Fatal("a retry past the window must not mint a second session")
	}
	if pe := billing.AsProtocolError(err); pe == nil || pe.Code != billing.CodeOperatorReview {
		t.Errorf("error = %v, want %s", err, billing.CodeOperatorReview)
	}

	if _, err := h.store.CloseDepositManually(context.Background(), billing.CloseDepositCommand{
		DepositID: depositID, Actor: "oncall@tokevo.test",
		Reason: "crashed create past the idempotency window; no session ever existed",
		Now:    h.now,
	}); err != nil {
		t.Fatalf("an operator must be able to close a parked deposit: %v", err)
	}
	if again := h.sweep(t, deposits.ScanFull); again.Visited != 0 {
		t.Errorf("a closed deposit is still swept (%d)", again.Visited)
	}
}

func TestAutomaticRedriveCanBeDisabled(t *testing.T) {
	h := newHarness(t)
	subject := h.subject(t, 0xBC03)
	depositID := crashedCreate(t, h, subject, "op-redrive-off")

	svc := h.serviceWithProviderWindow(t, -1)
	h.advance(time.Minute)
	out, err := svc.Scan(context.Background(), deposits.ScanOptions{
		Kind: deposits.ScanFull, Limit: 100, AlertAfter: time.Hour,
	})
	if err != nil {
		t.Fatal(err)
	}
	if out.Failed != 1 {
		t.Fatalf("with re-drive disabled the sweep reported %d failures, want 1", out.Failed)
	}
	if d := h.deposit(t, depositID); d.ProviderSessionID != "" {
		t.Errorf("a session was created with automatic re-drive disabled: %q",
			d.ProviderSessionID)
	}
}
