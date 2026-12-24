package billingoutbox

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"
)

type Repository interface {
	Append(ctx context.Context, e *Event) error

	ClaimBatch(ctx context.Context, now time.Time, limit int) ([]Event, error)

	MarkDispatched(ctx context.Context, eventID uuid.UUID, at time.Time) error

	RecordFailure(ctx context.Context, eventID uuid.UUID, reason string, nextAttemptAt time.Time) error

	PendingCount(ctx context.Context) (int64, error)

	WithDispatchLock(ctx context.Context, fn func(ctx context.Context) error) (bool, error)

	UnreportedOrganizations(ctx context.Context, limit int) ([]UnreportedOrganization, error)
}

type UnreportedOrganization struct {
	PublicID   string
	Name       string
	Slug       string
	IsPersonal bool
	CreatedAt  time.Time
	ArchivedAt *time.Time
	Known      bool
}

type VersionAllocator interface {
	Next(ctx context.Context, billingSubjectID string) (uint64, error)
}

type Clock interface {
	Now() time.Time
}

type IDSource interface {
	NewUUID() uuid.UUID
}

type Service struct {
	repo     Repository
	versions VersionAllocator
	clock    Clock
	ids      IDSource
	wake     chan struct{}
}

func NewService(repo Repository, versions VersionAllocator, clock Clock, ids IDSource) *Service {
	return &Service{repo: repo, versions: versions, clock: clock, ids: ids, wake: make(chan struct{}, 1)}
}

func (s *Service) Emit(ctx context.Context, req EmitRequest) (*Event, error) {
	if err := req.Validate(); err != nil {
		return nil, err
	}

	version, err := s.versions.Next(ctx, req.BillingSubjectID)
	if err != nil {
		return nil, fmt.Errorf("billingoutbox: allocate subject version: %w", err)
	}
	if version == 0 {
		return nil, fmt.Errorf("billingoutbox: allocator returned version 0 for %s; that is the "+
			"pre-first-event value and an event carrying it can never satisfy BS-16a",
			req.BillingSubjectID)
	}

	fields := make(map[string]any, len(req.Fields)+1)
	for k, v := range req.Fields {
		fields[k] = v
	}
	fields[SubjectVersionField] = version

	payload, err := json.Marshal(fields)
	if err != nil {
		return nil, fmt.Errorf("billingoutbox: marshal %s payload: %w", req.Kind, err)
	}

	now := s.clock.Now()
	event := &Event{
		EventID:          s.ids.NewUUID(),
		Kind:             req.Kind,
		BillingSubjectID: req.BillingSubjectID,
		SubjectVersion:   version,
		Payload:          payload,
		NextAttemptAt:    now,
		CreatedAt:        now,
	}
	if err := s.repo.Append(ctx, event); err != nil {
		return nil, fmt.Errorf("billingoutbox: append %s for %s: %w", req.Kind, req.BillingSubjectID, err)
	}
	return event, nil
}

func (s *Service) RequestDispatch() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

func (s *Service) DispatchRequests() <-chan struct{} { return s.wake }

const (
	reportBatch = 200
	reportActor = "system"
)

func (s *Service) ReportMissing(ctx context.Context) (int, error) {
	total := 0
	for {
		n := 0
		_, err := s.repo.WithDispatchLock(ctx, func(txCtx context.Context) error {
			orgs, err := s.repo.UnreportedOrganizations(txCtx, reportBatch)
			if err != nil {
				return err
			}
			for _, org := range orgs {
				if err := s.reportOrganization(txCtx, org); err != nil {
					return err
				}
			}
			n = len(orgs)
			return nil
		})
		if err != nil {
			return total, fmt.Errorf("billingoutbox: report organizations: %w", err)
		}
		total += n
		if n < reportBatch {
			return total, nil
		}
	}
}

func (s *Service) reportOrganization(ctx context.Context, org UnreportedOrganization) error {
	if !org.Known {
		if _, err := s.Emit(ctx, OrgCreated(org.PublicID, org.Name, org.Slug, org.CreatedAt, reportActor, org.IsPersonal)); err != nil {
			return err
		}
	}
	switch {
	case org.ArchivedAt != nil:
		_, err := s.Emit(ctx, OrgArchived(org.PublicID, *org.ArchivedAt, reportActor))
		return err
	case org.Known:
		_, err := s.Emit(ctx, OrgUnarchived(org.PublicID, reportActor))
		return err
	}
	return nil
}
