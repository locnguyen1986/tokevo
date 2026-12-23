package deposits_test

import (
	"context"
	"testing"
	"time"

	"tokevo/billing/internal/app/deposits"
	"tokevo/billing/internal/domain/billing"
)

// undocumentedRetention is a provider that never says how long it remembers an
// idempotency key, so no create may ever be re-driven.
type undocumentedRetention struct{ billing.PaymentProvider }

func (undocumentedRetention) IdempotencyPolicy() billing.IdempotencyPolicy {
	return billing.IdempotencyPolicy{MaxKeyLen: 64}
}

// The deposit row is durable before the provider is called. A duplicate request
// or a sweep that finds it while that call is still running must not hand it to
// an operator; once the call cannot still be running, it must.
func TestACreateStillRunningIsNotParked(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	stripe, err := h.registry.Get(billing.ProviderStripe)
	if err != nil {
		t.Fatal(err)
	}
	registry, err := billing.NewProviderRegistry(billing.ProviderStripe, undocumentedRetention{stripe})
	if err != nil {
		t.Fatal(err)
	}
	svc, err := deposits.New(h.store, registry, h.depositConfig(), deposits.NewMetrics(), h.clock)
	if err != nil {
		t.Fatal(err)
	}
	subject := h.subject(t, 0x9301)
	req := deposits.CreateRequest{SubjectID: subject, ClientOpKey: "op-running", Amount: "25.00", Currency: "USD"}
	h.stripe.setDropNextSessionResponse()
	if _, err := svc.Create(ctx, req); err == nil {
		t.Fatal("the create was supposed to lose its response")
	}
	depositID := h.sessionlessDeposit(t, subject).DepositID

	_, err = svc.Create(ctx, req)
	pe := billing.AsProtocolError(err)
	if pe == nil || pe.Code != billing.CodePurchaseInProgress || !pe.Retryable || pe.Terminal {
		t.Fatalf("a duplicate while the create may be running = %v, want a retryable %s", err, billing.CodePurchaseInProgress)
	}
	if _, err := svc.Reconcile(ctx, h.deposit(t, depositID)); err == nil {
		t.Fatal("a reconcile while the create may be running must report that it is waiting")
	}
	if h.deposit(t, depositID).Parked() {
		t.Fatal("a deposit whose create may still be running was parked")
	}

	h.advance(5 * time.Minute)
	if _, err := svc.Create(ctx, req); err == nil {
		t.Fatal("a create of unknown outcome must not be sent again")
	}
	if !h.deposit(t, depositID).Parked() {
		t.Fatal("a create whose outcome is lost must be parked")
	}
	if _, created, _ := h.stripe.counts(); created != 1 {
		t.Fatalf("%d sessions at the provider, want 1", created)
	}
}
