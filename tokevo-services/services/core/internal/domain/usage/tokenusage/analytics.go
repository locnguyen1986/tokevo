package tokenusage

import (
	"context"
	"time"

	"github.com/shopspring/decimal"
)

type AnalyticsScope struct {
	UserID         string
	OrganizationID *uint
	TeamID         *uint
	TeamIDs        []uint
	APIKeyID       string
	Model          string
	Provider       string
	AgentID        string
	Tag            string
	Client         string
}

func (s AnalyticsScope) ReadsFactTable() bool {
	return s.AgentID != "" || s.Tag != ""
}

type AnalyticsQuery struct {
	Scope                AnalyticsScope
	StartDate            time.Time
	EndDate              time.Time
	ExportByOrganization bool
}

// AnalyticsTotals is the rollup-grade aggregate over one window.
type AnalyticsTotals struct {
	RequestCount          int64           `json:"request_count"`
	TotalPromptTokens     int64           `json:"total_prompt_tokens"`
	TotalCompletionTokens int64           `json:"total_completion_tokens"`
	TotalTokens           int64           `json:"total_tokens"`
	EstimatedCostUSD      decimal.Decimal `json:"estimated_cost_usd"`
	// ActiveUsers / ActiveKeys / ActiveModels are distinct counts of the
	// rollup dimensions inside the scope. ActiveKeys excludes the
	// unattributed sentinel: session traffic is not a key. ActiveUsers counts
	// people; an organization's agents are ActiveAgents.
	ActiveUsers  int64 `json:"active_users"`
	ActiveAgents int64 `json:"active_agents"`
	ActiveKeys   int64 `json:"active_keys"`
	ActiveModels int64 `json:"active_models"`
}

// AnalyticsSummary pairs the window's totals with the window of equal length
// immediately before it, so a dashboard can show direction without a second
// round trip.
type AnalyticsSummary struct {
	Period         Period          `json:"period"`
	PreviousPeriod Period          `json:"previous_period"`
	Current        AnalyticsTotals `json:"current"`
	Previous       AnalyticsTotals `json:"previous"`
}

// AnalyticsReliability is the request-grade aggregate the rollups cannot
// carry: outcomes, latency percentiles and cache traffic, read from the raw
// fact table. Latency fields are nil when no row in the window measured them.
type AnalyticsReliability struct {
	RequestCount        int64             `json:"request_count"`
	ErrorCount          int64             `json:"error_count"`
	ErrorRate           float64           `json:"error_rate"`
	StreamCount         int64             `json:"stream_count"`
	CacheReadTokens     int64             `json:"cache_read_tokens"`
	CacheCreationTokens int64             `json:"cache_creation_tokens"`
	AvgDurationMS       *float64          `json:"avg_duration_ms"`
	P50DurationMS       *float64          `json:"p50_duration_ms"`
	P95DurationMS       *float64          `json:"p95_duration_ms"`
	P99DurationMS       *float64          `json:"p99_duration_ms"`
	AvgTTFTMS           *float64          `json:"avg_ttft_ms"`
	P95TTFTMS           *float64          `json:"p95_ttft_ms"`
	Errors              []ErrorClassCount `json:"errors"`
}

// ErrorClassCount is one error class and how often it occurred.
type ErrorClassCount struct {
	ErrorClass string `json:"error_class"`
	Count      int64  `json:"count"`
}

// ReliabilityPoint is one bucket of the outcome/latency time-series.
type ReliabilityPoint struct {
	BucketTime    time.Time `json:"bucket_time"`
	RequestCount  int64     `json:"request_count"`
	ErrorCount    int64     `json:"error_count"`
	AvgDurationMS *float64  `json:"avg_duration_ms"`
	P95DurationMS *float64  `json:"p95_duration_ms"`
	// The column tag pins the name gorm would otherwise derive as avg_ttftms.
	AvgTTFTMS *float64 `json:"avg_ttft_ms" gorm:"column:avg_ttft_ms"`
}

type BreakdownDimension string

const (
	BreakdownModel         BreakdownDimension = "model"
	BreakdownProvider      BreakdownDimension = "provider"
	BreakdownAPIKey        BreakdownDimension = "api_key"
	BreakdownUser          BreakdownDimension = "user"
	BreakdownTeam          BreakdownDimension = "team"
	BreakdownOrganization  BreakdownDimension = "organization"
	BreakdownWorkloadClass BreakdownDimension = "workload_class"
	BreakdownAgent         BreakdownDimension = "agent"
	BreakdownTag           BreakdownDimension = "tag"
)

func ParseBreakdownDimension(raw string) (BreakdownDimension, bool) {
	switch BreakdownDimension(raw) {
	case BreakdownModel, BreakdownProvider, BreakdownAPIKey, BreakdownUser, BreakdownTeam, BreakdownOrganization, BreakdownWorkloadClass, BreakdownAgent, BreakdownTag:
		return BreakdownDimension(raw), true
	}
	return "", false
}

func (d BreakdownDimension) ReadsFactTable() bool {
	return d == BreakdownWorkloadClass || d == BreakdownAgent || d == BreakdownTag
}

type BreakdownSort string

const (
	BreakdownSortTokens   BreakdownSort = "tokens"
	BreakdownSortCost     BreakdownSort = "cost"
	BreakdownSortRequests BreakdownSort = "requests"
)

func ParseBreakdownSort(raw string) (BreakdownSort, bool) {
	switch BreakdownSort(raw) {
	case "":
		return BreakdownSortTokens, true
	case BreakdownSortTokens, BreakdownSortCost, BreakdownSortRequests:
		return BreakdownSort(raw), true
	}
	return "", false
}

const UnattributedBreakdownKey = KeyFilterUnattributed

// BreakdownRow is one group of a breakdown. Label is resolved where core owns
// the entity — a user's email, a team's or organization's name — and empty
// otherwise (API keys are auth's; the client labels them from its own key
// listing).
type BreakdownRow struct {
	Key                   string          `json:"key"`
	Label                 string          `json:"label"`
	RequestCount          int64           `json:"request_count"`
	TotalPromptTokens     int64           `json:"total_prompt_tokens"`
	TotalCompletionTokens int64           `json:"total_completion_tokens"`
	TotalTokens           int64           `json:"total_tokens"`
	EstimatedCostUSD      decimal.Decimal `json:"estimated_cost_usd"`
	LastActiveAt          time.Time       `json:"last_active_at"`

	// PrincipalKind is "agent" on a member row whose principal is one of the
	// organization's agents (service accounts), whose Label is
	// then the agent's name. Omitted for people and for other dimensions.
	PrincipalKind string `json:"principal_kind,omitempty"`
}

const PrincipalKindAgent = "agent"

// BreakdownPage is one page of a breakdown; Total counts distinct keys so the
// client can paginate high-cardinality dimensions (members) without loading
// them all.
type BreakdownPage struct {
	OrganizationID *uint              `json:"organization_id,omitempty"`
	Dimension      BreakdownDimension `json:"dimension"`
	Rows           []BreakdownRow     `json:"rows"`
	Total          int64              `json:"total"`
	Limit          int                `json:"limit"`
	Offset         int                `json:"offset"`
}

// GroupedSeriesPoint is one bucket of one group of a grouped time-series
// (tokens by model over time). Key follows BreakdownRow.Key.
type GroupedSeriesPoint struct {
	ActivityPoint
	Key string `json:"key"`
}

// AnalyticsSeries is a time-series response carrying the granularity that
// was actually used, since the handler may derive it from the window.
type AnalyticsSeries struct {
	Granularity ActivityGranularity  `json:"granularity"`
	GroupBy     BreakdownDimension   `json:"group_by,omitempty"`
	Points      []ActivityPoint      `json:"points"`
	Groups      []GroupedSeriesPoint `json:"groups,omitempty"`
}

// ReliabilitySeries is the outcome/latency time-series with its granularity.
type ReliabilitySeries struct {
	Granularity ActivityGranularity `json:"granularity"`
	Points      []ReliabilityPoint  `json:"points"`
}

func DefaultAnalyticsGranularity(start, end time.Time) ActivityGranularity {
	span := end.Sub(start)
	switch {
	case span <= 48*time.Hour:
		return Activity5Min
	case span <= 14*24*time.Hour:
		return ActivityHour
	default:
		return ActivityDay
	}
}

func MaxAnalyticsSpan(g ActivityGranularity) time.Duration {
	switch g {
	case Activity5Min:
		return 31 * 24 * time.Hour
	case ActivityHour:
		return 366 * 24 * time.Hour
	default:
		return 366 * 24 * time.Hour
	}
}

const MinAnalyticsSpan = time.Minute

const MaxReliabilitySpan = 92 * 24 * time.Hour

func ReliabilityAvailable(start, end time.Time) bool {
	return end.Sub(start) <= MaxReliabilitySpan
}

const MaxUnalignedAnalyticsSpan = 31 * 24 * time.Hour

func DayAligned(start, end time.Time) bool {
	return start.Equal(start.UTC().Truncate(24*time.Hour)) && end.Equal(end.UTC().Truncate(24*time.Hour))
}

func PreviousWindow(start, end time.Time) (time.Time, time.Time) {
	return start.Add(-end.Sub(start)), start
}

func (s *Service) GetAnalyticsSummary(ctx context.Context, q AnalyticsQuery) (*AnalyticsSummary, error) {
	current, err := s.repo.GetAnalyticsTotals(ctx, q)
	if err != nil {
		return nil, err
	}
	prevStart, prevEnd := PreviousWindow(q.StartDate, q.EndDate)
	previous, err := s.repo.GetAnalyticsTotals(ctx, AnalyticsQuery{Scope: q.Scope, StartDate: prevStart, EndDate: prevEnd})
	if err != nil {
		return nil, err
	}
	return &AnalyticsSummary{
		Period:         Period{StartDate: q.StartDate, EndDate: q.EndDate},
		PreviousPeriod: Period{StartDate: prevStart, EndDate: prevEnd},
		Current:        current,
		Previous:       previous,
	}, nil
}

func (s *Service) GetAnalyticsSeries(ctx context.Context, q AnalyticsQuery, g ActivityGranularity, groupBy BreakdownDimension, top int) (*AnalyticsSeries, error) {
	points, err := s.repo.GetActivityPoints(ctx, ActivityFilter{
		UserID:         q.Scope.UserID,
		OrganizationID: q.Scope.OrganizationID,
		TeamID:         q.Scope.TeamID,
		TeamIDs:        q.Scope.TeamIDs,
		APIKeyID:       q.Scope.APIKeyID,
		AgentID:        q.Scope.AgentID,
		Tag:            q.Scope.Tag,
		Model:          q.Scope.Model,
		Provider:       q.Scope.Provider,
		StartDate:      q.StartDate,
		EndDate:        q.EndDate,
		Granularity:    g,
	})
	if err != nil {
		return nil, err
	}
	if points == nil {
		points = []ActivityPoint{}
	}
	out := &AnalyticsSeries{Granularity: g, Points: points}
	if groupBy != "" {
		groups, err := s.repo.GetAnalyticsGroupedSeries(ctx, q, g, groupBy, top)
		if err != nil {
			return nil, err
		}
		if groups == nil {
			groups = []GroupedSeriesPoint{}
		}
		out.GroupBy = groupBy
		out.Groups = groups
	}
	return out, nil
}

func (s *Service) GetAnalyticsBreakdown(ctx context.Context, q AnalyticsQuery, by BreakdownDimension, sort BreakdownSort, limit, offset int) (*BreakdownPage, error) {
	rows, total, err := s.repo.GetAnalyticsBreakdown(ctx, q, by, sort, limit, offset)
	if err != nil {
		return nil, err
	}
	if rows == nil {
		rows = []BreakdownRow{}
	}
	return &BreakdownPage{OrganizationID: q.Scope.OrganizationID, Dimension: by, Rows: rows, Total: total, Limit: limit, Offset: offset}, nil
}

func (s *Service) GetAnalyticsReliability(ctx context.Context, q AnalyticsQuery) (*AnalyticsReliability, error) {
	rel, err := s.repo.GetAnalyticsReliability(ctx, q)
	if err != nil {
		return nil, err
	}
	if rel.RequestCount > 0 {
		rel.ErrorRate = float64(rel.ErrorCount) / float64(rel.RequestCount)
	}
	if rel.Errors == nil {
		rel.Errors = []ErrorClassCount{}
	}
	return &rel, nil
}

func (s *Service) GetAnalyticsReliabilitySeries(ctx context.Context, q AnalyticsQuery, g ActivityGranularity) (*ReliabilitySeries, error) {
	points, err := s.repo.GetAnalyticsReliabilitySeries(ctx, q, g)
	if err != nil {
		return nil, err
	}
	if points == nil {
		points = []ReliabilityPoint{}
	}
	return &ReliabilitySeries{Granularity: g, Points: points}, nil
}

func (s *Service) ListAnalyticsRequests(ctx context.Context, q AnalyticsQuery, status RequestStatusFilter, route RouteFilter, limit int, beforeCreatedAt time.Time, beforeID int64) ([]Generation, bool, error) {
	return s.ListMyRequests(ctx, RequestFilter{
		UserID:          q.Scope.UserID,
		OrganizationID:  q.Scope.OrganizationID,
		TeamID:          q.Scope.TeamID,
		TeamIDs:         q.Scope.TeamIDs,
		Model:           q.Scope.Model,
		Provider:        q.Scope.Provider,
		Status:          status,
		APIKeyID:        q.Scope.APIKeyID,
		AgentID:         q.Scope.AgentID,
		Tag:             q.Scope.Tag,
		Route:           route,
		StartDate:       q.StartDate,
		EndDate:         q.EndDate,
		Limit:           limit,
		BeforeCreatedAt: beforeCreatedAt,
		BeforeID:        beforeID,
	})
}
