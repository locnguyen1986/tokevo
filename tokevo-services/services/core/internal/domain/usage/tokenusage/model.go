package tokenusage

import (
	"time"

	"github.com/lib/pq"
	"github.com/rs/zerolog/log"
	"github.com/shopspring/decimal"

	domainmodel "tokevo/core/internal/domain/catalog/model"
	"tokevo/core/internal/domain/catalog/price"
)

type TokenUsage struct {
	RunID *string `gorm:"column:run_id;type:uuid"`

	CostBasis       string  `gorm:"column:cost_basis;default:unknown"`
	PricingVersion  *string `gorm:"column:pricing_version"`
	RoutingDecision *string `gorm:"column:routing_decision;type:jsonb"`

	ID       int64 `gorm:"primaryKey;autoIncrement"`
	Inserted bool  `gorm:"-" json:"-"`

	SettledAt *time.Time `gorm:"column:settled_at"`

	UserID                       string           `gorm:"column:user_id;not null;index"`
	ProjectID                    *string          `gorm:"column:project_id;index"`
	OrganizationID               *int64           `gorm:"column:organization_id;index"`
	TeamID                       *int64           `gorm:"column:team_id;index"`
	Model                        string           `gorm:"column:model;not null;index"`
	Provider                     string           `gorm:"column:provider;not null;index"`
	PromptTokens                 int              `gorm:"column:prompt_tokens;not null;default:0"`
	CompletionTokens             int              `gorm:"column:completion_tokens;not null;default:0"`
	TotalTokens                  int              `gorm:"column:total_tokens;not null;default:0"`
	EstimatedCostUSD             decimal.Decimal  `gorm:"column:estimated_cost_usd;type:decimal(24,12)"`
	ProviderCostUSD              *decimal.Decimal `gorm:"column:provider_cost_usd;type:decimal(24,12)"`
	ExecutionID                  *string          `gorm:"column:execution_id;type:uuid"`
	RequestID                    *string          `gorm:"column:request_id"`
	Stream                       bool             `gorm:"column:stream;default:false"`
	UserAgent                    *string          `gorm:"column:user_agent"`
	ClientName                   *string          `gorm:"column:client_name"`
	Source                       string           `gorm:"column:source;size:20;default:proxy"`
	CacheReadTokens              int              `gorm:"column:cache_read_tokens;default:0"`
	CacheCreationTokens          int              `gorm:"column:cache_creation_tokens;default:0"`
	CacheCreation1hTokens        int              `gorm:"column:cache_creation_1h_tokens;default:0"`
	UsageLimitReservationGroupID *string          `gorm:"column:usage_limit_reservation_group_id;type:uuid"`
	RoutingTarget                string           `gorm:"column:routing_target;size:255"`
	APIKeyID                     *string          `gorm:"column:api_key_id;type:uuid"`
	AgentType                    *string          `gorm:"column:agent_type;size:16"`
	AgentID                      *string          `gorm:"column:agent_id;size:32"`
	AgentRevision                *int             `gorm:"column:agent_revision"`
	DurationMS                   *int             `gorm:"column:duration_ms"`
	TimeToFirstTokenMS           *int             `gorm:"column:time_to_first_token_ms"`
	Status                       *int16           `gorm:"column:status"`
	UpstreamStatus               *int16           `gorm:"column:upstream_status"`
	ErrorClass                   *string          `gorm:"column:error_class;size:64"`
	UsageReported                *bool            `gorm:"column:usage_reported"`
	FinishReason                 *string          `gorm:"column:finish_reason;size:32"`
	WorkloadClass                *string          `gorm:"column:workload_class;size:64"`
	LaunchID                     *string          `gorm:"column:launch_id;size:64"`
	ClientSessionID              *string          `gorm:"column:client_session_id;size:64"`
	UpstreamRequestID            *string          `gorm:"column:upstream_request_id;size:128"`
	Tags                         pq.StringArray   `gorm:"column:tags;type:text[]"`
	CredentialSource             *string          `gorm:"column:credential_source;size:16"`
	PoolCredentialID             *int64           `gorm:"column:pool_credential_id"`
	OrgCredentialID              *int64           `gorm:"column:org_credential_id"`
	ListCostUSD                  *decimal.Decimal `gorm:"column:list_cost_usd;type:decimal(24,12)"`
	CreatedAt                    time.Time        `gorm:"column:created_at;autoCreateTime"`
	CostIsExplicit               bool             `gorm:"-"`
}

func (TokenUsage) TableName() string {
	return "token_usage"
}

type TokenUsageDaily struct {
	ID                    int64           `gorm:"primaryKey;autoIncrement"`
	Date                  time.Time       `gorm:"column:usage_date;not null;index"`
	UserID                string          `gorm:"column:user_id;not null;index"`
	OrganizationID        int64           `gorm:"column:organization_id;not null;default:0"`
	APIKeyID              string          `gorm:"column:api_key_id;not null;default:'00000000-0000-0000-0000-000000000000'"`
	ProjectID             *string         `gorm:"column:project_id"`
	Model                 string          `gorm:"column:model;not null"`
	Provider              string          `gorm:"column:provider;not null"`
	TotalPromptTokens     int64           `gorm:"column:total_prompt_tokens;not null;default:0"`
	TotalCompletionTokens int64           `gorm:"column:total_completion_tokens;not null;default:0"`
	TotalTokens           int64           `gorm:"column:total_tokens;not null;default:0"`
	RequestCount          int             `gorm:"column:request_count;not null;default:0"`
	EstimatedCostUSD      decimal.Decimal `gorm:"column:estimated_cost_usd;type:decimal(24,12)"`
	CreatedAt             time.Time       `gorm:"column:created_at;autoCreateTime"`
	UpdatedAt             time.Time       `gorm:"column:updated_at;autoUpdateTime"`
}

func (TokenUsageDaily) TableName() string {
	return "token_usage_daily"
}

// UsageSummary represents aggregated usage statistics
type UsageSummary struct {
	Model                 string          `json:"model"`
	Provider              string          `json:"provider"`
	TotalPromptTokens     int64           `json:"total_prompt_tokens"`
	TotalCompletionTokens int64           `json:"total_completion_tokens"`
	TotalTokens           int64           `json:"total_tokens"`
	RequestCount          int64           `json:"request_count"`
	EstimatedCostUSD      decimal.Decimal `json:"estimated_cost_usd"`
	CacheReadTokens       int64           `json:"cache_read_tokens"`
	CacheCreationTokens   int64           `json:"cache_creation_tokens"`
	// CacheSavingsUSD is the estimated USD saved by cache reads versus paying the
	// full prompt rate, i.e. cache_read_tokens × (prompt_rate − cache_read_rate).
	// Populated for model-grained summaries (per-model and totals) and only when
	// the model has an explicit cache-read rate configured; otherwise zero.
	// No omitempty: decimal.Decimal is a struct, so encoding/json never treats it
	// as empty — the tag would be a silent no-op and is omitted for honesty.
	CacheSavingsUSD decimal.Decimal `json:"cache_savings_usd"`
}

// OrgUsageSummary aggregates platform usage for one organization.
//
// The bucket with OrganizationID 0 groups rows that carry no organization at
// all. Those are not history: the schema backfilled every NULL of its
// day, so anything in this bucket was written afterwards, by a principal that
// resolves to no single organization — a grandfathered API key that predates
// mandatory organization binding, or a user in several organizations with no
// active one. In a development environment that bucket grew large and surfaced as an
// id of 0 with an empty name, which reads like a rendering bug rather than
// what it is. It is labelled and flagged instead, so a dashboard can show it
// honestly and an operator can go bind the keys that produce it.
type OrgUsageSummary struct {
	OrganizationID   int64  `json:"organization_id"`
	OrganizationName string `json:"organization_name"`
	// Unattributed is true for the OrganizationID 0 bucket, so clients do not
	// have to know that zero is the sentinel.
	Unattributed          bool            `json:"unattributed"`
	TotalPromptTokens     int64           `json:"total_prompt_tokens"`
	TotalCompletionTokens int64           `json:"total_completion_tokens"`
	TotalTokens           int64           `json:"total_tokens"`
	RequestCount          int64           `json:"request_count"`
	EstimatedCostUSD      decimal.Decimal `json:"estimated_cost_usd"`
	ActiveUsers           int64           `json:"active_users"`
}

// DailyAggregate represents daily aggregated usage
type DailyAggregate struct {
	Date                  time.Time       `json:"date"`
	TotalPromptTokens     int64           `json:"total_prompt_tokens"`
	TotalCompletionTokens int64           `json:"total_completion_tokens"`
	TotalTokens           int64           `json:"total_tokens"`
	RequestCount          int64           `json:"request_count"`
	EstimatedCostUSD      decimal.Decimal `json:"estimated_cost_usd"`
}

type UserUsage struct {
	UserID                string          `json:"user_id"`
	TotalPromptTokens     int64           `json:"total_prompt_tokens"`
	TotalCompletionTokens int64           `json:"total_completion_tokens"`
	TotalTokens           int64           `json:"total_tokens"`
	RequestCount          int64           `json:"request_count"`
	EstimatedCostUSD      decimal.Decimal `json:"estimated_cost_usd"`
}

type UsageFilter struct {
	UserID    string
	ProjectID string
	Model     string
	Provider  string
	StartDate time.Time
	EndDate   time.Time
}

type UserUsageDetail struct {
	UserID                string          `json:"user_id"`
	Email                 string          `json:"email,omitempty"`
	Username              string          `json:"username,omitempty"`
	TotalPromptTokens     int64           `json:"total_prompt_tokens"`
	TotalCompletionTokens int64           `json:"total_completion_tokens"`
	TotalTokens           int64           `json:"total_tokens"`
	RequestCount          int64           `json:"request_count"`
	EstimatedCostUSD      decimal.Decimal `json:"estimated_cost_usd"`
	ByModel               []UsageSummary  `json:"by_model,omitempty" gorm:"-"`
	ByProvider            []UsageSummary  `json:"by_provider,omitempty" gorm:"-"`

	Name          string `json:"name,omitempty"`
	PrincipalKind string `json:"principal_kind,omitempty"`
}

type ActivityBucket struct {
	BucketTime            time.Time `json:"bucket_time"`
	TotalPromptTokens     int64     `json:"total_prompt_tokens"`
	TotalCompletionTokens int64     `json:"total_completion_tokens"`
	TotalTokens           int64     `json:"total_tokens"`
	RequestCount          int64     `json:"request_count"`
}

type TokenUsage5Min struct {
	ID                    int64           `gorm:"primaryKey;autoIncrement"`
	BucketTime            time.Time       `gorm:"column:bucket_time;not null;index"`
	UserID                string          `gorm:"column:user_id;not null;index"`
	OrganizationID        int64           `gorm:"column:organization_id;not null;default:0"`
	APIKeyID              string          `gorm:"column:api_key_id;not null;default:'00000000-0000-0000-0000-000000000000'"`
	ProjectID             string          `gorm:"column:project_id;not null;default:''"`
	Model                 string          `gorm:"column:model;not null"`
	Provider              string          `gorm:"column:provider;not null"`
	TotalPromptTokens     int64           `gorm:"column:total_prompt_tokens;not null;default:0"`
	TotalCompletionTokens int64           `gorm:"column:total_completion_tokens;not null;default:0"`
	TotalTokens           int64           `gorm:"column:total_tokens;not null;default:0"`
	RequestCount          int             `gorm:"column:request_count;not null;default:0"`
	EstimatedCostUSD      decimal.Decimal `gorm:"column:estimated_cost_usd;type:decimal(24,12)"`
	CreatedAt             time.Time       `gorm:"column:created_at;autoCreateTime"`
	UpdatedAt             time.Time       `gorm:"column:updated_at;autoUpdateTime"`
}

func (TokenUsage5Min) TableName() string {
	return "token_usage_5min"
}

type ModelPrice struct {
	PromptPrice          decimal.Decimal
	CompletionPrice      decimal.Decimal
	CacheCreationPrice   decimal.Decimal
	CacheReadPrice       decimal.Decimal
	CacheCreation1hPrice *decimal.Decimal `json:",omitempty"`
}

func CacheCreationSplit(total, oneHour int) (fiveMin, oneHourPart int) {
	if total <= 0 {
		return 0, 0
	}
	if oneHour < 0 {
		oneHour = 0
	}
	if oneHour > total {
		oneHour = total
	}
	return total - oneHour, oneHour
}

type Granularity string

const (
	GranularityMinutes Granularity = "minutes"
	GranularityHours   Granularity = "hours"
	GranularityDays    Granularity = "days"
)

func ParseGranularity(s string) Granularity {
	switch s {
	case "minutes":
		return GranularityMinutes
	case "hours":
		return GranularityHours
	default:
		return GranularityDays
	}
}

type UsageStatistics struct {
	Period            Period      `json:"period"`
	TotalDays         int         `json:"total_days"`
	TotalPeriods      int         `json:"total_periods"`
	Granularity       Granularity `json:"granularity"`
	TokensPerDay      StatRow     `json:"tokens_per_day"`
	RequestsPerDay    StatRow     `json:"requests_per_day"`
	ActiveUsersPerDay StatRow     `json:"active_users_per_day"`
}

type StatRow struct {
	Min  int64   `json:"min"`
	Mean float64 `json:"mean"`
	Max  int64   `json:"max"`
}

type PlatformDailyTrend struct {
	Date                  time.Time       `json:"date"`
	TotalPromptTokens     int64           `json:"total_prompt_tokens"`
	TotalCompletionTokens int64           `json:"total_completion_tokens"`
	TotalTokens           int64           `json:"total_tokens"`
	RequestCount          int64           `json:"request_count"`
	ActiveUsers           int64           `json:"active_users"`
	EstimatedCostUSD      decimal.Decimal `json:"estimated_cost_usd"`
}

type LeaderboardEntry struct {
	Rank                  int              `json:"rank"`
	UserID                string           `json:"user_id"`
	Email                 string           `json:"email,omitempty"`
	Username              string           `json:"username,omitempty"`
	TotalPromptTokens     int64            `json:"total_prompt_tokens"`
	TotalCompletionTokens int64            `json:"total_completion_tokens"`
	TotalTokens           int64            `json:"total_tokens"`
	RequestCount          int64            `json:"request_count"`
	DailyAvgTokens        float64          `json:"daily_avg_tokens"`
	AvgTokensPerRequest   float64          `json:"avg_tokens_per_request"`
	Performance           float64          `json:"performance"`
	EstimatedCostUSD      decimal.Decimal  `json:"estimated_cost_usd"`
	DailyUsage            []UserDailyUsage `json:"daily_usage,omitempty"`
}

type UserDailyUsage struct {
	Date        time.Time `json:"date"`
	TotalTokens int64     `json:"total_tokens"`
}

type LeaderboardResponse struct {
	Period  Period             `json:"period"`
	Entries []LeaderboardEntry `json:"entries"`
	Total   int64              `json:"total"`
	Limit   int                `json:"limit"`
	Offset  int                `json:"offset"`
}

type LeaderboardFilter struct {
	StartDate    time.Time
	EndDate      time.Time
	SortBy       string
	Limit        int
	Offset       int
	InternalOnly bool
	Provider     string
}

type PlatformStats struct {
	Period        Period `json:"period"`
	TotalUsers    int64  `json:"total_users"`
	TotalTokens   int64  `json:"total_tokens"`
	TotalRequests int64  `json:"total_requests"`
	TopUserTokens int64  `json:"top_user_tokens"`
	TopUserID     string `json:"top_user_id"`
	TopUserEmail  string `json:"top_user_email,omitempty"`
}

type UserUsageDetailEnhanced struct {
	UserID                string             `json:"user_id"`
	Email                 string             `json:"email,omitempty"`
	Username              string             `json:"username,omitempty"`
	JoinedDate            *time.Time         `json:"joined_date,omitempty"`
	TotalPromptTokens     int64              `json:"total_prompt_tokens"`
	TotalCompletionTokens int64              `json:"total_completion_tokens"`
	TotalTokens           int64              `json:"total_tokens"`
	RequestCount          int64              `json:"request_count"`
	DaysActive            int                `json:"days_active"`
	GlobalRank            int                `json:"global_rank"`
	DailyAvgTokens        float64            `json:"daily_avg_tokens"`
	PeakUsageDay          *DailyUsageDetail  `json:"peak_usage_day,omitempty"`
	MostUsedModel         string             `json:"most_used_model,omitempty"`
	LastUpdated           time.Time          `json:"last_updated"`
	ByModel               []UsageSummary     `json:"by_model,omitempty" gorm:"-"`
	ByProvider            []UsageSummary     `json:"by_provider,omitempty" gorm:"-"`
	DailyUsage            []DailyUsageDetail `json:"daily_usage,omitempty" gorm:"-"`
}

type DailyUsageDetail struct {
	Date         time.Time `json:"date"`
	TotalTokens  int64     `json:"total_tokens"`
	RequestCount int64     `json:"request_count"`
}

type PriceLookup interface {
	Lookup(model string) (ModelPrice, bool)
}

type unpricedLookup struct{}

func (unpricedLookup) Lookup(string) (ModelPrice, bool) { return ModelPrice{}, false }

var defaultLookup PriceLookup = unpricedLookup{}

func SetDefaultPriceLookup(l PriceLookup) {
	if l == nil {
		defaultLookup = unpricedLookup{}
		return
	}
	defaultLookup = l
}

func DefaultPriceLookup() PriceLookup { return defaultLookup }

var FallbackPrice = ModelPrice{
	PromptPrice:        decimal.NewFromFloat(0.000003),
	CompletionPrice:    decimal.NewFromFloat(0.000006),
	CacheCreationPrice: decimal.NewFromFloat(0.000003),
	CacheReadPrice:     decimal.NewFromFloat(0.000003),
}

func PriceOf(p domainmodel.Pricing) (ModelPrice, bool) {
	perToken := func(unit domainmodel.PriceUnit) decimal.Decimal {
		amount, _ := price.Rate(p.Lines, unit)
		return price.PerUnit(unit, amount)
	}
	out := ModelPrice{
		PromptPrice:        perToken(domainmodel.Per1KPromptTokens),
		CompletionPrice:    perToken(domainmodel.Per1KCompletionTokens),
		CacheCreationPrice: perToken(domainmodel.Per1KCacheCreationTokens),
		CacheReadPrice:     perToken(domainmodel.Per1KCacheReadTokens),
	}
	if _, ok := price.Line(p.Lines, domainmodel.Per1KCacheCreation1hTokens); ok {
		oneHour := perToken(domainmodel.Per1KCacheCreation1hTokens)
		out.CacheCreation1hPrice = &oneHour
	}
	_, prompt := price.Line(p.Lines, domainmodel.Per1KPromptTokens)
	_, completion := price.Line(p.Lines, domainmodel.Per1KCompletionTokens)
	return out, prompt || completion
}

type Tokens struct {
	Prompt, Completion, CacheCreation, CacheCreation1h, CacheRead int
}

func (p ModelPrice) Cost(t Tokens) decimal.Decimal {
	fiveMin, oneHour := CacheCreationSplit(t.CacheCreation, t.CacheCreation1h)
	oneHourPrice := p.CacheCreationPrice
	if p.CacheCreation1hPrice != nil {
		oneHourPrice = *p.CacheCreation1hPrice
	}
	total := decimal.Zero
	for _, c := range []struct {
		rate  decimal.Decimal
		count int
	}{
		{p.PromptPrice, t.Prompt}, {p.CompletionPrice, t.Completion},
		{p.CacheCreationPrice, fiveMin}, {oneHourPrice, oneHour}, {p.CacheReadPrice, max(t.CacheRead, 0)},
	} {
		total = total.Add(c.rate.Mul(decimal.NewFromInt(int64(c.count))))
	}
	return total
}

func CacheSavings(lookup PriceLookup, model string, cacheReadTokens int) decimal.Decimal {
	p, ok := lookup.Lookup(model)
	if !ok || cacheReadTokens <= 0 || p.CacheReadPrice.IsZero() || p.PromptPrice.LessThanOrEqual(p.CacheReadPrice) {
		return decimal.Zero
	}
	return p.PromptPrice.Sub(p.CacheReadPrice).Mul(decimal.NewFromInt(int64(cacheReadTokens)))
}

func EstimateCost(lookup PriceLookup, models []string, t Tokens) decimal.Decimal {
	for _, m := range models {
		if m == "" {
			continue
		}
		if p, ok := lookup.Lookup(m); ok {
			return p.Cost(t)
		}
	}
	log.Warn().Strs("models", models).
		Msg("fallback_pricing_used: model not found, using default $3/$6 per 1M tokens")
	return FallbackPrice.Cost(t)
}

func ResolvePriceWithBasis(models []string) (ModelPrice, string) {
	lookup := DefaultPriceLookup()
	for _, m := range models {
		if m == "" {
			continue
		}
		if source, ok := lookup.(interface {
			LookupWithBasis(string) (ModelPrice, bool, string)
		}); ok {
			if rate, found, basis := source.LookupWithBasis(m); found {
				return rate, basis
			}
		} else if rate, found := lookup.Lookup(m); found {
			return rate, "fallback_estimate"
		}
	}
	return FallbackPrice, "fallback_estimate"
}
