package deposits_test

import (
	"context"
	"errors"
	"testing"
	"time"
	"tokevo/billing/internal/domain/billing"
)

func TestEnsureStripeCustomerNeverCallsTheProviderWithoutAWallet(t *testing.T) {
	h := newHarness(t)
	calls := 0
	id, created, err := h.store.EnsureProviderCustomer(context.Background(), "org_00000000deadbeef", billing.ProviderStripe,
		bindWith(func(context.Context) (string, error) {
			calls++
			return "cus_should_not_exist", nil
		}))
	if err == nil {
		t.Fatal("an unknown billing subject must be refused")
	}
	if calls != 0 {
		t.Errorf("the provider was called %d times for a wallet that does not exist", calls)
	}
	if id != "" || created {
		t.Errorf("a refused binding returned (%q, %v)", id, created)
	}
}

func TestEnsureStripeCustomerSurfacesAProviderFailure(t *testing.T) {
	h := newHarness(t)
	subject := h.subject(t, 0xBA01)
	boom := errors.New("stripe is down")

	if _, _, err := h.store.EnsureProviderCustomer(context.Background(), subject, billing.ProviderStripe,
		bindWith(func(context.Context) (string, error) { return "", boom })); !errors.Is(err, boom) {
		t.Fatalf("the provider's error must reach the caller unchanged, got %v", err)
	}
	if w := h.wallet(t, subject); w.StripeCustomerID != "" {
		t.Errorf("the wallet was bound to %q despite a failed create", w.StripeCustomerID)
	}

	if _, _, err := h.store.EnsureProviderCustomer(context.Background(), subject, billing.ProviderStripe,
		bindWith(func(context.Context) (string, error) { return "   ", nil })); err == nil {
		t.Error("an empty customer id must be refused")
	}
	if w := h.wallet(t, subject); w.StripeCustomerID != "" {
		t.Errorf("the wallet was bound to %q from an empty create", w.StripeCustomerID)
	}

	id, created, err := h.store.EnsureProviderCustomer(context.Background(), subject, billing.ProviderStripe,
		bindWith(func(context.Context) (string, error) { return "cus_recovered", nil }))
	if err != nil {
		t.Fatalf("binding after two failures: %v", err)
	}
	if !created || id != "cus_recovered" {
		t.Errorf("got (%q, %v), want (cus_recovered, true)", id, created)
	}
	if w := h.wallet(t, subject); w.StripeCustomerID != "cus_recovered" {
		t.Errorf("wallet customer = %q, want cus_recovered", w.StripeCustomerID)
	}
}

func TestEnsureStripeCustomerDoesNotRecreateABoundCustomer(t *testing.T) {
	h := newHarness(t)
	subject := h.subject(t, 0xBA02)
	ctx := context.Background()

	if _, created, err := h.store.EnsureProviderCustomer(ctx, subject, billing.ProviderStripe,
		bindWith(func(context.Context) (string, error) { return "cus_first", nil })); err != nil || !created {
		t.Fatalf("first binding: created=%v err=%v", created, err)
	}

	calls := 0
	id, created, err := h.store.EnsureProviderCustomer(ctx, subject, billing.ProviderStripe,
		bindWith(func(context.Context) (string, error) {
			calls++
			return "cus_second", nil
		}))
	if err != nil {
		t.Fatalf("second call: %v", err)
	}
	if calls != 0 {
		t.Errorf("the provider was called %d times for an already-bound wallet", calls)
	}
	if id != "cus_first" || created {
		t.Errorf("got (%q, %v), want (cus_first, false)", id, created)
	}

	if _, derr := h.pool(t).Exec(ctx,
		`UPDATE wallets SET stripe_customer_id = 'cus_other' WHERE org_public_id = $1`,
		subject); derr == nil {
		t.Error("the wallet trigger must refuse a customer rebind")
	}
}

func TestEnsureStripeCustomerRefusesAMissingCreateFunction(t *testing.T) {
	h := newHarness(t)
	subject := h.subject(t, 0xBA03)
	if _, _, err := h.store.EnsureProviderCustomer(context.Background(), subject, billing.ProviderStripe, billing.CustomerBinding{}); err == nil {
		t.Fatal("a nil create function must be refused")
	}
}

func bindWith(create func(context.Context) (string, error)) billing.CustomerBinding {
	return billing.CustomerBinding{
		Create:         func(ctx context.Context, _ []byte) (string, error) { return create(ctx) },
		Request:        []byte(`{"test":true}`),
		IdempotencyKey: "wallet:test:customer:v1",
		Policy:         billing.IdempotencyPolicy{MaxKeyLen: 255, RetentionWindow: 24 * time.Hour},
	}
}
