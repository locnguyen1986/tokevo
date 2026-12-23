package application

import (
	"context"
	"errors"
	"time"

	"tokevo/auth/internal/domain/orgprovisioning"
	"tokevo/contract/billingcontract"
)

type OrgProvisioningRepository interface {
	FindProvisioningIntent(ctx context.Context, id string) (orgprovisioning.Intent, bool, error)
	ListProvisioningIntentsByState(ctx context.Context, state billingcontract.ProvisioningState, limit int) ([]orgprovisioning.Intent, error)
	TransitionProvisioningIntent(ctx context.Context, id string, next orgprovisioning.Intent, fromVersion int64) (orgprovisioning.Intent, bool, error)
	ExpireProvisioningIntents(ctx context.Context, now time.Time, limit int) ([]orgprovisioning.Intent, error)
}

type OrgProvisioningService struct {
	repo                 OrgProvisioningRepository
	provisioningDeadline time.Duration
	provisioningEnabled  bool
}

func NewOrgProvisioningService(repo OrgProvisioningRepository, deadline time.Duration) *OrgProvisioningService {
	if repo == nil {
		return nil
	}
	if deadline <= 0 {
		deadline = billingcontract.DefaultProvisioningDeadlineSeconds * time.Second
	}
	return &OrgProvisioningService{repo: repo, provisioningDeadline: deadline}
}

var ErrProvisioningUnavailable = errors.New("org provisioning is unavailable on this instance")

func (s *OrgProvisioningService) Get(ctx context.Context, id string) (orgprovisioning.Intent, error) {
	if s == nil || s.repo == nil {
		return orgprovisioning.Intent{}, ErrProvisioningUnavailable
	}
	intent, ok, err := s.repo.FindProvisioningIntent(ctx, id)
	if err != nil {
		return orgprovisioning.Intent{}, err
	}
	if !ok {
		return orgprovisioning.Intent{}, orgprovisioning.ErrNotFound
	}
	return intent, nil
}

func (s *OrgProvisioningService) List(ctx context.Context, state billingcontract.ProvisioningState, limit int) ([]orgprovisioning.Intent, error) {
	if s == nil || s.repo == nil {
		return nil, ErrProvisioningUnavailable
	}
	return s.repo.ListProvisioningIntentsByState(ctx, state, limit)
}

func (s *OrgProvisioningService) Transition(ctx context.Context, id string, req orgprovisioning.Transition) (orgprovisioning.Intent, error) {
	if s == nil || s.repo == nil {
		return orgprovisioning.Intent{}, ErrProvisioningUnavailable
	}
	current, err := s.Get(ctx, id)
	if err != nil {
		return orgprovisioning.Intent{}, err
	}
	if current.State == req.State {
		if req.ExpectedVersion > 0 && req.ExpectedVersion != current.StateVersion {
			return orgprovisioning.Intent{}, orgprovisioning.ErrVersionConflict
		}
		if err := s.assertNoDisagreement(current, req); err != nil {
			return orgprovisioning.Intent{}, err
		}
		return current, nil
	}
	if err := orgprovisioning.Validate(current, req); err != nil {
		return orgprovisioning.Intent{}, err
	}
	now := time.Now().UTC()
	retryDeadline := time.Time{}
	if req.State == billingcontract.ProvisioningRequested {
		retryDeadline = now.Add(s.provisioningDeadline)
	}
	next := orgprovisioning.Merge(current, req, now, retryDeadline)
	updated, ok, err := s.repo.TransitionProvisioningIntent(ctx, id, next, current.StateVersion)
	if err != nil {
		return orgprovisioning.Intent{}, err
	}
	if !ok {
		return orgprovisioning.Intent{}, orgprovisioning.ErrVersionConflict
	}
	return updated, nil
}

func (s *OrgProvisioningService) assertNoDisagreement(current orgprovisioning.Intent, req orgprovisioning.Transition) error {
	if req.BillingSubjectID != "" && current.BillingSubjectID != "" &&
		req.BillingSubjectID != current.BillingSubjectID {
		return orgprovisioning.ErrSubjectMismatch
	}
	if req.OrganizationID != 0 && current.OrganizationID != 0 &&
		req.OrganizationID != current.OrganizationID {
		return orgprovisioning.ErrSubjectMismatch
	}
	if req.Reason != billingcontract.ReasonNone && current.FailureReason != billingcontract.ReasonNone &&
		req.Reason != current.FailureReason {
		return orgprovisioning.ErrReasonMismatch
	}
	return nil
}

func (s *OrgProvisioningService) SweepExpired(ctx context.Context, now time.Time) ([]orgprovisioning.Intent, error) {
	if s == nil || s.repo == nil {
		return nil, ErrProvisioningUnavailable
	}
	return s.repo.ExpireProvisioningIntents(ctx, now, 0)
}
