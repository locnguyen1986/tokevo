package orgprovisioning

import (
	"context"
	"errors"

	"github.com/rs/zerolog"

	"tokevo/contract/billingcontract"
	"tokevo/core/internal/domain/people/organization"
)

var (
	ErrOnboardingIneligible = errors.New("account is not eligible for customer onboarding")
	ErrUserHasOrganizations = errors.New("orgprovisioning: user already belongs to an organization")
	ErrProvisioningDisabled = errors.New("orgprovisioning: personal-org provisioning is disabled on auth")
)

type IntentRequester interface {
	EnsureIntentForUser(ctx context.Context, userID uint) (Intent, error)
}

type OrgLister interface {
	ListOrganizationsForUser(ctx context.Context, userID uint) ([]organization.OrganizationMembershipView, error)
}

const (
	PersonalOrgPending     = "pending"
	PersonalOrgActive      = "active"
	PersonalOrgFailed      = "failed"
	PersonalOrgUnavailable = "unavailable"
)

type PersonalOrgStatus struct {
	State            string `json:"state"`
	IntentID         string `json:"intent_id,omitempty"`
	OrganizationID   uint   `json:"organization_id,omitempty"`
	BillingSubjectID string `json:"billing_subject_id,omitempty"`
	Reason           string `json:"reason,omitempty"`
}

type BootstrapService struct {
	enabled bool
	orgs    OrgLister
	intents IntentRequester
	log     zerolog.Logger
	// waiting carries at most one hint that somebody is looking at a setup
	// that is not finished, so the driver need not wait for its next tick.
	waiting      chan struct{}
	dispatchSync func()
}

func NewBootstrapService(enabled bool, orgs OrgLister, intents IntentRequester, log zerolog.Logger) *BootstrapService {
	return &BootstrapService{enabled: enabled, orgs: orgs, intents: intents, log: log, waiting: make(chan struct{}, 1)}
}

// WithSyncDispatch sets what delivers core's pending facts to auth at once.
// An intent only advances after auth has the organization.
func (b *BootstrapService) WithSyncDispatch(dispatch func()) *BootstrapService {
	b.dispatchSync = dispatch
	return b
}

// Waiting fires when a user's browser asks about a setup that is still
// pending. Hints arriving while one is unread are merged into it.
func (b *BootstrapService) Waiting() <-chan struct{} {
	if b == nil {
		return nil
	}
	return b.waiting
}

func (b *BootstrapService) hurry() {
	if b.dispatchSync != nil {
		b.dispatchSync()
	}
	select {
	case b.waiting <- struct{}{}:
	default:
	}
}

func (b *BootstrapService) Enabled() bool {
	return b != nil && b.enabled && b.orgs != nil && b.intents != nil
}

func (b *BootstrapService) EnsurePersonalOrg(ctx context.Context, userID uint) (*PersonalOrgStatus, error) {
	if !b.Enabled() || userID == 0 {
		return &PersonalOrgStatus{State: PersonalOrgUnavailable}, nil
	}
	memberships, err := b.orgs.ListOrganizationsForUser(ctx, userID)
	if err != nil {
		return nil, err
	}
	intent, err := b.intents.EnsureIntentForUser(ctx, userID)
	switch {
	case errors.Is(err, ErrUserHasOrganizations):
		return &PersonalOrgStatus{State: PersonalOrgUnavailable}, nil
	case err != nil:
		return nil, err
	}
	status := statusOf(intent)
	if status.State == PersonalOrgActive {
		mirrored := make(map[uint]OnboardingMembership, len(intent.Memberships))
		for _, membership := range intent.Memberships {
			mirrored[membership.ID] = membership
		}
		personal, exists := mirrored[intent.OrganizationID]
		if !exists || !personal.IsPersonal || personal.Role != "owner" {
			status.State = PersonalOrgPending
		}
		corePersonal := false
		for _, membership := range memberships {
			role := string(membership.Role)
			if owner := membership.Organization.OwnerID; owner != nil && *owner == userID {
				role = "owner"
				corePersonal = corePersonal || membership.Organization.ID == intent.OrganizationID && membership.Organization.IsPersonal
			}
			if mirror, exists := mirrored[membership.Organization.ID]; !exists || mirror.Role != role {
				status.State = PersonalOrgPending
			}
		}
		if !corePersonal {
			status.State = PersonalOrgPending
		}
	}
	if status.State == PersonalOrgPending {
		b.hurry()
	}
	return status, nil
}

func statusOf(intent Intent) *PersonalOrgStatus {
	out := &PersonalOrgStatus{
		IntentID:         intent.ID,
		OrganizationID:   intent.OrganizationID,
		BillingSubjectID: intent.BillingSubjectID,
	}
	switch intent.State {
	case billingcontract.ProvisioningActive:
		out.State = PersonalOrgActive
	case billingcontract.ProvisioningFailed, billingcontract.ProvisioningBlocked, billingcontract.ProvisioningAbandoned:
		out.State = PersonalOrgFailed
		out.Reason = string(intent.Reason)
	default:
		out.State = PersonalOrgPending
	}
	return out
}
