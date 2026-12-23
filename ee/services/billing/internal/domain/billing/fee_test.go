package billing

import (
	"testing"
	"time"

	"tokevo/billing/internal/domain/money"
)

func launchSchedule() FeeSchedule {
	return FeeSchedule{
		ID:                "launch-usd-v1",
		Version:           1,
		Currency:          "USD",
		EffectiveFrom:     time.Unix(0, 0).UTC(),
		RateNumerator:     55000,
		RateDenominator:   1000000,
		MinFeeMinor:       80,
		MinPrincipalMinor: 500,
		MaxPrincipalMinor: 2500000,
		MinorUnitScale:    2,
		RoundingMode:      money.RoundHalfUp,
	}
}

var quoteNow = time.Date(2026, 8, 23, 12, 0, 0, 0, time.UTC)

func TestLaunchFeeQuoteGoldens(t *testing.T) {
	s := launchSchedule()
	cases := []struct {
		name           string
		principalMinor int64
		wantFeeMinor   int64
		wantGrossMinor int64
	}{
		{"minimum purchase $5.00: 27.5c rounds to 28c, floor wins", 500, 80, 580},
		{"$10.00: 55c, floor still wins", 1000, 80, 1080},
		{"$14.54: 79.97c rounds to 80c, ties the floor", 1454, 80, 1534},
		{"$14.55: 80.025c rounds down to 80c, ties the floor", 1455, 80, 1535},
		{"$14.63: 80.465c rounds down to 80c, floor still wins", 1463, 80, 1543},
		{"$14.64: 80.52c rounds up to 81c, percentage takes over", 1464, 81, 1545},
		{"$15.00: 82.5c is an exact half, half_up gives 83c", 1500, 83, 1583},
		{"$100.00: 550c exactly, no rounding", 10000, 550, 10550},
		{"maximum purchase $25,000: 137500c exactly", 2500000, 137500, 2637500},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			q, err := s.Quote(tc.principalMinor, quoteNow)
			if err != nil {
				t.Fatalf("quote %d: %v", tc.principalMinor, err)
			}
			if q.FeeMinor != tc.wantFeeMinor {
				t.Errorf("fee = %d, want %d", q.FeeMinor, tc.wantFeeMinor)
			}
			if q.GrossMinor != tc.wantGrossMinor {
				t.Errorf("gross = %d, want %d", q.GrossMinor, tc.wantGrossMinor)
			}
			if q.GrossMinor != q.PrincipalMinor+q.FeeMinor+q.TaxMinor {
				t.Errorf("gross %d != principal %d + fee %d + tax %d",
					q.GrossMinor, q.PrincipalMinor, q.FeeMinor, q.TaxMinor)
			}
			if q.TaxMinor != 0 {
				t.Errorf("the launch schedule collects no tax, got %d", q.TaxMinor)
			}
			want, err := money.FromMinor(tc.principalMinor, 2)
			if err != nil {
				t.Fatal(err)
			}
			if q.PrincipalAmount != want {
				t.Errorf("principal amount = %s, want %s", q.PrincipalAmount, want)
			}
			if q.ScheduleID != s.ID {
				t.Errorf("quote does not carry its schedule id: %q", q.ScheduleID)
			}
		})
	}
}

func TestRoundingModeIsTheOnlyDifference(t *testing.T) {
	for mode, wantFee := range map[money.RoundingMode]int64{
		money.RoundHalfUp: 83,
		money.RoundCeil:   83,
		money.RoundFloor:  82,
	} {
		s := launchSchedule()
		s.RoundingMode = mode
		q, err := s.Quote(1500, quoteNow)
		if err != nil {
			t.Fatalf("%s: %v", mode, err)
		}
		if q.FeeMinor != wantFee {
			t.Errorf("%s on $15.00: fee = %d, want %d", mode, q.FeeMinor, wantFee)
		}
	}
	s := launchSchedule()
	s.RoundingMode = money.RoundCeil
	q, err := s.Quote(1455, quoteNow)
	if err != nil {
		t.Fatal(err)
	}
	if q.FeeMinor != 81 {
		t.Errorf("ceil on $14.55: fee = %d, want 81", q.FeeMinor)
	}
}

func TestQuoteRefusesOutOfRange(t *testing.T) {
	s := launchSchedule()
	for _, principal := range []int64{0, 1, 499, 2500001, 100000000} {
		if _, err := s.Quote(principal, quoteNow); err == nil {
			t.Errorf("%d minor units should be refused", principal)
		} else if pe := AsProtocolError(err); pe.Code != CodeAmountOutOfRange {
			t.Errorf("%d: code = %q, want %q", principal, pe.Code, CodeAmountOutOfRange)
		}
	}
	for _, principal := range []int64{500, 2500000} {
		if _, err := s.Quote(principal, quoteNow); err != nil {
			t.Errorf("%d minor units is inside the bounds and must be accepted: %v", principal, err)
		}
	}
}

func TestQuoteFailsClosedOnAnUnknownSchedule(t *testing.T) {
	cases := map[string]func(*FeeSchedule){
		"unknown rounding mode":  func(s *FeeSchedule) { s.RoundingMode = "bankers" },
		"zero denominator":       func(s *FeeSchedule) { s.RateDenominator = 0 },
		"rate at or above 1":     func(s *FeeSchedule) { s.RateNumerator = s.RateDenominator },
		"negative minimum fee":   func(s *FeeSchedule) { s.MinFeeMinor = -1 },
		"inverted bounds":        func(s *FeeSchedule) { s.MinPrincipalMinor, s.MaxPrincipalMinor = 100, 10 },
		"unsupported scale":      func(s *FeeSchedule) { s.MinorUnitScale = 9 },
		"malformed currency":     func(s *FeeSchedule) { s.Currency = "DOLLARS" },
		"declares tax it cannot": func(s *FeeSchedule) { s.CollectsTax = true },
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			s := launchSchedule()
			mutate(&s)
			if _, err := s.Quote(10000, quoteNow); err == nil {
				t.Fatal("expected the quote to be refused")
			}
		})
	}
}

func TestQuoteArithmeticDoesNotOverflow(t *testing.T) {
	s := launchSchedule()
	s.MaxPrincipalMinor = 900_000_000
	q, err := s.Quote(900_000_000, quoteNow)
	if err != nil {
		t.Fatalf("quote at the money type's ceiling: %v", err)
	}
	if q.FeeMinor != 49_500_000 {
		t.Errorf("fee = %d, want 49500000", q.FeeMinor)
	}
}
