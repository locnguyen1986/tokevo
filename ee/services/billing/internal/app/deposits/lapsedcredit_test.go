package deposits_test

import (
	"context"
	"testing"
	"time"

	"tokevo/billing/internal/app/deposits"
	"tokevo/billing/internal/domain/money"
)

// A wallet holding only lapsed credit is refused at admission, so auto top-up
// has to treat it as empty: the candidate scan selects it and the claim, which
// re-checks the threshold under the wallet lock, lets the charge through.
func TestAutoTopupRunsWhenOnlyLapsedCreditIsLeft(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	subject := h.subject(t, 0x9101)
	h.saveCard(t, subject, "lapse-card", "visa", "4242")
	h.creditedDeposit(t, subject, "lapse", "100.00")
	if _, err := h.svc.SetAutoTopup(ctx, deposits.SetAutoTopupRequest{
		SubjectID: subject, Enabled: true, Threshold: "10", Amount: "20",
	}); err != nil {
		t.Fatal(err)
	}
	if res, err := h.svc.RunAutoTopup(ctx, 30*time.Second); err != nil || res.Candidates != 0 {
		t.Fatalf("100 of live credit is not below a threshold of 10: %+v %v", res, err)
	}

	h.advance(366 * 24 * time.Hour)
	w := h.wallet(t, subject)
	available, err := w.Available()
	if err != nil {
		t.Fatal(err)
	}
	if !available.IsZero() || w.LedgerBalance != money.MustParse("100") {
		t.Fatalf("available = %s, ledger = %s; want 0 and an untouched 100", available, w.LedgerBalance)
	}
	res, err := h.svc.RunAutoTopup(ctx, 30*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if res.Candidates != 1 || res.Charged != 1 {
		t.Fatalf("auto top-up over lapsed credit = %+v, want one charge", res)
	}
	h.assertInvariants(t)
}
