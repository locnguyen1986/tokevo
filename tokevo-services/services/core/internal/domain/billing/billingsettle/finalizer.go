package billingsettle

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/rs/zerolog"
	"github.com/shopspring/decimal"

	"tokevo/contract/billingcontract"
	"tokevo/core/internal/domain/billing/billingattempt"
)

type FinalizerConfig struct {
	Batch int

	Lease time.Duration

	OwnerID string
}

func (c FinalizerConfig) withDefaults() FinalizerConfig {
	if c.Batch <= 0 {
		c.Batch = 50
	}
	if c.Lease <= 0 {
		c.Lease = 2 * time.Minute
	}
	if c.OwnerID == "" {
		c.OwnerID = "billing-finalizer"
	}
	return c
}

type Finalizer struct {
	settler   *Settler
	attempts  billingattempt.Repository
	providers billingattempt.ProviderRepository
	evidence  ProviderEvidence
	clock     Clock
	cfg       FinalizerConfig
	log       zerolog.Logger
}

func NewFinalizer(
	settler *Settler,
	attempts billingattempt.Repository,
	providers billingattempt.ProviderRepository,
	evidence ProviderEvidence,
	clock Clock,
	cfg FinalizerConfig,
	log zerolog.Logger,
) *Finalizer {
	return &Finalizer{
		settler: settler, attempts: attempts, providers: providers,
		evidence: evidence, clock: clock, cfg: cfg.withDefaults(),
		log: log.With().Str("component", "billing-settlement-finalizer").Logger(),
	}
}

type FinalizeResult struct {
	Claimed   int
	Settled   int
	Deferred  int
	Failed    int
	FencedOut int

	Backlog int64
}

func (f *Finalizer) Sweep(ctx context.Context) (FinalizeResult, error) {
	var out FinalizeResult
	if f == nil || f.attempts == nil || f.settler == nil {
		return out, nil
	}
	now := f.clock.Now()

	candidates, err := f.attempts.ListFinalizable(ctx, now, f.cfg.Batch)
	if err != nil {
		return out, fmt.Errorf("billingsettle: list finalizable attempts: %w", err)
	}
	for i := range candidates {
		a := candidates[i]
		f.finalizeOne(ctx, &a, now, &out)
	}
	if backlog, err := f.attempts.CountUncertain(ctx); err == nil {
		out.Backlog = backlog
	}
	return out, nil
}

func (f *Finalizer) finalizeOne(ctx context.Context, a *billingattempt.Attempt, now time.Time, out *FinalizeResult) {
	token := a.SettlementFenceToken + 1
	claimed, err := f.attempts.ClaimFence(ctx, billingattempt.FenceClaim{
		ExecutionID: a.ExecutionID,
		NewToken:    token,
		OwnerID:     f.cfg.OwnerID,
		LeaseUntil:  now.Add(f.cfg.Lease),
		Now:         now,
	})
	if err != nil {
		out.Failed++
		f.log.Warn().Err(err).Str("execution_id", a.ExecutionID.String()).
			Msg("could not claim the settlement fence")
		return
	}
	if !claimed {
		out.FencedOut++
		return
	}
	out.Claimed++
	a.SettlementFenceToken = token

	var progress *SettleRequest
	if f.settler.deps.Evidence != nil {
		req, err := f.settler.deps.Evidence.Recall(ctx, a.ExecutionID)
		if err != nil {
			out.Failed++
			f.log.Error().Err(err).Str("execution_id", a.ExecutionID.String()).Msg("could not read durable settlement evidence")
			return
		}
		if req != nil && req.Provisional {
			progress, req = req, nil
		}
		if req != nil {
			req.Attempt, req.Now = a, now
			_, err = f.settler.Settle(ctx, *req)
			if errors.Is(err, ErrFencedOut) {
				out.FencedOut++
			} else if err != nil {
				out.Failed++
				f.log.Error().Err(err).Str("execution_id", a.ExecutionID.String()).Msg("could not replay durable settlement evidence")
			} else {
				out.Settled++
			}
			return
		}
	}

	observed, serving, failed, source, err := f.gather(ctx, a)
	if err != nil {
		out.Failed++
		f.log.Warn().Err(err).Str("execution_id", a.ExecutionID.String()).
			Msg("could not gather settlement evidence")
		return
	}

	if !observed.RatedActualKnown && progress != nil && (a.StaleAfter == nil || !now.Before(*a.StaleAfter)) {
		observed, source = progress.Observed, "progress"
		serving = servingIdentity{ProviderKey: progress.ServingProvider, PricingVersion: progress.ServingPricingVersion}
	}

	var outcome Outcome
	hint := ""
	switch {
	case observed.RatedActualKnown:
		outcome = OutcomeClientDisconnect
		hint = "finalizer_evidence_" + source

	case f.windowExpired(a, now):
		outcome = OutcomeEvidenceWindowExpired
		hint = "evidence_window_expired"

	default:
		out.Deferred++
		f.recordDeferral(ctx, a, token)
		return
	}

	res, err := f.settler.Settle(ctx, SettleRequest{
		Attempt:               a,
		Outcome:               outcome,
		Observed:              observed,
		ServingProvider:       serving.ProviderKey,
		ServingPricingVersion: serving.PricingVersion,
		FailedInteractions:    failed,
		Usage:                 usageRowFor(a, observed),
		ReleaseReasonHint:     hint,
		Now:                   f.clock.Now(),
	})
	switch {
	case errors.Is(err, ErrFencedOut):
		out.FencedOut++
		return
	case errors.Is(err, ErrAlreadySettled):
		out.Settled++
		return
	case err != nil:
		out.Failed++
		f.log.Error().Err(err).Str("execution_id", a.ExecutionID.String()).
			Msg("could not settle an abandoned attempt; the hold is still standing")
		return
	}
	out.Settled++
	if outcome == OutcomeEvidenceWindowExpired {
		f.log.Error().
			Str("event", DiscretionaryReleaseEvent).
			Str("alert", "page").
			Str("execution_id", a.ExecutionID.String()).
			Str("billing_subject_id", a.BillingSubjectID).
			Str("route_producer", string(a.RouteProducer)).
			Str("exposure_bound", Canonical(res.Resolution.Money.ExposureBound)).
			Msg("the evidence window expired with nothing to rate: the hold is released, the " +
				"customer is not charged, and the platform absorbs the ceiling as EXPOSURE " +
				"(AT-36). This is a discretionary loss and the route needs review")
	}
}

const DiscretionaryReleaseEvent = "billing_settlement_discretionary_release"

func (f *Finalizer) recordDeferral(ctx context.Context, a *billingattempt.Attempt, token int64) {
	from := uncertainSources(a.State)
	if len(from) == 0 {
		f.log.Debug().Str("execution_id", a.ExecutionID.String()).
			Msg("no evidence yet and the AT-34 window is still open; the attempt stays UNCERTAIN")
		return
	}
	if _, err := f.attempts.Apply(ctx, billingattempt.Transition{
		ExecutionID:    a.ExecutionID,
		From:           from,
		To:             billingcontract.AttemptUncertain,
		HeldFenceToken: &token,
		LastError: "no settlement evidence yet and the AT-34 evidence window is still open; " +
			"deferring rather than absorbing a cost nobody has established",
	}); err != nil && !errors.Is(err, billingattempt.ErrStateConflict) {
		f.log.Debug().Err(err).Str("execution_id", a.ExecutionID.String()).
			Msg("could not record the settlement deferral")
	}
}

func (f *Finalizer) windowExpired(a *billingattempt.Attempt, now time.Time) bool {
	return a.EvidenceWindowUntil != nil && !now.Before(*a.EvidenceWindowUntil)
}

func uncertainSources(current billingcontract.AttemptState) []billingcontract.AttemptState {
	if current == billingcontract.AttemptUncertain {
		return nil
	}
	return []billingcontract.AttemptState{
		billingcontract.AttemptProviderAccepted,
		billingcontract.AttemptSettling,
	}
}

func usageRowFor(a *billingattempt.Attempt, obs Observed) UsageRow {
	return UsageRow{
		UserID:         a.UsageUserID,
		OrganizationID: a.UsageOrganizationID,
		Model:          a.UsageModel,
		Provider:       a.UsageProvider,

		Source:             "settlement_finalizer",
		PromptTokens:       obs.PromptTokens,
		CompletionTokens:   obs.CompletionTokens,
		CacheReadTokens:    obs.CacheReadTokens,
		CacheWriteTokens:   obs.CacheWriteTokens,
		CacheWrite1hTokens: obs.CacheWrite1hTokens,
		Cost:               decimal.Zero,
	}
}
