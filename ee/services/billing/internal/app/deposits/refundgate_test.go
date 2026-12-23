package deposits_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"tokevo/billing/internal/app/deposits"
	"tokevo/billing/internal/domain/billing"
	"tokevo/billing/internal/domain/money"
	"tokevo/contract/billingcontract"
)

func creditedDeposit(t *testing.T, h *harness, subject, op, amount string) (billing.Deposit, *fakeSession) {
	t.Helper()
	res := h.create(t, subject, op, amount)
	sess := h.stripe.pay(res.SessionID)
	h.deliver(t, checkoutCompletedEvent("evt_"+op, sess, false))
	h.assertCreditedOnce(t, subject, res.DepositID, amount)
	return h.deposit(t, res.DepositID), sess
}

func refundReq(depositID string) deposits.RefundDepositRequest {
	return deposits.RefundDepositRequest{
		DepositID: depositID, Actor: "oncall@tokevo", Reason: "gate test",
	}
}

func refusalConditions(t *testing.T, err error) []string {
	t.Helper()
	var pe *billing.ProtocolError
	if !errors.As(err, &pe) {
		t.Fatalf("expected a protocol error, got %v", err)
	}
	if pe.Code != billing.CodeRefundNotEligible {
		t.Fatalf("expected %s, got %s (%s)", billing.CodeRefundNotEligible, pe.Code, pe.Message)
	}
	return pe.Conditions
}

func assertCondition(t *testing.T, err error, want string) {
	t.Helper()
	for _, c := range refusalConditions(t, err) {
		if c == want {
			return
		}
	}
	t.Fatalf("refusal did not name %s: %v", want, err)
}

func countRefundDebits(t *testing.T, h *harness, depositID string) int {
	t.Helper()
	var n int
	if err := h.pool(t).QueryRow(context.Background(), `
SELECT count(*) FROM ledger_effects e
JOIN refund_orders o ON o.refund_order_id::text = e.source_id
WHERE e.effect_type = 'refund_debit' AND o.deposit_id = $1::uuid`, depositID).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func countReversals(t *testing.T, h *harness, depositID string) int {
	t.Helper()
	var n int
	if err := h.pool(t).QueryRow(context.Background(), `
SELECT count(*) FROM ledger_effects
WHERE effect_type = 'reversal' AND payload->>'deposit_id' = $1`, depositID).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestRefundEligibilityMatrix(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()

	t.Run("R1 outside the 24h window", func(t *testing.T) {
		subject := h.subject(t, 0xB4B1)
		dep, _ := creditedDeposit(t, h, subject, "r1", "25.00")
		h.advance(25 * time.Hour)
		_, err := h.svc.RefundDeposit(ctx, refundReq(dep.DepositID))
		assertCondition(t, err, billingcontract.RefundR1WithinWindow)
	})

	t.Run("R2 settled spend on the grant", func(t *testing.T) {
		subject := h.subject(t, 0xB4B2)
		dep, _ := creditedDeposit(t, h, subject, "r2", "25.00")
		if _, err := h.store.Authorize(ctx, billing.AuthorizeCommand{
			ChargeEventID: "r2-ce", SubjectID: subject, MaxAmount: money.MustParse("1.00"),
			Currency: "USD", PricingVersion: "pv-1", OperationEpoch: h.now, Now: h.now,
		}); err != nil {
			t.Fatal(err)
		}
		if _, err := h.store.Resolve(ctx, billing.ResolveCommand{
			ChargeEventID: "r2-ce",
			Resolution: billing.Resolution{
				Kind: "CAPTURE", ExecutionID: "r2-ex", Currency: "USD",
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
		_, err := h.svc.RefundDeposit(ctx, refundReq(dep.DepositID))
		assertCondition(t, err, billingcontract.RefundR2NoSettledSpend)
	})

	t.Run("R3 active authorization hold", func(t *testing.T) {
		subject := h.subject(t, 0xB4B3)
		dep, _ := creditedDeposit(t, h, subject, "r3", "25.00")
		if _, err := h.store.Authorize(ctx, billing.AuthorizeCommand{
			ChargeEventID: "r3-ce", SubjectID: subject, MaxAmount: money.MustParse("2.00"),
			Currency: "USD", PricingVersion: "pv-1", OperationEpoch: h.now, Now: h.now,
		}); err != nil {
			t.Fatal(err)
		}
		_, err := h.svc.RefundDeposit(ctx, refundReq(dep.DepositID))
		assertCondition(t, err, billingcontract.RefundR3NoActiveHolds)
	})

	t.Run("R4 a second refund against the same deposit", func(t *testing.T) {
		subject := h.subject(t, 0xB4B4)
		dep, _ := creditedDeposit(t, h, subject, "r4", "25.00")
		h.stripe.nextRefundCreateStatus = "pending"
		first, err := h.svc.RefundDeposit(ctx, refundReq(dep.DepositID))
		if err != nil {
			t.Fatalf("first refund: %v", err)
		}
		if first.Settled || first.Order.State.Terminal() {
			t.Fatalf("fixture: expected an in-flight order, got %+v", first.Order)
		}
		again, err := h.svc.RefundDeposit(ctx, refundReq(dep.DepositID))
		if err != nil {
			t.Fatalf("second press: %v", err)
		}
		if again.Created || again.Order.RefundOrderID != first.Order.RefundOrderID {
			t.Fatalf("expected the same in-flight order back, got created=%v id=%s",
				again.Created, again.Order.RefundOrderID)
		}
	})

	t.Run("R5 partial amount refused by name", func(t *testing.T) {
		subject := h.subject(t, 0xB4B5)
		dep, _ := creditedDeposit(t, h, subject, "r5", "25.00")
		req := refundReq(dep.DepositID)
		req.RequestedAmount = "10.00"
		_, err := h.svc.RefundDeposit(ctx, req)
		if err == nil {
			t.Fatal("a partial amount must be refused")
		}
		if !strings.Contains(err.Error(), "10.00") {
			t.Fatalf("the refusal must quote the figure the admin typed: %v", err)
		}
	})

	t.Run("R6 frozen wallet", func(t *testing.T) {
		subject := h.subject(t, 0xB4B6)
		dep, _ := creditedDeposit(t, h, subject, "r6", "25.00")
		if _, err := h.store.AcquireFreezeHold(ctx, billing.AcquireFreezeHoldCommand{
			SubjectID: subject, Kind: billing.FreezeHoldManual, Key: "r6-hold",
			Reason: "gate test", Actor: "test", Now: h.now,
		}); err != nil {
			t.Fatal(err)
		}
		_, err := h.svc.RefundDeposit(ctx, refundReq(dep.DepositID))
		assertCondition(t, err, billingcontract.RefundR6NotFrozen)
	})

	t.Run("R8 the deposit repaid debt on arrival", func(t *testing.T) {
		subject := h.subject(t, 0xB4B8)
		debt := h.manufactureDebt(t, subject, "r8", "10.00")
		if !debt.IsPositive() {
			t.Fatal("fixture: expected debt")
		}
		res := h.create(t, subject, "r8-pay", "25.00")
		sess := h.stripe.pay(res.SessionID)
		h.deliver(t, checkoutCompletedEvent("evt_r8-pay", sess, false))
		_, err := h.svc.RefundDeposit(ctx, refundReq(res.DepositID))
		assertCondition(t, err, billingcontract.RefundR8NoDebtRepayment)
	})

	t.Run("unpaid deposit (no charge bound)", func(t *testing.T) {
		subject := h.subject(t, 0xB4B9)
		res := h.create(t, subject, "uncredited", "25.00")
		_, err := h.svc.RefundDeposit(ctx, refundReq(res.DepositID))
		assertCondition(t, err, billing.RefundB4bDepositHasCharge)
	})
}

func TestRefundHappyPathExactlyOnce(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	subject := h.subject(t, 0xB4BA)
	dep, sess := creditedDeposit(t, h, subject, "happy", "25.00")

	out, err := h.svc.RefundDeposit(ctx, refundReq(dep.DepositID))
	if err != nil {
		t.Fatalf("refund: %v", err)
	}
	if !out.Created || !out.Settled || out.Order.State != billing.RefundOrderSucceeded {
		t.Fatalf("expected a created and settled order, got %+v", out)
	}
	if got := countRefundDebits(t, h, dep.DepositID); got != 1 {
		t.Fatalf("refund_debit effects = %d, want 1", got)
	}
	wallet := h.wallet(t, subject)
	if avail, aerr := wallet.Available(); aerr != nil || !avail.IsZero() {
		t.Fatalf("available after a full refund = %s (%v), want 0", avail, aerr)
	}

	again, err := h.svc.RefundDeposit(ctx, refundReq(dep.DepositID))
	if err != nil {
		t.Fatalf("re-press: %v", err)
	}
	if again.Created || again.Settled {
		t.Fatalf("a re-press must replay, got %+v", again)
	}

	h.deliver(t, chargeRefundedEvent("evt_refunded_happy", sess, false, nil))
	if got := countRefundDebits(t, h, dep.DepositID); got != 1 {
		t.Fatalf("after the webhook: refund_debit effects = %d, want 1", got)
	}
	if got := countReversals(t, h, dep.DepositID); got != 0 {
		t.Fatalf("our own refund must not be reversed as external, got %d reversals", got)
	}

	h.advance(time.Hour)
	if _, err := h.svc.SweepRefundOrders(ctx, time.Minute, time.Minute, 100); err != nil {
		t.Fatalf("sweep: %v", err)
	}
	if got := countRefundDebits(t, h, dep.DepositID); got != 1 {
		t.Fatalf("after the sweep: refund_debit effects = %d, want 1", got)
	}
	h.assertInvariants(t)
}

func TestRefundWebhookBeforeResponse(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	subject := h.subject(t, 0xB4BB)
	dep, sess := creditedDeposit(t, h, subject, "race", "25.00")

	h.stripe.dropNextRefundCreateResponse = true
	if _, err := h.svc.RefundDeposit(ctx, refundReq(dep.DepositID)); err == nil {
		t.Fatal("expected the lost response to surface as an error")
	}
	h.deliver(t, chargeRefundedEvent("evt_refunded_race", sess, false, nil))
	if got := countRefundDebits(t, h, dep.DepositID); got != 1 {
		t.Fatalf("refund_debit effects = %d, want 1", got)
	}
	if got := countReversals(t, h, dep.DepositID); got != 0 {
		t.Fatalf("the adopted refund must not also reverse externally, got %d", got)
	}
	out, err := h.svc.RefundDeposit(ctx, refundReq(dep.DepositID))
	if err != nil {
		t.Fatalf("retry after the webhook: %v", err)
	}
	if out.Created || out.Settled {
		t.Fatalf("the retry must replay the settled order, got %+v", out)
	}
	if got := h.stripe.refundCreateCount(); got != 1 {
		t.Fatalf("provider refund creates = %d, want exactly 1", got)
	}
	h.assertInvariants(t)
}

func TestRefundSweepResumesLostResponse(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	subject := h.subject(t, 0xB4BC)
	dep, _ := creditedDeposit(t, h, subject, "resume", "25.00")

	h.stripe.dropNextRefundCreateResponse = true
	if _, err := h.svc.RefundDeposit(ctx, refundReq(dep.DepositID)); err == nil {
		t.Fatal("expected the lost response to surface as an error")
	}
	h.advance(5 * time.Minute)
	settled, err := h.svc.SweepRefundOrders(ctx, time.Minute, time.Minute, 100)
	if err != nil {
		t.Fatalf("sweep: %v", err)
	}
	if settled != 1 {
		t.Fatalf("sweep settled = %d, want 1", settled)
	}
	if got := h.stripe.refundCreateCount(); got != 1 {
		t.Fatalf("provider create calls = %d, want 1 (the recovery adopts, never re-creates)", got)
	}
	if got := countRefundDebits(t, h, dep.DepositID); got != 1 {
		t.Fatalf("refund_debit effects = %d, want 1", got)
	}
	h.assertInvariants(t)
}

func TestRefundSweepRetriesAFailedCreate(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	subject := h.subject(t, 0xB4C1)
	dep, _ := creditedDeposit(t, h, subject, "refail", "25.00")

	h.stripe.failNextRefundCreate = true
	if _, err := h.svc.RefundDeposit(ctx, refundReq(dep.DepositID)); err == nil {
		t.Fatal("expected the failed create to surface as an error")
	}
	h.advance(5 * time.Minute)
	settled, err := h.svc.SweepRefundOrders(ctx, time.Minute, time.Minute, 100)
	if err != nil {
		t.Fatalf("sweep: %v", err)
	}
	if settled != 1 {
		t.Fatalf("sweep settled = %d, want 1", settled)
	}
	if got := h.stripe.refundCreateCount(); got != 2 {
		t.Fatalf("provider create calls = %d, want 2 (failed attempt + safe retry)", got)
	}
	if got := countRefundDebits(t, h, dep.DepositID); got != 1 {
		t.Fatalf("refund_debit effects = %d, want 1", got)
	}
	h.assertInvariants(t)
}

func TestRefundAlreadyRefundedConverges(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	subject := h.subject(t, 0xB4BD)
	dep, sess := creditedDeposit(t, h, subject, "conv", "25.00")

	h.stripe.refundCharge(sess.ID, "re_foreign_gross", 2500+138, "succeeded")

	out, err := h.svc.RefundDeposit(ctx, refundReq(dep.DepositID))
	if err != nil {
		t.Fatalf("refund: %v", err)
	}
	if out.Settled {
		t.Fatalf("a foreign full refund must not settle our order: %+v", out)
	}
	if got := countRefundDebits(t, h, dep.DepositID); got != 0 {
		t.Fatalf("refund_debit effects = %d, want 0", got)
	}
	h.assertInvariants(t)
}

func TestRefundReservationReleasedOnFailure(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	subject := h.subject(t, 0xB4BE)
	dep, _ := creditedDeposit(t, h, subject, "fail", "25.00")

	beforeAvail, berr := h.wallet(t, subject).Available()
	if berr != nil {
		t.Fatal(berr)
	}
	h.stripe.forceAlreadyRefunded = true
	out, err := h.svc.RefundDeposit(ctx, refundReq(dep.DepositID))
	h.stripe.forceAlreadyRefunded = false
	if err != nil {
		t.Fatalf("the verb reports the outcome, not an error: %v", err)
	}
	if out.Order.State != billing.RefundOrderFailed {
		t.Fatalf("order state = %s, want FAILED", out.Order.State)
	}
	afterAvail, aerr := h.wallet(t, subject).Available()
	if aerr != nil {
		t.Fatal(aerr)
	}
	if afterAvail != beforeAvail {
		t.Fatalf("available before %s != after %s: the reservation leaked",
			beforeAvail, afterAvail)
	}
	if got := countRefundDebits(t, h, dep.DepositID); got != 0 {
		t.Fatalf("refund_debit effects = %d, want 0", got)
	}
	h.assertInvariants(t)
}

func TestExternalRefundStillReverses(t *testing.T) {
	h := newHarness(t)
	subject := h.subject(t, 0xB4BF)
	dep, sess := creditedDeposit(t, h, subject, "ext", "25.00")

	h.stripe.refundCharge(sess.ID, "re_dashboard_5", 500, "succeeded")
	h.deliver(t, chargeRefundedEvent("evt_ext_refund", sess, false, nil))
	if got := countReversals(t, h, dep.DepositID); got != 1 {
		t.Fatalf("external reversal effects = %d, want 1", got)
	}
	h.assertInvariants(t)
}

func TestRefundPendingThenSettles(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	subject := h.subject(t, 0xB4C0)
	dep, _ := creditedDeposit(t, h, subject, "pend", "25.00")

	h.stripe.nextRefundCreateStatus = "pending"
	out, err := h.svc.RefundDeposit(ctx, refundReq(dep.DepositID))
	if err != nil {
		t.Fatalf("refund: %v", err)
	}
	if out.Settled || out.Order.ProviderRefundID == "" {
		t.Fatalf("expected a bound, unsettled order, got %+v", out.Order)
	}
	if got := countRefundDebits(t, h, dep.DepositID); got != 0 {
		t.Fatalf("a pending refund must not settle, got %d effects", got)
	}

	h.stripe.settlePendingRefund(out.Order.ProviderRefundID)
	h.advance(5 * time.Minute)
	if _, err := h.svc.SweepRefundOrders(ctx, time.Minute, time.Minute, 100); err != nil {
		t.Fatalf("sweep: %v", err)
	}
	if got := countRefundDebits(t, h, dep.DepositID); got != 1 {
		t.Fatalf("refund_debit effects after settle = %d, want 1", got)
	}
	h.assertInvariants(t)
}

func TestRefundPortMissingIs503(t *testing.T) {
	h := newHarness(t)
	svc, err := deposits.New(depositStoreOnly{h.store}, h.registry, h.depositConfig(),
		deposits.NewMetrics(), h.clock)
	if err != nil {
		t.Fatal(err)
	}
	_, rerr := svc.RefundDeposit(context.Background(), refundReq("dep_whatever"))
	var pe *billing.ProtocolError
	if !errors.As(rerr, &pe) || pe.Status != 503 || !pe.Retryable {
		t.Fatalf("expected a retryable 503, got %v", rerr)
	}
}

type depositStoreOnly struct{ billing.DepositStore }

func TestNoLotRefusalCarriesTheWalletConditions(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	subject := h.subject(t, 0xB4C2)

	if debt := h.manufactureDebt(t, subject, "nolot", "10.00"); !debt.IsPositive() {
		t.Fatal("fixture: expected debt")
	}
	if _, err := h.store.AcquireFreezeHold(ctx, billing.AcquireFreezeHoldCommand{
		SubjectID: subject, Kind: billing.FreezeHoldManual, Key: "nolot-hold",
		Reason: "gate test", Actor: "test", Now: h.now,
	}); err != nil {
		t.Fatal(err)
	}
	res := h.create(t, subject, "nolot-unpaid", "25.00")

	_, err := h.svc.RefundDeposit(ctx, refundReq(res.DepositID))
	want := []string{
		billingcontract.RefundR6NotFrozen,
		billingcontract.RefundR7NoDebt,
		billing.RefundB4bDepositCredited,
		billing.RefundB4bDepositHasCharge,
		billing.RefundB4bGrantBelongsDeposit,
	}
	got := refusalConditions(t, err)
	idx := -1
	for _, w := range want {
		found := -1
		for i, g := range got {
			if g == w {
				found = i
				break
			}
		}
		if found < 0 {
			t.Fatalf("refusal did not name %s: %v", w, got)
		}
		if found <= idx {
			t.Fatalf("condition %s out of order: got %v", w, got)
		}
		idx = found
	}
}
