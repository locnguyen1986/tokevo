package billingcontract

import (
	"math"
	"testing"
)

func TestAmountRangeIsExact(t *testing.T) {
	maxUSD := int64(math.MaxInt64 / microPerUSD)
	if _, err := NewUSD(maxUSD); err != nil {
		t.Errorf("NewUSD(%d) rejected the largest representable dollar value: %v", maxUSD, err)
	}
	if _, err := NewUSD(maxUSD + 1); err == nil {
		t.Errorf("NewUSD(%d) accepted an unrepresentable value", maxUSD+1)
	}
	minUSD := int64(math.MinInt64 / microPerUSD)
	if _, err := NewUSD(minUSD); err != nil {
		t.Errorf("NewUSD(%d) rejected the smallest representable dollar value: %v", minUSD, err)
	}
	if _, err := NewUSD(minUSD - 1); err == nil {
		t.Errorf("NewUSD(%d) accepted an unrepresentable value", minUSD-1)
	}

	maxCents := int64(math.MaxInt64 / microPerCent)
	if _, err := NewCents(maxCents); err != nil {
		t.Errorf("NewCents(%d) rejected the largest representable value: %v", maxCents, err)
	}
	if _, err := NewCents(maxCents + 1); err == nil {
		t.Error("NewCents accepted an unrepresentable value")
	}
}

func TestAmountStringHandlesMinInt64(t *testing.T) {
	got := MinAmount.String()
	if got[0] != '-' {
		t.Fatalf("MinAmount.String() = %q, which is not negative", got)
	}
	if want := "-9223372036854.775808"; got != want {
		t.Fatalf("MinAmount.String() = %q, want %q", got, want)
	}
	if MaxAmount.String() != "9223372036854.775807" {
		t.Fatalf("MaxAmount.String() = %q", MaxAmount.String())
	}
	if USD(-1).String() != "-1.000000" {
		t.Fatalf("USD(-1).String() = %q", USD(-1).String())
	}
	if Cents(1).String() != "0.010000" {
		t.Fatalf("Cents(1).String() = %q", Cents(1).String())
	}
}

func TestCheckedArithmeticRejectsOverflow(t *testing.T) {
	if _, err := AddAmount(MaxAmount, 1); err == nil {
		t.Error("AddAmount(MaxAmount, 1) did not report overflow")
	}
	if _, err := AddAmount(MinAmount, -1); err == nil {
		t.Error("AddAmount(MinAmount, -1) did not report overflow")
	}
	if got, err := AddAmount(MaxAmount, MinAmount); err != nil || got != -1 {
		t.Errorf("AddAmount(Max, Min) = %v, %v; want -1, nil", got, err)
	}

	if _, err := SubAmount(MinAmount, 1); err == nil {
		t.Error("SubAmount(MinAmount, 1) did not report overflow")
	}
	if _, err := SubAmount(0, MinAmount); err == nil {
		t.Error("SubAmount(0, MinAmount) did not report overflow")
	}
	if got, err := SubAmount(-1, MinAmount); err != nil || got != MaxAmount {
		t.Errorf("SubAmount(-1, MinAmount) = %v, %v; want MaxAmount, nil", got, err)
	}

	if _, err := SumAmounts([]Amount{MaxAmount, MaxAmount}); err == nil {
		t.Error("SumAmounts did not report overflow")
	}
	if got, err := SumAmounts(nil); err != nil || got != 0 {
		t.Errorf("SumAmounts(nil) = %v, %v; want 0, nil", got, err)
	}
	if got, err := SumAmounts([]Amount{USD(1), USD(2), USD(-3)}); err != nil || got != 0 {
		t.Errorf("SumAmounts = %v, %v; want 0, nil", got, err)
	}
}

func TestSubCentFixtures(t *testing.T) {
	if Micro := Amount(1); Micro.String() != "0.000001" {
		t.Fatalf("one micro-USD renders as %q", Micro.String())
	}

	charge := Amount(1_234)
	if charge.String() != "0.001234" {
		t.Fatalf("sub-cent charge renders as %q", charge.String())
	}

	many := make([]Amount, 1000)
	for i := range many {
		many[i] = charge
	}
	total, err := SumAmounts(many)
	if err != nil {
		t.Fatalf("summing sub-cent charges failed: %v", err)
	}
	if total != Amount(1_234_000) || total.String() != "1.234000" {
		t.Fatalf("1000 x %s = %s, want 1.234000", charge, total)
	}

	w := WalletSnapshot{
		Lots: []GrantLot{{
			ID: "g", Original: Amount(10_000), SpendAllocations: Amount(1_234),
		}},
		Effects: []Effect{
			{EffectDepositCredit, "dep", Amount(10_000)},
			{EffectSpendCapture, "ce", -Amount(1_234)},
		},
	}
	assertBalanced(t, "sub-cent wallet", w)
	if got := w.Lots[0].RemainingOrZero(); got != Amount(8_766) {
		t.Fatalf("sub-cent remaining = %s, want 0.008766", got)
	}
}
