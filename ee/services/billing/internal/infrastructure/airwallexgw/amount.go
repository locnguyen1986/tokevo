package airwallexgw

import (
	"encoding/json"
	"strings"

	"tokevo/billing/internal/domain/money"
)

var iso4217Scale = map[string]int{
	"BIF": 0, "CLP": 0, "DJF": 0, "GNF": 0, "ISK": 0, "JPY": 0, "KMF": 0, "KRW": 0,
	"PYG": 0, "RWF": 0, "UGX": 0, "UYI": 0, "VND": 0, "VUV": 0, "XAF": 0, "XOF": 0, "XPF": 0,
	"BHD": 3, "IQD": 3, "JOD": 3, "KWD": 3, "LYD": 3, "OMR": 3, "TND": 3,
	"AED": 2, "ARS": 2, "AUD": 2, "BDT": 2, "BGN": 2, "BRL": 2, "CAD": 2, "CHF": 2, "CNY": 2,
	"COP": 2, "CZK": 2, "DKK": 2, "EGP": 2, "EUR": 2, "GBP": 2, "HKD": 2, "HUF": 2, "IDR": 2,
	"ILS": 2, "INR": 2, "KES": 2, "LKR": 2, "MAD": 2, "MXN": 2, "MYR": 2, "NGN": 2, "NOK": 2,
	"NZD": 2, "PEN": 2, "PHP": 2, "PKR": 2, "PLN": 2, "QAR": 2, "RON": 2, "RSD": 2, "SAR": 2,
	"SEK": 2, "SGD": 2, "THB": 2, "TRY": 2, "TWD": 2, "TZS": 2, "UAH": 2, "USD": 2, "ZAR": 2,
}

func CurrencyScale(code string) (int, bool) {
	s, ok := iso4217Scale[strings.ToUpper(strings.TrimSpace(code))]
	return s, ok
}

func minorToDecimal(minor int64, scale int) string {
	neg := minor < 0
	u := uint64(minor) //nolint:gosec // G115: wraps for negatives only to be overwritten by the neg branch below
	if neg {
		u = uint64(-minor)
	}
	digits := formatUint(u)
	if scale <= 0 {
		if neg {
			return "-" + digits
		}
		return digits
	}
	for len(digits) <= scale {
		digits = "0" + digits
	}
	out := digits[:len(digits)-scale] + "." + digits[len(digits)-scale:]
	if neg {
		return "-" + out
	}
	return out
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

func decimalToMinor(field string, n json.Number, scale int) (int64, error) {
	raw := strings.TrimSpace(n.String())
	if raw == "" {
		return 0, verificationRefused(field, "empty")
	}
	a, err := money.Parse(raw)
	if err != nil {
		return 0, verificationRefused(field, raw+": "+err.Error())
	}
	minor, err := money.ToMinorExact(a, scale)
	if err != nil {
		return 0, verificationRefused(field, raw+" at scale "+formatUint(uint64(scale))+": "+err.Error()) //nolint:gosec // G115: scale is a validated non-negative decimal scale
	}
	return minor, nil
}
