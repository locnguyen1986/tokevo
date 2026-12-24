package billingsettle

import (
	"context"
	"errors"
	"fmt"

	"github.com/shopspring/decimal"

	"tokevo/contract/billingcontract"
	"tokevo/core/internal/domain/billing/billingattempt"
	"tokevo/core/internal/domain/billing/billingcharge"
	"tokevo/core/internal/domain/billing/billingroute"
)

func (s *Settler) commit(ctx context.Context, a *billingattempt.Attempt, plan settlementPlan, req SettleRequest) (SettleResult, error) {
	held := a.SettlementFenceToken
	newToken := held + 1

	outcome, err := s.deps.Attempts.Apply(ctx, billingattempt.Transition{
		ExecutionID: a.ExecutionID,
		From: []billingcontract.AttemptState{
			billingcontract.AttemptProviderAccepted,
			billingcontract.AttemptSettling,
			billingcontract.AttemptUncertain,
		},
		To:                billingcontract.AttemptSettled,
		HeldFenceToken:    &held,
		SetFenceToken:     &newToken,
		ClearCompensation: true,
	})
	switch {
	case errors.Is(err, billingattempt.ErrFenceLost):
		return SettleResult{}, fmt.Errorf("%w: %w", ErrFencedOut, err)
	case err != nil:
		return SettleResult{}, fmt.Errorf("billingsettle: transition %s to SETTLED: %w",
			a.ExecutionID, err)
	case outcome == billingattempt.OutcomeAlreadyAtTarget:
		return SettleResult{}, ErrAlreadySettled
	}

	res := Resolution{
		ExecutionID:             a.ExecutionID,
		ChargeEventID:           a.ChargeEventID,
		Kind:                    plan.kind,
		Money:                   plan.money,
		ReleaseReason:           plan.releaseReason,
		Currency:                a.Currency,
		PricingVersion:          req.pricingVersion(a),
		SettlementPolicyVersion: a.SettlementPolicyVersion,
		FenceToken:              newToken,
		OperationEpoch:          req.Now,
		OccurredAt:              req.Now,
		CreatedAt:               req.Now,
	}
	if plan.kind == billingcontract.ResolutionShadowObservation {
		res.ChargeEventID = nil
	}
	if err := s.deps.Resolutions.Insert(ctx, res); err != nil {
		if errors.Is(err, ErrAlreadySettled) {
			return SettleResult{}, ErrAlreadySettled
		}
		return SettleResult{}, fmt.Errorf("billingsettle: write the resolution for %s: %w",
			a.ExecutionID, err)
	}

	usage := req.Usage
	usage.CostBasis = "committed_charge"
	if plan.kind == billingcontract.ResolutionShadowObservation {
		usage.CostBasis = "not_billed_shadow"
	}
	pricingVersion := req.pricingVersion(a)
	usage.PricingVersion = &pricingVersion
	usage.ExecutionID = a.ExecutionID
	usage.Cost = plan.money.CustomerCharge
	if req.Observed.RatedActualKnown {
		usage.PromptTokens = req.Observed.PromptTokens + req.Observed.VoiceInputTokens
		usage.CompletionTokens = req.Observed.CompletionTokens + req.Observed.VoiceOutputTokens
		usage.CacheReadTokens = req.Observed.CacheReadTokens + req.Observed.VoiceCacheReadTokens
		usage.CacheWriteTokens = req.Observed.CacheWriteTokens
		usage.CacheWrite1hTokens = req.Observed.CacheWrite1hTokens
	}
	usage.LimitGroupID = a.UsageLimitReservationGroupID
	if err := s.deps.Usage.Record(ctx, usage); err != nil {
		return SettleResult{}, fmt.Errorf("billingsettle: write the usage row for %s: %w",
			a.ExecutionID, err)
	}
	if g := a.UsageLimitReservationGroupID; g != nil && *g != "" {
		if err := s.deps.Limits.Finalize(ctx, *g,
			limitTotalFor(req.Observed.RatedActualKnown, a.RouteProducer, usage),
			plan.money.CustomerCharge); err != nil {
			return SettleResult{}, fmt.Errorf(
				"billingsettle: finalize the usage-limit reservation for %s: %w", a.ExecutionID, err)
		}
	}

	out := SettleResult{Resolution: res, Obligations: plan.obligations}
	if plan.kind == billingcontract.ResolutionShadowObservation {
		if err := s.deps.Observations.Record(ctx, observationOf(a, plan, req)); err != nil {
			return SettleResult{}, fmt.Errorf(
				"billingsettle: write the shadow observation for %s: %w", a.ExecutionID, err)
		}
	} else {
		row, err := envelopeRowFor(a, res)
		if err != nil {
			return SettleResult{}, err
		}
		if err := s.deps.Outbox.Append(ctx, row); err != nil {
			if errors.Is(err, billingcharge.ErrAlreadyQueued) {
				return SettleResult{}, ErrAlreadySettled
			}
			return SettleResult{}, fmt.Errorf(
				"billingsettle: append the resolution envelope for %s: %w", a.ExecutionID, err)
		}
		out.Queued = true
	}

	if plan.obligations.TripOverageBreaker {
		if err := s.deps.Breaker.Trip(ctx, a.RouteProducer, req.ServingProvider, req.pricingVersion(a),
			plan.obligations.Excess, fmt.Sprintf(
				"settlement of %s rated %s against a ceiling of %s", a.ExecutionID,
				Canonical(plan.money.RatedActual), Canonical(plan.money.AuthorizedAmount)),
		); err != nil {
			return SettleResult{}, fmt.Errorf(
				"billingsettle: record the AZ-29 overage trip for %s: %w", a.ExecutionID, err)
		}
	}
	if plan.kind != billingcontract.ResolutionShadowObservation {
		if owed := pendingFailedTrips(a, plan.money.AuthorizedAmount, req.FailedInteractions); len(owed) > 0 {
			if err := s.deps.BreakerWork.Enqueue(ctx, owed); err != nil {
				return SettleResult{}, fmt.Errorf(
					"billingsettle: record the failed-interaction breaker work for %s: %w",
					a.ExecutionID, err)
			}
			out.FailedTrips = owed
		}
	}

	a.State = billingcontract.AttemptSettled
	a.SettlementFenceToken = newToken
	return out, nil
}

func observationOf(a *billingattempt.Attempt, plan settlementPlan, req SettleRequest) Observation {
	would := decimal.Zero
	if plan.money.RatedActualKnown {
		would = plan.money.RatedActual
	}
	return Observation{
		ExecutionID:             a.ExecutionID,
		BillingSubjectID:        a.BillingSubjectID,
		AdmissionKind:           a.AdmissionKind,
		RouteProducer:           string(a.RouteProducer),
		ProviderKey:             req.ServingProvider,
		RatedActualKnown:        plan.money.RatedActualKnown,
		RatedActual:             plan.money.RatedActual,
		WouldHaveCharged:        would,
		Currency:                a.Currency,
		PricingVersion:          req.pricingVersion(a),
		SettlementPolicyVersion: a.SettlementPolicyVersion,
		ObservedAt:              req.Now,
	}
}

func limitTotalFor(rated bool, producer billingroute.Producer, usage UsageRow) int {
	if rated || cacheReadIsDisjointFor(producer) {
		return usage.PromptTokens + usage.CompletionTokens +
			usage.CacheReadTokens + usage.CacheWriteTokens
	}
	return usage.PromptTokens + usage.CompletionTokens + usage.CacheWriteTokens
}

func cacheReadIsDisjointFor(producer billingroute.Producer) bool {
	switch producer {
	case billingroute.ProducerMessages, billingroute.ProducerMessagesCount:
		return true
	default:
		return false
	}
}
