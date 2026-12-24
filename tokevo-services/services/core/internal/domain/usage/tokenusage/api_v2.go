package tokenusage

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/rs/zerolog/log"
	"github.com/shopspring/decimal"
)

// Generation is the single-request detail, the OpenRouter /api/v1/generation
// shape adapted to Tokevo's ontology. It is a projection of one token_usage
// row minus internal bookkeeping (reservation group, raw user id).
type Generation struct {
	ID        int64   `json:"id"`
	RequestID *string `json:"request_id"`
	// ExecutionID is the A0 EX-1 canonical generation id — the same value the
	// inference response returned as `execution_id` — and the key that joins
	// this row to its settlement. Absent on rows recorded before that schema change.
	ExecutionID *string `json:"execution_id,omitempty"`
	// BillingStatus is the closed vocabulary GET /v1/generation and the
	// inference response's `usage.cost_details.billing_status` already use:
	// final · pending · not_billed · cancelled. Derived from the billing
	// attempt and settlement rows by the same rule (billinggeneration.DeriveStatus);
	// `not_billed` when there is no attempt at all, which is every row on a
	// DISABLED deployment and every pre-billing row.
	BillingStatus       string          `json:"billing_status"`
	Model               string          `json:"model"`
	Provider            string          `json:"provider"`
	RoutingTarget       string          `json:"routing_target,omitempty"`
	PromptTokens        int             `json:"prompt_tokens"`
	CompletionTokens    int             `json:"completion_tokens"`
	CacheReadTokens     int             `json:"cache_read_tokens"`
	CacheCreationTokens int             `json:"cache_creation_tokens"`
	TotalTokens         int             `json:"total_tokens"`
	EstimatedCostUSD    decimal.Decimal `json:"estimated_cost_usd"`
	Stream              bool            `json:"stream"`
	Source              string          `json:"source"`
	Status              *int16          `json:"status,omitempty"`
	UpstreamStatus      *int16          `json:"upstream_status,omitempty"`
	ErrorClass          *string         `json:"error_class,omitempty"`
	UsageReported       *bool           `json:"usage_reported,omitempty"`
	FinishReason        *string         `json:"finish_reason,omitempty"`
	DurationMS          *int            `json:"duration_ms,omitempty"`
	TimeToFirstTokenMS  *int            `json:"time_to_first_token_ms,omitempty"`
	APIKeyID            *string         `json:"api_key_id,omitempty"`
	OrganizationID      *int64          `json:"organization_id,omitempty"`
	// The key's agent classification as admitted for THIS request:
	// request investigation shows the assignment the row observed, which can
	// differ from the key's current one after a reassignment.
	AgentType     *string `json:"agent_type,omitempty"`
	AgentID       *string `json:"agent_id,omitempty"`
	AgentRevision *int    `json:"agent_revision,omitempty"`
	// Tags are the request's own X-Tokevo-Tag labels, never the
	// organization's data capture default tags. Labels only.
	Tags []string `json:"tags,omitempty"`
	// ModelRoute is present when the request named the `tokevo/auto` virtual
	// model: Model is then the catalog model the router chose, and this says
	// what was asked for and why that model served it.
	ModelRoute *ModelRouteSummary `json:"model_route,omitempty"`
	// Fusion is present when the request is one part of an answer that a fusion
	// model gave: a panel model's answer, or the judge's reply.
	Fusion    *FusionSummary `json:"fusion,omitempty"`
	CreatedAt time.Time      `json:"created_at"`
}

// ModelRouteSummary is the part of an auto-routing decision
// (routing_decision.model_route, written by domain/routing/modelrouter) a request
// view shows. The full decision — probabilities, rejected candidates,
// classifier latency — stays on the row.
type ModelRouteSummary struct {
	Requested      string   `json:"requested"`
	Tier           string   `json:"tier"`
	ClassifiedTier string   `json:"classified_tier,omitempty"`
	Reason         string   `json:"reason"`
	Confidence     *float64 `json:"confidence,omitempty"`
	Cached         bool     `json:"cached,omitempty"`
	// BaselineModel and BaselineCostUSD are the always-strongest-tier
	// alternative and the same tokens priced at it (see WithRouteBaseline);
	// absent when either price is unknown.
	BaselineModel   string           `json:"baseline_model,omitempty"`
	BaselineCostUSD *decimal.Decimal `json:"baseline_cost_usd,omitempty"`
	// Task is the kind of work the classifier named, and PickedBy why a model
	// other than the tier's first served (strength, native_api).
	Task     string `json:"task,omitempty"`
	PickedBy string `json:"picked_by,omitempty"`
	// Correction: the request corrected the previous turn's answer, which
	// PreviousModel / PreviousTier gave. Sticky: it stayed on the previous
	// turn's model for its prompt cache.
	Correction    bool   `json:"correction,omitempty"`
	PreviousModel string `json:"previous_model,omitempty"`
	PreviousTier  string `json:"previous_tier,omitempty"`
	Sticky        bool   `json:"sticky,omitempty"`
	// ToolFailures: the failed tool steps that moved the turn up, or would have
	// without the cap EscalationHeld names.
	ToolFailures   int    `json:"tool_failures,omitempty"`
	EscalationHeld string `json:"escalation_held,omitempty"`
	// FallbackFrom: the models tried before this one in the same request,
	// which could not answer.
	FallbackFrom []string `json:"fallback_from,omitempty"`
	// Rule is the policy rule that decided, RuleMode whether it is on or a
	// canary, and RuleTrials the rules that matched without deciding.
	Rule       string             `json:"rule,omitempty"`
	RuleMode   string             `json:"rule_mode,omitempty"`
	RuleTrials []RuleTrialSummary `json:"rule_trials,omitempty"`
}

// RuleTrialSummary is a routing rule tried on a request without deciding it: a
// shadow, or a canary for a conversation outside its share (control). CostUSD
// is the request's tokens at Model's price, absent when that is unknown.
type RuleTrialSummary struct {
	Rule    string           `json:"rule"`
	Outcome string           `json:"outcome"`
	Model   string           `json:"model,omitempty"`
	CostUSD *decimal.Decimal `json:"cost_usd,omitempty"`
}

// FusionSummary says which fusion answer a request belongs to. The requests
// with one ID add up to what that answer cost; Of is how many there are.
type FusionSummary struct {
	ID    string `json:"id"`
	Model string `json:"model"`
	Part  string `json:"part"`
	Of    int    `json:"of"`
}

func fusionOf(routingDecision *string) *FusionSummary {
	var doc struct {
		Fusion *FusionSummary `json:"fusion"`
	}
	if routingDecision == nil || !strings.Contains(*routingDecision, `fusion`) || !readDecision(*routingDecision, &doc) ||
		doc.Fusion == nil || doc.Fusion.ID == "" {
		return nil
	}
	return doc.Fusion
}

func readDecision(decision string, into any) bool {
	raw := []byte(decision)
	var wrapped string
	if err := json.Unmarshal(raw, &wrapped); err == nil {
		raw = []byte(wrapped)
	}
	return json.Unmarshal(raw, into) == nil
}

func modelRouteOf(routingDecision *string) *ModelRouteSummary {
	if routingDecision == nil || !strings.Contains(*routingDecision, "model_route") {
		return nil
	}
	var doc struct {
		ModelRoute *ModelRouteSummary `json:"model_route"`
	}
	if !readDecision(*routingDecision, &doc) || doc.ModelRoute == nil || doc.ModelRoute.Requested == "" {
		return nil
	}
	return doc.ModelRoute
}

func GenerationFromRow(row *TokenUsage) *Generation {
	if row == nil {
		return nil
	}
	return &Generation{
		ID:                  row.ID,
		RequestID:           row.RequestID,
		ExecutionID:         row.ExecutionID,
		BillingStatus:       BillingStatusNotBilled,
		Model:               row.Model,
		Provider:            row.Provider,
		RoutingTarget:       row.RoutingTarget,
		PromptTokens:        row.PromptTokens,
		CompletionTokens:    row.CompletionTokens,
		CacheReadTokens:     row.CacheReadTokens,
		CacheCreationTokens: row.CacheCreationTokens,
		TotalTokens:         row.TotalTokens,
		EstimatedCostUSD:    row.EstimatedCostUSD,
		Stream:              row.Stream,
		Source:              row.Source,
		Status:              row.Status,
		UpstreamStatus:      row.UpstreamStatus,
		ErrorClass:          row.ErrorClass,
		FinishReason:        row.FinishReason,
		UsageReported:       row.UsageReported,
		DurationMS:          row.DurationMS,
		TimeToFirstTokenMS:  row.TimeToFirstTokenMS,
		APIKeyID:            row.APIKeyID,
		OrganizationID:      row.OrganizationID,
		AgentType:           row.AgentType,
		AgentID:             row.AgentID,
		AgentRevision:       row.AgentRevision,
		Tags:                []string(row.Tags),
		ModelRoute:          modelRouteOf(row.RoutingDecision),
		Fusion:              fusionOf(row.RoutingDecision),
		CreatedAt:           row.CreatedAt,
	}
}

type ActivityGranularity string

const (
	Activity5Min ActivityGranularity = "5min"
	ActivityHour ActivityGranularity = "hour"
	ActivityDay  ActivityGranularity = "day"
)

const UnattributedKeySentinel = "00000000-0000-0000-0000-000000000000"

const KeyFilterUnattributed = "none"

type ActivityFilter struct {
	UserID         string
	OrganizationID *uint
	TeamID         *uint
	TeamIDs        []uint
	StartDate      time.Time
	EndDate        time.Time
	Granularity    ActivityGranularity
	Model          string
	Provider       string
	APIKeyID       string
	AgentID        string
	Tag            string
}

// ActivityPoint is one bucket of the activity time-series. Superset of the
// legacy ActivityBucket: it carries cost, which the rollups always had and
// the old shape dropped.
type ActivityPoint struct {
	BucketTime            time.Time       `json:"bucket_time"`
	TotalPromptTokens     int64           `json:"total_prompt_tokens"`
	TotalCompletionTokens int64           `json:"total_completion_tokens"`
	TotalTokens           int64           `json:"total_tokens"`
	RequestCount          int64           `json:"request_count"`
	EstimatedCostUSD      decimal.Decimal `json:"estimated_cost_usd"`
}

type RequestStatusFilter string

const (
	RequestsAll     RequestStatusFilter = ""
	RequestsSuccess RequestStatusFilter = "success"
	RequestsError   RequestStatusFilter = "error"
)

type RequestFilter struct {
	UserID          string
	OrganizationID  *uint
	TeamID          *uint
	TeamIDs         []uint
	Model           string
	Provider        string
	Status          RequestStatusFilter
	APIKeyID        string
	AgentID         string
	Tag             string
	Route           RouteFilter
	StartDate       time.Time
	EndDate         time.Time
	Limit           int
	BeforeCreatedAt time.Time
	BeforeID        int64
}

type RouteFilter struct {
	Routed bool
	Tier   string
	Reason string
}

func (f RouteFilter) Narrows() bool { return f.Routed || f.Tier != "" || f.Reason != "" }

// GenerationPage is one page of the recent-generations listing. NextCursor
// is opaque to callers and empty on the last page.
type GenerationPage struct {
	Data       []Generation `json:"data"`
	NextCursor string       `json:"next_cursor,omitempty"`
}

// KeyUsageSummary aggregates one API key's traffic for the caller. A nil
// APIKeyID groups rows recorded without key attribution (session traffic).
type KeyUsageSummary struct {
	APIKeyID              *string         `json:"api_key_id"`
	TotalPromptTokens     int64           `json:"total_prompt_tokens"`
	TotalCompletionTokens int64           `json:"total_completion_tokens"`
	TotalTokens           int64           `json:"total_tokens"`
	RequestCount          int64           `json:"request_count"`
	ErrorCount            int64           `json:"error_count"`
	EstimatedCostUSD      decimal.Decimal `json:"estimated_cost_usd"`
	LastUsedAt            time.Time       `json:"last_used_at"`
}

func (s *Service) GetMyGeneration(ctx context.Context, userID, requestID string) (*Generation, error) {
	row, err := s.repo.GetGenerationByRequestID(ctx, userID, requestID)
	if err != nil || row == nil {
		return nil, err
	}
	out := []Generation{*GenerationFromRow(row)}
	s.annotateBillingStatus(ctx, out)
	return &out[0], nil
}

const BillingStatusNotBilled = "not_billed"

const BillingStatusUnknown = "unknown"

type BillingStatusResolver interface {
	BillingStatuses(ctx context.Context, executionIDs []string) (map[string]string, error)
}

type BillingStatusWired struct{}

func (s *Service) SetBillingStatusResolver(r BillingStatusResolver) {
	if s != nil {
		s.billingStatus = r
	}
}

func (s *Service) annotateBillingStatus(ctx context.Context, generations []Generation) {
	if s == nil || s.billingStatus == nil || len(generations) == 0 {
		return
	}
	ids := make([]string, 0, len(generations))
	for i := range generations {
		if generations[i].ExecutionID != nil && *generations[i].ExecutionID != "" {
			ids = append(ids, *generations[i].ExecutionID)
		}
	}
	if len(ids) == 0 {
		return
	}
	statuses, err := s.billingStatus.BillingStatuses(ctx, ids)
	if err != nil {
		log.Warn().Err(err).Int("generations", len(ids)).
			Msg("[tokenusage] billing status lookup failed; the listing is served with billing_status=unknown")
		for i := range generations {
			if generations[i].ExecutionID != nil && *generations[i].ExecutionID != "" {
				generations[i].BillingStatus = BillingStatusUnknown
			}
		}
		return
	}
	for i := range generations {
		if generations[i].ExecutionID == nil {
			continue
		}
		if status, ok := statuses[*generations[i].ExecutionID]; ok && status != "" {
			generations[i].BillingStatus = status
		}
	}
}

func (s *Service) GetMyActivity(ctx context.Context, filter ActivityFilter) ([]ActivityPoint, error) {
	return s.repo.GetActivityPoints(ctx, filter)
}

func (s *Service) ListMyRequests(ctx context.Context, filter RequestFilter) ([]Generation, bool, error) {
	rows, err := s.repo.ListUserRequests(ctx, filter)
	if err != nil {
		return nil, false, err
	}
	hasMore := false
	if filter.Limit > 0 && len(rows) > filter.Limit {
		hasMore = true
		rows = rows[:filter.Limit]
	}
	out := make([]Generation, len(rows))
	for i := range rows {
		out[i] = *GenerationFromRow(rows[i])
	}
	s.annotateBillingStatus(ctx, out)
	return out, hasMore, nil
}

func (s *Service) GetMyKeyUsage(ctx context.Context, userID string, startDate, endDate time.Time) ([]KeyUsageSummary, error) {
	return s.repo.GetUserKeyUsage(ctx, userID, startDate, endDate)
}

// KeyUsageDetail is the single-key drilldown: totals, a daily series, and
// the key's most recent generations, all owner-scoped.
type KeyUsageDetail struct {
	APIKeyID       string          `json:"api_key_id"`
	Totals         KeyUsageSummary `json:"totals"`
	Daily          []ActivityPoint `json:"daily"`
	RecentRequests []Generation    `json:"recent_requests"`
}

const keyDetailRecentLimit = 20

func (s *Service) GetMyKeyDetail(ctx context.Context, userID, apiKeyID string, startDate, endDate time.Time) (*KeyUsageDetail, error) {
	totals, err := s.repo.GetUserKeyTotals(ctx, userID, apiKeyID, startDate, endDate)
	if err != nil {
		return nil, err
	}
	daily, err := s.repo.GetActivityPoints(ctx, ActivityFilter{
		UserID:      userID,
		StartDate:   startDate,
		EndDate:     endDate,
		Granularity: ActivityDay,
		APIKeyID:    apiKeyID,
	})
	if err != nil {
		return nil, err
	}
	rows, err := s.repo.ListUserRequests(ctx, RequestFilter{
		UserID:    userID,
		APIKeyID:  apiKeyID,
		StartDate: startDate,
		EndDate:   endDate,
		Limit:     keyDetailRecentLimit,
	})
	if err != nil {
		return nil, err
	}
	if len(rows) > keyDetailRecentLimit {
		rows = rows[:keyDetailRecentLimit]
	}
	recent := make([]Generation, len(rows))
	for i := range rows {
		recent[i] = *GenerationFromRow(rows[i])
	}
	s.annotateBillingStatus(ctx, recent)
	return &KeyUsageDetail{
		APIKeyID:       apiKeyID,
		Totals:         totals,
		Daily:          daily,
		RecentRequests: recent,
	}, nil
}
