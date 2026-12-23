package deposits_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"tokevo/billing/internal/app/deposits"
	"tokevo/billing/internal/domain/billing"
)

// "Another request with this key is in progress" is not a refusal: the first
// request may be about to refund the customer, so the credit reserved for it
// must not be handed back.
func TestARefundKeyInUseKeepsTheReservation(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	subject := h.subject(t, 0x9201)
	dep, _ := creditedDeposit(t, h, subject, "keyinuse", "25.00")
	h.stripe.refundKeyInUse = true
	if _, err := h.svc.RefundDeposit(ctx, refundReq(dep.DepositID)); err == nil {
		t.Fatal("the first drive cannot succeed: the provider answered that the key is in use")
	}
	var state string
	if err := h.pool(t).QueryRow(ctx,
		`SELECT state FROM refund_orders WHERE deposit_id = $1::uuid`, dep.DepositID).Scan(&state); err != nil {
		t.Fatal(err)
	}
	if state != string(billing.RefundOrderProviderRequested) {
		t.Fatalf("order = %s, want it still waiting for the provider", state)
	}
	if n := countRefundDebits(t, h, dep.DepositID); n != 0 {
		t.Fatalf("%d refund debits before the provider answered", n)
	}
}

// One unreadable dispute in a window is reported and holds the watermark, while
// the readable one beside it is settled.
func TestAnUnreadableDisputeDoesNotHideTheOthers(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	stripe, err := h.registry.Get(billing.ProviderStripe)
	if err != nil {
		t.Fatal(err)
	}
	disc := &discoveringStripe{PaymentProvider: stripe, complete: true}
	registry, err := billing.NewProviderRegistry(billing.ProviderStripe, disc)
	if err != nil {
		t.Fatal(err)
	}
	svc, err := deposits.New(h.store, registry, h.depositConfig(), deposits.NewMetrics(), h.clock)
	if err != nil {
		t.Fatal(err)
	}
	subject := h.subject(t, 0x9202)
	_, sess := h.creditedDeposit(t, subject, "disc-bad", "30.00")
	if _, err := svc.DiscoverDisputes(ctx, 0); err != nil {
		t.Fatal(err)
	}
	h.advance(time.Hour)
	h.stripe.openDispute(sess.ID, "du_good", "needs_response", sess.AmountTotal)
	facts, err := stripe.ReadDispute(ctx, "du_good")
	if err != nil {
		t.Fatal(err)
	}
	disc.set([]billing.DiscoveredDispute{{Facts: facts, UpdatedAt: h.now}}, true, nil)
	disc.failures = []billing.DisputeDiscoveryFailure{{DisputeID: "du_bad", Err: errors.New("unreadable amount")}}
	rep, err := svc.DiscoverDisputes(ctx, 0)
	if err == nil || rep.ItemFailures != 1 || rep.Settled != 1 || rep.Advanced != 0 {
		t.Fatalf("report = %+v, err = %v; want one settled, one failed, no advance", rep, err)
	}
}

// TestAProviderDetachPromotesTheNextCard: a card removed at the provider is the
// default, another card is saved, and auto top-up charges the default. The next
// card has to take over without anybody loading the card list.
func TestAProviderDetachPromotesTheNextCard(t *testing.T) {
	h := newHarness(t)
	// A production clock carries nanoseconds and timestamptz keeps microseconds.
	h.now = h.now.Add(123456789 * time.Nanosecond)
	ctx := context.Background()
	subject := h.subject(t, 0x9102)
	first := h.saveCard(t, subject, "detach-a", "visa", "4242")
	second := h.saveCard(t, subject, "detach-b", "mastercard", "4444")
	if !first.IsDefault {
		t.Fatal("the first card saved is expected to be the default")
	}
	if _, err := h.svc.SetAutoTopup(ctx, deposits.SetAutoTopupRequest{
		SubjectID: subject, Enabled: true, Threshold: "5", Amount: "20",
	}); err != nil {
		t.Fatal(err)
	}
	for _, event := range []string{"evt_detach_1", "evt_detach_2"} {
		h.deliver(t, paymentMethodDetachedEvent(event, first.ProviderPaymentMethodID))
		candidates, err := h.store.ListAutoTopupCandidates(ctx, h.now, 10)
		if err != nil {
			t.Fatal(err)
		}
		if len(candidates) != 1 || candidates[0].DefaultCard.PaymentMethodID != second.PaymentMethodID {
			t.Fatalf("after %s the candidates are %+v, want the wallet with its second card", event, candidates)
		}
	}
}
