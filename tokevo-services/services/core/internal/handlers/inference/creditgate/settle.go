package creditgate

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/shopspring/decimal"

	"tokevo/contract/billingcontract"
	"tokevo/core/internal/domain/billing/billingadmission"
	"tokevo/core/internal/domain/billing/billingattempt"
	"tokevo/core/internal/domain/billing/billingceiling"
	"tokevo/core/internal/domain/billing/billingsettle"
	"tokevo/core/internal/domain/usage/usagetracking"
	"tokevo/core/internal/responses/usagecost"
)

type SettleOutcome struct {
	Outcome billingsettle.Outcome

	ServingProvider string

	UsageKnown bool

	PromptTokens       int
	CompletionTokens   int
	CacheReadTokens    int
	CacheWriteTokens   int
	CacheWrite1hTokens int

	Images      int64
	WebSearches int64

	AudioInputTokens     int64
	AudioCacheReadTokens int64
	AudioOutputTokens    int64
	ImageInputTokens     int64
	ImageCacheReadTokens int64
	AudioInputSeconds    int64

	Usage usagetracking.UsageEvent

	ReleaseReasonHint string
}

type SettleReport struct {
	Settled bool

	Resolution billingcontract.SettlementResolution

	LimitSettled bool

	Cost usagecost.Cost
}

func (g *Gate) Settle(ctx context.Context, t Ticket, obs SettleOutcome) (SettleReport, error) {
	if g == nil {
		return SettleReport{}, nil
	}
	sctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), g.persistTimeout())
	defer cancel()

	if t.Bypassed() {
		observeShadowBypass(t, obs)
		return g.recordBypassed(sctx, t, obs)
	}

	a := billingadmission.AttemptOf(t.Decision)
	if a == nil {
		return SettleReport{}, fmt.Errorf(
			"creditgate: Settle was given an admitted ticket with no attempt row")
	}
	observed := g.rate(t, obs)

	if g.deps.Settler == nil {
		return SettleReport{LimitSettled: true, Cost: unresolvedCost(a, observed)}, fmt.Errorf(
			"creditgate: attempt %s was admitted and no settler is configured, so its hold "+
				"stays until the finalizer resolves it", a.ExecutionID)
	}

	serving := obs.ServingProvider
	if serving == "" {
		serving = t.providerKey
	}
	_, pricingVersion := t.RatingSnapshot()

	deadline, _ := sctx.Deadline()
	evidenceCtx, evidenceCancel := context.WithTimeout(sctx, time.Until(deadline)/2)
	req, err := g.deps.Settler.Remember(evidenceCtx, billingsettle.SettleRequest{
		Attempt:               a,
		Outcome:               obs.Outcome,
		Observed:              observed,
		ServingProvider:       serving,
		ServingPricingVersion: pricingVersion,
		Usage:                 g.usageRowFrom(sctx, obs),
		ReleaseReasonHint:     obs.ReleaseReasonHint,
		Now:                   g.now(),
	})
	evidenceCancel()
	var res billingsettle.SettleResult
	if errors.Is(err, billingsettle.ErrEvidenceUnavailable) {
		g.log.Error().Err(err).Str("execution_id", a.ExecutionID.String()).
			Msg("recovery evidence unavailable; attempting the atomic settlement directly")
		res, err = g.deps.Settler.Settle(sctx, req)
	} else if err == nil {
		res, err = g.deps.Settler.Settle(sctx, req)
	}
	if err != nil {
		if errors.Is(err, billingsettle.ErrFencedOut) {
			return g.fencedOut(sctx, t, a, observed)
		}
		return SettleReport{LimitSettled: true, Cost: unresolvedCost(a, observed)}, err
	}
	if res.Stored {
		g.log.Info().
			Str("execution_id", t.ExecutionID.String()).
			Str("resolution", string(res.Resolution.Kind)).
			Msg("the attempt was already settled; the stored resolution stands (AT-38)")
	}
	return SettleReport{
		Settled:      true,
		Resolution:   res.Resolution.Kind,
		LimitSettled: true,
		Cost:         resolvedCost(res.Resolution),
	}, nil
}

func resolvedCost(res billingsettle.Resolution) usagecost.Cost {
	if res.Kind == billingcontract.ResolutionShadowObservation {
		return usagecost.NotBilled(res.Money.RatedActual, res.Money.RatedActualKnown, res.Currency)
	}
	return usagecost.Final(res.Money.CustomerCharge, res.Currency)
}

func unresolvedCost(a *billingattempt.Attempt, observed billingsettle.Observed) usagecost.Cost {
	if a != nil && a.AdmissionKind != billingcontract.AdmissionCreditAuthorized {
		return usagecost.NotBilled(observed.RatedActual, observed.RatedActualKnown, a.Currency)
	}
	return usagecost.Pending()
}

func (g *Gate) fencedOut(ctx context.Context, t Ticket, a *billingattempt.Attempt,
	observed billingsettle.Observed) (SettleReport, error) {
	stored, err := g.deps.Settler.Resolution(ctx, a.ExecutionID)
	if err == nil && stored != nil {
		g.log.Info().
			Str("execution_id", t.ExecutionID.String()).
			Str("resolution", string(stored.Kind)).
			Msg("the settlement fence was taken while this request was in flight and the winner " +
				"has recorded its resolution; it owns the settlement (AT-24, AT-38)")
		return SettleReport{
			Settled:      true,
			Resolution:   stored.Kind,
			LimitSettled: true,
			Cost:         resolvedCost(*stored),
		}, nil
	}
	g.log.Error().Err(err).
		Str("execution_id", t.ExecutionID.String()).
		Msg("the settlement fence was taken while this request was in flight and the winner " +
			"has recorded no resolution; this generation is unsettled and the evidence this " +
			"handler observed is lost to the finalizer, which will settle it from the child " +
			"record or absorb the ceiling (AT-36)")
	return SettleReport{
		LimitSettled: true,
		Cost:         unresolvedCost(a, observed),
	}, fmt.Errorf(
		"creditgate: the settlement fence for attempt %s was taken by another worker and no "+
			"resolution exists yet; this handler's evidence could not be recorded", a.ExecutionID)
}

func (g *Gate) rate(t Ticket, obs SettleOutcome) billingsettle.Observed {
	out := billingsettle.Observed{
		RatedActualKnown:   obs.UsageKnown,
		PromptTokens:       obs.PromptTokens,
		CompletionTokens:   obs.CompletionTokens,
		CacheReadTokens:    obs.CacheReadTokens,
		CacheWriteTokens:   obs.CacheWriteTokens,
		CacheWrite1hTokens: obs.CacheWrite1hTokens,
		Images:             obs.Images,
		WebSearches:        obs.WebSearches,
		EvidenceKind:       billingcontract.EvidenceAbsent,

		VoiceInputTokens:     int(obs.AudioInputTokens + obs.ImageInputTokens),
		VoiceCacheReadTokens: int(obs.AudioCacheReadTokens + obs.ImageCacheReadTokens),
		VoiceOutputTokens:    int(obs.AudioOutputTokens),
		AudioInputSeconds:    obs.AudioInputSeconds,
	}
	if !obs.UsageKnown {
		observeShadowSettleUnavailable(t)
		return out
	}
	snapshot, _ := t.RatingSnapshot()
	observed := observedOf(obs)
	rated, err := billingceiling.RateFromSnapshot(snapshot, t.dialect.RatedUsage(observed))
	if err != nil {
		observeShadowSettleUnavailable(t)
		g.log.Error().Err(err).
			Str("execution_id", t.ExecutionID.String()).
			Msg("could not re-rate the settlement from the pricing snapshot the request was " +
				"dispatched on; settling with NO rated figure rather than against a catalog that " +
				"may have moved (AT-40)")
		out.RatedActualKnown = false
		return out
	}
	out.RatedActual = rated
	observeShadowSettle(t, t.dialect.RatedUsage(observed), rated)
	out.EvidenceKind = billingcontract.EvidenceAuthoritative
	return out
}

func (g *Gate) RecordProgress(ctx context.Context, t Ticket, obs SettleOutcome) {
	if g == nil || g.deps.Settler == nil || t.Bypassed() || !obs.UsageKnown {
		return
	}
	a := billingadmission.AttemptOf(t.Decision)
	if a == nil || a.AdmissionKind != billingcontract.AdmissionCreditAuthorized {
		return
	}
	snapshot, pricingVersion := t.RatingSnapshot()
	rated, err := billingceiling.RateFromSnapshot(snapshot, t.dialect.RatedUsage(observedOf(obs)))
	if err != nil {
		return
	}
	serving := obs.ServingProvider
	if serving == "" {
		serving = t.providerKey
	}
	observed := billingsettle.Observed{
		RatedActualKnown:   true,
		RatedActual:        rated,
		PromptTokens:       obs.PromptTokens,
		CompletionTokens:   obs.CompletionTokens,
		CacheReadTokens:    obs.CacheReadTokens,
		CacheWriteTokens:   obs.CacheWriteTokens,
		CacheWrite1hTokens: obs.CacheWrite1hTokens,
	}
	attempt := *a
	go func() {
		pctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), progressTimeout)
		defer cancel()
		if err := g.deps.Settler.RememberProgress(pctx, &attempt, observed, serving, pricingVersion); err != nil {
			g.log.Warn().Err(err).Str("execution_id", attempt.ExecutionID.String()).
				Msg("could not keep the usage reported so far; if core stops before this answer ends, the platform absorbs its cost")
		}
	}()
}

const progressTimeout = 5 * time.Second

func observedOf(obs SettleOutcome) billingceiling.Observed {
	return billingceiling.Observed{
		PromptTokens:       int64(obs.PromptTokens),
		CompletionTokens:   int64(obs.CompletionTokens),
		CacheReadTokens:    int64(obs.CacheReadTokens),
		CacheWriteTokens:   int64(obs.CacheWriteTokens),
		CacheWrite1hTokens: int64(obs.CacheWrite1hTokens),
		Requests:           1,
		Images:             obs.Images,
		WebSearches:        obs.WebSearches,

		AudioInputTokens:     obs.AudioInputTokens,
		AudioCacheReadTokens: obs.AudioCacheReadTokens,
		AudioOutputTokens:    obs.AudioOutputTokens,
		ImageInputTokens:     obs.ImageInputTokens,
		ImageCacheReadTokens: obs.ImageCacheReadTokens,
		AudioInputSeconds:    obs.AudioInputSeconds,
	}
}

const CostBasisBYOKInternal = "byok_internal"

func (g *Gate) recordBypassed(ctx context.Context, t Ticket, obs SettleOutcome) (SettleReport, error) {
	if g.deps.Usage == nil || (!obs.UsageKnown && !obs.Usage.RecordTokenUsage) {
		return SettleReport{Cost: usagecost.NotBilled(decimal.Zero, false, "")}, nil
	}
	event := obs.Usage
	if event.CostBasis != CostBasisBYOKInternal {
		event.CostBasis = "not_billed_bypass"
	}
	event.ExecutionID = t.UsageExecutionID()
	event.UsageLimitReservationGroupID = t.ReservationGroupID()
	if !obs.UsageKnown {
		event.UsageLimitReservationGroupID = nil
	}

	estimate := usagetracking.EstimateCost(event)
	if event.HasExplicitCost {
		estimate = event.CostUSD
	}
	cost := usagecost.NotBilled(estimate, obs.UsageKnown, "")

	if err := g.deps.Usage.Record(ctx, event); err != nil {
		return SettleReport{Cost: cost}, err
	}
	return SettleReport{
		LimitSettled: event.UsageLimitReservationGroupID != nil,
		Cost:         cost,
	}, nil
}

func (g *Gate) usageRowFrom(ctx context.Context, obs SettleOutcome) billingsettle.UsageRow {
	e := obs.Usage
	return billingsettle.UsageRow{
		RunID:              e.RunID,
		RoutingDecision:    e.RoutingDecision,
		UserID:             e.UserID,
		PromptTokens:       e.InputTokens,
		CompletionTokens:   e.OutputTokens,
		CacheReadTokens:    e.CacheReadTokens,
		CacheWriteTokens:   e.CacheCreationTokens,
		CacheWrite1hTokens: e.CacheCreation1hTokens,
		OrganizationID:     g.organizationFor(ctx, e),
		ProjectID:          e.ProjectID,
		RequestID:          e.RequestID,
		WorkloadClass:      e.WorkloadClass,
		LaunchID:           e.LaunchID,
		Tags:               e.Tags,
		ClientSessionID:    e.ClientSessionID,
		UpstreamRequestID:  e.UpstreamRequestID,
		Model:              e.Model,
		Provider:           e.Provider,
		RoutingTarget:      e.RoutingTarget,
		Source:             sourceOr(e.Source),
		Stream:             e.Stream,
		UserAgent:          e.UserAgent,
		ClientName:         e.ClientName,
		TeamID:             e.TeamID,
		APIKeyID:           e.APIKeyID,
		AgentType:          e.AgentType,
		AgentID:            e.AgentID,
		AgentRevision:      e.AgentRevision,
		DurationMS:         e.DurationMS,
		TimeToFirstTokenMS: e.TimeToFirstTokenMS,
		Status:             e.Status,
		UpstreamStatus:     e.UpstreamStatus,
		ErrorClass:         e.ErrorClass,
		FinishReason:       e.FinishReason,
		UsageReported:      e.UsageReported,
		CredentialSource:   credentialSourceOr(e.CredentialSource),
		PoolCredentialID:   e.PoolCredentialID,

		ProviderCostUSD: e.ProviderCostUSD,
	}
}

func credentialSourceOr(src string) *string {
	if src == "" {
		return nil
	}
	v := src
	return &v
}

func (g *Gate) organizationFor(ctx context.Context, e usagetracking.UsageEvent) *uint {
	if e.OrganizationID != nil || g.deps.Usage == nil {
		return e.OrganizationID
	}
	return g.deps.Usage.ResolveOrganization(ctx, e.UserID)
}

func sourceOr(s string) string {
	if s == "" {
		return "proxy"
	}
	return s
}

func (g *Gate) persistTimeout() time.Duration {
	if g.deps.PersistTimeout > 0 {
		return g.deps.PersistTimeout
	}
	return 30 * time.Second
}

func (g *Gate) now() time.Time {
	if g.deps.Now != nil {
		return g.deps.Now()
	}
	return time.Now()
}
