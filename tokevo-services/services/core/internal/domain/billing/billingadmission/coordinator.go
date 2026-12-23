package billingadmission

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
	"tokevo/core/internal/domain/billing/billingroute"
)

type Config struct {
	Currency string

	SettlementPolicyVersion string

	MaxRequestDuration time.Duration
	ClockSkewAllowance time.Duration

	EvidenceWindow time.Duration

	CompensationBackoffBase time.Duration
	CompensationBackoffMax  time.Duration

	ProviderCallResumeAfter time.Duration

	CompensationOwnerID string

	CompensationClaimLease time.Duration

	StatusLeaseMaxLifetime time.Duration

	MaxInFlightPerSubject int

	MaxExposurePerSubject decimal.Decimal
}

func (c Config) withDefaults() Config {
	if c.Currency == "" {
		c.Currency = "USD"
	}
	if c.SettlementPolicyVersion == "" {
		c.SettlementPolicyVersion = DefaultSettlementPolicyVersion
	}
	if c.MaxRequestDuration <= 0 {
		c.MaxRequestDuration = time.Hour
	}
	if c.ClockSkewAllowance <= 0 {
		c.ClockSkewAllowance = time.Minute
	}
	if c.EvidenceWindow <= 0 {
		c.EvidenceWindow = 24 * time.Hour
	}
	if c.CompensationBackoffBase <= 0 {
		c.CompensationBackoffBase = 5 * time.Second
	}
	if c.CompensationBackoffMax <= 0 {
		c.CompensationBackoffMax = 5 * time.Minute
	}
	if c.ProviderCallResumeAfter <= 0 {
		c.ProviderCallResumeAfter = c.MaxRequestDuration + c.ClockSkewAllowance
	}
	if c.CompensationOwnerID == "" {
		c.CompensationOwnerID = "core-admission"
	}
	if c.CompensationClaimLease <= 0 {
		c.CompensationClaimLease = 2 * time.Minute
	}
	if c.StatusLeaseMaxLifetime <= 0 {
		c.StatusLeaseMaxLifetime = 60 * time.Second
	}
	return c
}

const DefaultSettlementPolicyVersion = "bm-v1"

var ErrAmbientTransaction = errors.New(
	"billingadmission: this operation performs an irreversible external action and MUST NOT run " +
		"inside a caller's transaction (AT-31): nothing it writes is durable until the outer " +
		"owner commits, so an outer rollback would leave the external effect with no record of it")

func (c *Coordinator) refuseAmbientTransaction(ctx context.Context, op, consequence string) error {
	if !c.uow.InTransaction(ctx) {
		return nil
	}
	return fmt.Errorf("%w: %s: %s", ErrAmbientTransaction, op, consequence)
}

type Coordinator struct {
	attempts   billingattempt.Repository
	providers  billingattempt.ProviderRepository
	uow        billingattempt.UnitOfWork
	limits     LimitReserver
	billing    AuthorizationClient
	activation ActivationSource
	status     SubjectStatusSource
	breaker    BreakerGate
	exposure   ExposureReader
	clock      Clock
	ids        IDSource
	cfg        Config
	log        zerolog.Logger

	freezeEpochs *FreezeEpochWatermark
	lastGood     *LastGoodStatusLog
}

type Deps struct {
	Attempts   billingattempt.Repository
	Providers  billingattempt.ProviderRepository
	UOW        billingattempt.UnitOfWork
	Limits     LimitReserver
	Billing    AuthorizationClient
	Activation ActivationSource
	Clock      Clock
	IDs        IDSource

	Status SubjectStatusSource

	Breaker BreakerGate

	Exposure ExposureReader
}

func NewCoordinator(d Deps, cfg Config, log zerolog.Logger) *Coordinator {
	return &Coordinator{
		attempts:     d.Attempts,
		providers:    d.Providers,
		uow:          d.UOW,
		limits:       d.Limits,
		billing:      d.Billing,
		activation:   d.Activation,
		status:       d.Status,
		breaker:      d.Breaker,
		exposure:     d.Exposure,
		clock:        d.Clock,
		ids:          d.IDs,
		cfg:          cfg.withDefaults(),
		log:          log.With().Str("component", "billing-admission-coordinator").Logger(),
		freezeEpochs: NewFreezeEpochWatermark(),
		lastGood:     NewLastGoodStatusLog(),
	}
}

func (c *Coordinator) MintExecutionID() uuid.UUID {
	if c == nil || c.ids == nil {
		return uuid.New()
	}
	return c.ids.NewUUID()
}

type AdmitRequest struct {
	BillingSubjectID string

	CredentialID string

	ClientRequestID *string

	Classification billingroute.Classification

	MaxAmount decimal.Decimal

	CostIsBoundable bool

	UnboundableIsTransient bool

	UnboundableReason string

	PricingVersion string

	Limit LimitReserveRequest

	FreeModel bool

	ProviderKey string
}

type Decision struct {
	Proceed bool

	Bypassed bool

	Attempt *billingattempt.Attempt

	Refusal *Refusal

	Limit LimitReservation

	ExecutionID uuid.UUID
}

func (d Decision) UsageExecutionID() *uuid.UUID {
	if d.ExecutionID == uuid.Nil {
		return nil
	}
	id := d.ExecutionID
	return &id
}

func (d Decision) LimitExceeded() bool {
	return !d.Proceed && d.Refusal == nil && d.Limit.Err != nil
}

func (c *Coordinator) Admit(ctx context.Context, req AdmitRequest) (Decision, error) {
	if err := req.validate(); err != nil {
		return Decision{}, err
	}

	if err := c.refuseAmbientTransaction(ctx, "Admit",
		"the attempt row would not be committed before the Authorize, so an outer rollback "+
			"would orphan a live credit hold with no attempt row to compensate it from"); err != nil {
		return Decision{}, err
	}

	act, err := c.activation.Resolve(ctx, req.BillingSubjectID)
	if err != nil {
		if coded := codedRefusal(err); coded != nil {
			return Decision{Refusal: coded}, nil
		}
		return Decision{Refusal: refusalFor(CodeBillingUnavailable,
			fmt.Sprintf("activation state unresolved: %v", err))}, nil
	}
	now := c.clock.Now()
	if act.Expired(now) {
		return Decision{Refusal: refusalFor(CodeBillingUnavailable,
			"cached activation state is past its authority-issued valid_until")}, nil
	}

	if act.Mode == billingattempt.ModeDisabled {
		return Decision{Proceed: true, Bypassed: true, ExecutionID: c.ids.NewUUID()}, nil
	}

	kind, refusal := c.admissionKind(ctx, act, req)
	if refusal != nil {
		return Decision{Refusal: refusal}, nil
	}

	if kind == billingcontract.AdmissionCreditAuthorized {
		if !req.CostIsBoundable {
			reason := req.UnboundableReason
			if reason == "" {
				reason = "request cost cannot be bounded and cannot be clamped"
			}
			if req.UnboundableIsTransient {
				return Decision{Refusal: refusalFor(CodeBillingUnavailable, reason)}, nil
			}
			return Decision{Refusal: refusalFor(CodeNotSafelyBillable, reason)}, nil
		}
		if !req.MaxAmount.IsPositive() {
			return Decision{Refusal: refusalFor(CodeNotSafelyBillable, fmt.Sprintf(
				"a credit-authorized admission needs a positive ceiling; %s bounds nothing and "+
					"could never lawfully capture (AZ-27, AT-28h)", req.MaxAmount))}, nil
		}
		if req.MaxAmount.Exponent() < -CanonicalMoneyScale {
			return Decision{Refusal: refusalFor(CodeNotSafelyBillable, fmt.Sprintf(
				"ceiling %s carries more precision than the %d-digit canonical scale, so the "+
					"amount core freezes and the amount billing reserves would differ",
				req.MaxAmount, CanonicalMoneyScale))}, nil
		}
		if refusal := c.refuseTrippedBreaker(ctx, req); refusal != nil {
			return Decision{Refusal: refusal}, nil
		}
		if refusal := c.refuseOverExposure(ctx, req); refusal != nil {
			return Decision{Refusal: refusal}, nil
		}
	}

	attempt, limit, err := c.open(ctx, req, act, kind, now)
	if err != nil {
		return Decision{}, err
	}
	if !limit.Allowed {
		return Decision{Limit: limit}, nil
	}

	if kind != billingcontract.AdmissionCreditAuthorized {
		if err := c.admitWithoutHold(ctx, attempt); err != nil {
			c.compensate(ctx, attempt, limit, "admitted-state write failed")
			return Decision{Refusal: refusalFor(CodeBillingUnavailable,
				fmt.Sprintf("could not record admission: %v", err))}, nil
		}
		return Decision{
			Proceed:     true,
			Attempt:     attempt,
			Limit:       limit,
			ExecutionID: attempt.ExecutionID,
		}, nil
	}

	res, err := c.billing.Authorize(ctx, AuthorizeRequest{
		ChargeEventID:    *attempt.ChargeEventID,
		BillingSubjectID: attempt.BillingSubjectID,
		MaxAmount:        req.MaxAmount,
		Currency:         c.cfg.Currency,
		PricingVersion:   attempt.PricingVersion,
		OperationEpoch:   attempt.CreatedAt,
		OpID:             c.ids.NewUUID(),
	})
	if err != nil {
		c.compensate(ctx, attempt, limit, fmt.Sprintf("authorize failed: %v", err))
		if errors.Is(err, ErrBillingUnavailable) {
			return Decision{Refusal: refusalFor(CodeBillingUnavailable, err.Error())}, nil
		}
		return Decision{Refusal: refusalFor(CodeBillingUnavailable,
			fmt.Sprintf("authorize error: %v", err))}, nil
	}
	if !res.Granted {
		c.compensate(ctx, attempt, limit, "authorization refused")
		if res.Refusal != nil {
			return Decision{Refusal: res.Refusal, Limit: limit}, nil
		}
		return Decision{Refusal: refusalFor(CodeBillingUnavailable,
			"authorization refused without a reason code"), Limit: limit}, nil
	}

	granted := res.AuthorizedAmount
	if problem, ok := c.validateGrantedCeiling(res, req); !ok {
		c.compensate(ctx, attempt, limit, "unusable authorization: "+problem)
		return Decision{Refusal: refusalFor(CodeBillingUnavailable, fmt.Sprintf(
			"billing's authorization cannot be relied on: %s", problem))}, nil
	}
	if _, err := c.attempts.Apply(ctx, billingattempt.Transition{
		ExecutionID: attempt.ExecutionID,
		From: []billingcontract.AttemptState{
			billingcontract.AttemptCreated, billingcontract.AttemptLimitReserved,
		},
		To:               billingcontract.AttemptAdmitted,
		AuthorizedAmount: &granted,
	}); err != nil {
		c.compensate(ctx, attempt, limit, fmt.Sprintf("admitted-state write failed: %v", err))
		return Decision{Refusal: refusalFor(CodeBillingUnavailable,
			fmt.Sprintf("could not record admission: %v", err))}, nil
	}
	attempt.State = billingcontract.AttemptAdmitted
	attempt.AuthorizedAmount = &granted

	return Decision{
		Proceed:     true,
		Attempt:     attempt,
		Limit:       limit,
		ExecutionID: attempt.ExecutionID,
	}, nil
}

func (c *Coordinator) validateGrantedCeiling(res AuthorizeResult, req AdmitRequest) (problem string, ok bool) {
	granted := res.AuthorizedAmount
	switch {
	case res.Currency == "":
		return "the grant states no currency, so the ceiling cannot be checked against the " +
			"attempt's " + c.cfg.Currency, false
	case res.Currency != c.cfg.Currency:
		return fmt.Sprintf("the grant is in %s and the attempt is in %s; a ceiling in another "+
			"currency does not bound this request", res.Currency, c.cfg.Currency), false
	case !granted.IsPositive():
		return fmt.Sprintf("the granted ceiling is %s; a non-positive ceiling bounds nothing and "+
			"can never lawfully capture (AZ-27, AT-28h)", granted), false
	case granted.Exponent() < -CanonicalMoneyScale:
		return fmt.Sprintf("the granted ceiling %s carries more precision than the %d-digit "+
			"canonical scale both sides store, so the two sides cannot agree on the figure every "+
			"settlement is validated against", granted, CanonicalMoneyScale), false
	case !granted.Equal(req.MaxAmount):
		return fmt.Sprintf("billing granted %s for a requested ceiling of %s, and ADR-0001 "+
			"defines no partial authorization", granted, req.MaxAmount), false
	}
	return "", true
}

func (req AdmitRequest) validate() error {
	if req.BillingSubjectID == "" {
		return fmt.Errorf("billingadmission: billing_subject_id is required (A0 BS-1)")
	}
	if req.CredentialID == "" {
		return fmt.Errorf("billingadmission: credential_id is required (A0 PB-7)")
	}
	if req.Classification.Producer == "" {
		return fmt.Errorf("billingadmission: an admission needs a route classification; an " +
			"attempt with no producer is unmetered spend (AT-41)")
	}
	if req.PricingVersion == "" {
		return fmt.Errorf("billingadmission: pricing_version is required — it is part of the " +
			"Authorize semantic core and a settlement rated at a different version is a " +
			"different financial statement")
	}
	if req.MaxAmount.IsNegative() {
		return fmt.Errorf("billingadmission: max_amount must be non-negative")
	}
	return nil
}

func (c *Coordinator) admissionKind(ctx context.Context, act Activation, req AdmitRequest) (billingcontract.AdmissionKind, *Refusal) {
	switch act.Mode {
	case billingattempt.ModeShadow:
		return billingcontract.AdmissionShadow, nil

	case billingattempt.ModePausedClosed:
		if !req.FreeModel {
			return "", refusalFor(CodeBillingUnavailable,
				"activation is PAUSED_CLOSED: no new paid admission while draining")
		}
		return c.pausedClosedFreeAdmission(ctx, req.BillingSubjectID, act)

	case billingattempt.ModeEnforcing, billingattempt.ModeEnforced:
		if req.FreeModel {
			return c.freeAdmission(ctx, req.BillingSubjectID)
		}
		return billingcontract.AdmissionCreditAuthorized, nil

	default:
		return "", refusalFor(CodeBillingUnavailable,
			fmt.Sprintf("unknown activation mode %q", act.Mode))
	}
}

func (c *Coordinator) refuseTrippedBreaker(ctx context.Context, req AdmitRequest) *Refusal {
	if c.breaker == nil {
		return nil
	}
	if req.ProviderKey == "" {
		return refusalFor(CodeBillingUnavailable,
			"a credit-authorized admission must name the provider it plans to contact, or the "+
				"AZ-29 overage breaker cannot be evaluated for this route")
	}
	tripped, err := c.breaker.Tripped(ctx, BreakerKey{
		Producer:       string(req.Classification.Producer),
		Provider:       req.ProviderKey,
		PricingVersion: req.PricingVersion,
	})
	if err != nil {
		c.log.Error().Err(err).
			Str("producer", string(req.Classification.Producer)).
			Str("provider", req.ProviderKey).
			Str("pricing_version", req.PricingVersion).
			Msg("could not evaluate the overage breaker; refusing the admission")
		return refusalFor(CodeBillingUnavailable,
			"the overage circuit breaker's state could not be established for this "+
				"(route, provider, pricing_version) triple")
	}
	if !tripped {
		return nil
	}
	c.log.Warn().
		Str("event", "billing_overage_breaker_refused_admission").
		Str("producer", string(req.Classification.Producer)).
		Str("provider", req.ProviderKey).
		Str("pricing_version", req.PricingVersion).
		Str("billing_subject_id", req.BillingSubjectID).
		Msg("refusing admission: the overage circuit breaker is tripped for this " +
			"(route, provider, pricing_version) triple (AZ-29)")
	return refusalFor(CodeBillingUnavailable, fmt.Sprintf(
		"the overage circuit breaker is tripped for %s on %s at pricing version %s; a settlement "+
			"exceeded its authorized ceiling, so this pricing version is invalidated until "+
			"reviewed (AZ-29)",
		req.Classification.Producer, req.ProviderKey, req.PricingVersion))
}

func (c *Coordinator) refuseOverExposure(ctx context.Context, req AdmitRequest) *Refusal {
	if c.exposure == nil {
		return nil
	}
	maxCount := c.cfg.MaxInFlightPerSubject
	maxAmount := c.cfg.MaxExposurePerSubject
	if maxCount <= 0 && !maxAmount.IsPositive() {
		return nil
	}
	snap, err := c.exposure.Outstanding(ctx, req.BillingSubjectID)
	if err != nil {
		c.log.Error().Err(err).
			Str("billing_subject_id", req.BillingSubjectID).
			Msg("could not read the subject's outstanding exposure while a per-subject cap is " +
				"configured; refusing the admission rather than lifting the cap")
		return refusalFor(CodeBillingUnavailable,
			"this billing subject's outstanding exposure could not be established, and a "+
				"per-subject cap is in force")
	}
	if maxCount > 0 && snap.Count >= int64(maxCount) {
		return refusalFor(CodeBillingUnavailable, fmt.Sprintf(
			"this billing subject already holds %d un-settled credit authorizations and the "+
				"configured in-flight cap is %d; retry once some settle",
			snap.Count, maxCount))
	}
	if maxAmount.IsPositive() {
		projected := snap.Authorized.Add(req.MaxAmount)
		if projected.GreaterThan(maxAmount) {
			return refusalFor(CodeBillingUnavailable, fmt.Sprintf(
				"this billing subject's outstanding authorized exposure is %s and admitting this "+
					"request would take it to %s, past the configured cap of %s; retry once some "+
					"settle", snap.Authorized, projected, maxAmount))
		}
	}
	return nil
}

func (c *Coordinator) open(
	ctx context.Context,
	req AdmitRequest,
	act Activation,
	kind billingcontract.AdmissionKind,
	now time.Time,
) (*billingattempt.Attempt, LimitReservation, error) {
	executionID := c.ids.NewUUID()
	var chargeEventID *uuid.UUID
	if kind.RequiresChargeEventID() {
		id := c.ids.NewUUID()
		chargeEventID = &id
	}

	var (
		limit   LimitReservation
		attempt *billingattempt.Attempt
	)

	err := c.uow.Within(ctx, func(txCtx context.Context) error {
		var err error
		limit, err = c.limits.Reserve(txCtx, req.Limit)
		if err != nil {
			return fmt.Errorf("reserve usage limits: %w", err)
		}
		if !limit.Allowed {
			return errLimitRefused
		}

		attempt = &billingattempt.Attempt{
			ExecutionID:                  executionID,
			ChargeEventID:                chargeEventID,
			BillingSubjectID:             req.BillingSubjectID,
			CredentialID:                 req.CredentialID,
			ClientRequestID:              req.ClientRequestID,
			AdmissionKind:                kind,
			BillingMode:                  act.Mode,
			ActivationEpoch:              act.Epoch,
			Currency:                     c.cfg.Currency,
			RouteProducer:                req.Classification.Producer,
			PricingVersion:               req.PricingVersion,
			SettlementPolicyVersion:      c.cfg.SettlementPolicyVersion,
			UsageLimitReservationGroupID: limit.GroupID,
			UsageUserID:                  req.Limit.UserID,
			UsageOrganizationID:          req.Limit.OrganizationID,
			UsageModel:                   req.Limit.Model,
			UsageProvider:                req.Limit.Provider,
			State:                        billingattempt.BornState(limit.Reserved()),
			StateChangedAt:               now,
			CreatedAt:                    now,
			UpdatedAt:                    now,
		}
		if err := attempt.Validate(); err != nil {
			return fmt.Errorf("attempt is not well formed: %w", err)
		}
		return c.attempts.Insert(txCtx, attempt)
	})

	if errors.Is(err, errLimitRefused) {
		return nil, limit, nil
	}
	if err != nil {
		return nil, limit, fmt.Errorf("billingadmission: open attempt: %w", err)
	}
	return attempt, limit, nil
}

var errLimitRefused = errors.New("billingadmission: usage limit refused the reservation")

func (c *Coordinator) admitWithoutHold(ctx context.Context, a *billingattempt.Attempt) error {
	if _, err := c.attempts.Apply(ctx, billingattempt.Transition{
		ExecutionID: a.ExecutionID,
		From: []billingcontract.AttemptState{
			billingcontract.AttemptCreated, billingcontract.AttemptLimitReserved,
		},
		To: billingcontract.AttemptAdmitted,
	}); err != nil {
		return err
	}
	a.State = billingcontract.AttemptAdmitted
	return nil
}

var ErrAlreadyDispatching = errors.New(
	"billingadmission: another caller already committed DISPATCHING; only the caller that " +
		"applied the transition may issue the provider call")

func (c *Coordinator) MarkDispatching(ctx context.Context, a *billingattempt.Attempt) error {
	if a == nil {
		return fmt.Errorf("billingadmission: MarkDispatching needs an attempt")
	}
	now := c.clock.Now()
	staleAfter := now.Add(c.cfg.MaxRequestDuration + c.cfg.ClockSkewAllowance)
	evidenceUntil := now.Add(c.cfg.EvidenceWindow)

	outcome, err := c.attempts.Apply(ctx, billingattempt.Transition{
		ExecutionID:                a.ExecutionID,
		From:                       []billingcontract.AttemptState{billingcontract.AttemptAdmitted},
		To:                         billingcontract.AttemptDispatching,
		StaleAfter:                 &staleAfter,
		RequireNoCompensationClaim: true,
		EvidenceWindowUntil:        &evidenceUntil,
	})
	if err != nil {
		return err
	}
	if outcome != billingattempt.OutcomeApplied {
		return ErrAlreadyDispatching
	}
	a.State = billingcontract.AttemptDispatching
	a.StaleAfter = &staleAfter
	a.EvidenceWindowUntil = &evidenceUntil
	return nil
}

type ProviderContact struct {
	ProviderKey   string
	ProviderModel *string

	RequestID *string

	PricingVersion  string
	PricingSnapshot []byte
}

var (
	ErrProviderCallInFlight = errors.New(
		"billingadmission: this attempt has an unresolved provider interaction; a second " +
			"concurrent one would put two provider calls under one authorization (AT-13)")

	ErrProviderCallResolved = errors.New(
		"billingadmission: this attempt's provider interaction has already resolved; a further " +
			"call is a fallback and must say so, because it needs a NEW request key rather than " +
			"the resolved one")

	ErrProviderCallNotOpenable = errors.New(
		"billingadmission: the attempt's durable state admits no provider call")

	ErrBreakerRefusedProvider = errors.New(
		"billingadmission: the overage circuit breaker refused this provider, and no provider " +
			"call was issued")
)

func (c *Coordinator) OpenProviderCall(ctx context.Context, a *billingattempt.Attempt, plan ProviderPlan) (ProviderRequestKey, error) {
	if a == nil {
		return ProviderRequestKey{}, fmt.Errorf("billingadmission: OpenProviderCall needs an attempt")
	}
	if plan.ProviderKey == "" {
		return ProviderRequestKey{}, fmt.Errorf(
			"billingadmission: a provider plan must name its provider, or the child record cannot " +
				"say who was contacted")
	}
	if err := c.refuseAmbientTransaction(ctx, "OpenProviderCall",
		"the DISPATCHING transition and the provider child would not be durable when this "+
			"returns, so the outbound call would be issued against writes an outer rollback "+
			"can still take away (AT-7)"); err != nil {
		return ProviderRequestKey{}, err
	}
	pricingVersion := plan.PricingVersion
	if pricingVersion == "" {
		pricingVersion = a.PricingVersion
	}

	if c.breaker != nil && a.AdmissionKind == billingcontract.AdmissionCreditAuthorized {
		tripped, err := c.breaker.Tripped(ctx, BreakerKey{
			Producer:       string(a.RouteProducer),
			Provider:       plan.ProviderKey,
			PricingVersion: pricingVersion,
		})
		if err != nil {
			return ProviderRequestKey{}, fmt.Errorf("%w: the overage breaker's state could not "+
				"be established for %s on %s at pricing version %s: %v",
				ErrBreakerRefusedProvider, a.RouteProducer, plan.ProviderKey, pricingVersion, err)
		}
		if tripped {
			return ProviderRequestKey{}, fmt.Errorf(
				"%w: the overage circuit breaker is tripped for %s on %s at pricing version %s "+
					"(AZ-29)", ErrBreakerRefusedProvider, a.RouteProducer, plan.ProviderKey,
				pricingVersion)
		}
	}

	var out ProviderRequestKey
	err := c.uow.Within(ctx, func(txCtx context.Context) error {
		durable, err := c.attempts.Get(txCtx, a.ExecutionID)
		if err != nil {
			return fmt.Errorf("open provider call %s: cannot read the durable state: %w",
				a.ExecutionID, err)
		}
		switch durable.State {
		case billingcontract.AttemptAdmitted,
			billingcontract.AttemptDispatching,
			billingcontract.AttemptProviderAccepted:
		default:
			return fmt.Errorf("%w: attempt %s is durably %s (the caller's copy said %s)",
				ErrProviderCallNotOpenable, a.ExecutionID, durable.State, a.State)
		}
		a.State = durable.State
		a.StaleAfter = durable.StaleAfter
		a.EvidenceWindowUntil = durable.EvidenceWindowUntil

		kids, err := c.providers.ListProviders(txCtx, a.ExecutionID)
		if err != nil {
			return fmt.Errorf("open provider call %s: cannot read the provider children: %w",
				a.ExecutionID, err)
		}
		if inFlight := unresolvedChild(kids); inFlight != nil {
			if plan.Fallback {
				return fmt.Errorf("%w: child %d (%s) has not resolved, so this fallback would be a "+
					"second simultaneous interaction rather than a successor to a finished one",
					ErrProviderCallInFlight, inFlight.ChildSeq, inFlight.ProviderKey)
			}
			claimed, won, err := c.providers.ClaimStaleProviderCall(txCtx,
				billingattempt.ProviderCallClaim{
					ExecutionID: a.ExecutionID,
					ProviderKey: plan.ProviderKey,
					OwnerID:     c.cfg.CompensationOwnerID,
					Now:         c.clock.Now(),
					Lease:       c.cfg.ProviderCallResumeAfter,
				})
			if err != nil {
				return fmt.Errorf("open provider call %s: cannot claim the unresolved provider "+
					"call: %w", a.ExecutionID, err)
			}
			if !won {
				switch {
				case inFlight.ProviderKey != plan.ProviderKey:
					return fmt.Errorf("%w: the unresolved interaction is with %q and this plan "+
						"names %q; resuming would call one provider under another's committed "+
						"identity", ErrProviderCallInFlight, inFlight.ProviderKey, plan.ProviderKey)
				case inFlight.RequestKey == nil:
					return fmt.Errorf("%w: child %d carries no request key, so a retry has no "+
						"identity to present and cannot be made safe against double billing",
						ErrProviderCallInFlight, inFlight.ChildSeq)
				default:
					return fmt.Errorf("%w: child %d (%s) is leased until %s and the caller holding "+
						"it may still be waiting on the response; only that caller may issue the "+
						"call", ErrProviderCallInFlight, inFlight.ChildSeq, inFlight.ProviderKey,
						leaseDescription(inFlight.CallLeaseUntil))
				}
			}
			if claimed == nil || claimed.RequestKey == nil {
				return fmt.Errorf("%w: the claim reported a win but returned no resumable child",
					ErrProviderCallInFlight)
			}
			out = ProviderRequestKey{Key: *claimed.RequestKey, ChildSeq: claimed.ChildSeq}
			c.log.Warn().
				Str("execution_id", a.ExecutionID.String()).
				Int("child_seq", claimed.ChildSeq).
				Dur("child_age", c.clock.Now().Sub(claimed.StartedAt)).
				Msg("took over an abandoned provider call under its committed request key")
			return nil
		}

		firstCall := durable.State == billingcontract.AttemptAdmitted
		switch {
		case plan.Fallback && len(kids) == 0:
			return fmt.Errorf("%w: attempt %s has no provider child, so there is no interaction to "+
				"fall back FROM", ErrProviderCallNotOpenable, a.ExecutionID)
		case plan.Fallback && firstCall:
			return fmt.Errorf("%w: attempt %s is still ADMITTED, so a fallback would skip the "+
				"DISPATCHING transition and issue the outbound call with no durable record that "+
				"it was issued (AT-7)", ErrProviderCallNotOpenable, a.ExecutionID)
		case !plan.Fallback && !firstCall && len(kids) == 0:
			return fmt.Errorf("%w: attempt %s is durably %s with no provider child; the caller "+
				"that applied the transition owns the call", ErrAlreadyDispatching,
				a.ExecutionID, durable.State)
		case !plan.Fallback && !firstCall:
			return fmt.Errorf("%w: attempt %s is durably %s with every child resolved",
				ErrProviderCallResolved, a.ExecutionID, durable.State)
		}

		if firstCall {
			if err := c.markDispatchingTx(txCtx, a); err != nil {
				return err
			}
		}

		requestKey := c.ids.NewUUID()
		startedAt := c.clock.Now()
		leaseUntil := startedAt.Add(c.cfg.ProviderCallResumeAfter)
		owner := c.cfg.CompensationOwnerID
		child := &billingattempt.ProviderAttempt{
			ExecutionID:     a.ExecutionID,
			State:           billingattempt.ProviderDispatching,
			RequestKey:      &requestKey,
			ProviderKey:     plan.ProviderKey,
			ProviderModel:   plan.ProviderModel,
			PricingVersion:  pricingVersion,
			PricingSnapshot: plan.PricingSnapshot,
			CallLeaseUntil:  &leaseUntil,
			CallOwner:       &owner,
			EvidenceKind:    billingcontract.EvidenceUnspecified,
			StartedAt:       startedAt,
		}
		if err := child.Validate(); err != nil {
			return fmt.Errorf("provider child record: %w", err)
		}
		seq, err := c.providers.AppendProvider(txCtx, child)
		if err != nil {
			return fmt.Errorf("append provider child: %w", err)
		}
		out = ProviderRequestKey{Key: requestKey, ChildSeq: seq}
		return nil
	})
	if err != nil {
		return ProviderRequestKey{}, err
	}
	return out, nil
}

func leaseDescription(until *time.Time) string {
	if until == nil {
		return "(no lease recorded)"
	}
	return until.UTC().Format(time.RFC3339Nano)
}

func unresolvedChild(kids []billingattempt.ProviderAttempt) *billingattempt.ProviderAttempt {
	for i := range kids {
		if kids[i].State == billingattempt.ProviderDispatching {
			return &kids[i]
		}
	}
	return nil
}

func (c *Coordinator) markDispatchingTx(ctx context.Context, a *billingattempt.Attempt) error {
	now := c.clock.Now()
	staleAfter := now.Add(c.cfg.MaxRequestDuration + c.cfg.ClockSkewAllowance)
	evidenceUntil := now.Add(c.cfg.EvidenceWindow)

	outcome, err := c.attempts.Apply(ctx, billingattempt.Transition{
		ExecutionID:                a.ExecutionID,
		From:                       []billingcontract.AttemptState{billingcontract.AttemptAdmitted},
		To:                         billingcontract.AttemptDispatching,
		StaleAfter:                 &staleAfter,
		EvidenceWindowUntil:        &evidenceUntil,
		RequireNoCompensationClaim: true,
	})
	if err != nil {
		return err
	}
	if outcome != billingattempt.OutcomeApplied {
		return ErrAlreadyDispatching
	}
	a.State = billingcontract.AttemptDispatching
	a.StaleAfter = &staleAfter
	a.EvidenceWindowUntil = &evidenceUntil
	return nil
}

func (c *Coordinator) MarkProviderAccepted(
	ctx context.Context,
	a *billingattempt.Attempt,
	key ProviderRequestKey,
	contact ProviderContact,
) error {
	if a == nil {
		return fmt.Errorf("billingadmission: MarkProviderAccepted needs an attempt")
	}
	at := c.clock.Now()

	return c.uow.Within(ctx, func(txCtx context.Context) error {
		if _, err := c.attempts.Apply(txCtx, billingattempt.Transition{
			ExecutionID:            a.ExecutionID,
			From:                   []billingcontract.AttemptState{billingcontract.AttemptDispatching},
			To:                     billingcontract.AttemptProviderAccepted,
			ProviderFirstContactAt: &at,
		}); err != nil {
			return err
		}
		if err := c.providers.RecordProviderOutcome(txCtx, billingattempt.ProviderOutcome{
			ExecutionID:       a.ExecutionID,
			ChildSeq:          key.ChildSeq,
			State:             billingattempt.ProviderAccepted,
			ProviderRequestID: contact.RequestID,
			At:                at,
		}); err != nil {
			return fmt.Errorf("record provider acceptance: %w", err)
		}
		if a.State != billingcontract.AttemptProviderAccepted {
			a.State = billingcontract.AttemptProviderAccepted
			a.ProviderFirstContactAt = &at
		}
		return nil
	})
}

func (c *Coordinator) CloseProviderCallFailed(
	ctx context.Context,
	a *billingattempt.Attempt,
	key ProviderRequestKey,
	cause error,
) error {
	if a == nil {
		return nil
	}
	reason := ""
	if cause != nil {
		reason = cause.Error()
	}
	return c.providers.RecordProviderOutcome(ctx, billingattempt.ProviderOutcome{
		ExecutionID: a.ExecutionID,
		ChildSeq:    key.ChildSeq,
		State:       billingattempt.ProviderFailed,
		Outcome:     truncateOutcome(reason),
		At:          c.clock.Now(),
	})
}

const maxOutcomeBytes = 32

func truncateOutcome(s string) string {
	if len(s) <= maxOutcomeBytes {
		return s
	}
	return s[:maxOutcomeBytes]
}

func (c *Coordinator) AbandonBeforeDispatch(ctx context.Context, a *billingattempt.Attempt, limit LimitReservation, reason string) error {
	if a == nil {
		return nil
	}
	if a.State.IsTerminal() {
		return fmt.Errorf("billingadmission: attempt %s is %s (terminal) and needs no "+
			"compensation (AT-I1)", a.ExecutionID, a.State)
	}
	if a.ProviderContactPossible() {
		return fmt.Errorf("billingadmission: attempt %s is at %s, where non-contact is not "+
			"provable; AT-8 gives no path to CANCELLED and the hold must be stranded instead",
			a.ExecutionID, a.State)
	}
	return c.compensateErr(ctx, a, limit, reason)
}

func (c *Coordinator) StrandAfterDispatch(ctx context.Context, a *billingattempt.Attempt, reason string) error {
	if a == nil {
		return nil
	}
	if err := c.refuseAmbientTransaction(ctx, "StrandAfterDispatch",
		"billing would raise the alarm and an outer rollback would discard the UNCERTAIN "+
			"transition that records the obligation, leaving a stranded hold core cannot see"); err != nil {
		return err
	}
	if a.State.IsTerminal() {
		return fmt.Errorf("billingadmission: attempt %s is %s (terminal); its outcome is already "+
			"recorded and stranding it would alarm on a closed record (AT-I1)",
			a.ExecutionID, a.State)
	}
	if !a.ProviderContactPossible() {
		return fmt.Errorf("billingadmission: attempt %s is at %s, where non-contact IS provable; "+
			"stranding it would retain a hold that should be cancelled", a.ExecutionID, a.State)
	}
	strandPending := false
	if a.HoldsAuthorization() {
		if err := c.billing.Strand(ctx, StrandRequest{
			ChargeEventID:  *a.ChargeEventID,
			Reason:         reason,
			OperationEpoch: a.CreatedAt,
			OpID:           c.ids.NewUUID(),
		}); err != nil {
			strandPending = true
			c.log.Warn().Err(err).
				Str("execution_id", a.ExecutionID.String()).
				Msg("strand call failed; marking the attempt UNCERTAIN with the strand obligation " +
					"recorded for retry")
		}
	}
	from := []billingcontract.AttemptState{
		billingcontract.AttemptDispatching,
		billingcontract.AttemptProviderAccepted,
		billingcontract.AttemptSettling,
	}
	next := c.clock.Now().Add(c.backoff(a.CompensationAttempts))
	transition := billingattempt.Transition{
		ExecutionID:      a.ExecutionID,
		From:             from,
		To:               billingcontract.AttemptUncertain,
		LastError:        reason,
		SetStrandPending: strandPending,
	}
	if strandPending {
		transition.CompensationNextAt = &next
	}
	if _, err := c.attempts.Apply(ctx, transition); err != nil {
		return err
	}
	a.State = billingcontract.AttemptUncertain
	a.StrandPending = strandPending
	return nil
}

func (c *Coordinator) RetryStrand(ctx context.Context, a *billingattempt.Attempt) error {
	if a == nil || !a.StrandPending {
		return nil
	}
	if !a.HoldsAuthorization() {
		if err := c.attempts.DischargeStrandObligation(ctx, a.ExecutionID); err != nil {
			return err
		}
		a.StrandPending = false
		return nil
	}
	if err := c.billing.Strand(ctx, StrandRequest{
		ChargeEventID:  *a.ChargeEventID,
		Reason:         "retrying an unacknowledged strand",
		OperationEpoch: a.CreatedAt,
		OpID:           c.ids.NewUUID(),
	}); err != nil {
		next := c.clock.Now().Add(c.backoff(a.CompensationAttempts))
		if recErr := c.attempts.RecordCompensationFailure(
			ctx, a.ExecutionID, fmt.Sprintf("strand retry failed: %v", err), next); recErr != nil {
			return errors.Join(err, recErr)
		}
		return err
	}
	if err := c.attempts.DischargeStrandObligation(ctx, a.ExecutionID); err != nil {
		return err
	}
	a.StrandPending = false
	return nil
}

func (c *Coordinator) compensate(ctx context.Context, a *billingattempt.Attempt, limit LimitReservation, reason string) {
	if err := c.compensateErr(ctx, a, limit, reason); err != nil {
		c.log.Error().Err(err).
			Str("execution_id", a.ExecutionID.String()).
			Str("reason", reason).
			Msg("compensation incomplete; the attempt is left non-terminal for the reaper")
	}
}

func (c *Coordinator) compensateErr(ctx context.Context, a *billingattempt.Attempt, limit LimitReservation, reason string) error {
	if err := c.refuseAmbientTransaction(ctx, "compensation",
		"the compensation claim would not be committed before the external Cancel, so a "+
			"dispatcher could still win ADMITTED -> DISPATCHING after the hold was released"); err != nil {
		return err
	}

	claimedFrom := a.State
	durable, claimed, err := c.attempts.ClaimOneForCompensation(ctx, a.ExecutionID,
		billingattempt.AttemptClaim{
			OwnerID: c.cfg.CompensationOwnerID,
			Now:     c.clock.Now(),
			Lease:   c.cfg.CompensationClaimLease,
		})
	switch {
	case errors.Is(err, billingattempt.ErrNotFound):
		return nil
	case err != nil:
		return fmt.Errorf("compensate %s: cannot claim the attempt or read its durable state: %w",
			a.ExecutionID, err)
	}

	if durable == nil {
		return fmt.Errorf("compensate %s: the repository returned neither a claim nor a "+
			"durable row, so there is no state to decide from", a.ExecutionID)
	}
	if !claimed {
		a.State = durable.State
		switch {
		case durable.State.IsTerminal():
			return nil
		case durable.State.ProviderContactPossible():
			return fmt.Errorf("billingadmission: attempt %s is durably at %s; AT-8 gives no "+
				"cancellation path past DISPATCHING, so the hold must be stranded rather than "+
				"released (the in-memory copy said %s)", a.ExecutionID, durable.State, claimedFrom)
		default:
			return fmt.Errorf("billingadmission: attempt %s is durably at %s, which the "+
				"compensation claim should have granted; refusing to cancel without a claim",
				a.ExecutionID, durable.State)
		}
	}

	a.State = durable.State
	var problems []error

	if durable.HoldsAuthorization() {
		if err := c.billing.Cancel(ctx, CancelRequest{
			ChargeEventID:   *durable.ChargeEventID,
			Reason:          reason,
			NonContactProof: fmt.Sprintf("attempt never left %s; the provider call was never issued", a.State),
			OperationEpoch:  durable.CreatedAt,
			OpID:            c.ids.NewUUID(),
		}); err != nil {
			problems = append(problems, fmt.Errorf("cancel authorization: %w", err))
		}
	}

	groupID := limit.GroupID
	if groupID == nil {
		groupID = durable.UsageLimitReservationGroupID
	}
	if groupID != nil && *groupID != "" {
		if err := c.limits.Cancel(ctx, *groupID); err != nil {
			problems = append(problems, fmt.Errorf("cancel usage-limit reservation: %w", err))
		}
	}

	if len(problems) > 0 {
		err := errors.Join(problems...)
		next := c.clock.Now().Add(c.backoff(durable.CompensationAttempts))
		if recErr := c.attempts.RecordCompensationFailure(ctx, a.ExecutionID, err.Error(), next); recErr != nil {
			return errors.Join(err, recErr)
		}
		return err
	}

	if _, err := c.attempts.Apply(ctx, billingattempt.Transition{
		ExecutionID: a.ExecutionID,
		From: []billingcontract.AttemptState{
			billingcontract.AttemptCreated,
			billingcontract.AttemptLimitReserved,
			billingcontract.AttemptAdmitted,
		},
		To:                billingcontract.AttemptCancelled,
		LastError:         reason,
		ClearCompensation: true,
	}); err != nil {
		return fmt.Errorf("mark cancelled: %w", err)
	}
	a.State = billingcontract.AttemptCancelled
	return nil
}

func (c *Coordinator) backoff(attempts int) time.Duration {
	d := c.cfg.CompensationBackoffBase
	for i := 0; i < attempts && d < c.cfg.CompensationBackoffMax; i++ {
		d *= 2
	}
	if d > c.cfg.CompensationBackoffMax {
		d = c.cfg.CompensationBackoffMax
	}
	return d
}
