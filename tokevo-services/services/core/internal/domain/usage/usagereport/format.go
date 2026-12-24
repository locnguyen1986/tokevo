package usagereport

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/shopspring/decimal"
)

func FormatUSD(d decimal.Decimal) string {
	neg := d.IsNegative()
	s := d.Abs().StringFixed(2)
	whole, frac, _ := strings.Cut(s, ".")
	out := "$" + groupDigits(whole) + "." + frac
	if neg {
		return "-" + out
	}
	return out
}

func FormatInt(n int64) string {
	if n < 0 {
		return "-" + groupDigits(strconv.FormatInt(-n, 10))
	}
	return groupDigits(strconv.FormatInt(n, 10))
}

func groupDigits(s string) string {
	if len(s) <= 3 {
		return s
	}
	var b strings.Builder
	lead := len(s) % 3
	if lead > 0 {
		b.WriteString(s[:lead])
	}
	for i := lead; i < len(s); i += 3 {
		if b.Len() > 0 {
			b.WriteByte(',')
		}
		b.WriteString(s[i : i+3])
	}
	return b.String()
}

func FormatTokens(n int64) string {
	f := float64(n)
	switch {
	case f >= 1e9:
		return fmt.Sprintf("%.2f B", f/1e9)
	case f >= 1e6:
		return fmt.Sprintf("%.1f M", f/1e6)
	case f >= 1e4:
		return fmt.Sprintf("%.1f K", f/1e3)
	default:
		return FormatInt(n)
	}
}

func FormatPct(f float64) string {
	return strconv.FormatFloat(roundTo(f*100, 1), 'f', 1, 64) + "%"
}

func FormatChange(f float64) string {
	r := roundTo(f*100, 1)
	switch {
	case r > 0:
		return "▲ " + strconv.FormatFloat(r, 'f', 1, 64) + "%"
	case r < 0:
		return "▼ " + strconv.FormatFloat(-r, 'f', 1, 64) + "%"
	default:
		return "0.0%"
	}
}

func FormatDuration(ms float64) string {
	return strconv.FormatFloat(roundTo(ms/1000, 1), 'f', 1, 64) + " s"
}

func roundTo(f float64, places int) float64 {
	p := math.Pow(10, float64(places))
	return math.Round(f*p) / p
}

func change(cur, prev float64) *float64 {
	if prev == 0 {
		return nil
	}
	c := cur/prev - 1
	return &c
}

func decChange(cur, prev decimal.Decimal) *float64 {
	c, _ := cur.Float64()
	p, _ := prev.Float64()
	return change(c, p)
}
