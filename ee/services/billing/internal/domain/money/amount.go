package money

import (
	"errors"
	"fmt"
	"math"
	"strings"

	"tokevo/contract/billingcontract"
)

type Amount int64

const Scale = 12

const unitsPerUSD int64 = 1_000_000_000_000

const Zero Amount = 0

var (
	ErrOverflow  = errors.New("money: amount arithmetic overflowed")
	ErrMalformed = errors.New("money: not a decimal amount")
	ErrPrecision = fmt.Errorf("money: more than %d fraction digits", Scale)
	ErrRange     = errors.New("money: amount out of representable range")
	ErrNegative  = errors.New("money: amount must be non-negative")
)

func Parse(s string) (Amount, error) {
	if s == "" {
		return 0, ErrMalformed
	}
	neg := false
	switch s[0] {
	case '+':
		s = s[1:]
	case '-':
		neg = true
		s = s[1:]
	}
	intPart, fracPart := s, ""
	if i := strings.IndexByte(s, '.'); i >= 0 {
		intPart, fracPart = s[:i], s[i+1:]
	}
	if intPart == "" || !allDigits(intPart) {
		return 0, ErrMalformed
	}
	if strings.IndexByte(s, '.') >= 0 && (fracPart == "" || !allDigits(fracPart)) {
		return 0, ErrMalformed
	}
	if len(fracPart) > Scale {
		for _, c := range fracPart[Scale:] {
			if c != '0' {
				return 0, ErrPrecision
			}
		}
		fracPart = fracPart[:Scale]
	}
	magnitude, err := parseDigitsU(intPart)
	if err != nil {
		return 0, err
	}
	const maxMagnitude = uint64(math.MaxInt64) + 1
	if magnitude > maxMagnitude/uint64(unitsPerUSD) {
		return 0, ErrRange
	}
	magnitude *= uint64(unitsPerUSD)
	if fracPart != "" {
		frac, ferr := parseDigitsU(fracPart + strings.Repeat("0", Scale-len(fracPart)))
		if ferr != nil {
			return 0, ferr
		}
		if magnitude > maxMagnitude-frac {
			return 0, ErrRange
		}
		magnitude += frac
	}
	if neg {
		if magnitude == maxMagnitude {
			return Amount(math.MinInt64), nil
		}
		return Amount(-int64(magnitude)), nil
	}
	if magnitude > uint64(math.MaxInt64) {
		return 0, ErrRange
	}
	return Amount(magnitude), nil
}

func MustParse(s string) Amount {
	a, err := Parse(s)
	if err != nil {
		panic(fmt.Sprintf("money.MustParse(%q): %v", s, err))
	}
	return a
}

func allDigits(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

func parseDigitsU(s string) (uint64, error) {
	var v uint64
	for i := 0; i < len(s); i++ {
		d := uint64(s[i] - '0')
		if v > (math.MaxUint64-d)/10 {
			return 0, ErrRange
		}
		v = v*10 + d
	}
	return v, nil
}

func (a Amount) String() string {
	neg := a < 0
	var u uint64
	if neg {
		u = uint64(-(int64(a) + 1)) + 1 //nolint:gosec // G115: a is negative here, so -(a+1) is non-negative and fits uint64
	} else {
		u = uint64(a)
	}
	whole := u / uint64(unitsPerUSD)
	frac := u % uint64(unitsPerUSD)
	var b strings.Builder
	if neg {
		b.WriteByte('-')
	}
	b.WriteString(formatUint(whole))
	b.WriteByte('.')
	fs := formatUint(frac)
	for i := len(fs); i < Scale; i++ {
		b.WriteByte('0')
	}
	b.WriteString(fs)
	return b.String()
}

func formatUint(v uint64) string {
	if v == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for v > 0 {
		i--
		buf[i] = byte('0' + v%10)
		v /= 10
	}
	return string(buf[i:])
}

func Add(a, b Amount) (Amount, error) {
	sum, err := billingcontract.AddAmount(a.Protocol(), b.Protocol())
	if err != nil {
		return 0, ErrOverflow
	}
	return FromProtocol(sum), nil
}

func Sub(a, b Amount) (Amount, error) {
	d, err := billingcontract.SubAmount(a.Protocol(), b.Protocol())
	if err != nil {
		return 0, ErrOverflow
	}
	return FromProtocol(d), nil
}

func Sum(xs ...Amount) (Amount, error) {
	var total Amount
	for _, x := range xs {
		var err error
		if total, err = Add(total, x); err != nil {
			return 0, err
		}
	}
	return total, nil
}

func Min(a, b Amount) Amount {
	if a < b {
		return a
	}
	return b
}

func Max(a, b Amount) Amount {
	if a > b {
		return a
	}
	return b
}

func (a Amount) IsZero() bool     { return a == 0 }
func (a Amount) IsPositive() bool { return a > 0 }
func (a Amount) IsNegative() bool { return a < 0 }

func (a Amount) Neg() (Amount, error) {
	if a == Amount(math.MinInt64) {
		return 0, ErrOverflow
	}
	return -a, nil
}

func (a Amount) Protocol() billingcontract.Amount { return billingcontract.Amount(a) }

func FromProtocol(a billingcontract.Amount) Amount { return Amount(a) }
