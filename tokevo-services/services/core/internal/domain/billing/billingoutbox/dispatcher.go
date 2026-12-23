package billingoutbox

import (
	"context"
	"fmt"
	"time"

	"github.com/rs/zerolog"
)

type Sender interface {
	Send(ctx context.Context, e Event) error
}

type DeliveryGate interface {
	DeliveryEnabled() bool
}

type Dispatcher struct {
	repo   Repository
	sender Sender
	gate   DeliveryGate
	clock  Clock
	log    zerolog.Logger

	batch       int
	backoffBase time.Duration
	backoffMax  time.Duration
}

type DispatcherConfig struct {
	Batch       int
	BackoffBase time.Duration
	BackoffMax  time.Duration
}

func NewDispatcher(repo Repository, sender Sender, gate DeliveryGate, clock Clock, cfg DispatcherConfig, log zerolog.Logger) *Dispatcher {
	if cfg.Batch <= 0 {
		cfg.Batch = 50
	}
	if cfg.BackoffBase <= 0 {
		cfg.BackoffBase = 5 * time.Second
	}
	if cfg.BackoffMax <= 0 {
		cfg.BackoffMax = 5 * time.Minute
	}
	return &Dispatcher{
		repo:        repo,
		sender:      sender,
		gate:        gate,
		clock:       clock,
		log:         log.With().Str("component", "billing-lifecycle-dispatcher").Logger(),
		batch:       cfg.Batch,
		backoffBase: cfg.BackoffBase,
		backoffMax:  cfg.BackoffMax,
	}
}

type DispatchResult struct {
	Skipped bool

	Delivered int
	Deferred  int

	Pending int64
}

func (d *Dispatcher) DispatchPending(ctx context.Context) (DispatchResult, error) {
	var out DispatchResult

	if d.gate == nil || !d.gate.DeliveryEnabled() {
		out.Skipped = true
		return out, nil
	}
	if d.sender == nil {
		return out, fmt.Errorf("billingoutbox: delivery is enabled but no sender is configured")
	}

	locked, err := d.repo.WithDispatchLock(ctx, func(txCtx context.Context) error {
		events, listErr := d.repo.ClaimBatch(txCtx, d.clock.Now(), d.batch)
		if listErr != nil {
			return listErr
		}
		for i := range events {
			e := events[i]
			if sendErr := d.sender.Send(txCtx, e); sendErr != nil {
				next := d.clock.Now().Add(d.backoff(e.Attempts))
				if recErr := d.repo.RecordFailure(txCtx, e.EventID, sendErr.Error(), next); recErr != nil {
					return fmt.Errorf("record delivery failure for %s: %w", e.EventID, recErr)
				}
				out.Deferred++
				d.log.Warn().Err(sendErr).
					Str("event_id", e.EventID.String()).
					Str("kind", string(e.Kind)).
					Str("subject", e.BillingSubjectID).
					Uint64("subject_version", e.SubjectVersion).
					Int("attempts", e.Attempts+1).
					Msg("billing lifecycle event deferred")
				continue
			}
			if markErr := d.repo.MarkDispatched(txCtx, e.EventID, d.clock.Now()); markErr != nil {
				return fmt.Errorf("mark %s dispatched: %w", e.EventID, markErr)
			}
			out.Delivered++
		}
		return nil
	})
	if err != nil {
		return out, fmt.Errorf("billingoutbox: dispatch cycle: %w", err)
	}
	if !locked {
		return out, nil
	}

	pending, err := d.repo.PendingCount(ctx)
	if err != nil {
		d.log.Warn().Err(err).Msg("could not read the billing lifecycle backlog")
		return out, nil
	}
	out.Pending = pending
	return out, nil
}

func (d *Dispatcher) backoff(attempts int) time.Duration {
	delay := d.backoffBase
	for i := 0; i < attempts && delay < d.backoffMax; i++ {
		delay *= 2
	}
	if delay > d.backoffMax {
		delay = d.backoffMax
	}
	return delay
}
