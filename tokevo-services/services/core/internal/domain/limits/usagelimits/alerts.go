package usagelimits

import (
	"sort"
	"time"

	"github.com/shopspring/decimal"
)

var DefaultAlertThresholds = []int64{50, 80, 100}

const MaxAlertThresholds = 5

const EventKindThreshold = "threshold"

type Event struct {
	ID             int64           `json:"id" gorm:"primaryKey;autoIncrement"`
	PolicyID       int64           `json:"policy_id" gorm:"column:policy_id;not null"`
	OrganizationID *uint           `json:"organization_id,omitempty" gorm:"column:organization_id"`
	SubjectKey     string          `json:"subject_key" gorm:"column:subject_key;not null"`
	PeriodStart    time.Time       `json:"period_start" gorm:"column:period_start;not null"`
	PeriodEnd      time.Time       `json:"period_end" gorm:"column:period_end;not null"`
	Kind           string          `json:"kind" gorm:"column:kind;not null"`
	Threshold      int             `json:"threshold" gorm:"column:threshold;not null"`
	Dimension      LimitDimension  `json:"dimension" gorm:"column:dimension;not null"`
	Used           decimal.Decimal `json:"used" gorm:"column:used;type:decimal(24,12);not null"`
	Limit          decimal.Decimal `json:"limit" gorm:"column:limit_value;type:decimal(24,12);not null"`
	OccurredAt     time.Time       `json:"occurred_at" gorm:"column:occurred_at;autoCreateTime"`
}

func (Event) TableName() string { return "budget_events" }

type Crossing struct {
	Threshold int
	Dimension LimitDimension
	Used      decimal.Decimal
	Limit     decimal.Decimal
}

func CrossedThresholds(policy Policy, before, after Amount) []Crossing {
	if len(policy.AlertThresholds) == 0 {
		return nil
	}
	beforeRatio, _, _, _ := furthestDimension(policy, before)
	afterRatio, dimension, used, limit := furthestDimension(policy, after)
	if dimension == "" {
		return nil
	}
	var out []Crossing
	for _, raw := range policy.AlertThresholds {
		t := decimal.NewFromInt(raw).Div(decimal.NewFromInt(100))
		if beforeRatio.LessThan(t) && afterRatio.GreaterThanOrEqual(t) {
			out = append(out, Crossing{Threshold: int(raw), Dimension: dimension, Used: used, Limit: limit})
		}
	}
	return out
}

func furthestDimension(policy Policy, used Amount) (decimal.Decimal, LimitDimension, decimal.Decimal, decimal.Decimal) {
	best := decimal.NewFromInt(-1)
	var dimension LimitDimension
	var bestUsed, bestLimit decimal.Decimal
	consider := func(d LimitDimension, u decimal.Decimal, limit *decimal.Decimal) {
		if limit == nil {
			return
		}
		ratio := decimal.Zero
		switch {
		case limit.IsPositive():
			ratio = u.Div(*limit)
		case u.IsPositive():
			ratio = decimal.NewFromInt(1)
		}
		if ratio.GreaterThan(best) {
			best, dimension, bestUsed, bestLimit = ratio, d, u, *limit
		}
	}
	consider(DimensionUSD, used.CostUSD, policy.LimitUSD)
	consider(DimensionRequests, decimal.NewFromInt(used.Requests), dimensionLimit(policy, DimensionRequests))
	consider(DimensionTotalTokens, decimal.NewFromInt(used.TotalTokens), dimensionLimit(policy, DimensionTotalTokens))
	if dimension == "" {
		return decimal.Zero, "", decimal.Zero, decimal.Zero
	}
	return best, dimension, bestUsed, bestLimit
}

func NormalizeAlertThresholds(in []int64) []int64 {
	seen := map[int64]bool{}
	out := make([]int64, 0, len(in))
	for _, v := range in {
		if !seen[v] {
			seen[v] = true
			out = append(out, v)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

func validateAlertThresholds(policy Policy) error {
	if len(policy.AlertThresholds) > MaxAlertThresholds {
		return NewValidationError("a budget may alert at most at %d thresholds", MaxAlertThresholds)
	}
	for _, v := range policy.AlertThresholds {
		if v < 1 || v > 100 {
			return NewValidationError("alert thresholds are percentages between 1 and 100")
		}
	}
	return nil
}

type Headroom struct {
	RemainingUSD decimal.Decimal
	ResetAt      time.Time
	PolicyID     int64
}

func HeadroomAfter(result *CheckResult, amount Amount) *Headroom {
	if result == nil {
		return nil
	}
	var out *Headroom
	for _, d := range result.Decisions {
		if d.Policy.EnforcementMode != EnforcementBlock || d.Policy.LimitUSD == nil {
			continue
		}
		remaining := d.Remaining.CostUSD.Sub(amount.CostUSD)
		if remaining.IsNegative() {
			remaining = decimal.Zero
		}
		reset := d.PeriodEnd
		if reset.IsZero() {
			reset = d.Window.WindowEnd
		}
		if out == nil || remaining.LessThan(out.RemainingUSD) {
			out = &Headroom{RemainingUSD: remaining, ResetAt: reset, PolicyID: d.Policy.ID}
		}
	}
	return out
}
