package model

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"sort"
)

func PricingHash(lines []PriceLine) string {
	raw, err := json.Marshal(canonicalPriceLines(lines))
	if err != nil {
		return "unmarshalable"
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:8])
}

type canonicalPriceLine struct {
	Unit     string `json:"unit"`
	Amount   int64  `json:"amount_micro_usd"`
	Currency string `json:"currency"`
}

func canonicalPriceLines(lines []PriceLine) []canonicalPriceLine {
	out := make([]canonicalPriceLine, 0, len(lines))
	for _, l := range lines {
		cur := l.Currency
		if cur == "" {
			cur = "USD"
		}
		out = append(out, canonicalPriceLine{Unit: string(l.Unit), Amount: int64(l.Amount), Currency: cur})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Unit != out[j].Unit {
			return out[i].Unit < out[j].Unit
		}
		if out[i].Amount != out[j].Amount {
			return out[i].Amount < out[j].Amount
		}
		return out[i].Currency < out[j].Currency
	})
	return out
}
