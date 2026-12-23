package usagetracking

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"tokevo/core/internal/domain/usage/tokenusage"
)

type UsageEvent struct {
	RunID *string

	CostBasis       string
	PricingVersion  *string
	RoutingDecision *string

	UserID               uint
	ProjectID            *string
	OrganizationID       *uint
	OrganizationResolved bool
	TeamID               *uint
	ResponseID           *uint
	ResponseUUID         *string

	ExecutionID                  *uuid.UUID
	RequestID                    *string
	UsageLimitReservationGroupID *string

	Model    string
	Provider string
	Source   string

	RoutingTarget string

	InputTokens           int
	OutputTokens          int
	CacheReadTokens       int
	CacheCreationTokens   int
	CacheCreation1hTokens int
	TotalTokens           int
	Tags                  []string

	CostUSD         decimal.Decimal
	HasExplicitCost bool
	ProviderCostUSD *decimal.Decimal

	Stream            bool
	UserAgent         *string
	ClientName        *string
	WorkloadClass     *string
	LaunchID          *string
	ClientSessionID   *string
	UpstreamRequestID *string
	CreatedAt         time.Time

	APIKeyID           *string
	AgentType          *string
	AgentID            *string
	AgentRevision      *int
	DurationMS         *int
	TimeToFirstTokenMS *int
	Status             *int
	UpstreamStatus     *int
	ErrorClass         string
	UsageReported      *bool
	FinishReason       string

	CredentialSource string
	PoolCredentialID *int64
	OrgCredentialID  *int64
	ListCostUSD      *decimal.Decimal

	RecordTokenUsage bool
}

const (
	ErrorClassUpstreamError       = "upstream_error"
	ErrorClassUpstreamRateLimited = "upstream_rate_limited"
	ErrorClassTimeout             = "timeout"
	ErrorClassClientCancelled     = "client_cancelled"
	ErrorClassRequestRejected     = "request_rejected"
)

func (e UsageEvent) normalize() UsageEvent {
	e.Model = strings.ToLower(strings.TrimSpace(e.Model))
	e.Provider = strings.TrimSpace(e.Provider)
	e.RoutingTarget = strings.ToLower(strings.TrimSpace(e.RoutingTarget))
	e.ErrorClass = truncate(strings.TrimSpace(e.ErrorClass), 64)
	e.FinishReason = truncate(strings.TrimSpace(e.FinishReason), 32)
	if e.Source == "" {
		e.Source = "proxy"
	}
	if e.TotalTokens == 0 {
		e.TotalTokens = e.InputTokens + e.OutputTokens + e.CacheReadTokens + e.CacheCreationTokens
	}
	if e.CreatedAt.IsZero() {
		e.CreatedAt = time.Now()
	}
	if e.HasExplicitCost {
		if e.CostBasis == "" {
			e.CostBasis = "unknown"
		}
	} else {
		rate, basis := tokenusage.ResolvePriceWithBasis([]string{e.Model, e.RoutingTarget})
		if e.TotalTokens > 0 {
			e.CostUSD = rate.Cost(tokensOf(e))
		}
		if e.CostBasis == "" {
			e.CostBasis = basis
		}
		if e.PricingVersion == nil {
			if raw, err := json.Marshal(rate); err == nil {
				v := fmt.Sprintf("estimate-v1:%x", sha256.Sum256(raw))
				e.PricingVersion = &v
			}
		}
	}
	return withRouteBaseline(e)
}

func truncate(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max]
}

func ClassifyStatus(status int) string {
	switch {
	case status < 400:
		return ""
	case status == 429:
		return ErrorClassUpstreamRateLimited
	case status == 408 || status == 504:
		return ErrorClassTimeout
	case status == 499:
		return ErrorClassClientCancelled
	case status >= 500:
		return ErrorClassUpstreamError
	default:
		return ErrorClassRequestRejected
	}
}

func EstimateCost(event UsageEvent) decimal.Decimal {
	return tokenusage.EstimateCost(tokenusage.DefaultPriceLookup(), []string{event.Model, event.RoutingTarget}, tokensOf(event))
}

func tokensOf(e UsageEvent) tokenusage.Tokens {
	return tokenusage.Tokens{
		Prompt: e.InputTokens, Completion: e.OutputTokens, CacheRead: e.CacheReadTokens,
		CacheCreation: e.CacheCreationTokens, CacheCreation1h: e.CacheCreation1hTokens,
	}
}
