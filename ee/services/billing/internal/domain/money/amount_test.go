package money

import (
	"errors"
	"math"
	"math/rand"
	"strings"
	"testing"

	"tokevo/contract/billingcontract"
)

func TestParseExact(t *testing.T) {
	cases := []struct {
		in   string
		want Amount
	}{
		{"0", 0},
		{"0.0", 0},
		{"1", Amount(unitsPerUSD)},
		{"-1", Amount(-unitsPerUSD)},
		{"+1", Amount(unitsPerUSD)},
		{"0.000001", 1_000_000},
		{"0.000000000001", 1},
		{"-0.000000000001", -1},
		{"1.5", 1_500_000_000_000},
		{"1.500000000000", 1_500_000_000_000},
		{"1.5000000000000000", 1_500_000_000_000},
		{"9223372.036854775807", math.MaxInt64},
		{"-9223372.036854775807", -math.MaxInt64},
	}
	for _, tc := range cases {
		got, err := Parse(tc.in)
		if err != nil {
			t.Errorf("Parse(%q) = %v", tc.in, err)
			continue
		}
		if got != tc.want {
			t.Errorf("Parse(%q) = %d, want %d", tc.in, got, tc.want)
		}
	}
}

func TestParseRefusesRatherThanRounds(t *testing.T) {
	overPrecise := []string{
		"0.0000000000001",
		"1.0000000000001",
		"-0.0000000000009",
	}
	for _, in := range overPrecise {
		if _, err := Parse(in); !errors.Is(err, ErrPrecision) {
			t.Errorf("Parse(%q) = %v, want ErrPrecision", in, err)
		}
	}
}

func TestParseRejectsMalformed(t *testing.T) {
	for _, in := range []string{
		"", "  ", "abc", "1.2.3", "1e6", "1E6", "1,000", "$1", "1.", ".5",
		"1 000", "+", "-", "0x10", "NaN", "Inf", "1_000",
	} {
		if _, err := Parse(in); err == nil {
			t.Errorf("Parse(%q) should have failed", in)
		}
	}
}

func TestParseRejectsOutOfRange(t *testing.T) {
	for _, in := range []string{
		"9223373", "10000000", "99999999999999999999", "-9223373",
	} {
		if _, err := Parse(in); err == nil {
			t.Errorf("Parse(%q) should have failed as out of range", in)
		}
	}
}

func TestStringIsCanonical(t *testing.T) {
	cases := []struct{ in, want string }{
		{"0", "0.000000000000"},
		{"1", "1.000000000000"},
		{"1.5", "1.500000000000"},
		{"-1.5", "-1.500000000000"},
		{"0.000000000001", "0.000000000001"},
		{"-0.000000000001", "-0.000000000001"},
		{"9223372.036854775807", "9223372.036854775807"},
	}
	for _, tc := range cases {
		v := MustParse(tc.in)
		if got := v.String(); got != tc.want {
			t.Errorf("MustParse(%q).String() = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestStringMostNegative(t *testing.T) {
	got := Amount(math.MinInt64).String()
	if !strings.HasPrefix(got, "-") {
		t.Fatalf("Amount(MinInt64).String() = %q, must be negative", got)
	}
	if got != "-9223372.036854775808" {
		t.Fatalf("Amount(MinInt64).String() = %q", got)
	}
}

func TestRoundTrip(t *testing.T) {
	rng := rand.New(rand.NewSource(20260823))
	for i := 0; i < 20000; i++ {
		v := Amount(rng.Int63() - rng.Int63())
		back, err := Parse(v.String())
		if err != nil {
			t.Fatalf("Parse(%q) from %d: %v", v.String(), int64(v), err)
		}
		if back != v {
			t.Fatalf("round trip: %d -> %q -> %d", int64(v), v.String(), int64(back))
		}
	}
}

func TestAddSubOverflowIsAnError(t *testing.T) {
	max := Amount(math.MaxInt64)
	if _, err := Add(max, MustParse("0.000000000001")); !errors.Is(err, ErrOverflow) {
		t.Fatalf("Add past MaxInt64 = %v, want ErrOverflow", err)
	}
	min := Amount(math.MinInt64)
	if _, err := Sub(min, MustParse("0.000000000001")); !errors.Is(err, ErrOverflow) {
		t.Fatalf("Sub past MinInt64 = %v, want ErrOverflow", err)
	}
	if _, err := Amount(math.MinInt64).Neg(); !errors.Is(err, ErrOverflow) {
		t.Fatalf("Neg(MinInt64) should overflow")
	}
}

func TestSumChecksEveryStep(t *testing.T) {
	half := Amount(math.MaxInt64 / 2)
	if _, err := Sum(half, half, half); !errors.Is(err, ErrOverflow) {
		t.Fatal("Sum must detect an overflow mid-slice, not at the end")
	}
	got, err := Sum(MustParse("1"), MustParse("2.5"), MustParse("-0.5"))
	if err != nil {
		t.Fatal(err)
	}
	if got != MustParse("3") {
		t.Fatalf("Sum = %s, want 3", got)
	}
}

func TestProtocolConversionIsExact(t *testing.T) {
	rng := rand.New(rand.NewSource(4242))
	for i := 0; i < 5000; i++ {
		v := Amount(rng.Int63() - rng.Int63())
		if FromProtocol(v.Protocol()) != v {
			t.Fatalf("protocol round trip changed %d", int64(v))
		}
	}
	a, b := MustParse("0.000000000001"), MustParse("0.000000000002")
	if a.Protocol() >= b.Protocol() {
		t.Fatal("protocol conversion must preserve ordering")
	}
	sum, err := billingcontract.AddAmount(a.Protocol(), b.Protocol())
	if err != nil {
		t.Fatal(err)
	}
	if FromProtocol(sum) != MustParse("0.000000000003") {
		t.Fatalf("delegated addition = %s", FromProtocol(sum))
	}
}

func TestProtocolStringIsInjective(t *testing.T) {
	seen := make(map[string]Amount, 40000)
	rng := rand.New(rand.NewSource(31337))
	var probes []Amount
	for i := int64(-2_000_000); i <= 2_000_000; i += 1 {
		if i%97 == 0 {
			probes = append(probes, Amount(i))
		}
	}
	for i := 0; i < 20000; i++ {
		probes = append(probes, Amount(rng.Int63()-rng.Int63()))
	}
	for _, v := range probes {
		s := v.Protocol().String()
		if prev, dup := seen[s]; dup && prev != v {
			t.Fatalf("the projection's rendering collided: %d and %d both render %q",
				int64(prev), int64(v), s)
		}
		seen[s] = v
	}
}

func TestMinMax(t *testing.T) {
	a, b := MustParse("1"), MustParse("2")
	if Min(a, b) != a || Min(b, a) != a {
		t.Fatal("Min")
	}
	if Max(a, b) != b || Max(b, a) != b {
		t.Fatal("Max")
	}
}

func TestMustParsePanicsOnBadConstant(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("MustParse must panic on an unrepresentable constant")
		}
	}()
	MustParse("0.0000000000001")
}
