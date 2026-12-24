package billingadmission

import (
	"context"
	"fmt"
	"time"

	"tokevo/contract/billingcontract"
	"tokevo/core/internal/domain/billing/billingattempt"
)

type RecoveryOp string

const (
	RecoveryNone RecoveryOp = "none"

	RecoveryCancel RecoveryOp = "cancel"

	RecoveryStrand RecoveryOp = "strand"

	RecoveryFinalize RecoveryOp = "finalize"
)

type Recovery struct {
	Op RecoveryOp

	Target billingcontract.AttemptState

	Why string
}

func RecoveryFor(a *billingattempt.Attempt, now time.Time) (Recovery, error) {
	if a == nil {
		return Recovery{}, fmt.Errorf("billingadmission: RecoveryFor needs an attempt")
	}

	stale := a.StaleAfter != nil && !now.Before(*a.StaleAfter)

	switch a.State {
	case billingcontract.AttemptSettled, billingcontract.AttemptCancelled:
		return Recovery{Op: RecoveryNone, Why: "terminal"}, nil

	case billingcontract.AttemptCreated,
		billingcontract.AttemptLimitReserved,
		billingcontract.AttemptAdmitted:
		return Recovery{
			Op:     RecoveryCancel,
			Target: billingcontract.AttemptCancelled,
			Why: fmt.Sprintf("attempt never left %s, so the provider call was never issued "+
				"(AT-8: non-contact is structural here)", a.State),
		}, nil

	case billingcontract.AttemptDispatching:
		if !stale {
			return Recovery{Op: RecoveryNone, Why: "in flight; the deadline has not passed"}, nil
		}
		return Recovery{
			Op:     RecoveryStrand,
			Target: billingcontract.AttemptUncertain,
			Why: "stale at DISPATCHING: non-contact is no longer provable, so the hold is " +
				"retained and the outcome resolved from evidence (AT-8, AT-32 K4/K5)",
		}, nil

	case billingcontract.AttemptProviderAccepted:
		if stale {
			return Recovery{
				Op:     RecoveryStrand,
				Target: billingcontract.AttemptUncertain,
				Why: "stale at PROVIDER_ACCEPTED past its AT-9 deadline: the hold is retained " +
					"and an alarm raised, and the finalizer still resolves it from the child " +
					"evidence (AT-9, AT-32a, AT-32 K15-PROVIDER_ACCEPTED)",
			}, nil
		}
		return Recovery{
			Op: RecoveryFinalize,
			Why: "at PROVIDER_ACCEPTED there is provider evidence to query; a fenced finalizer " +
				"resolves it (AT-23, AT-26)",
		}, nil

	case billingcontract.AttemptSettling:
		return Recovery{
			Op: RecoveryFinalize,
			Why: "SETTLING is owned by a fence holder; recovery is the next finalizer claiming a " +
				"higher token once the lease expires, not an outside write (AT-23a, AT-32 K11)",
		}, nil

	case billingcontract.AttemptUncertain:
		return Recovery{
			Op: RecoveryFinalize,
			Why: "UNCERTAIN resolves exactly once within the evidence window, and only ever " +
				"to SETTLED (AT-10, AT-34)",
		}, nil

	default:
		return Recovery{}, fmt.Errorf(
			"billingadmission: no recovery defined for attempt state %q; the state machine and "+
				"the reaper have diverged (AT-33)", a.State)
	}
}

type Reaper struct {
	coordinator *Coordinator
	batch       int

	ownerID string

	claimLease time.Duration

	minAge time.Duration
}

func NewReaper(c *Coordinator, batch int, ownerID string, claimLease, minAge time.Duration) *Reaper {
	if batch <= 0 {
		batch = 100
	}
	if ownerID == "" {
		ownerID = "billing-reaper"
	}
	if claimLease <= 0 {
		claimLease = 2 * time.Minute
	}
	if minAge <= 0 {
		minAge = c.cfg.MaxRequestDuration + c.cfg.ClockSkewAllowance
	}
	return &Reaper{coordinator: c, batch: batch, ownerID: ownerID, claimLease: claimLease, minAge: minAge}
}

func (r *Reaper) claim(now time.Time) billingattempt.CompensationClaim {
	return billingattempt.CompensationClaim{
		OwnerID: r.ownerID,
		Now:     now,
		Lease:   r.claimLease,
		MinAge:  r.minAge,
		Limit:   r.batch,
	}
}

type SweepResult struct {
	Cancelled int
	Stranded  int
	Skipped   int
	Failed    int

	StrandsRetried int

	Uncertain int64
}

func (r *Reaper) Sweep(ctx context.Context) (SweepResult, error) {
	var out SweepResult
	now := r.coordinator.clock.Now()

	pending, err := r.coordinator.attempts.ClaimForCompensation(ctx, r.claim(now))
	if err != nil {
		return out, fmt.Errorf("billingadmission: claim attempts for compensation: %w", err)
	}
	for i := range pending {
		a := &pending[i]
		rec, err := RecoveryFor(a, now)
		if err != nil {
			out.Failed++
			r.coordinator.log.Error().Err(err).Str("execution_id", a.ExecutionID.String()).
				Msg("reaper cannot derive a recovery; leaving the attempt untouched")
			continue
		}
		if rec.Op != RecoveryCancel {
			out.Skipped++
			continue
		}
		limit := LimitReservation{GroupID: a.UsageLimitReservationGroupID, Allowed: true}
		if err := r.coordinator.compensateErr(ctx, a, limit, rec.Why); err != nil {
			out.Failed++
			continue
		}
		out.Cancelled++
	}

	stale, err := r.coordinator.attempts.ListStale(ctx, now, r.batch)
	if err != nil {
		return out, fmt.Errorf("billingadmission: list stale attempts: %w", err)
	}
	for i := range stale {
		a := &stale[i]
		rec, err := RecoveryFor(a, now)
		if err != nil {
			out.Failed++
			continue
		}
		switch rec.Op {
		case RecoveryStrand:
			if err := r.coordinator.StrandAfterDispatch(ctx, a, rec.Why); err != nil {
				out.Failed++
				r.coordinator.log.Error().Err(err).Str("execution_id", a.ExecutionID.String()).
					Msg("could not strand a stale attempt")
				continue
			}
			out.Stranded++
		case RecoveryFinalize:
			out.Skipped++
		default:
			out.Skipped++
		}
	}

	strandRetries, err := r.coordinator.attempts.ClaimStrandRetries(ctx, r.claim(now))
	if err != nil {
		return out, fmt.Errorf("billingadmission: claim strand retries: %w", err)
	}
	for i := range strandRetries {
		a := &strandRetries[i]
		if err := r.coordinator.RetryStrand(ctx, a); err != nil {
			out.Failed++
			r.coordinator.log.Warn().Err(err).
				Str("execution_id", a.ExecutionID.String()).
				Msg("strand retry failed; billing still has no alarm on this hold")
			continue
		}
		out.StrandsRetried++
	}

	if n, err := r.coordinator.attempts.CountUncertain(ctx); err != nil {
		r.coordinator.log.Warn().Err(err).Msg("could not read the UNCERTAIN backlog")
	} else {
		out.Uncertain = n
	}

	return out, nil
}
