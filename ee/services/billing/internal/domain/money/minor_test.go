package money

import (
	"errors"
	"math"
	"testing"
)

func TestMinorRoundTripIsExact(t *testing.T) {
	for _, minor := range []int64{0, 1, 80, 500, 1455, 2500000, 900_000_000, -1, -2500000} {
		a, err := FromMinor(minor, 2)
		if err != nil {
			t.Fatalf("FromMinor(%d): %v", minor, err)
		}
		back, err := ToMinorExact(a, 2)
		if err != nil {
			t.Fatalf("ToMinorExact(%s): %v", a, err)
		}
		if back != minor {
			t.Errorf("%d round-tripped to %d", minor, back)
		}
	}
}

func TestToMinorExactRefusesSubCentAmounts(t *testing.T) {
	for _, s := range []string{"5.005", "0.000000000001", "1.001", "-2.5010"} {
		a := MustParse(s)
		if _, err := ToMinorExact(a, 2); !errors.Is(err, ErrNotMinorAligned) {
			t.Errorf("ToMinorExact(%s) = %v, want ErrNotMinorAligned", s, err)
		}
		if IsMinorAligned(a, 2) {
			t.Errorf("IsMinorAligned(%s) should be false", s)
		}
	}
	for _, s := range []string{"5.00", "5", "0.01", "-25000.00"} {
		if !IsMinorAligned(MustParse(s), 2) {
			t.Errorf("IsMinorAligned(%s) should be true", s)
		}
	}
}

func TestRoundToMinorModes(t *testing.T) {
	cases := []struct {
		amount string
		scale  int
		half   int64
		ceil   int64
		floor  int64
	}{
		{"0.825", 2, 83, 83, 82},
		{"0.80025", 2, 80, 81, 80},
		{"0.8049", 2, 80, 81, 80},
		{"0.805", 2, 81, 81, 80},
		{"0.80", 2, 80, 80, 80},
		{"-0.825", 2, -83, -82, -83},
		{"-0.80025", 2, -80, -80, -81},
		{"-0.8049", 2, -80, -80, -81},
		{"-0.805", 2, -81, -80, -81},
		{"-0.80", 2, -80, -80, -80},
		{"-1.1", 0, -1, -1, -2},
		{"1.1", 0, 1, 2, 1},
		{"-1.5", 0, -2, -1, -2},
		{"1.5", 0, 2, 2, 1},
		{"-1", 0, -1, -1, -1},
		{"-0.0015", 3, -2, -1, -2},
		{"0.0015", 3, 2, 2, 1},
	}
	for _, tc := range cases {
		a := MustParse(tc.amount)
		for mode, want := range map[RoundingMode]int64{
			RoundHalfUp: tc.half, RoundCeil: tc.ceil, RoundFloor: tc.floor,
		} {
			got, err := RoundToMinor(a, tc.scale, mode)
			if err != nil {
				t.Fatalf("%s %s: %v", tc.amount, mode, err)
			}
			if got != want {
				t.Errorf("RoundToMinor(%s, scale %d, %s) = %d, want %d",
					tc.amount, tc.scale, mode, got, want)
			}
		}
	}
}

func TestCeilAndFloorBracketTheInput(t *testing.T) {
	for _, scale := range []int{0, 2, 3} {
		for _, amount := range []string{
			"0", "1.1", "-1.1", "0.825", "-0.825", "12.345", "-12.345",
			"0.000000000001", "-0.000000000001", "25000", "-25000",
		} {
			a := MustParse(amount)
			ceil, err := RoundToMinor(a, scale, RoundCeil)
			if err != nil {
				t.Fatalf("ceil(%s, %d): %v", amount, scale, err)
			}
			floor, err := RoundToMinor(a, scale, RoundFloor)
			if err != nil {
				t.Fatalf("floor(%s, %d): %v", amount, scale, err)
			}
			ceilAmount, err := FromMinor(ceil, scale)
			if err != nil {
				t.Fatalf("FromMinor(%d, %d): %v", ceil, scale, err)
			}
			floorAmount, err := FromMinor(floor, scale)
			if err != nil {
				t.Fatalf("FromMinor(%d, %d): %v", floor, scale, err)
			}
			if ceilAmount < a {
				t.Errorf("ceil(%s, scale %d) = %s, which is BELOW its input",
					amount, scale, ceilAmount)
			}
			if floorAmount > a {
				t.Errorf("floor(%s, scale %d) = %s, which is ABOVE its input",
					amount, scale, floorAmount)
			}
			aligned := IsMinorAligned(a, scale)
			if aligned && ceil != floor {
				t.Errorf("an aligned amount (%s, scale %d) must not move: ceil %d, floor %d",
					amount, scale, ceil, floor)
			}
			if !aligned && ceil-floor != 1 {
				t.Errorf("ceil(%s, scale %d) - floor = %d, want exactly 1 minor unit",
					amount, scale, ceil-floor)
			}
			half, err := RoundToMinor(a, scale, RoundHalfUp)
			if err != nil {
				t.Fatalf("half_up(%s, %d): %v", amount, scale, err)
			}
			if half != ceil && half != floor {
				t.Errorf("half_up(%s, scale %d) = %d, outside [floor %d, ceil %d]",
					amount, scale, half, floor, ceil)
			}
		}
	}
}

func TestRoundToMinorRefusesAnUnknownMode(t *testing.T) {
	if _, err := RoundToMinor(MustParse("0.825"), 2, RoundingMode("bankers")); err == nil {
		t.Fatal("an unknown rounding mode must be refused")
	}
	for _, m := range []RoundingMode{RoundHalfUp, RoundCeil, RoundFloor} {
		if !m.Valid() {
			t.Errorf("%s should be valid", m)
		}
	}
	if RoundingMode("").Valid() {
		t.Error("the empty mode must not be valid: an unset column is not a default")
	}
}

func TestUnsupportedScaleIsRefused(t *testing.T) {
	for _, scale := range []int{-1, 7, 13, 100} {
		if _, err := FromMinor(1, scale); !errors.Is(err, ErrScaleUnsupported) {
			t.Errorf("FromMinor at scale %d = %v, want ErrScaleUnsupported", scale, err)
		}
		if _, err := ToMinorExact(1, scale); !errors.Is(err, ErrScaleUnsupported) {
			t.Errorf("ToMinorExact at scale %d = %v, want ErrScaleUnsupported", scale, err)
		}
	}
}

func TestFromMinorRefusesRatherThanWraps(t *testing.T) {
	for _, minor := range []int64{1e10, math.MaxInt64, math.MinInt64} {
		if _, err := FromMinor(minor, 2); !errors.Is(err, ErrRange) {
			t.Errorf("FromMinor(%d) = %v, want ErrRange", minor, err)
		}
	}
	if _, err := FromMinor(922_337_203, 2); err != nil {
		t.Errorf("FromMinor near the ceiling should succeed: %v", err)
	}
}
