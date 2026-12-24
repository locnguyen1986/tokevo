package deposits_test

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"tokevo/billing/internal/domain/billing"
	"tokevo/billing/internal/domain/money"
	"tokevo/contract/billingcontract"
)

func TestCancelARefundReservationStraightFromPending(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	subject := h.subject(t, 0xB4D6)
	dep, _ := creditedDeposit(t, h, subject, "cancelpending", "25.00")
	before := availableOf(t, h, subject)

	orderID := uuid.NewString()
	res, err := h.store.ReserveRefund(ctx,
		reserveCommandFor(t, h, dep, orderID, refundInputFor(dep, orderID)))
	if err != nil {
		t.Fatalf("reserve: %v", err)
	}
	if res.Order.State != billing.RefundOrderPending {
		t.Fatalf("expected PENDING, got %s", res.Order.State)
	}
	if res.Order.RequestedAt != nil {
		t.Fatal("a PENDING order must carry no requested_at")
	}
	if avail := availableOf(t, h, subject); avail == before {
		t.Fatal("fixture: the reservation did not take the credit out of available")
	}

	cancelled, cerr := h.store.CancelRefundReservation(ctx, billing.CancelRefundCommand{
		RefundOrderID: orderID,
		Reason:        "the operator changed their mind before the provider was asked",
		Now:           h.now,
	})
	if cerr != nil {
		t.Fatalf("cancelling from PENDING must commit: %v", cerr)
	}
	if !cancelled.Applied || cancelled.Order.State != billing.RefundOrderFailed {
		t.Fatalf("expected an applied FAILED order, got %+v", cancelled)
	}
	if cancelled.Order.RequestedAt != nil {
		t.Fatal("a cancel from PENDING must not invent a requested_at")
	}
	if avail := availableOf(t, h, subject); avail != before {
		t.Fatalf("available = %s, want %s: the reservation was not released", avail, before)
	}
	h.assertInvariants(t)

	out, rerr := h.svc.RefundDeposit(ctx, refundReq(dep.DepositID))
	if rerr != nil {
		t.Fatalf("a cancelled reservation must not block the next attempt: %v", rerr)
	}
	if !out.Created || !out.Settled {
		t.Fatalf("expected a fresh settled order, got %+v", out)
	}
	h.assertInvariants(t)
}

func TestTheOperatorRefundVerbAuditsEveryAttempt(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()

	t.Run("a successful refund", func(t *testing.T) {
		subject := h.subject(t, 0xB4D7)
		dep, _ := creditedDeposit(t, h, subject, "audit-ok", "25.00")
		if _, err := h.svc.RefundDeposit(ctx, refundReq(dep.DepositID)); err != nil {
			t.Fatalf("refund: %v", err)
		}
		if got := h.countAudit(t, "deposit_refund", dep.DepositID); got != 1 {
			t.Fatalf("deposit_refund audit rows = %d, want 1", got)
		}
	})

	t.Run("a business refusal", func(t *testing.T) {
		subject := h.subject(t, 0xB4D8)
		dep, _ := creditedDeposit(t, h, subject, "audit-refused", "25.00")
		if _, err := h.store.Authorize(ctx, billing.AuthorizeCommand{
			ChargeEventID: "audit-ce", SubjectID: subject, MaxAmount: money.MustParse("1.00"),
			Currency: "USD", PricingVersion: "pv-1", OperationEpoch: h.now, Now: h.now,
		}); err != nil {
			t.Fatal(err)
		}
		if _, err := h.store.Resolve(ctx, billing.ResolveCommand{
			ChargeEventID: "audit-ce",
			Resolution: billing.Resolution{
				Kind: "CAPTURE", ExecutionID: "audit-ex", Currency: "USD",
				PricingVersion: "pv-1", SettlementPolicyVersion: "sp-1",
				RatedActualKnown: true,
				RatedActual:      money.MustParse("1.00"),
				CustomerCharge:   money.MustParse("1.00"),
				AuthorizedAmount: money.MustParse("1.00"),
				LossKind:         "NONE", FenceToken: 1, OccurredAt: h.now,
			},
			OperationEpoch: h.now, Now: h.now,
		}); err != nil {
			t.Fatal(err)
		}
		if _, err := h.svc.RefundDeposit(ctx, refundReq(dep.DepositID)); err == nil {
			t.Fatal("a partly-spent purchase must be refused")
		}
		if got := h.countAudit(t, "deposit_refund", dep.DepositID); got != 1 {
			t.Fatalf("a REFUSED attempt must leave an audit row, got %d", got)
		}
	})

	t.Run("a partial amount", func(t *testing.T) {
		subject := h.subject(t, 0xB4D9)
		dep, _ := creditedDeposit(t, h, subject, "audit-partial", "25.00")
		req := refundReq(dep.DepositID)
		req.RequestedAmount = "10.00"
		if _, err := h.svc.RefundDeposit(ctx, req); err == nil {
			t.Fatal("a partial amount must be refused")
		}
		if got := h.countAudit(t, "deposit_refund", dep.DepositID); got != 1 {
			t.Fatalf("a partial attempt must leave an audit row, got %d", got)
		}
		if detail := h.auditDetail(t, "deposit_refund", dep.DepositID); !strings.Contains(detail, "10.00") {
			t.Fatalf("the audit detail must quote the requested amount, got %s", detail)
		}
	})

	t.Run("a deposit with no charge", func(t *testing.T) {
		subject := h.subject(t, 0xB4DA)
		res := h.create(t, subject, "audit-nocharge", "25.00")
		if _, err := h.svc.RefundDeposit(ctx, refundReq(res.DepositID)); err == nil {
			t.Fatal("an unpaid deposit must be refused")
		}
		if got := h.countAudit(t, "deposit_refund", res.DepositID); got != 1 {
			t.Fatalf("a no-charge attempt must leave an audit row, got %d", got)
		}
	})
}

func TestNoChargeIsRefusedByTheLockedAdmission(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	subject := h.subject(t, 0xB4DB)
	res := h.create(t, subject, "nocharge", "25.00")

	_, err := h.svc.RefundDeposit(ctx, refundReq(res.DepositID))
	conditions := refusalConditions(t, err)
	if len(conditions) < 2 {
		t.Fatalf("the refusal must name every evaluable condition, got %v", conditions)
	}
	for _, want := range []string{billing.RefundB4bDepositHasCharge, billing.RefundB4bDepositCredited} {
		found := false
		for _, c := range conditions {
			if c == want {
				found = true
			}
		}
		if !found {
			t.Errorf("the refusal must name %s, got %v", want, conditions)
		}
	}
	orders, oerr := h.store.RefundOrdersForDeposit(ctx, res.DepositID)
	if oerr != nil {
		t.Fatal(oerr)
	}
	if len(orders) != 0 {
		t.Fatalf("a refused admission must insert no order, got %d", len(orders))
	}
	if got := h.stripe.refundCreateCount(); got != 0 {
		t.Fatalf("provider create calls = %d, want 0", got)
	}
	h.assertInvariants(t)
}

func TestRefundVerificationRefusesABadProviderAnswer(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()

	cases := []struct {
		name       string
		stage      func(t *testing.T, dep billing.Deposit)
		says       string
		resolvable bool
	}{
		{
			name:       "the answer expands no charge",
			stage:      func(*testing.T, billing.Deposit) { h.stripe.setRefundCreateShape(true, false, 0, "") },
			says:       "names no charge",
			resolvable: true,
		},
		{
			name:       "the charge is in the live band",
			stage:      func(*testing.T, billing.Deposit) { h.stripe.setRefundCreateShape(false, true, 0, "") },
			says:       "livemode",
			resolvable: true,
		},
		{
			name: "the provider refunded a different amount",
			stage: func(t *testing.T, dep billing.Deposit) {
				h.stripe.setRefundCreateShape(false, false, dep.Quote.GrossMinor, "")
			},
			says: "and the provider refunded",
		},
		{
			name:  "the provider refunded a different currency",
			stage: func(*testing.T, billing.Deposit) { h.stripe.setRefundCreateShape(false, false, 0, "EUR") },
			says:  "and the provider refunded",
		},
	}
	for i, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			subject := h.subject(t, 0xB4E0+i)
			dep, _ := creditedDeposit(t, h, subject, "verify"+strconv.Itoa(i), "25.00")
			tc.stage(t, dep)
			defer h.stripe.setRefundCreateShape(false, false, 0, "")

			out, err := h.svc.RefundDeposit(ctx, refundReq(dep.DepositID))
			var pe *billing.ProtocolError
			if !errors.As(err, &pe) {
				t.Fatalf("expected a verification refusal, got %v (outcome %+v)", err, out)
			}
			if pe.Code != billing.CodeVerificationFailed {
				t.Fatalf("expected %s, got %s (%s)", billing.CodeVerificationFailed, pe.Code, pe.Message)
			}
			if !strings.Contains(pe.Message, tc.says) {
				t.Fatalf("the refusal should say %q, got %q", tc.says, pe.Message)
			}
			if got := countRefundDebits(t, h, dep.DepositID); got != 0 {
				t.Fatalf("an unverified answer must write no effect, got %d", got)
			}
			if out.Settled {
				t.Fatal("an unverified answer must not settle the order")
			}
			if refundOrderRow(t, h, out.Order.RefundOrderID).State.Terminal() {
				t.Fatal("an unverified answer must leave the order in flight")
			}
			h.advance(5 * time.Minute)
			if _, serr := h.svc.SweepRefundOrders(ctx, time.Minute, time.Minute, 100); serr != nil {
				t.Fatalf("the sweep must not fail the batch over one order: %v", serr)
			}
			swept := refundOrderRow(t, h, out.Order.RefundOrderID)
			if tc.resolvable {
				if !swept.State.Terminal() {
					t.Fatalf("the sweep must resolve a shape refusal from the charge, order is %s",
						swept.State)
				}
			} else {
				if swept.State.Terminal() {
					t.Fatalf("a refusal about the MONEY must not be resolved by a machine, "+
						"order is %s", swept.State)
				}
				_, again := h.svc.RefundDeposit(ctx, refundReq(dep.DepositID))
				var pe2 *billing.ProtocolError
				if !errors.As(again, &pe2) {
					t.Fatalf("a re-press must keep refusing, got %v", again)
				}
				if pe2.Alert != billingcontract.AlertPage {
					t.Fatalf("a money disagreement must page, got alert %q", pe2.Alert)
				}
			}
			h.assertInvariants(t)
		})
	}
}

func TestSettleRefundRefusesANonSucceededStatus(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	subject := h.subject(t, 0xB4E5)
	dep, _ := creditedDeposit(t, h, subject, "statusguard", "25.00")

	h.stripe.nextRefundCreateStatus = "pending"
	out, err := h.svc.RefundDeposit(ctx, refundReq(dep.DepositID))
	if err != nil {
		t.Fatalf("refund: %v", err)
	}
	if out.Order.ProviderRefundID == "" || out.Settled {
		t.Fatalf("fixture: expected a bound, unsettled order, got %+v", out.Order)
	}

	for _, status := range []string{"pending", "requires_action", "failed", "", "SUCCEEDED_ISH"} {
		_, serr := h.store.SettleRefund(ctx, billing.SettleRefundCommand{
			RefundOrderID:    out.Order.RefundOrderID,
			ProviderRefundID: out.Order.ProviderRefundID,
			ProviderStatus:   status,
			Now:              h.now,
		})
		if serr == nil {
			t.Fatalf("settling on provider status %q must be refused", status)
		}
		if got := countRefundDebits(t, h, dep.DepositID); got != 0 {
			t.Fatalf("a refused settlement must write no effect, got %d", got)
		}
	}
	applied, aerr := h.store.SettleRefund(ctx, billing.SettleRefundCommand{
		RefundOrderID:    out.Order.RefundOrderID,
		ProviderRefundID: out.Order.ProviderRefundID,
		ProviderStatus:   "succeeded",
		Now:              h.now,
	})
	if aerr != nil {
		t.Fatalf("settling on `succeeded` must apply: %v", aerr)
	}
	if !applied.Applied {
		t.Fatal("expected the settlement to apply")
	}
	h.assertInvariants(t)
}

func TestABoundRereadPersistsTheNewestProviderStatus(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()

	t.Run("a pending refund that fails", func(t *testing.T) {
		subject := h.subject(t, 0xB4E6)
		dep, _ := creditedDeposit(t, h, subject, "status-fail", "25.00")
		before := availableOf(t, h, subject)

		h.stripe.nextRefundCreateStatus = "pending"
		out, err := h.svc.RefundDeposit(ctx, refundReq(dep.DepositID))
		if err != nil {
			t.Fatalf("refund: %v", err)
		}
		if got := refundOrderRow(t, h, out.Order.RefundOrderID).ProviderRefundStatus; got != "pending" {
			t.Fatalf("the row should record the create's status, got %q", got)
		}

		h.stripe.failPendingRefund(out.Order.ProviderRefundID)
		h.advance(5 * time.Minute)
		if _, serr := h.svc.SweepRefundOrders(ctx, time.Minute, time.Minute, 100); serr != nil {
			t.Fatalf("sweep: %v", serr)
		}
		row := refundOrderRow(t, h, out.Order.RefundOrderID)
		if row.State != billing.RefundOrderFailed {
			t.Fatalf("a failed provider refund must fail the order, got %s", row.State)
		}
		if row.ProviderRefundStatus != "failed" {
			t.Fatalf("provider_refund_status = %q, want failed: the row must carry the "+
				"provider's newest word, not the create's", row.ProviderRefundStatus)
		}
		if avail := availableOf(t, h, subject); avail != before {
			t.Fatalf("available = %s, want %s: a failed refund must release its reservation",
				avail, before)
		}
		if got := h.countAudit(t, "refund_sweep_failed", out.Order.RefundOrderID); got != 1 {
			t.Fatalf("refund_sweep_failed audit rows = %d, want 1", got)
		}
		if got := h.countAudit(t, "refund_sweep_settled", out.Order.RefundOrderID); got != 0 {
			t.Fatalf("a cancelled order must not be audited as settled, got %d rows", got)
		}
		h.assertInvariants(t)
	})

	t.Run("a pending refund that settles", func(t *testing.T) {
		subject := h.subject(t, 0xB4E7)
		dep, _ := creditedDeposit(t, h, subject, "status-settle", "25.00")

		h.stripe.nextRefundCreateStatus = "pending"
		out, err := h.svc.RefundDeposit(ctx, refundReq(dep.DepositID))
		if err != nil {
			t.Fatalf("refund: %v", err)
		}
		h.stripe.settlePendingRefund(out.Order.ProviderRefundID)
		h.advance(5 * time.Minute)
		if _, serr := h.svc.SweepRefundOrders(ctx, time.Minute, time.Minute, 100); serr != nil {
			t.Fatalf("sweep: %v", serr)
		}
		row := refundOrderRow(t, h, out.Order.RefundOrderID)
		if row.State != billing.RefundOrderSucceeded {
			t.Fatalf("expected SUCCEEDED, got %s", row.State)
		}
		if row.ProviderRefundStatus != "succeeded" {
			t.Fatalf("provider_refund_status = %q, want succeeded", row.ProviderRefundStatus)
		}
		if got := h.countAudit(t, "refund_sweep_settled", out.Order.RefundOrderID); got != 1 {
			t.Fatalf("refund_sweep_settled audit rows = %d, want 1", got)
		}
		if got := h.countAudit(t, "refund_sweep_failed", out.Order.RefundOrderID); got != 0 {
			t.Fatalf("a settled order must not be audited as failed, got %d rows", got)
		}
		h.assertInvariants(t)
	})
}

func TestTheRefundOrderTagRidesTheProviderRequest(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	subject := h.subject(t, 0xB4E8)
	dep, _ := creditedDeposit(t, h, subject, "tag", "25.00")

	orderID := uuid.NewString()
	res, err := h.gw.RefundPayment(ctx, refundInputFor(dep, orderID))
	if err != nil {
		t.Fatalf("refund: %v", err)
	}
	if !res.Refund.NamesRefundOrder(orderID) {
		t.Fatalf("the created refund must carry its order tag, got metadata %v",
			res.Refund.Metadata)
	}
	charge, cerr := h.gw.ReadCharge(ctx, dep.ProviderChargeID)
	if cerr != nil {
		t.Fatalf("read charge: %v", cerr)
	}
	tagged := 0
	for _, r := range charge.Refunds {
		if r.NamesRefundOrder(orderID) {
			tagged++
		}
	}
	if tagged != 1 {
		t.Fatalf("the charge's refund enumeration carries the tag on %d refunds, want 1", tagged)
	}
	if res.Livemode != h.gw.Livemode() {
		t.Fatalf("the result's band = %v, want the credential's %v", res.Livemode, h.gw.Livemode())
	}
}
