package usagecost

import (
	"encoding/json"
	"strings"

	"github.com/shopspring/decimal"
)

type Status string

const (
	StatusFinal Status = "final"

	StatusPending Status = "pending"

	StatusNotBilled Status = "not_billed"
)

type Cost struct {
	Cost json.Number `json:"cost,omitempty"`

	Details *Details `json:"cost_details,omitempty"`
}

type Details struct {
	BillingStatus Status `json:"billing_status"`

	Currency string `json:"currency,omitempty"`

	EstimatedCost json.Number `json:"estimated_cost,omitempty"`
}

func Final(charge decimal.Decimal, currency string) Cost {
	return Cost{
		Cost: Amount(charge),
		Details: &Details{
			BillingStatus: StatusFinal,
			Currency:      normalizeCurrency(currency),
		},
	}
}

func Pending() Cost {
	return Cost{Details: &Details{BillingStatus: StatusPending}}
}

func NotBilled(rated decimal.Decimal, ratedKnown bool, currency string) Cost {
	out := Cost{
		Cost: Amount(decimal.Zero),
		Details: &Details{
			BillingStatus: StatusNotBilled,
			Currency:      normalizeCurrency(currency),
		},
	}
	if ratedKnown {
		out.Details.EstimatedCost = Amount(rated)
	}
	return out
}

func (c Cost) Members() map[string]json.RawMessage {
	encoded, err := json.Marshal(c)
	if err != nil {
		return nil
	}
	var out map[string]json.RawMessage
	if err := json.Unmarshal(encoded, &out); err != nil || len(out) == 0 {
		return nil
	}
	return out
}

func (c Cost) MergeInto(usage map[string]json.RawMessage) bool {
	members := c.Members()
	if len(members) == 0 || usage == nil {
		return false
	}
	for k, v := range members {
		usage[k] = v
	}
	return true
}

func Amount(d decimal.Decimal) json.Number {
	s := d.String()
	if !validNumber(s) {
		return ""
	}
	return json.Number(s)
}

func validNumber(s string) bool {
	if s == "" {
		return false
	}
	s = strings.TrimPrefix(s, "-")
	if s == "" {
		return false
	}
	intPart, fracPart, hasFrac := strings.Cut(s, ".")
	if !allDigits(intPart) {
		return false
	}
	if hasFrac && !allDigits(fracPart) {
		return false
	}
	return true
}

func allDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func normalizeCurrency(c string) string {
	c = strings.ToUpper(strings.TrimSpace(c))
	if c == "" {
		return "USD"
	}
	return c
}
