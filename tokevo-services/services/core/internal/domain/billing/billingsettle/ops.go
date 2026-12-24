package billingsettle

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/rs/zerolog"

	"tokevo/core/internal/domain/billing/billingattempt"
	"tokevo/core/internal/domain/billing/billingcharge"
)

var (
	ErrRepairInvalid = errors.New("billingsettle: the repair command is not valid")

	ErrRepairNotFound = errors.New("billingsettle: there is no resolution envelope to repair")

	ErrRepairConflict = errors.New("billingsettle: the envelope's state does not permit this repair")
)

type RepairAction string

const (
	RepairRedrive RepairAction = "redrive"

	RepairDeadLetter RepairAction = "dead_letter"

	RepairRequeueFromDLQ RepairAction = "requeue_from_dlq"
)

type RepairCommand struct {
	ExecutionID uuid.UUID
	Action      RepairAction

	Actor string

	Reason string
}

func (c RepairCommand) Validate() error {
	if c.ExecutionID == uuid.Nil {
		return fmt.Errorf("%w: a repair needs the execution id it acts on", ErrRepairInvalid)
	}
	switch c.Action {
	case RepairRedrive, RepairDeadLetter, RepairRequeueFromDLQ:
	default:
		return fmt.Errorf("%w: %q is not a repair action; the set is closed so an "+
			"audit row can never describe something the code cannot do", ErrRepairInvalid, c.Action)
	}
	if strings.TrimSpace(c.Actor) == "" {
		return fmt.Errorf("%w: a repair must name its actor; an unattributed money "+
			"movement is one nobody owns", ErrRepairInvalid)
	}
	if strings.TrimSpace(c.Reason) == "" {
		return fmt.Errorf("%w: a repair must state a reason; the audit exists to be "+
			"read by the next person, and \"redriven\" tells them nothing", ErrRepairInvalid)
	}
	return nil
}

type RepairAudit struct {
	ExecutionID uuid.UUID
	Action      RepairAction
	Actor       string
	Reason      string
	BeforeState []byte
	CreatedAt   time.Time
}

type RepairRepository interface {
	Audit(ctx context.Context, a RepairAudit) error
}

type Ops struct {
	outbox  billingcharge.Repository
	repairs RepairRepository
	uow     billingattempt.UnitOfWork
	clock   Clock
	log     zerolog.Logger
}

func NewOps(outbox billingcharge.Repository, repairs RepairRepository,
	uow billingattempt.UnitOfWork, clock Clock, log zerolog.Logger) *Ops {
	return &Ops{
		outbox: outbox, repairs: repairs, uow: uow, clock: clock,
		log: log.With().Str("component", "billing-settlement-ops").Logger(),
	}
}

func (o *Ops) Repair(ctx context.Context, cmd RepairCommand) error {
	if err := cmd.Validate(); err != nil {
		return err
	}
	row, err := o.outbox.Get(ctx, cmd.ExecutionID)
	if err != nil {
		return fmt.Errorf("billingsettle: read the envelope for %s: %w", cmd.ExecutionID, err)
	}
	if row == nil {
		return fmt.Errorf(
			"%w: no envelope exists for %s; an attempt with no envelope is a settlement "+
				"problem rather than a delivery one, and the reconciler reports it as AT-I11",
			ErrRepairNotFound, cmd.ExecutionID)
	}
	if row.DispatchedAt != nil {
		return fmt.Errorf(
			"%w: the resolution for %s was delivered at %s; a delivered resolution is "+
				"terminal and re-sending it is not a repair", ErrRepairConflict,
			cmd.ExecutionID, row.DispatchedAt)
	}

	now := o.clock.Now()
	return o.uow.Within(ctx, func(txCtx context.Context) error {
		fresh, err := o.outbox.Get(txCtx, cmd.ExecutionID)
		if err != nil {
			return fmt.Errorf("billingsettle: re-read the envelope for the audit: %w", err)
		}
		if fresh == nil {
			return fmt.Errorf(
				"%w: the envelope for %s vanished between the pre-flight read and the "+
					"repair transaction", ErrRepairConflict, cmd.ExecutionID)
		}
		before, err := snapshotEnvelope(fresh)
		if err != nil {
			return err
		}
		if err := o.repairs.Audit(txCtx, RepairAudit{
			ExecutionID: cmd.ExecutionID,
			Action:      cmd.Action,
			Actor:       cmd.Actor,
			Reason:      cmd.Reason,
			BeforeState: before,
			CreatedAt:   now,
		}); err != nil {
			return fmt.Errorf("billingsettle: write the repair audit: %w", err)
		}

		switch cmd.Action {
		case RepairRedrive, RepairRequeueFromDLQ:
			if row.DeadLetteredAt == nil {
				return fmt.Errorf(
					"%w: the envelope for %s is not dead-lettered, so it is already in the "+
						"queue; redriving a live row would only reset its backoff",
					ErrRepairConflict, cmd.ExecutionID)
			}
			ok, err := o.outbox.Requeue(txCtx, cmd.ExecutionID, now)
			if err != nil {
				return fmt.Errorf("billingsettle: requeue %s: %w", cmd.ExecutionID, err)
			}
			if !ok {
				return fmt.Errorf(
					"%w: the envelope for %s was not requeued; it changed under the repair",
					ErrRepairConflict, cmd.ExecutionID)
			}
		case RepairDeadLetter:
			if row.DeadLetteredAt != nil {
				return fmt.Errorf("%w: the envelope for %s is already dead-lettered",
					ErrRepairConflict, cmd.ExecutionID)
			}
			ok, err := o.outbox.DeadLetter(txCtx, cmd.ExecutionID, row.ClaimGeneration,
				"parked by "+cmd.Actor+": "+cmd.Reason, now)
			if err != nil {
				return fmt.Errorf("billingsettle: dead-letter %s: %w", cmd.ExecutionID, err)
			}
			if !ok {
				return fmt.Errorf(
					"%w: the envelope for %s was not parked; a dispatcher holds a newer "+
						"claim on it", ErrRepairConflict, cmd.ExecutionID)
			}
		}
		o.log.Warn().
			Str("event", RepairEvent).
			Str("execution_id", cmd.ExecutionID.String()).
			Str("action", string(cmd.Action)).
			Str("actor", cmd.Actor).
			Str("reason", cmd.Reason).
			Msg("an operator repaired a settlement resolution's delivery state")
		return nil
	})
}

const RepairEvent = "billing_settlement_repaired"

func snapshotEnvelope(row *billingcharge.Row) ([]byte, error) {
	b, err := json.Marshal(map[string]any{
		"attempts":           row.Attempts,
		"next_attempt_at":    row.NextAttemptAt,
		"last_error":         row.LastError,
		"dead_lettered_at":   row.DeadLetteredAt,
		"dead_letter_reason": row.DeadLetterReason,
		"claim_generation":   row.ClaimGeneration,
	})
	if err != nil {
		return nil, fmt.Errorf("billingsettle: snapshot the envelope state for the audit: %w", err)
	}
	return b, nil
}
