package deposits_test

import (
	"context"
	"testing"
	"time"

	"tokevo/billing/internal/domain/billing"
)

func TestTheDepositAggregateSeesWhatThePageCannot(t *testing.T) {
	h := newHarness(t)
	subject := h.subject(t, 0xE501)

	old := h.create(t, subject, "e5-ancient", "25.00")
	h.advance(11 * 24 * time.Hour)
	if err := h.store.RecordReconcileOutcome(context.Background(), old.DepositID,
		9, h.now.Add(12*time.Hour), "provider unreachable"); err != nil {
		t.Fatal(err)
	}
	oldRow := h.deposit(t, old.DepositID)

	const young = 4
	for i := 0; i < young; i++ {
		h.create(t, subject, "e5-young-"+string(rune('a'+i)), "5.00")
	}

	page, err := h.store.ListNonterminalDeposits(context.Background(),
		billing.DepositSweepQuery{Limit: 3, Now: h.now})
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range page {
		if d.DepositID == old.DepositID {
			t.Fatal("the oldest deposit is on the page, so this test is no longer testing " +
				"the case the gauge got wrong")
		}
	}
	var pageOldest time.Duration
	for _, d := range page {
		if age := h.now.Sub(d.CreatedAt); age > pageOldest {
			pageOldest = age
		}
	}
	if pageOldest > time.Hour {
		t.Fatalf("the page's own oldest row is %s old; the crowd was supposed to be young", pageOldest)
	}

	snap, err := h.store.DepositGauges(context.Background())
	if err != nil {
		t.Fatalf("deposit gauges: %v", err)
	}
	if snap.Nonterminal != young+1 {
		t.Errorf("Nonterminal = %d, want %d: a count taken off the capped page would have "+
			"answered 3", snap.Nonterminal, young+1)
	}
	if !snap.OldestCreatedAt.Equal(oldRow.CreatedAt) {
		t.Errorf("OldestCreatedAt = %s, want %s (the page's oldest is %s old, which is what "+
			"the age gauge used to report)",
			snap.OldestCreatedAt, oldRow.CreatedAt, pageOldest)
	}
	if snap.Parked != 0 || !snap.OldestParkedAt.IsZero() {
		t.Errorf("nothing is parked yet, but the snapshot says %d / %s",
			snap.Parked, snap.OldestParkedAt)
	}
}

func TestAParkedDepositIsCountedByItsOwnGauges(t *testing.T) {
	h := newHarness(t)
	subject := h.subject(t, 0xE502)
	ctx := context.Background()

	stuck := h.create(t, subject, "e5-parked", "40.00")
	live := h.create(t, subject, "e5-live", "10.00")
	h.advance(3 * 24 * time.Hour)

	parkedAt := h.now
	if _, parkedNow, err := h.store.ParkDeposit(ctx, billing.ParkDepositCommand{
		DepositID: stuck.DepositID,
		Reason:    "the provider's idempotency retention lapsed; a re-drive could mint a second session",
		Now:       parkedAt,
	}); err != nil || !parkedNow {
		t.Fatalf("park: parkedNow=%v err=%v", parkedNow, err)
	}
	h.advance(6 * time.Hour)

	snap, err := h.store.DepositGauges(ctx)
	if err != nil {
		t.Fatalf("deposit gauges: %v", err)
	}
	if snap.Parked != 1 {
		t.Errorf("Parked = %d, want 1", snap.Parked)
	}
	if !snap.OldestParkedAt.Equal(parkedAt) {
		t.Errorf("OldestParkedAt = %s, want the park time %s", snap.OldestParkedAt, parkedAt)
	}
	if snap.Nonterminal != 1 {
		t.Errorf("Nonterminal = %d, want 1 (only %s is still being swept)",
			snap.Nonterminal, live.DepositID)
	}

	if _, err := h.store.CloseDepositManually(ctx, billing.CloseDepositCommand{
		DepositID: stuck.DepositID,
		Actor:     "user_e5_operator",
		Reason:    "the customer paid by another method; no session was ever created",
		Now:       h.now,
	}); err != nil {
		t.Fatalf("manual close: %v", err)
	}
	closed, err := h.store.DepositGauges(ctx)
	if err != nil {
		t.Fatalf("deposit gauges: %v", err)
	}
	if closed.Parked != 0 || !closed.OldestParkedAt.IsZero() {
		t.Errorf("a manually closed park is still on the gauge (%d / %s): the queue would "+
			"only ever grow", closed.Parked, closed.OldestParkedAt)
	}
	if closed.Nonterminal != 1 {
		t.Errorf("Nonterminal = %d after the close, want the 1 live deposit", closed.Nonterminal)
	}
}
