package deposits_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"tokevo/billing/internal/app/deposits"
	"tokevo/billing/internal/domain/billing"
)

func TestAsyncSettlementAfterAFailureStillCredits(t *testing.T) {
	h := newHarness(t)
	subject := h.subject(t, 0xB501)
	res := h.create(t, subject, "op-async", "25.00")
	sess := h.stripe.session(res.SessionID)

	h.deliver(t, paymentIntentFailedEvent("evt_declined", sess, false, res.DepositID))
	failed := h.deposit(t, res.DepositID)
	if failed.PaymentStatus != billing.PaymentFailed {
		t.Fatalf("payment_status = %s, want FAILED", failed.PaymentStatus)
	}
	if failed.FailureCode == "" {
		t.Fatal("a declined payment must record its decline code")
	}

	paid := h.stripe.pay(res.SessionID)
	h.deliver(t, checkoutCompletedEvent("evt_retry_paid", paid, false))

	h.assertCreditedOnce(t, subject, res.DepositID, "25.00")
	settled := h.deposit(t, res.DepositID)
	if settled.FailureCode != "" || settled.FailureMessage != "" {
		t.Errorf("a settled deposit still carries the earlier failure (%q / %q)",
			settled.FailureCode, settled.FailureMessage)
	}
}

func TestCancelledThenSettledStillCredits(t *testing.T) {
	h := newHarness(t)
	subject := h.subject(t, 0xB502)
	res := h.create(t, subject, "op-cancel-settle", "25.00")
	sess := h.stripe.session(res.SessionID)

	if _, err := h.store.AdvanceDeposit(context.Background(), billing.AdvanceDepositCommand{
		DepositID:      res.DepositID,
		To:             billing.PaymentCancelled,
		FailureCode:    "abandoned",
		FailureMessage: "the customer walked away",
		Now:            h.now,
	}); err != nil {
		t.Fatal(err)
	}

	paid := h.stripe.pay(sess.ID)
	h.deliver(t, checkoutCompletedEvent("evt_late_settle", paid, false))
	h.assertCreditedOnce(t, subject, res.DepositID, "25.00")
	if d := h.deposit(t, res.DepositID); d.FailureCode != "" {
		t.Errorf("a settled deposit still carries %q", d.FailureCode)
	}
}

func TestSucceededIsReachableOnlyThroughTheSettlementCommand(t *testing.T) {
	h := newHarness(t)
	subject := h.subject(t, 0xB503)
	res := h.create(t, subject, "op-refail", "25.00")

	if _, err := h.store.AdvanceDeposit(context.Background(), billing.AdvanceDepositCommand{
		DepositID: res.DepositID, To: billing.PaymentFailed,
		FailureCode: "card_declined", FailureMessage: "Your card was declined.",
		Now: h.now,
	}); err != nil {
		t.Fatal(err)
	}
	_, err := h.store.AdvanceDeposit(context.Background(), billing.AdvanceDepositCommand{
		DepositID: res.DepositID, To: billing.PaymentSucceeded, Now: h.now,
	})
	if err == nil {
		t.Fatal("a bare status write to SUCCEEDED must be refused: it would strand a payment")
	}
	if !strings.Contains(err.Error(), "settlement command") {
		t.Errorf("the refusal should name the alternative, got: %v", err)
	}
	_, derr := h.pool(t).Exec(context.Background(), `
UPDATE deposits SET
  payment_status = 'SUCCEEDED', payment_failure_code = NULL, payment_failure_message = NULL
WHERE deposit_id = $1::uuid`, res.DepositID)
	if derr == nil {
		t.Fatal("the deposits CHECK must refuse SUCCEEDED with a zero credited principal")
	}
	if !strings.Contains(derr.Error(), "deposits_succeeded_iff_credited") {
		t.Errorf("the refusal should name the constraint, got: %v", derr)
	}

	paid := h.stripe.pay(res.SessionID)
	h.deliver(t, checkoutCompletedEvent("evt_refail_paid", paid, false))
	h.assertCreditedOnce(t, subject, res.DepositID, "25.00")
	if d := h.deposit(t, res.DepositID); d.FailureCode != "" || d.FailureMessage != "" {
		t.Errorf("the failure reason survived the settlement: %q / %q", d.FailureCode, d.FailureMessage)
	}
	if _, err := h.store.AdvanceDeposit(context.Background(), billing.AdvanceDepositCommand{
		DepositID: res.DepositID, To: billing.PaymentFailed, Now: h.now,
	}); err == nil {
		t.Error("SUCCEEDED -> FAILED must still be refused")
	}
}

func TestCreditedPrincipalIsTheQuoteOrNothing(t *testing.T) {
	h := newHarness(t)
	subject := h.subject(t, 0xB504)
	res := h.create(t, subject, "op-partial", "25.00")
	paid := h.stripe.pay(res.SessionID)
	h.deliver(t, checkoutCompletedEvent("evt_partial", paid, false))
	h.assertCreditedOnce(t, subject, res.DepositID, "25.00")

	_, err := h.pool(t).Exec(context.Background(),
		`UPDATE deposits SET credited_principal = 5 WHERE deposit_id = $1::uuid`, res.DepositID)
	if err == nil {
		t.Fatal("a credited principal must never be revised (LG-9)")
	}

	other := h.create(t, subject, "op-partial-2", "25.00")
	_, err = h.pool(t).Exec(context.Background(), `
UPDATE deposits SET
  payment_status = 'SUCCEEDED', credited_principal = 5, debt_repaid_amount = 5,
  credited_at = now()
WHERE deposit_id = $1::uuid`, other.DepositID)
	if err == nil {
		t.Fatal("crediting less than the quoted principal must be refused")
	}
	if !strings.Contains(err.Error(), "deposits_credited_all_or_nothing") {
		t.Errorf("the refusal should name the constraint, got: %v", err)
	}
}

func TestProviderIdsAreWriteOnce(t *testing.T) {
	h := newHarness(t)
	subject := h.subject(t, 0xB505)
	res := h.create(t, subject, "op-writeonce", "25.00")
	h.stripe.pay(res.SessionID)
	h.advance(time.Hour)
	h.sweep(t, deposits.ScanFull)
	h.assertCreditedOnce(t, subject, res.DepositID, "25.00")

	d := h.deposit(t, res.DepositID)
	for _, tc := range []struct {
		col, want string
	}{
		{"stripe_checkout_session_id = 'cs_other'", "checkout session"},
		{"stripe_payment_intent_id = 'pi_other'", "payment intent"},
		{"stripe_charge_id = 'ch_other'", "charge"},
		{"stripe_balance_transaction_id = 'txn_other'", "balance transaction"},
		{"stripe_customer_id = 'cus_other'", "Stripe customer"},
	} {
		_, err := h.pool(t).Exec(context.Background(),
			`UPDATE deposits SET `+tc.col+` WHERE deposit_id = $1::uuid`, res.DepositID)
		if err == nil {
			t.Errorf("UPDATE deposits SET %s must be refused: provider ids are write-once", tc.col)
			continue
		}
		if !strings.Contains(err.Error(), tc.want) {
			t.Errorf("the refusal for %q should name the object (%q), got: %v", tc.col, tc.want, err)
		}
	}
	if d.ProviderChargeID == "" || d.ProviderSettlementID == "" || d.ProviderCustomerID == "" {
		t.Errorf("the settlement must bind charge / balance transaction / customer, got %q / %q / %q",
			d.ProviderChargeID, d.ProviderSettlementID, d.ProviderCustomerID)
	}
}

func TestFeeScheduleRetirementIsFinalAndWindowsDoNotOverlap(t *testing.T) {
	h := newHarness(t)
	pool := h.pool(t)
	ctx := context.Background()

	_, err := pool.Exec(ctx, `
INSERT INTO fee_schedules
  (fee_schedule_id, version, currency, effective_from, effective_to, percentage_rate,
   min_fee_minor, min_principal_minor, max_principal_minor, minor_unit_scale, rounding_mode)
VALUES ('overlap-usd-v2', 2, 'USD', '2026-01-01', '2027-01-01', 0.06,
        80, 500, 2500000, 2, 'half_up')`)
	if err == nil {
		t.Fatal("two USD schedules covering one instant must be refused")
	}
	if !strings.Contains(err.Error(), "overlap") {
		t.Errorf("the refusal should name the rule, got: %v", err)
	}

	if _, err := pool.Exec(ctx,
		`UPDATE fee_schedules SET effective_to = '2027-01-01' WHERE fee_schedule_id = 'launch-usd-v1'`); err != nil {
		t.Fatalf("retiring a schedule must be permitted: %v", err)
	}
	if _, err := pool.Exec(ctx, `
INSERT INTO fee_schedules
  (fee_schedule_id, version, currency, effective_from, percentage_rate,
   min_fee_minor, min_principal_minor, max_principal_minor, minor_unit_scale, rounding_mode)
VALUES ('successor-usd-v2', 2, 'USD', '2027-01-01', 0.06, 80, 500, 2500000, 2, 'half_up')`); err != nil {
		t.Fatalf("an abutting successor must be permitted: %v", err)
	}

	for _, stmt := range []string{
		`UPDATE fee_schedules SET effective_to = NULL WHERE fee_schedule_id = 'launch-usd-v1'`,
		`UPDATE fee_schedules SET effective_to = '2028-01-01' WHERE fee_schedule_id = 'launch-usd-v1'`,
	} {
		if _, err := pool.Exec(ctx, stmt); err == nil {
			t.Errorf("%q must be refused: a retirement is final", stmt)
		} else if !strings.Contains(err.Error(), "retirement is final") {
			t.Errorf("the refusal for %q should name the rule, got: %v", stmt, err)
		}
	}
}
