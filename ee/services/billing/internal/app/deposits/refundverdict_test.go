package deposits_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"tokevo/billing/internal/domain/billing"
	"tokevo/billing/internal/domain/money"
)

func refundOrderRow(t *testing.T, h *harness, orderID string) billing.RefundOrder {
	t.Helper()
	o, err := h.store.ReadRefundOrder(context.Background(), orderID)
	if err != nil {
		t.Fatalf("read refund order %s: %v", orderID, err)
	}
	return o
}

func refundInputFor(dep billing.Deposit, orderID string) billing.RefundPaymentInput {
	return billing.RefundPaymentInput{
		RefundOrderID:   orderID,
		DepositID:       dep.DepositID,
		ChargeID:        dep.ProviderChargeID,
		PaymentIntentID: dep.ProviderPaymentID,
		AmountMinor:     dep.Quote.PrincipalMinor,
		Currency:        dep.Quote.Currency,
		Reason:          "requested_by_customer",
		IdempotencyKey:  billing.RefundIdempotencyKey(orderID),
	}
}

func reserveCommandFor(
	t *testing.T, h *harness, dep billing.Deposit, orderID string, in billing.RefundPaymentInput,
) billing.ReserveRefundCommand {
	t.Helper()
	body, err := json.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	return billing.ReserveRefundCommand{
		RefundOrderID:        orderID,
		DepositID:            dep.DepositID,
		Actor:                "oncall@tokevo",
		Reason:               "verdict test",
		RequestedAmount:      dep.Quote.PrincipalAmount,
		RequestedAmountMinor: dep.Quote.PrincipalMinor,
		Currency:             dep.Quote.Currency,
		ProviderRequest:      body,
		Now:                  h.now,
	}
}

func availableOf(t *testing.T, h *harness, subject string) money.Amount {
	t.Helper()
	avail, err := h.wallet(t, subject).Available()
	if err != nil {
		t.Fatal(err)
	}
	return avail
}

func TestRefundRecoveryDoesNotDuplicateAPendingCreateAfterKeyEviction(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	subject := h.subject(t, 0xB4D1)
	dep, sess := creditedDeposit(t, h, subject, "evict", "25.00")

	h.stripe.nextRefundCreateStatus = "pending"
	h.stripe.dropNextRefundCreateResponse = true
	lost, err := h.svc.RefundDeposit(ctx, refundReq(dep.DepositID))
	if err == nil {
		t.Fatal("expected the lost response to surface as an error")
	}
	orderID := lost.Order.RefundOrderID
	if orderID == "" {
		t.Fatalf("the verb must hand back the order it opened: %+v", lost)
	}
	if got := h.stripe.refundObjectsOnCharge(sess.ChargeID); got != 1 {
		t.Fatalf("fixture: provider refund objects = %d, want 1", got)
	}

	h.stripe.evictRefundIdempotencyKey(billing.RefundIdempotencyKey(orderID))

	h.advance(5 * time.Minute)
	if _, serr := h.svc.SweepRefundOrders(ctx, time.Minute, time.Minute, 100); serr != nil {
		t.Fatalf("sweep: %v", serr)
	}

	if got := h.stripe.refundObjectsOnCharge(sess.ChargeID); got != 1 {
		t.Fatalf("provider refund objects = %d, want exactly 1: the recovery created a "+
			"second refund of the customer's money", got)
	}
	if got := h.stripe.refundCreateCount(); got != 1 {
		t.Fatalf("provider create calls = %d, want 1 (the recovery binds, never re-creates)", got)
	}
	bound := refundOrderRow(t, h, orderID)
	if bound.ProviderRefundID == "" {
		t.Fatal("the recovery must bind the refund it found rather than leaving the order unbound")
	}
	if bound.State != billing.RefundOrderProviderRequested {
		t.Fatalf("a pending refund must leave the order in flight, got %s", bound.State)
	}
	if got := countRefundDebits(t, h, dep.DepositID); got != 0 {
		t.Fatalf("a pending refund must not settle, got %d effects", got)
	}

	h.stripe.settlePendingRefund(bound.ProviderRefundID)
	h.advance(5 * time.Minute)
	if _, serr := h.svc.SweepRefundOrders(ctx, time.Minute, time.Minute, 100); serr != nil {
		t.Fatalf("sweep after settlement: %v", serr)
	}
	if got := countRefundDebits(t, h, dep.DepositID); got != 1 {
		t.Fatalf("refund_debit effects = %d, want 1", got)
	}
	if got := h.stripe.refundObjectsOnCharge(sess.ChargeID); got != 1 {
		t.Fatalf("provider refund objects = %d, want 1", got)
	}
	h.assertInvariants(t)
}

func TestRefundRecoveryWithARetainedKeyStillCreatesOnce(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	subject := h.subject(t, 0xB4D2)
	dep, sess := creditedDeposit(t, h, subject, "retain", "25.00")

	h.stripe.nextRefundCreateStatus = "pending"
	h.stripe.dropNextRefundCreateResponse = true
	if _, err := h.svc.RefundDeposit(ctx, refundReq(dep.DepositID)); err == nil {
		t.Fatal("expected the lost response to surface as an error")
	}
	h.advance(5 * time.Minute)
	if _, err := h.svc.SweepRefundOrders(ctx, time.Minute, time.Minute, 100); err != nil {
		t.Fatalf("sweep: %v", err)
	}
	if got := h.stripe.refundObjectsOnCharge(sess.ChargeID); got != 1 {
		t.Fatalf("provider refund objects = %d, want 1", got)
	}
	if got := h.stripe.refundCreateCount(); got != 1 {
		t.Fatalf("provider create calls = %d, want 1: the recovery must resolve from the "+
			"charge rather than leaning on the provider's idempotency record", got)
	}
	h.assertInvariants(t)
}

func TestRefundProviderReplayComparesTheStoredBody(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	subject := h.subject(t, 0xB4D3)
	dep, sess := creditedDeposit(t, h, subject, "replay", "25.00")

	in := refundInputFor(dep, uuid.NewString())
	first, err := h.gw.RefundPayment(ctx, in)
	if err != nil {
		t.Fatalf("first refund: %v", err)
	}
	if first.Refund.RefundID == "" {
		t.Fatal("the create must name its refund object")
	}

	replay, rerr := h.gw.RefundPayment(ctx, in)
	if rerr != nil {
		t.Fatalf("a byte-identical replay must succeed: %v", rerr)
	}
	if replay.Refund.RefundID != first.Refund.RefundID {
		t.Fatalf("the replay returned refund %s, not %s",
			replay.Refund.RefundID, first.Refund.RefundID)
	}
	if got := h.stripe.refundObjectsOnCharge(sess.ChargeID); got != 1 {
		t.Fatalf("provider refund objects after a replay = %d, want 1", got)
	}

	drifted := in
	drifted.AmountMinor = dep.Quote.GrossMinor
	if _, derr := h.gw.RefundPayment(ctx, drifted); derr == nil {
		t.Fatal("the same idempotency key with a different body must be refused")
	}
	if got := h.stripe.refundObjectsOnCharge(sess.ChargeID); got != 1 {
		t.Fatalf("a refused replay must create nothing, objects = %d", got)
	}
}

func TestRefundRecoveryWaitsOnAnUntaggedInFlightRefund(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	subject := h.subject(t, 0xB4D4)
	dep, sess := creditedDeposit(t, h, subject, "undecidable", "25.00")

	h.stripe.nextRefundCreateStatus = "pending"
	h.stripe.dropNextRefundCreateResponse = true
	lost, err := h.svc.RefundDeposit(ctx, refundReq(dep.DepositID))
	if err == nil {
		t.Fatal("expected the lost response to surface as an error")
	}
	orderID := lost.Order.RefundOrderID
	h.stripe.evictRefundIdempotencyKey(billing.RefundIdempotencyKey(orderID))
	h.stripe.hideRefundMetadata(true)

	_, rerr := h.svc.RefundDeposit(ctx, refundReq(dep.DepositID))
	var pe *billing.ProtocolError
	if !errors.As(rerr, &pe) {
		t.Fatalf("expected a protocol error, got %v", rerr)
	}
	if pe.Code != billing.CodeRefundOrderAwaitsProviderRefund {
		t.Fatalf("expected %s, got %s (%s)",
			billing.CodeRefundOrderAwaitsProviderRefund, pe.Code, pe.Message)
	}
	if !pe.Retryable {
		t.Fatal("the refusal must be retryable: the provider resolves it without a human")
	}
	if got := h.stripe.refundObjectsOnCharge(sess.ChargeID); got != 1 {
		t.Fatalf("provider refund objects = %d, want 1: nothing may be created beside an "+
			"in-flight refund of our own amount", got)
	}
	if avail := availableOf(t, h, subject); !avail.IsZero() {
		t.Fatalf("available = %s, want 0 while the refund is undecided", avail)
	}
	if refundOrderRow(t, h, orderID).State != billing.RefundOrderProviderRequested {
		t.Fatal("the order must stay in flight")
	}

	h.stripe.settlePendingRefund("re_b4b_0001")
	h.advance(5 * time.Minute)
	if _, serr := h.svc.SweepRefundOrders(ctx, time.Minute, time.Minute, 100); serr != nil {
		t.Fatalf("sweep: %v", serr)
	}
	if got := countRefundDebits(t, h, dep.DepositID); got != 1 {
		t.Fatalf("refund_debit effects = %d, want 1", got)
	}
	if got := h.stripe.refundObjectsOnCharge(sess.ChargeID); got != 1 {
		t.Fatalf("provider refund objects = %d, want 1", got)
	}
	h.assertInvariants(t)
}

func TestReserveRefundRefusesADriftingProviderRequest(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	subject := h.subject(t, 0xB4D5)
	dep, _ := creditedDeposit(t, h, subject, "binding", "25.00")
	before := availableOf(t, h, subject)

	cases := []struct {
		name   string
		mutate func(*billing.RefundPaymentInput)
		names  string
	}{
		{
			name:   "the gross instead of the principal",
			mutate: func(in *billing.RefundPaymentInput) { in.AmountMinor = dep.Quote.GrossMinor },
			names:  "amount",
		},
		{
			name:   "another charge entirely",
			mutate: func(in *billing.RefundPaymentInput) { in.ChargeID = "ch_somebody_else" },
			names:  "charge",
		},
		{
			name:   "no charge at all",
			mutate: func(in *billing.RefundPaymentInput) { in.ChargeID = "" },
			names:  "charge",
		},
		{
			name:   "another deposit's payment intent",
			mutate: func(in *billing.RefundPaymentInput) { in.PaymentIntentID = "pi_somebody_else" },
			names:  "payment intent",
		},
		{
			name: "another deposit",
			mutate: func(in *billing.RefundPaymentInput) {
				in.DepositID = "99999999-9999-9999-9999-999999999999"
			},
			names: "deposit",
		},
		{
			name: "another order",
			mutate: func(in *billing.RefundPaymentInput) {
				in.RefundOrderID = "88888888-8888-8888-8888-888888888888"
			},
			names: "refund order",
		},
		{
			name:   "a drifting currency",
			mutate: func(in *billing.RefundPaymentInput) { in.Currency = "EUR" },
			names:  "currency",
		},
		{
			name: "a key the row will not record",
			mutate: func(in *billing.RefundPaymentInput) {
				in.IdempotencyKey = "refund:somebody-else:v1"
			},
			names: "idempotency key",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			orderID := uuid.NewString()
			in := refundInputFor(dep, orderID)
			tc.mutate(&in)
			_, err := h.store.ReserveRefund(ctx, reserveCommandFor(t, h, dep, orderID, in))
			if err == nil {
				t.Fatalf("a body naming a different %s must be refused", tc.names)
			}
			if !strings.Contains(err.Error(), tc.names) {
				t.Fatalf("the refusal should name the %s, got %v", tc.names, err)
			}
			if _, rerr := h.store.ReadRefundOrder(ctx, orderID); rerr == nil {
				t.Fatal("a refused reservation must leave no order row behind")
			}
			if avail := availableOf(t, h, subject); avail != before {
				t.Fatalf("available = %s, want %s: the refused reservation leaked", avail, before)
			}
		})
	}

	t.Run("the command's currency drifts from the quote", func(t *testing.T) {
		orderID := uuid.NewString()
		cmd := reserveCommandFor(t, h, dep, orderID, refundInputFor(dep, orderID))
		cmd.Currency = "EUR"
		_, err := h.store.ReserveRefund(ctx, cmd)
		if err == nil {
			t.Fatal("a command quoting another currency must be refused")
		}
		if !strings.Contains(err.Error(), "EUR") {
			t.Fatalf("the refusal should name the currency asked for, got %v", err)
		}
		if _, rerr := h.store.ReadRefundOrder(ctx, orderID); rerr == nil {
			t.Fatal("a refused reservation must leave no order row behind")
		}
		if avail := availableOf(t, h, subject); avail != before {
			t.Fatalf("available = %s, want %s: the refused reservation leaked", avail, before)
		}
	})

	orderID := uuid.NewString()
	res, err := h.store.ReserveRefund(ctx,
		reserveCommandFor(t, h, dep, orderID, refundInputFor(dep, orderID)))
	if err != nil {
		t.Fatalf("an honest body must reserve: %v", err)
	}
	if !res.Created || res.Order.State != billing.RefundOrderPending {
		t.Fatalf("expected a PENDING order, got %+v", res.Order)
	}
	h.assertInvariants(t)
}

func TestRefundRecoveryStopsForARefundTaggedWithTheWrongAmount(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	subject := h.subject(t, 0xB4F1)
	dep, sess := creditedDeposit(t, h, subject, "mistagged", "25.00")

	h.stripe.nextRefundCreateStatus = "pending"
	h.stripe.dropNextRefundCreateResponse = true
	lost, err := h.svc.RefundDeposit(ctx, refundReq(dep.DepositID))
	if err == nil {
		t.Fatal("expected the lost response to surface as an error")
	}
	orderID := lost.Order.RefundOrderID
	h.stripe.dropRefundsOnCharge(sess.ChargeID)
	h.stripe.plantTaggedRefund(sess.ID, "re_mistagged", orderID, dep.Quote.GrossMinor, "pending")
	h.stripe.evictRefundIdempotencyKey(billing.RefundIdempotencyKey(orderID))

	_, rerr := h.svc.RefundDeposit(ctx, refundReq(dep.DepositID))
	var pe *billing.ProtocolError
	if !errors.As(rerr, &pe) {
		t.Fatalf("expected a protocol error, got %v", rerr)
	}
	if pe.Code != billing.CodeRefundOrderNeedsOperator {
		t.Fatalf("expected %s, got %s (%s)", billing.CodeRefundOrderNeedsOperator, pe.Code, pe.Message)
	}
	if got := h.stripe.refundObjectsOnCharge(sess.ChargeID); got != 1 {
		t.Fatalf("provider refund objects = %d, want 1: nothing may be created beside a "+
			"refund the provider made from our own request", got)
	}
	if got := countRefundDebits(t, h, dep.DepositID); got != 0 {
		t.Fatalf("a mistagged refund must not settle, got %d effects", got)
	}
	h.assertInvariants(t)
}

func TestRefundRecoveryPrefersASettledRefundOverAPendingOne(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	subject := h.subject(t, 0xB4F2)
	dep, sess := creditedDeposit(t, h, subject, "precedence", "25.00")

	h.stripe.nextRefundCreateStatus = "pending"
	h.stripe.dropNextRefundCreateResponse = true
	if _, err := h.svc.RefundDeposit(ctx, refundReq(dep.DepositID)); err == nil {
		t.Fatal("expected the lost response to surface as an error")
	}
	h.stripe.hideRefundMetadata(true)
	h.stripe.refundCharge(sess.ID, "re_precedence_settled", dep.Quote.PrincipalMinor, "succeeded")

	out, rerr := h.svc.RefundDeposit(ctx, refundReq(dep.DepositID))
	if rerr != nil {
		t.Fatalf("a settled candidate must resolve the order rather than block: %v", rerr)
	}
	if out.Order.State != billing.RefundOrderSucceeded {
		t.Fatalf("order state = %s, want SUCCEEDED", out.Order.State)
	}
	if out.Order.ProviderRefundID != "re_precedence_settled" {
		t.Fatalf("adopted %q, want the settled refund", out.Order.ProviderRefundID)
	}
	if got := countRefundDebits(t, h, dep.DepositID); got != 1 {
		t.Fatalf("refund_debit effects = %d, want 1", got)
	}
	if avail := availableOf(t, h, subject); !avail.IsZero() {
		t.Fatalf("available = %s, want 0 after a full refund settled", avail)
	}
	h.assertInvariants(t)
}

func TestReserveRefundRefusesAForeignProviderReason(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	subject := h.subject(t, 0xB4F3)
	dep, _ := creditedDeposit(t, h, subject, "reason", "25.00")
	before := availableOf(t, h, subject)

	for _, reason := range []string{"fraudulent", "duplicate", ""} {
		orderID := uuid.NewString()
		in := refundInputFor(dep, orderID)
		in.Reason = reason
		_, err := h.store.ReserveRefund(ctx, reserveCommandFor(t, h, dep, orderID, in))
		if err == nil {
			t.Fatalf("a body carrying provider reason %q must be refused", reason)
		}
		if !strings.Contains(err.Error(), "provider reason") {
			t.Fatalf("the refusal should name the provider reason, got %v", err)
		}
		if _, rerr := h.store.ReadRefundOrder(ctx, orderID); rerr == nil {
			t.Fatal("a refused reservation must leave no order row behind")
		}
		if avail := availableOf(t, h, subject); avail != before {
			t.Fatalf("available = %s, want %s: the refused reservation leaked", avail, before)
		}
	}
}
