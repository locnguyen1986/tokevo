package billingcontract

import (
	"errors"
	"math"
	"strconv"
)

type Amount int64

const (
	microPerUSD  = 1_000_000
	microPerCent = 10_000

	MaxAmount Amount = math.MaxInt64
	MinAmount Amount = math.MinInt64
)

var (
	ErrAmountOverflow = errors.New("billingcontract: amount arithmetic overflowed int64")
	ErrAmountRange    = errors.New("billingcontract: amount out of representable range")
	ErrAmountNegative = errors.New("billingcontract: amount must be non-negative")
)

func USD(dollars int64) Amount {
	a, err := NewUSD(dollars)
	if err != nil {
		panic(err)
	}
	return a
}

func NewUSD(dollars int64) (Amount, error) {
	if dollars > math.MaxInt64/microPerUSD || dollars < math.MinInt64/microPerUSD {
		return 0, ErrAmountRange
	}
	return Amount(dollars * microPerUSD), nil
}

func Cents(cents int64) Amount {
	a, err := NewCents(cents)
	if err != nil {
		panic(err)
	}
	return a
}

func NewCents(cents int64) (Amount, error) {
	if cents > math.MaxInt64/microPerCent || cents < math.MinInt64/microPerCent {
		return 0, ErrAmountRange
	}
	return Amount(cents * microPerCent), nil
}

func AddAmount(a, b Amount) (Amount, error) {
	s := a + b
	if (a > 0 && b > 0 && s < a) || (a < 0 && b < 0 && s > a) {
		return 0, ErrAmountOverflow
	}
	return s, nil
}

func SubAmount(a, b Amount) (Amount, error) {
	if b == MinAmount {
		if a >= 0 {
			return 0, ErrAmountOverflow
		}
		return Amount(int64(a) - math.MinInt64), nil
	}
	return AddAmount(a, -b)
}

func SumAmounts(xs []Amount) (Amount, error) {
	var total Amount
	for _, x := range xs {
		var err error
		total, err = AddAmount(total, x)
		if err != nil {
			return 0, err
		}
	}
	return total, nil
}

func (a Amount) String() string {
	if a == MinAmount {
		return "-9223372036854.775808"
	}
	neg := a < 0
	v := int64(a)
	if neg {
		v = -v
	}
	s := strconv.FormatInt(v/microPerUSD, 10) + "." + pad6(v%microPerUSD)
	if neg {
		return "-" + s
	}
	return s
}

func pad6(v int64) string {
	s := strconv.FormatInt(v, 10)
	for len(s) < 6 {
		s = "0" + s
	}
	return s
}
