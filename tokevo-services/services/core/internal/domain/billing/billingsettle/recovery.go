package billingsettle

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"

	"tokevo/contract/billingcontract"
	"tokevo/core/internal/domain/billing/billingattempt"
)

var ErrEvidenceUnavailable = errors.New("settlement evidence storage unavailable")

type SettlementEvidence interface {
	Remember(context.Context, uuid.UUID, SettleRequest) (*SettleRequest, error)
	Recall(context.Context, uuid.UUID) (*SettleRequest, error)
}

func (s *Settler) Remember(ctx context.Context, req SettleRequest) (SettleRequest, error) {
	if s.deps.Evidence == nil {
		return req, nil
	}
	if req.Attempt == nil || !req.Outcome.Valid() {
		return req, fmt.Errorf("billingsettle: cannot preserve an invalid settlement request")
	}
	if s.deps.UOW.InTransaction(ctx) {
		return req, fmt.Errorf("billingsettle: recovery evidence must commit outside a settlement transaction")
	}
	policy, err := PolicyFor(PolicyVersion(req.Attempt.SettlementPolicyVersion))
	if err != nil {
		return req, err
	}
	row, err := policy.RowFor(req.Attempt.RouteProducer, req.Outcome)
	if err != nil {
		return req, err
	}
	if plan, err := s.plan(req.Attempt, row, req); err != nil {
		s.tripForRefusedPlan(ctx, req.Attempt, plan, req)
		return req, err
	}
	saved, err := s.deps.Evidence.Remember(ctx, req.Attempt.ExecutionID, req)
	if err != nil {
		return req, fmt.Errorf("%w: preserve provider evidence: %w", ErrEvidenceUnavailable, err)
	}
	if saved == nil {
		return req, fmt.Errorf("%w: evidence store returned no observation", ErrEvidenceUnavailable)
	}
	saved.Attempt, saved.Now = req.Attempt, req.Now
	return *saved, nil
}

func (s *Settler) RememberProgress(ctx context.Context, a *billingattempt.Attempt, observed Observed,
	provider, pricingVersion string) error {
	if s == nil || s.deps.Evidence == nil || a == nil || !observed.RatedActualKnown {
		return nil
	}
	observed.EvidenceKind = billingcontract.EvidencePartial
	_, err := s.deps.Evidence.Remember(ctx, a.ExecutionID, SettleRequest{
		Outcome:               OutcomeClientDisconnect,
		Observed:              observed,
		ServingProvider:       provider,
		ServingPricingVersion: pricingVersion,
		ReleaseReasonHint:     "finalizer_evidence_progress",
		Provisional:           true,
	})
	return err
}
