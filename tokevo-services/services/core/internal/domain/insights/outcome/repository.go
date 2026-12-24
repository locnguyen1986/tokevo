package outcome

import (
	"context"
	"time"

	"github.com/shopspring/decimal"

	"tokevo/core/internal/domain/usage/tokenusage"
)

type ListQuery struct {
	Start  time.Time
	End    time.Time
	Kind   string
	Limit  int
	Offset int
}

// GroupRow is one row of an aggregate: by kind, or by workload class.
type GroupRow struct {
	Key               string          `json:"key"`
	Count             int64           `json:"count"`
	AttributedCostUSD decimal.Decimal `json:"attributed_cost_usd"`
	AttributedTokens  int64           `json:"attributed_tokens"`
	LinesChanged      float64         `json:"lines_changed"`
	// CostPerOutcome is attributed cost ÷ count; CostPerKLOC is attributed
	// cost ÷ (lines changed ÷ 1000). Nil when the divisor is zero.
	CostPerOutcome *decimal.Decimal `json:"cost_per_outcome"`
	CostPerKLOC    *decimal.Decimal `json:"cost_per_kloc"`
}

type Aggregate struct {
	Count              int64
	AttributedCostUSD  decimal.Decimal
	AttributedTokens   int64
	AttributedRequests int64
	Attributed         int64
	ByKind             []GroupRow
	ByWorkloadClass    []GroupRow
	Metrics            map[string]float64
}

type Repository interface {
	Upsert(ctx context.Context, o *Outcome) (created bool, err error)
	ListByReporter(ctx context.Context, actor Actor, q ListQuery) ([]Outcome, int64, error)
	AttributeExecutions(ctx context.Context, orgID int64, executionIDs []string, since, until time.Time) (Attributed, error)
	AttributeWindow(ctx context.Context, actor Actor, start, end time.Time) (Attributed, error)
	Aggregate(ctx context.Context, scope tokenusage.AnalyticsScope, start, end time.Time) (Aggregate, error)
	Recent(ctx context.Context, scope tokenusage.AnalyticsScope, start, end time.Time, limit int) ([]Outcome, error)
}
