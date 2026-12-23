package authsync

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

var ErrPermanent = errors.New("authsync: permanent send failure")

type Outbox interface {
	Enqueue(ctx context.Context, kind EventKind, payload any) error
	ListPending(ctx context.Context, limit int) ([]Event, error)
	MarkDispatched(ctx context.Context, id uint, lastError string) error
	MarkRetry(ctx context.Context, id uint, lastError string, nextAttemptAt time.Time) error
	WithDispatchLock(ctx context.Context, fn func(ctx context.Context) error) (bool, error)
}

type Sender interface {
	Send(ctx context.Context, event Event) error
}

type Dispatcher struct {
	outbox    Outbox
	sender    Sender
	batchSize int
	baseDelay time.Duration
	maxDelay  time.Duration
}

func NewDispatcher(outbox Outbox, sender Sender) *Dispatcher {
	return &Dispatcher{
		outbox:    outbox,
		sender:    sender,
		batchSize: 50,
		baseDelay: 5 * time.Second,
		maxDelay:  5 * time.Minute,
	}
}

type StalledEvent struct {
	ID       uint
	Kind     EventKind
	Attempts int
	Err      string
	Age      time.Duration
}

type DispatchResult struct {
	Sent     int
	Rejected int
	Stalled  *StalledEvent
	Ran      bool
}

func (d *Dispatcher) DispatchPending(ctx context.Context) (DispatchResult, error) {
	if d == nil || d.outbox == nil || d.sender == nil {
		return DispatchResult{}, nil
	}
	var result DispatchResult
	acquired, err := d.outbox.WithDispatchLock(ctx, func(ctx context.Context) error {
		var innerErr error
		result, innerErr = d.drainLocked(ctx)
		return innerErr
	})
	result.Ran = acquired
	return result, err
}

func (d *Dispatcher) drainLocked(ctx context.Context) (DispatchResult, error) {
	events, err := d.outbox.ListPending(ctx, d.batchSize)
	if err != nil {
		return DispatchResult{}, fmt.Errorf("authsync: list pending: %w", err)
	}
	var result DispatchResult
	now := time.Now()
	for _, event := range events {
		if event.NextAttemptAt.After(now) {
			if event.Attempts > 0 {
				result.Stalled = &StalledEvent{
					ID:       event.ID,
					Kind:     event.Kind,
					Attempts: event.Attempts,
					Err:      event.LastError,
					Age:      time.Since(event.CreatedAt),
				}
			}
			break
		}
		err := d.sender.Send(ctx, event)
		switch {
		case err == nil:
			if err := d.outbox.MarkDispatched(ctx, event.ID, ""); err != nil {
				return result, fmt.Errorf("authsync: mark dispatched %d: %w", event.ID, err)
			}
			result.Sent++
		case errors.Is(err, ErrPermanent):
			if err := d.outbox.MarkDispatched(ctx, event.ID, err.Error()); err != nil {
				return result, fmt.Errorf("authsync: mark rejected %d: %w", event.ID, err)
			}
			result.Rejected++
		default:
			delay := d.backoff(event.Attempts + 1)
			if markErr := d.outbox.MarkRetry(ctx, event.ID, err.Error(), time.Now().Add(delay)); markErr != nil {
				return result, fmt.Errorf("authsync: mark retry %d: %w", event.ID, markErr)
			}
			result.Stalled = &StalledEvent{
				ID:       event.ID,
				Kind:     event.Kind,
				Attempts: event.Attempts + 1,
				Err:      err.Error(),
				Age:      time.Since(event.CreatedAt),
			}
			return result, nil
		}
	}
	return result, nil
}

func (d *Dispatcher) backoff(attempts int) time.Duration {
	delay := d.baseDelay
	for i := 1; i < attempts; i++ {
		delay *= 2
		if delay >= d.maxDelay {
			return d.maxDelay
		}
	}
	if delay > d.maxDelay {
		return d.maxDelay
	}
	return delay
}

type Recorder struct {
	outbox Outbox
	wake   chan struct{}
}

func NewRecorder(outbox Outbox) *Recorder {
	return &Recorder{outbox: outbox, wake: make(chan struct{}, 1)}
}

func (r *Recorder) RequestDispatch() {
	if r == nil || r.wake == nil {
		return
	}
	select {
	case r.wake <- struct{}{}:
	default:
	}
}

func (r *Recorder) DispatchRequests() <-chan struct{} {
	if r == nil {
		return nil
	}
	return r.wake
}

func (r *Recorder) enqueue(ctx context.Context, kind EventKind, payload any) error {
	if r == nil || r.outbox == nil {
		return nil
	}
	return r.outbox.Enqueue(ctx, kind, payload)
}

func (r *Recorder) OrgUpserted(ctx context.Context, p OrgUpsertPayload) error {
	return r.enqueue(ctx, KindOrgUpsert, p)
}

func (r *Recorder) OrgMemberUpserted(ctx context.Context, orgID, userID uint, role string) error {
	return r.enqueue(ctx, KindOrgMemberUpsert, OrgMemberUpsertPayload{OrgID: orgID, UserID: userID, Role: role})
}

func (r *Recorder) OrgMemberStateUpserted(ctx context.Context, orgID, userID uint, disabled bool) error {
	return r.enqueue(ctx, KindOrgMemberUpsert, OrgMemberStatePayload(orgID, userID, disabled))
}

func OrgMemberStatePayload(orgID, userID uint, disabled bool) OrgMemberUpsertPayload {
	d := disabled
	return OrgMemberUpsertPayload{OrgID: orgID, UserID: userID, Disabled: &d}
}

func (r *Recorder) OrgMemberRemoved(ctx context.Context, orgID, userID uint) error {
	return r.enqueue(ctx, KindOrgMemberRemove, OrgMemberRemovePayload{OrgID: orgID, UserID: userID})
}

func (r *Recorder) TeamOwnerUpserted(ctx context.Context, teamID, userID, orgID uint) error {
	return r.enqueue(ctx, KindTeamOwnerUpsert, TeamOwnerUpsertPayload{TeamID: teamID, UserID: userID, OrgID: orgID})
}

func (r *Recorder) TeamMemberUpserted(ctx context.Context, teamID, userID, orgID uint, role string) error {
	return r.enqueue(ctx, KindTeamMemberUpsert, TeamMemberUpsertPayload{TeamID: teamID, UserID: userID, OrgID: orgID, Role: role})
}

func (r *Recorder) TeamMemberRemoved(ctx context.Context, teamID, userID uint) error {
	return r.enqueue(ctx, KindTeamMemberRemove, TeamMemberRemovePayload{TeamID: teamID, UserID: userID})
}

func (r *Recorder) ScopePurged(ctx context.Context, scopeKind string, scopeID uint) error {
	return r.enqueue(ctx, KindScopePurge, ScopePurgePayload{ScopeKind: scopeKind, ScopeID: scopeID})
}

func (r *Recorder) OrgArchived(ctx context.Context, p OrgLifecyclePayload) error {
	return r.enqueue(ctx, KindOrgArchived, p)
}

func (r *Recorder) OrgUnarchived(ctx context.Context, p OrgLifecyclePayload) error {
	return r.enqueue(ctx, KindOrgUnarchived, p)
}

func (r *Recorder) OrgDeleted(ctx context.Context, p OrgLifecyclePayload) error {
	return r.enqueue(ctx, KindOrgDeleted, p)
}

func (r *Recorder) OrgMerged(ctx context.Context, p OrgMergedPayload) error {
	return r.enqueue(ctx, KindOrgMerged, p)
}

func DecodePayload(event Event, out any) error {
	if err := json.Unmarshal(event.Payload, out); err != nil {
		return fmt.Errorf("authsync: decode %s payload: %w", event.Kind, err)
	}
	return nil
}
