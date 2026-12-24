package money

import (
	"errors"
	"math"
)

var (
	ErrNotMinorAligned  = errors.New("money: amount is not aligned to the currency's minor unit")
	ErrScaleUnsupported = errors.New("money: unsupported minor-unit scale")
)

type RoundingMode string

const (
	RoundHalfUp RoundingMode = "half_up"
	RoundCeil   RoundingMode = "ceil"
	RoundFloor  RoundingMode = "floor"
)

func (m RoundingMode) Valid() bool {
	switch m {
	case RoundHalfUp, RoundCeil, RoundFloor:
		return true
	}
	return false
}

const maxMinorScale = 6

func unitsPerMinor(scale int) (int64, error) {
	if scale < 0 || scale > maxMinorScale {
		return 0, ErrScaleUnsupported
	}
	v := int64(1)
	for i := 0; i < Scale-scale; i++ {
		v *= 10
	}
	return v, nil
}

func FromMinor(minor int64, scale int) (Amount, error) {
	per, err := unitsPerMinor(scale)
	if err != nil {
		return 0, err
	}
	if minor != 0 {
		if minor > math.MaxInt64/per || minor < math.MinInt64/per {
			return 0, ErrRange
		}
	}
	return Amount(minor * per), nil
}

func ToMinorExact(a Amount, scale int) (int64, error) {
	per, err := unitsPerMinor(scale)
	if err != nil {
		return 0, err
	}
	if int64(a)%per != 0 {
		return 0, ErrNotMinorAligned
	}
	return int64(a) / per, nil
}

func IsMinorAligned(a Amount, scale int) bool {
	per, err := unitsPerMinor(scale)
	if err != nil {
		return false
	}
	return int64(a)%per == 0
}

func RoundToMinor(a Amount, scale int, mode RoundingMode) (int64, error) {
	if !mode.Valid() {
		return 0, errors.New("money: unknown rounding mode " + string(mode))
	}
	per, err := unitsPerMinor(scale)
	if err != nil {
		return 0, err
	}
	q, r := int64(a)/per, int64(a)%per
	if r == 0 {
		return q, nil
	}
	negative := r < 0
	mag := r
	if negative {
		mag = -mag
	}
	toPlusInfinity := func() (int64, error) {
		if negative {
			return q, nil
		}
		if q == math.MaxInt64 {
			return 0, ErrOverflow
		}
		return q + 1, nil
	}
	toMinusInfinity := func() (int64, error) {
		if !negative {
			return q, nil
		}
		if q == math.MinInt64 {
			return 0, ErrOverflow
		}
		return q - 1, nil
	}
	switch mode {
	case RoundHalfUp:
		if mag < per-mag {
			return q, nil
		}
		if negative {
			return toMinusInfinity()
		}
		return toPlusInfinity()
	case RoundCeil:
		return toPlusInfinity()
	case RoundFloor:
		return toMinusInfinity()
	}
	return 0, errors.New("money: unknown rounding mode " + string(mode))
}
