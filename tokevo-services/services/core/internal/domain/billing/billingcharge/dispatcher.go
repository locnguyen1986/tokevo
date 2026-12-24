package billingcharge

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/rs/zerolog"
)

type Resolver interface {
	Resolve(ctx context.Context, e Envelope) error
}

type PermanentRefusal interface {
	error
	Permanent() bool
}

func permanent(err error) bool {
	var p PermanentRefusal
	return errors.As(err, &p) && p.Permanent()
}

type DeliveryGate interface {
	DeliveryEnabled() bool
}

type Repository interface {
	Append(ctx context.Context, row Row) error

	ClaimBatch(ctx context.Context, owner string, now, until time.Time, limit int) ([]Row, error)

	MarkDelivered(ctx context.Context, executionID uuid.UUID, generation int64, at time.Time) (bool, error)

	RecordFailure(ctx context.Context, executionID uuid.UUID, generation int64,
		reason string, nextAttemptAt time.Time) (bool, error)

	DeadLetter(ctx context.Context, executionID uuid.UUID, generation int64,
		reason string, at time.Time) (bool, error)

	Get(ctx context.Context, executionID uuid.UUID) (*Row, error)

	Requeue(ctx context.Context, executionID uuid.UUID, at time.Time) (bool, error)

	PendingCount(ctx context.Context) (int64, error)
	OldestPendingAge(ctx context.Context, now time.Time) (time.Duration, error)
	DeadLetterCount(ctx context.Context) (int64, error)
}

type DispatcherConfig struct {
	Batch       int
	ClaimLease  time.Duration
	BackoffBase time.Duration
	BackoffMax  time.Duration
	MaxAttempts int
}

func (c DispatcherConfig) withDefaults() DispatcherConfig {
	if c.Batch <= 0 {
		c.Batch = 50
	}
	if c.ClaimLease <= 0 {
		c.ClaimLease = 2 * time.Minute
	}
	if c.BackoffBase <= 0 {
		c.BackoffBase = 5 * time.Second
	}
	if c.BackoffMax <= 0 {
		c.BackoffMax = 10 * time.Minute
	}
	if c.MaxAttempts <= 0 {
		c.MaxAttempts = 12
	}
	return c
}

type Dispatcher struct {
	repo     Repository
	resolver Resolver
	gate     DeliveryGate
	clock    Clock
	owner    string
	cfg      DispatcherConfig
	log      zerolog.Logger
}

type Clock interface{ Now() time.Time }

func NewDispatcher(repo Repository, resolver Resolver, gate DeliveryGate, clock Clock,
	owner string, cfg DispatcherConfig, log zerolog.Logger) *Dispatcher {
	if owner == "" {
		owner = "billing-charge-dispatcher"
	}
	return &Dispatcher{
		repo: repo, resolver: resolver, gate: gate, clock: clock,
		owner: owner, cfg: cfg.withDefaults(),
		log: log.With().Str("component", "billing-charge-dispatcher").Logger(),
	}
}

const (
	UnknownCount int64 = -1

	UnknownAge = -time.Second
)

const BacklogUnreadableEvent = "billing_charge_outbox_backlog_unreadable"

type DispatchResult struct {
	Skipped bool

	Delivered    int
	Deferred     int
	DeadLettered int

	Pending       int64
	OldestPending time.Duration
	DLQDepth      int64
}

func unknownBacklog() DispatchResult {
	return DispatchResult{
		Pending:       UnknownCount,
		OldestPending: UnknownAge,
		DLQDepth:      UnknownCount,
	}
}

func (d *Dispatcher) DispatchPending(ctx context.Context) (DispatchResult, error) {
	out := unknownBacklog()
	if d == nil || d.repo == nil {
		return out, nil
	}
	if d.gate == nil || !d.gate.DeliveryEnabled() {
		out.Skipped = true
		d.observe(ctx, &out)
		return out, nil
	}
	if d.resolver == nil {
		return out, fmt.Errorf("billingcharge: delivery is enabled but no resolver is configured")
	}

	now := d.clock.Now()
	rows, err := d.repo.ClaimBatch(ctx, d.owner, now, now.Add(d.cfg.ClaimLease), d.cfg.Batch)
	if err != nil {
		return out, fmt.Errorf("billingcharge: claim a dispatch batch: %w", err)
	}

	for i := range rows {
		row := rows[i]
		d.deliverOne(ctx, row, &out)
	}
	d.observe(ctx, &out)
	return out, nil
}

func (d *Dispatcher) deliverOne(ctx context.Context, row Row, out *DispatchResult) {
	if err := row.Validate(); err != nil {
		d.park(ctx, row, "the stored envelope is not dispatchable: "+err.Error(), out)
		return
	}

	sendErr := d.resolver.Resolve(ctx, row.Envelope)
	now := d.clock.Now()

	if sendErr == nil {
		ok, err := d.repo.MarkDelivered(ctx, row.ExecutionID, row.ClaimGeneration, now)
		if err != nil {
			d.log.Error().Err(err).Str("execution_id", row.ExecutionID.String()).
				Msg("billing accepted the resolution and core could not record it; the next pass " +
					"redelivers, which billing answers with the stored result (AZ-12)")
			return
		}
		if !ok {
			d.log.Warn().Str("execution_id", row.ExecutionID.String()).
				Int64("held_generation", row.ClaimGeneration).
				Msg("the dispatch claim was taken over mid-send; not recording a delivery this " +
					"worker cannot prove")
			return
		}
		out.Delivered++
		return
	}

	if permanent(sendErr) {
		d.park(ctx, row, "billing refused the resolution permanently: "+sendErr.Error(), out)
		return
	}
	if row.Attempts+1 >= d.cfg.MaxAttempts {
		d.park(ctx, row, fmt.Sprintf(
			"delivery failed %d times; last error: %v", row.Attempts+1, sendErr), out)
		return
	}

	next := now.Add(d.backoff(row.Attempts))
	ok, err := d.repo.RecordFailure(ctx, row.ExecutionID, row.ClaimGeneration, sendErr.Error(), next)
	if err != nil {
		d.log.Error().Err(err).Str("execution_id", row.ExecutionID.String()).
			Msg("could not record a delivery failure; the claim will expire and the row is retried")
		return
	}
	if !ok {
		return
	}
	out.Deferred++
	d.log.Warn().Err(sendErr).
		Str("execution_id", row.ExecutionID.String()).
		Str("resolution", string(row.Resolution)).
		Int("attempts", row.Attempts+1).
		Time("next_attempt_at", next).
		Msg("billing resolution deferred")
}

func (d *Dispatcher) park(ctx context.Context, row Row, reason string, out *DispatchResult) {
	ok, err := d.repo.DeadLetter(ctx, row.ExecutionID, row.ClaimGeneration, reason, d.clock.Now())
	if err != nil {
		d.log.Error().Err(err).Str("execution_id", row.ExecutionID.String()).
			Msg("could not dead-letter an undeliverable resolution")
		return
	}
	if !ok {
		return
	}
	out.DeadLettered++
	d.log.Error().
		Str("event", DeadLetterEvent).
		Str("alert", "page").
		Str("execution_id", row.ExecutionID.String()).
		Str("charge_event_id", row.ChargeEventID.String()).
		Str("billing_subject_id", row.BillingSubjectID).
		Str("resolution", string(row.Resolution)).
		Int("attempts", row.Attempts).
		Str("reason", reason).
		Msg("a settlement resolution could not be delivered and has been dead-lettered; the " +
			"customer's hold is still standing on the billing side until an operator redrives it")
}

const DeadLetterEvent = "billing_charge_outbox_dead_lettered"

const LagEvent = "billing_charge_outbox_lag"

func (d *Dispatcher) observe(ctx context.Context, out *DispatchResult) {
	if n, err := d.repo.PendingCount(ctx); err == nil {
		out.Pending = n
	} else {
		out.Pending = UnknownCount
		d.reportUnreadable(err, "pending",
			"how many settlement resolutions are committed here and unknown to billing")
	}
	if age, err := d.repo.OldestPendingAge(ctx, d.clock.Now()); err == nil {
		out.OldestPending = age
	} else {
		out.OldestPending = UnknownAge
		d.reportUnreadable(err, "oldest_pending_age",
			"how long the oldest undelivered resolution has been waiting")
	}
	if n, err := d.repo.DeadLetterCount(ctx); err == nil {
		out.DLQDepth = n
	} else {
		out.DLQDepth = UnknownCount
		d.reportUnreadable(err, "dead_lettered",
			"how many resolutions nobody is trying to deliver at all")
	}
}

func (d *Dispatcher) reportUnreadable(err error, figure, answers string) {
	d.log.Warn().Err(err).
		Str("event", BacklogUnreadableEvent).
		Str("figure", figure).
		Str("figure_answers", answers).
		Msg("a charge-outbox backlog figure could not be read; it is published as a negative " +
			"sentinel rather than as 0, because 0 would silently resolve the alert that says " +
			"money is outstanding")
}

func (d *Dispatcher) backoff(attempts int) time.Duration {
	delay := d.cfg.BackoffBase
	for i := 0; i < attempts && delay < d.cfg.BackoffMax; i++ {
		delay *= 2
	}
	if delay > d.cfg.BackoffMax {
		delay = d.cfg.BackoffMax
	}
	return delay
}
