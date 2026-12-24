package billing

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/lib/pq"
	"github.com/shopspring/decimal"

	"tokevo/core/internal/domain/billing/billingbreaker"
	"tokevo/core/internal/domain/billing/billingroute"
	"tokevo/core/internal/domain/billing/billingsettle"
	"tokevo/core/internal/domain/limits/usagelimits"
	"tokevo/core/internal/domain/usage/tokenusage"
)

type SettlementUsageWriter struct {
	svc *tokenusage.Service
}

var _ billingsettle.UsageWriter = (*SettlementUsageWriter)(nil)

func NewSettlementUsageWriter(svc *tokenusage.Service) *SettlementUsageWriter {
	return &SettlementUsageWriter{svc: svc}
}

func (w *SettlementUsageWriter) Record(ctx context.Context, u billingsettle.UsageRow) error {
	if w == nil || w.svc == nil {
		return fmt.Errorf(
			"billing: no token-usage service is configured, so the settlement cannot write the " +
				"usage row AT-17 requires it to commit atomically with the resolution")
	}
	execID := u.ExecutionID.String()
	usage := &tokenusage.TokenUsage{
		UserID:             strconv.FormatUint(uint64(u.UserID), 10),
		OrganizationID:     orgIDOf(u.OrganizationID),
		ExecutionID:        &execID,
		Model:              u.Model,
		Provider:           u.Provider,
		RoutingTarget:      u.RoutingTarget,
		Source:             u.Source,
		Stream:             u.Stream,
		UserAgent:          u.UserAgent,
		ClientName:         u.ClientName,
		TeamID:             orgIDOf(u.TeamID),
		APIKeyID:           u.APIKeyID,
		AgentType:          u.AgentType,
		AgentID:            u.AgentID,
		AgentRevision:      u.AgentRevision,
		DurationMS:         u.DurationMS,
		TimeToFirstTokenMS: u.TimeToFirstTokenMS,
		Status:             usageStatus(u.Status),
		UpstreamStatus:     usageStatus(u.UpstreamStatus),
		ErrorClass:         usageLabel(u.ErrorClass, 64),
		FinishReason:       usageLabel(u.FinishReason, 32),
		UsageReported:      u.UsageReported,
		ProjectID:          u.ProjectID,
		RequestID:          u.RequestID,
		WorkloadClass:      u.WorkloadClass,
		LaunchID:           u.LaunchID,
		Tags:               tagsColumn(u.Tags),
		ClientSessionID:    u.ClientSessionID,
		UpstreamRequestID:  u.UpstreamRequestID,
		CredentialSource:   u.CredentialSource,
		PoolCredentialID:   u.PoolCredentialID,
		ProviderCostUSD:    u.ProviderCostUSD,
		RunID:              u.RunID,
		CostBasis:          u.CostBasis, PricingVersion: u.PricingVersion, RoutingDecision: u.RoutingDecision,

		PromptTokens:          u.PromptTokens,
		CompletionTokens:      u.CompletionTokens,
		CacheReadTokens:       u.CacheReadTokens,
		CacheCreationTokens:   u.CacheWriteTokens,
		CacheCreation1hTokens: u.CacheWrite1hTokens,
		TotalTokens: u.PromptTokens + u.CompletionTokens +
			u.CacheReadTokens + u.CacheWriteTokens,

		EstimatedCostUSD: u.Cost,

		UsageLimitReservationGroupID: u.LimitGroupID,
	}
	if err := w.svc.RecordSettled(ctx, usage); err != nil {
		return fmt.Errorf("billing: write the settlement's usage row: %w", err)
	}
	return nil
}

func usageStatus(v *int) *int16 {
	if v == nil {
		return nil
	}
	n := int16(*v) //nolint:gosec // G115: HTTP status codes fit int16
	return &n
}

func usageLabel(v string, limit int) *string {
	v = strings.TrimSpace(v)
	if v == "" {
		return nil
	}
	if len(v) > limit {
		v = v[:limit]
	}
	return &v
}

func orgIDOf(v *uint) *int64 {
	if v == nil {
		return nil
	}
	out := int64(*v) //nolint:gosec // G115: database IDs are positive identity values far below 2^63
	return &out
}

func (r *LimitReserver) Finalize(ctx context.Context, groupID string, tokens int, cost decimal.Decimal) error {
	if r == nil || r.svc == nil || groupID == "" {
		return nil
	}
	return r.svc.FinalizeReservationGroup(ctx, groupID, usagelimits.Amount{
		Requests:    1,
		TotalTokens: int64(tokens),
		CostUSD:     cost,
	})
}

var _ billingsettle.LimitFinalizer = (*LimitReserver)(nil)

type SettlementBreakerTripper struct {
	breaker *billingbreaker.Breaker
}

var _ billingsettle.BreakerTripper = (*SettlementBreakerTripper)(nil)

func NewSettlementBreakerTripper(b *billingbreaker.Breaker) *SettlementBreakerTripper {
	return &SettlementBreakerTripper{breaker: b}
}

func (t *SettlementBreakerTripper) Trip(ctx context.Context, producer billingroute.Producer,
	provider, pricingVersion string, excess decimal.Decimal, reason string) error {
	if t == nil || t.breaker == nil {
		return fmt.Errorf(
			"billing: no overage breaker is configured, so the AZ-29 trip this settlement owes " +
				"cannot be recorded; a mispriced route would keep serving")
	}
	_, err := t.breaker.Trip(ctx, billingbreaker.Key{
		Producer:       producer,
		Provider:       provider,
		PricingVersion: pricingVersion,
	}, excess, reason)
	return err
}

type NoProviderEvidence struct{}

var _ billingsettle.ProviderEvidence = NoProviderEvidence{}

func (NoProviderEvidence) Lookup(context.Context, string, string) (
	billingsettle.Observed, bool, bool, error) {
	return billingsettle.Observed{}, false, false, nil
}

func tagsColumn(tags []string) pq.StringArray {
	if len(tags) == 0 {
		return nil
	}
	return pq.StringArray(tags)
}
