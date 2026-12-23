// Package routingcost compares rates only after converting them to request costs.
package routingcost

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"sort"
	"strings"

	"github.com/shopspring/decimal"
	"tokevo/core/internal/domain/catalog/model"
	"tokevo/core/internal/domain/catalog/price"
)

type Units = price.Units

type Quote struct {
	Amount       decimal.Decimal   `json:"amount_usd"`
	Currency     string            `json:"currency"`
	Version      string            `json:"rate_version"`
	Completeness string            `json:"completeness"`
	Missing      []model.PriceUnit `json:"missing_dimensions"`
}

// Calculate preserves unknown rates and explicit zero prices. The caller owns
// unit estimates; output limits are ceilings and must not be passed as forecasts.
func Calculate(pricing model.Pricing, units Units) Quote {
	raw, _ := json.Marshal(pricing)
	hash := sha256.Sum256(raw)
	q := Quote{Currency: "USD", Version: hex.EncodeToString(hash[:]), Completeness: "complete", Missing: []model.PriceUnit{}}
	seen := map[model.PriceUnit]bool{}
	invalid := false
	for _, line := range pricing.Lines {
		foreign := line.Currency != "" && !strings.EqualFold(line.Currency, "USD")
		if model.PriceLineRefusal(line) != "" || foreign || seen[line.Unit] {
			invalid = true
		}
		seen[line.Unit] = true
	}
	for unit, count := range units {
		if count < 0 {
			invalid = true
		}
		if count <= 0 {
			continue
		}
		rate, exists := price.Line(pricing.Lines, unit)
		if !exists {
			q.Missing = append(q.Missing, unit)
			continue
		}
		q.Amount = q.Amount.Add(price.Cost(unit, rate, count))
	}
	sort.Slice(q.Missing, func(i, j int) bool { return q.Missing[i] < q.Missing[j] })
	if len(q.Missing) > 0 {
		q.Completeness = "partial"
	}
	if len(pricing.Lines) == 0 || invalid {
		q.Completeness = "unknown"
	}
	return q
}
