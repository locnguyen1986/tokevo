package deposits_test

import (
	"context"
	"testing"
	"time"

	"tokevo/billing/internal/domain/billing"
)

func TestOpsAgeFilterIsAppliedBeforeTheLimit(t *testing.T) {
	h := newHarness(t)
	subject := h.subject(t, 0xB701)

	old := h.create(t, subject, "op-ancient", "25.00")
	h.advance(48 * time.Hour)
	if err := h.store.RecordReconcileOutcome(context.Background(), old.DepositID,
		9, h.now.Add(12*time.Hour), "provider unreachable"); err != nil {
		t.Fatal(err)
	}

	const young = 12
	for i := 0; i < young; i++ {
		h.create(t, subject, "op-young-"+string(rune('a'+i)), "5.00")
	}

	cutoff := 24 * time.Hour

	got, err := h.store.ListNonterminalDeposits(context.Background(), billing.DepositSweepQuery{
		CreatedBefore: h.now.Add(-cutoff),
		OldestFirst:   true,
		Limit:         5,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Fatalf("the age-filtered listing returned %d deposits, want exactly the 1 old one "+
			"(a limit taken in sweep order would have returned 0)", len(got))
	}
	if got[0].DepositID != old.DepositID {
		t.Errorf("returned deposit %s, want the old %s", got[0].DepositID, old.DepositID)
	}

	all, err := h.store.ListNonterminalDeposits(context.Background(), billing.DepositSweepQuery{
		OldestFirst: true, Limit: 100,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != young+1 {
		t.Errorf("the unfiltered listing returned %d deposits, want %d", len(all), young+1)
	}
	if all[0].DepositID != old.DepositID {
		t.Errorf("oldest-first ordering put %s first, want %s", all[0].DepositID, old.DepositID)
	}
}

func TestSweepOrderingIsUnchanged(t *testing.T) {
	h := newHarness(t)
	subject := h.subject(t, 0xB702)

	first := h.create(t, subject, "op-first", "25.00")
	h.advance(time.Hour)
	second := h.create(t, subject, "op-second", "25.00")

	if err := h.store.RecordReconcileOutcome(context.Background(), first.DepositID,
		5, h.now.Add(6*time.Hour), "backing off"); err != nil {
		t.Fatal(err)
	}
	got, err := h.store.ListNonterminalDeposits(context.Background(), billing.DepositSweepQuery{
		DueBefore: h.now, Limit: 10,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].DepositID != second.DepositID {
		t.Fatalf("the sweep should see only the due deposit %s, got %d rows", second.DepositID, len(got))
	}
}
