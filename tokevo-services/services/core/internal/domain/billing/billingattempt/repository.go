package billingattempt

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"tokevo/contract/billingcontract"
)

type TransitionOutcome string

const (
	OutcomeApplied TransitionOutcome = "applied"

	OutcomeAlreadyAtTarget TransitionOutcome = "already_at_target"
)

type Transition struct {
	ExecutionID uuid.UUID

	From []billingcontract.AttemptState

	To billingcontract.AttemptState

	HeldFenceToken *int64

	SetFenceToken *int64

	AuthorizedAmount *decimal.Decimal

	StaleAfter          *time.Time
	EvidenceWindowUntil *time.Time

	ProviderFirstContactAt *time.Time

	LastError string

	RequireNoCompensationClaim bool

	SetStrandPending bool

	CompensationNextAt *time.Time

	ClearCompensation bool
}

func (t Transition) Validate() error {
	if t.ExecutionID == uuid.Nil {
		return fmt.Errorf("%w: execution_id is required", ErrIllegalTransition)
	}
	if len(t.From) == 0 {
		return fmt.Errorf("%w: a transition must name the states it is legal from — an "+
			"unconditional UPDATE is how a terminal attempt gets reopened", ErrIllegalTransition)
	}
	for _, from := range t.From {
		if _, ok := billingcontract.AllowAttemptTransition(from, t.To); !ok {
			return fmt.Errorf("%w: %s -> %s is not in billingcontract.AttemptTransitions()",
				ErrIllegalTransition, from, t.To)
		}
	}
	if t.AuthorizedAmount != nil && t.To != billingcontract.AttemptAdmitted {
		return fmt.Errorf("%w: authorized_amount is frozen at admission, so it may only be "+
			"written on the edge into ADMITTED (AT-12)", ErrIllegalTransition)
	}
	if t.ProviderFirstContactAt != nil && t.To != billingcontract.AttemptProviderAccepted {
		return fmt.Errorf("%w: provider_first_contact_at belongs to the PROVIDER_ACCEPTED edge",
			ErrIllegalTransition)
	}
	if t.SetStrandPending && t.To != billingcontract.AttemptUncertain {
		return fmt.Errorf("%w: a strand obligation is only owed on the edge into UNCERTAIN",
			ErrIllegalTransition)
	}
	if t.SetFenceToken != nil {
		if t.To != billingcontract.AttemptSettled {
			return fmt.Errorf("%w: the settlement fence is raised as part of committing a "+
				"resolution, so it may only move on the edge into SETTLED (AT-19a)",
				ErrIllegalTransition)
		}
		if t.HeldFenceToken == nil {
			return fmt.Errorf("%w: raising the fence without holding one is not a "+
				"compare-and-set; a writer that cannot name the token it holds cannot carry it "+
				"in the resolution envelope either (AT-25)", ErrIllegalTransition)
		}
		if *t.SetFenceToken <= *t.HeldFenceToken {
			return fmt.Errorf("%w: the settlement fence must strictly increase (%d -> %d) (AT-23)",
				ErrIllegalTransition, *t.HeldFenceToken, *t.SetFenceToken)
		}
	}
	return nil
}

type CompensationClaim struct {
	OwnerID string

	Now time.Time

	Lease time.Duration

	MinAge time.Duration

	Limit int
}

func (c CompensationClaim) Validate() error {
	if c.OwnerID == "" {
		return fmt.Errorf("a compensation claim must name its owner, or a stuck claim cannot be traced")
	}
	if c.Lease <= 0 {
		return fmt.Errorf("a compensation claim needs a positive lease, or it is not exclusive at all")
	}
	if c.MinAge <= 0 {
		return fmt.Errorf("a compensation claim needs a positive minimum age: with none, the reaper " +
			"treats every live in-flight admission as abandoned and races the dispatcher")
	}
	return nil
}

type AttemptClaim struct {
	OwnerID string

	Now time.Time

	Lease time.Duration
}

func (c AttemptClaim) Validate() error {
	if c.OwnerID == "" {
		return fmt.Errorf("a compensation claim must name its owner, or a stuck claim cannot be traced")
	}
	if c.Lease <= 0 {
		return fmt.Errorf("a compensation claim needs a positive lease, or the next reaper pass " +
			"would pick up an attempt this one is still compensating")
	}
	return nil
}

type FenceClaim struct {
	ExecutionID uuid.UUID
	NewToken    int64
	OwnerID     string
	LeaseUntil  time.Time
	Now         time.Time
}

func (c FenceClaim) Validate() error {
	if c.ExecutionID == uuid.Nil {
		return fmt.Errorf("fence claim needs an execution_id")
	}
	if c.NewToken <= 0 {
		return fmt.Errorf("fence token must be positive: zero is the never-claimed value and " +
			"a resolution carrying it would fail AT-19's fence requirement")
	}
	if c.OwnerID == "" {
		return fmt.Errorf("a fence claim must name its owner, or a stuck lease cannot be traced " +
			"to a worker")
	}
	if !c.LeaseUntil.After(c.Now) {
		return fmt.Errorf("a lease that has already expired claims nothing")
	}
	return nil
}

type Repository interface {
	Insert(ctx context.Context, a *Attempt) error

	Get(ctx context.Context, executionID uuid.UUID) (*Attempt, error)

	Apply(ctx context.Context, t Transition) (TransitionOutcome, error)

	ClaimFence(ctx context.Context, c FenceClaim) (bool, error)

	ClaimForCompensation(ctx context.Context, c CompensationClaim) ([]Attempt, error)

	ClaimOneForCompensation(ctx context.Context, executionID uuid.UUID, c AttemptClaim) (*Attempt, bool, error)

	ClaimStrandRetries(ctx context.Context, c CompensationClaim) ([]Attempt, error)

	DischargeStrandObligation(ctx context.Context, executionID uuid.UUID) error

	ListStale(ctx context.Context, now time.Time, limit int) ([]Attempt, error)

	ListFinalizable(ctx context.Context, now time.Time, limit int) ([]Attempt, error)

	CountUncertain(ctx context.Context) (int64, error)

	CountUnfinished(ctx context.Context) (int64, error)

	RecordCompensationFailure(ctx context.Context, executionID uuid.UUID, reason string, nextAttemptAt time.Time) error
}

type UnitOfWork interface {
	Within(ctx context.Context, fn func(ctx context.Context) error) error

	InTransaction(ctx context.Context) bool
}
