package billing

import (
	"errors"
	"math"
	"math/rand"
	"testing"
	"time"

	"tokevo/billing/internal/domain/money"
)

func at(day int) time.Time {
	return time.Date(2026, 8, day, 0, 0, 0, 0, time.UTC)
}

func ptr(t time.Time) *time.Time { return &t }

func lot(id string, priority int, expires *time.Time, created time.Time, remaining string) Grant {
	return Grant{
		GrantID:   id,
		Kind:      GrantPurchased,
		Original:  money.MustParse(remaining),
		Remaining: money.MustParse(remaining),

		SpendPriority: priority,
		ExpiresAt:     expires,
		CreatedAt:     created,
	}
}

func TestAllocationOrderIsLG10(t *testing.T) {
	lots := []Grant{
		lot("g-purchased-old", 100, ptr(at(20)), at(1), "10"),
		lot("g-promo-late", 10, ptr(at(30)), at(2), "10"),
		lot("g-promo-soon", 10, ptr(at(5)), at(3), "10"),
		lot("g-promo-never", 10, nil, at(4), "10"),
		lot("g-promo-tie-b", 10, ptr(at(5)), at(3), "10"),
	}
	got := SortAllocationOrder(lots)
	want := []string{
		"g-promo-soon",
		"g-promo-tie-b",
		"g-promo-late",
		"g-promo-never",
		"g-purchased-old",
	}
	for i, id := range want {
		if got[i].GrantID != id {
			t.Fatalf("position %d = %s, want %s (full order: %v)", i, got[i].GrantID, id, ids(got))
		}
	}
}

func TestAllocationOrderIsTotalAndInputIndependent(t *testing.T) {
	base := []Grant{
		lot("a", 10, ptr(at(5)), at(1), "3"),
		lot("b", 10, ptr(at(5)), at(1), "3"),
		lot("c", 10, nil, at(1), "3"),
		lot("d", 100, ptr(at(2)), at(1), "3"),
		lot("e", 10, ptr(at(4)), at(9), "3"),
	}
	want, err := PlanAllocation(base, nil, money.MustParse("11"))
	if err != nil {
		t.Fatal(err)
	}
	rng := rand.New(rand.NewSource(1))
	for i := 0; i < 200; i++ {
		shuffled := make([]Grant, len(base))
		copy(shuffled, base)
		rng.Shuffle(len(shuffled), func(x, y int) { shuffled[x], shuffled[y] = shuffled[y], shuffled[x] })
		got, gerr := PlanAllocation(shuffled, nil, money.MustParse("11"))
		if gerr != nil {
			t.Fatal(gerr)
		}
		if len(got) != len(want) {
			t.Fatalf("shuffle %d changed the plan length: %d vs %d", i, len(got), len(want))
		}
		for j := range got {
			if got[j].GrantID != want[j].GrantID || got[j].Amount != want[j].Amount {
				t.Fatalf("shuffle %d changed the plan at %d: %+v vs %+v", i, j, got[j], want[j])
			}
		}
	}
}

func TestPlanAllocationRespectsHolds(t *testing.T) {
	lots := []Grant{lot("a", 10, nil, at(1), "10")}
	holds := map[string]money.Amount{"a": money.MustParse("7")}

	plan, err := PlanAllocation(lots, holds, money.MustParse("3"))
	if err != nil {
		t.Fatalf("3 of the 3 free units must allocate: %v", err)
	}
	if len(plan) != 1 || plan[0].Amount != money.MustParse("3") {
		t.Fatalf("plan = %+v", plan)
	}
	if _, err := PlanAllocation(lots, holds, money.MustParse("4")); !errors.Is(err, ErrInsufficientCredit) {
		t.Fatalf("4 units must be refused with only 3 free, got %v", err)
	}
}

func TestPlanAllocationRefusesPartial(t *testing.T) {
	lots := []Grant{lot("a", 10, nil, at(1), "2")}
	if _, err := PlanAllocation(lots, nil, money.MustParse("5")); !errors.Is(err, ErrInsufficientCredit) {
		t.Fatalf("want ErrInsufficientCredit, got %v", err)
	}
}

func TestPlanAllocationSpansLotsInOrder(t *testing.T) {
	lots := []Grant{
		lot("g5", 100, ptr(at(10)), at(1), "40"),
		lot("g6", 100, ptr(at(20)), at(2), "100"),
	}
	plan, err := PlanAllocation(lots, nil, money.MustParse("60"))
	if err != nil {
		t.Fatal(err)
	}
	if len(plan) != 2 {
		t.Fatalf("plan = %+v", plan)
	}
	if plan[0].GrantID != "g5" || plan[0].Amount != money.MustParse("40") {
		t.Fatalf("first allocation = %+v", plan[0])
	}
	if plan[1].GrantID != "g6" || plan[1].Amount != money.MustParse("20") {
		t.Fatalf("second allocation = %+v", plan[1])
	}
}

func TestComputeRemainingIsLG2(t *testing.T) {
	g := Grant{
		Original:              money.MustParse("100"),
		SpendAllocations:      money.MustParse("30"),
		Refunds:               money.MustParse("5"),
		Expiries:              money.MustParse("2"),
		RevocationAllocations: money.MustParse("10"),
		MergeTransfersOut:     money.MustParse("3"),
		Restorations:          money.MustParse("20"),
	}
	got, err := g.ComputeRemaining()
	if err != nil {
		t.Fatal(err)
	}
	if got != money.MustParse("70") {
		t.Fatalf("remaining = %s, want 70", got)
	}
}

func TestRemainingMayExceedOriginal(t *testing.T) {
	g := Grant{Original: money.MustParse("10"), Restorations: money.MustParse("4")}
	got, err := g.ComputeRemaining()
	if err != nil {
		t.Fatal(err)
	}
	if got != money.MustParse("14") {
		t.Fatalf("remaining = %s, want 14", got)
	}
}

func TestAvailabilityIsAFactAboutCurrentState(t *testing.T) {
	now := at(15)
	cases := []struct {
		name string
		g    Grant
		want bool
	}{
		{"live", Grant{Original: money.MustParse("10")}, true},
		{"future expiry", Grant{Original: money.MustParse("10"), ExpiresAt: ptr(at(20))}, true},
		{"expired", Grant{Original: money.MustParse("10"), ExpiresAt: ptr(at(10))}, false},
		{"expires exactly now", Grant{Original: money.MustParse("10"), ExpiresAt: ptr(now)}, false},
		{"refunded", Grant{Original: money.MustParse("10"), RefundReservation: RefundReservationDone}, false},
		{"fully refunded", Grant{Original: money.MustParse("10"), Refunds: money.MustParse("10")}, false},
		{"fully revoked", Grant{Original: money.MustParse("10"), RevocationAllocations: money.MustParse("10")}, false},
		{"partly revoked", Grant{Original: money.MustParse("10"), RevocationAllocations: money.MustParse("4")}, true},
		{"fully transferred away", Grant{Original: money.MustParse("10"), MergeTransfersOut: money.MustParse("10")}, false},
		{"partly transferred", Grant{Original: money.MustParse("10"), MergeTransfersOut: money.MustParse("4")}, true},
		{"revoked and transferred to exactly zero", Grant{
			Original:              money.MustParse("10"),
			RevocationAllocations: money.MustParse("4"),
			MergeTransfersOut:     money.MustParse("6"),
		}, false},
		{"refunded and expired to exactly zero", Grant{
			Original: money.MustParse("10"),
			Refunds:  money.MustParse("7"),
			Expiries: money.MustParse("3"),
		}, false},
		{"disposals that still leave value", Grant{
			Original:              money.MustParse("10"),
			Refunds:               money.MustParse("2"),
			RevocationAllocations: money.MustParse("3"),
			MergeTransfersOut:     money.MustParse("1"),
		}, true},
		{"fully spent is still a restoration target", Grant{
			Original:         money.MustParse("10"),
			SpendAllocations: money.MustParse("10"),
		}, true},
		{"overflowing disposal columns fail closed", Grant{
			Original:              money.MustParse("10"),
			Refunds:               money.Amount(math.MaxInt64),
			RevocationAllocations: money.Amount(math.MaxInt64),
		}, false},
		{"a negative disposal column fails closed", Grant{
			Original: money.MustParse("10"),
			Refunds:  -money.MustParse("1"),
		}, false},
	}
	for _, tc := range cases {
		if got := tc.g.Available(now); got != tc.want {
			t.Errorf("%s: Available = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestSpendPriorityOrdersPromoBeforePurchased(t *testing.T) {
	if DefaultSpendPriority(GrantPromotional) >= DefaultSpendPriority(GrantPurchased) {
		t.Fatal("promotional credit must be spent before purchased credit")
	}
	if DefaultSpendPriority(GrantKind("something_new")) <= DefaultSpendPriority(GrantPurchased) {
		t.Fatal("an unknown grant kind must not sort ahead of purchased credit")
	}
}

func TestRefundEligibleKinds(t *testing.T) {
	for _, k := range []GrantKind{GrantPurchased, GrantPromotional} {
		if !k.RefundEligibleKind() {
			t.Errorf("%s should be refund-eligible", k)
		}
	}
	for _, k := range []GrantKind{
		GrantCorrectionCredit, GrantDebtRepaymentRestoration, GrantMergeTransfer, GrantManualCredit,
	} {
		if k.RefundEligibleKind() {
			t.Errorf("%s must never carry a refund window", k)
		}
	}
}

func ids(lots []Grant) []string {
	out := make([]string, 0, len(lots))
	for _, l := range lots {
		out = append(out, l.GrantID)
	}
	return out
}
