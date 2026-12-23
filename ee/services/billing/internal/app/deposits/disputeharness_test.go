package deposits_test

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"

	"tokevo/billing/internal/domain/billing"
	"tokevo/billing/internal/domain/money"
)

func (h *harness) disputeRow(t *testing.T, disputeID string) billing.Dispute {
	t.Helper()
	d, err := h.store.ReadDispute(context.Background(), disputeID)
	if err != nil {
		t.Fatalf("read dispute %s: %v", disputeID, err)
	}
	return d
}

func (h *harness) freezeHolds(t *testing.T, subject string) []billing.FreezeHold {
	t.Helper()
	holds, err := h.store.ListFreezeHolds(context.Background(), subject, true)
	if err != nil {
		t.Fatalf("list freeze holds for %s: %v", subject, err)
	}
	return holds
}

func (h *harness) grants(t *testing.T, subject string) []billing.Grant {
	t.Helper()
	lots, err := h.store.ListGrants(context.Background(), subject)
	if err != nil {
		t.Fatalf("list grants for %s: %v", subject, err)
	}
	return lots
}

func (h *harness) lotFor(t *testing.T, subject, depositID string) billing.Grant {
	t.Helper()
	for _, g := range h.grants(t, subject) {
		if g.SourceKey == depositID {
			return g
		}
	}
	t.Fatalf("no lot exists for deposit %s", depositID)
	return billing.Grant{}
}

func (h *harness) spend(t *testing.T, subject, prefix, amount string) {
	t.Helper()
	ctx := context.Background()
	if _, err := h.store.Authorize(ctx, billing.AuthorizeCommand{
		ChargeEventID: prefix + "-ce", SubjectID: subject, MaxAmount: money.MustParse(amount),
		Currency: "USD", PricingVersion: "pv-1", OperationEpoch: h.now, Now: h.now,
	}); err != nil {
		t.Fatalf("authorize %s for %s: %v", amount, subject, err)
	}
	if _, err := h.store.Resolve(ctx, billing.ResolveCommand{
		ChargeEventID: prefix + "-ce",
		Resolution: billing.Resolution{
			Kind: "CAPTURE", ExecutionID: prefix + "-ex", Currency: "USD",
			PricingVersion: "pv-1", SettlementPolicyVersion: "sp-1",
			RatedActualKnown: true,
			RatedActual:      money.MustParse(amount),
			CustomerCharge:   money.MustParse(amount),
			AuthorizedAmount: money.MustParse(amount),
			LossKind:         "NONE",
			FenceToken:       1,
			OccurredAt:       h.now,
		},
		OperationEpoch: h.now, Now: h.now,
	}); err != nil {
		t.Fatalf("capture %s for %s: %v", amount, subject, err)
	}
}

func (h *harness) creditedDeposit(t *testing.T, subject, prefix, amount string) (string, *fakeSession) {
	t.Helper()
	res := h.create(t, subject, prefix+"-key", amount)
	sess := h.stripe.pay(res.SessionID)
	h.deliver(t, checkoutCompletedEvent("evt_"+prefix+"_paid", sess, false))
	dep := h.deposit(t, res.DepositID)
	if !dep.CreditedPrincipal.IsPositive() {
		t.Fatalf("deposit %s was not credited", res.DepositID)
	}
	return res.DepositID, sess
}

func (h *harness) refundEligibility(t *testing.T, subject, depositID string) []string {
	t.Helper()
	lot := h.lotFor(t, subject, depositID)
	w := h.wallet(t, subject)
	dep := h.deposit(t, depositID)
	return billing.CheckRefundEligibility(billing.RefundRequest{
		Now:                     h.now,
		Lot:                     lot,
		RequestedAmount:         lot.Remaining,
		WalletFrozen:            w.Frozen(),
		OutstandingDebt:         w.OutstandingDebt,
		DepositDebtRepaidAmount: dep.DebtRepaidAmount,
	})
}

type recordedOutcome struct {
	outcome string
	detail  string
}

func (h *harness) eventOutcome(t *testing.T, eventID string) recordedOutcome {
	t.Helper()
	var got recordedOutcome
	if err := h.pool(t).QueryRow(context.Background(),
		`SELECT coalesce(outcome,''), coalesce(outcome_detail,'')
		 FROM payment_events WHERE provider_event_id = $1`, eventID).
		Scan(&got.outcome, &got.detail); err != nil {
		t.Fatal(err)
	}
	return got
}

func hasCode(codes []string, want string) bool {
	for _, c := range codes {
		if c == want {
			return true
		}
	}
	return false
}

func assertAmount(t *testing.T, what string, got money.Amount, want string) {
	t.Helper()
	if got != money.MustParse(want) {
		t.Errorf("%s = %s, want %s", what, got, want)
	}
}

func (h *harness) effectAmount(t *testing.T, effectType, sourceID string) (money.Amount, bool) {
	t.Helper()
	var raw string
	err := h.pool(t).QueryRow(context.Background(),
		`SELECT amount::text FROM ledger_effects WHERE effect_type = $1 AND source_id = $2`,
		effectType, sourceID).Scan(&raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, false
	}
	if err != nil {
		t.Fatal(err)
	}
	amount, perr := money.Parse(raw)
	if perr != nil {
		t.Fatalf("parse the %s effect under %s (%q): %v", effectType, sourceID, raw, perr)
	}
	return amount, true
}
