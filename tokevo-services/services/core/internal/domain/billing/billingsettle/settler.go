package billingsettle

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/rs/zerolog"
	"github.com/shopspring/decimal"

	"tokevo/contract/billingcontract"
	"tokevo/core/internal/domain/billing/billingattempt"
)

var ErrAlreadySettled = errors.New(
	"billingsettle: the attempt already carries a settlement resolution; AT-18 permits exactly " +
		"one and AT-38 makes it immutable")

var ErrFencedOut = errors.New(
	"billingsettle: the settlement fence was taken by a higher token, so this worker writes " +
		"nothing and produces no envelope (AT-19a, AT-24)")

type SettleRequest struct {
	Attempt *billingattempt.Attempt

	Outcome Outcome

	Observed Observed

	ServingProvider string

	ServingPricingVersion string

	Usage UsageRow

	FailedInteractions []FailedInteraction

	ReleaseReasonHint string

	Provisional bool `json:",omitempty"`

	Now time.Time
}

func (r SettleRequest) pricingVersion(a *billingattempt.Attempt) string {
	if v := r.ServingPricingVersion; v != "" {
		return v
	}
	return a.PricingVersion
}

type FailedInteraction struct {
	ChildSeq int

	ProviderKey    string
	PricingVersion string
	RatedActual    decimal.Decimal
}

type Observed struct {
	RatedActualKnown bool

	EvidenceKind billingcontract.EvidenceKind

	RatedActual decimal.Decimal

	PromptTokens       int
	CompletionTokens   int
	CacheReadTokens    int
	CacheWriteTokens   int
	CacheWrite1hTokens int

	Images      int64
	WebSearches int64

	VoiceInputTokens     int
	VoiceCacheReadTokens int
	VoiceOutputTokens    int
	AudioInputSeconds    int64
}

type UsageRow struct {
	RunID *string

	CostBasis       string
	PricingVersion  *string
	RoutingDecision *string

	UserID             uint
	OrganizationID     *uint
	ConversationID     *string
	Model              string
	Provider           string
	RoutingTarget      string
	Source             string
	Stream             bool
	UserAgent          *string
	ClientName         *string
	TeamID             *uint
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

	ProviderCostUSD *decimal.Decimal

	ProjectID *string
	RequestID *string

	WorkloadClass *string

	LaunchID          *string
	ClientSessionID   *string
	UpstreamRequestID *string
	Tags              []string

	PromptTokens       int
	CompletionTokens   int
	CacheReadTokens    int
	CacheWriteTokens   int
	CacheWrite1hTokens int

	ExecutionID uuid.UUID
	Cost        decimal.Decimal

	LimitGroupID *string

	CredentialSource *string
	PoolCredentialID *int64
}

type Resolution struct {
	ExecutionID   uuid.UUID
	ChargeEventID *uuid.UUID

	Kind  billingcontract.SettlementResolution
	Money Money

	ReleaseReason           string
	Currency                string
	PricingVersion          string
	SettlementPolicyVersion string

	FenceToken     int64
	OperationEpoch time.Time
	OccurredAt     time.Time
	CreatedAt      time.Time
}

type Observation struct {
	ExecutionID      uuid.UUID
	BillingSubjectID string
	AdmissionKind    billingcontract.AdmissionKind
	RouteProducer    string
	ProviderKey      string

	RatedActualKnown bool
	RatedActual      decimal.Decimal
	WouldHaveCharged decimal.Decimal

	Currency                string
	PricingVersion          string
	SettlementPolicyVersion string
	ObservedAt              time.Time
}

type SettleResult struct {
	Stored bool

	Resolution Resolution
	Queued     bool

	FailedTrips []PendingTrip

	Obligations Obligations
}

type Deps struct {
	Evidence     SettlementEvidence
	Attempts     billingattempt.Repository
	UOW          billingattempt.UnitOfWork
	Resolutions  Resolutions
	Observations Observations
	Usage        UsageWriter
	Limits       LimitFinalizer
	Outbox       Outbox
	Breaker      BreakerTripper
	BreakerWork  BreakerWork
	Clock        Clock
}

type Settler struct {
	deps Deps
	log  zerolog.Logger
}

func NewSettler(deps Deps, log zerolog.Logger) *Settler {
	return &Settler{deps: deps, log: log.With().Str("component", "billing-settler").Logger()}
}

func (s *Settler) Settle(ctx context.Context, req SettleRequest) (SettleResult, error) {
	if req.Attempt == nil {
		return SettleResult{}, fmt.Errorf("billingsettle: Settle needs an attempt")
	}
	a := req.Attempt
	if !req.Outcome.Valid() {
		return SettleResult{}, fmt.Errorf(
			"billingsettle: %q is not a settlement outcome this build knows; a settlement whose "+
				"outcome nobody classified is unmetered spend (AT-39, AT-41)", req.Outcome)
	}
	if req.Now.IsZero() {
		req.Now = s.deps.Clock.Now()
	}

	req.Now = req.Now.UTC().Truncate(time.Microsecond)

	policy, err := PolicyFor(PolicyVersion(a.SettlementPolicyVersion))
	if err != nil {
		return SettleResult{}, err
	}
	row, err := policy.RowFor(a.RouteProducer, req.Outcome)
	if err != nil {
		return SettleResult{}, err
	}

	plan, planErr := s.plan(a, row, req)
	if planErr != nil {
		s.tripForRefusedPlan(ctx, a, plan, req)
		return SettleResult{}, planErr
	}
	req.Usage.RoutingDecision = routeBaseline(plan, req)

	var out SettleResult
	if err := s.deps.UOW.Within(ctx, func(txCtx context.Context) error {
		res, terr := s.commit(txCtx, a, plan, req)
		out = res
		return terr
	}); err != nil {
		if errors.Is(err, ErrAlreadySettled) {
			stored, rerr := s.deps.Resolutions.Get(ctx, a.ExecutionID)
			if rerr != nil {
				return SettleResult{}, fmt.Errorf(
					"billingsettle: attempt %s is already settled and its resolution could not be "+
						"read back: %w", a.ExecutionID, rerr)
			}
			if stored == nil {
				return SettleResult{}, fmt.Errorf(
					"billingsettle: attempt %s is SETTLED and carries no resolution, which AT-I3 "+
						"forbids; this is a reconciliation-visible inconsistency", a.ExecutionID)
			}
			return SettleResult{Stored: true, Resolution: *stored}, nil
		}
		return SettleResult{}, err
	}
	s.observeCommitted(a, plan, req)
	return out, nil
}

func pendingFailedTrips(a *billingattempt.Attempt, ceiling decimal.Decimal,
	failed []FailedInteraction) []PendingTrip {
	var out []PendingTrip
	for _, f := range failed {
		if !f.RatedActual.GreaterThan(ceiling) {
			continue
		}
		out = append(out, PendingTrip{
			ExecutionID:    a.ExecutionID,
			ChildSeq:       f.ChildSeq,
			RouteProducer:  a.RouteProducer,
			ProviderKey:    f.ProviderKey,
			PricingVersion: f.PricingVersion,
			Excess:         f.RatedActual.Sub(ceiling),
			Reason: fmt.Sprintf(
				"a failed provider interaction on %s (child %d) rated %s against a ceiling "+
					"of %s (AT-14: its cost is platform loss)",
				a.ExecutionID, f.ChildSeq, Canonical(f.RatedActual), Canonical(ceiling)),
		})
	}
	return out
}

func (s *Settler) DrainBreakerWork(ctx context.Context, limit int) (drained, failed int, err error) {
	if s == nil || s.deps.BreakerWork == nil || s.deps.Breaker == nil {
		return 0, 0, nil
	}
	now := s.deps.Clock.Now()
	readCtx, cancelRead := context.WithTimeout(ctx, breakerWorkStepTimeout)
	owed, err := s.deps.BreakerWork.ClaimPending(readCtx, now, limit)
	cancelRead()
	if err != nil {
		return 0, 0, fmt.Errorf("billingsettle: read the owed breaker work: %w", err)
	}
	for _, w := range owed {
		if ctx.Err() != nil {
			break
		}
		tripCtx, cancelTrip := context.WithTimeout(ctx, breakerWorkStepTimeout)
		discharged, terr := s.deps.BreakerWork.Discharge(tripCtx, w.ExecutionID, w.ChildSeq, now,
			func(txCtx context.Context) error {
				return s.deps.Breaker.Trip(txCtx, w.RouteProducer, w.ProviderKey, w.PricingVersion,
					w.Excess, w.Reason)
			})
		cancelTrip()
		if terr != nil {
			failed++
			next := s.deps.Clock.Now().Add(breakerWorkBackoff(w.Attempts))
			deferCtx, cancelDefer := context.WithTimeout(
				context.WithoutCancel(ctx), breakerWorkStepTimeout)
			derr := s.deps.BreakerWork.Defer(deferCtx, w.ExecutionID, w.ChildSeq,
				terr.Error(), next)
			cancelDefer()
			if derr != nil {
				s.log.Error().Err(derr).Str("execution_id", w.ExecutionID.String()).
					Msg("could not record a failed breaker-work attempt")
			}
			s.log.Error().Err(terr).
				Str("event", FailedInteractionTripEvent).
				Str("alert", "page").
				Str("execution_id", w.ExecutionID.String()).
				Int("child_seq", w.ChildSeq).
				Str("failed_provider", w.ProviderKey).
				Str("failed_pricing_version", w.PricingVersion).
				Str("excess", Canonical(w.Excess)).
				Msg("a failed provider interaction exceeded its hold and its AZ-29 trip could " +
					"not be recorded; that route is still serving, and the work is retained " +
					"for the next pass (AT-14)")
			continue
		}
		if discharged {
			drained++
		}
	}
	return drained, failed, nil
}

func (s *Settler) PendingBreakerWork(ctx context.Context) (int64, error) {
	if s == nil || s.deps.BreakerWork == nil {
		return 0, nil
	}
	cctx, cancel := context.WithTimeout(ctx, breakerWorkStepTimeout)
	defer cancel()
	return s.deps.BreakerWork.PendingCount(cctx)
}

const breakerWorkStepTimeout = 10 * time.Second

func breakerWorkBackoff(attempts int) time.Duration {
	delay := 5 * time.Second
	for i := 0; i < attempts && delay < 10*time.Minute; i++ {
		delay *= 2
	}
	if delay > 10*time.Minute {
		delay = 10 * time.Minute
	}
	return delay
}

const FailedInteractionTripEvent = "billing_failed_interaction_trip_lost"

func (s *Settler) Resolution(ctx context.Context, executionID uuid.UUID) (*Resolution, error) {
	if s == nil || s.deps.Resolutions == nil {
		return nil, nil
	}
	return s.deps.Resolutions.Get(ctx, executionID)
}

func (s *Settler) tripForRefusedPlan(ctx context.Context, a *billingattempt.Attempt, plan settlementPlan, req SettleRequest) {
	if !plan.obligations.TripOverageBreaker || s.deps.Breaker == nil {
		return
	}
	if err := s.deps.Breaker.Trip(ctx, a.RouteProducer, req.ServingProvider, req.pricingVersion(a),
		plan.obligations.Excess, fmt.Sprintf(
			"settlement of %s was REFUSED as malformed and still rated %s over its ceiling of %s",
			a.ExecutionID, Canonical(plan.money.RatedActual), Canonical(plan.money.AuthorizedAmount)),
	); err != nil {
		s.log.Error().Err(err).
			Str("execution_id", a.ExecutionID.String()).
			Msg("a malformed settlement owed an AZ-29 overage trip and it could not be recorded; " +
				"the mispriced route is still serving (AT-28f)")
	}
}
