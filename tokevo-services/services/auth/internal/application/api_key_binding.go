package application

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"tokevo/auth/internal/domain/apikey"
	"tokevo/auth/internal/domain/identity"
	"tokevo/auth/internal/domain/orgprovisioning"
	"tokevo/contract/billingcontract"
)

type OrgBindingRepository interface {
	IsOrgMember(ctx context.Context, userID, orgID int64) (bool, error)
	ListUserOrganizations(ctx context.Context, userID int64) ([]identity.OrganizationMembership, error)
	ResolveOrgBinding(ctx context.Context, orgID int64) (string, error)
	EnsureLiveProvisioningIntent(ctx context.Context, userID int64, deadline time.Time) (orgprovisioning.Intent, error)
	CreateAPIKeyVerifyingOwnerView(ctx context.Context, key apikey.Key) (apikey.Key, error)
	BindAPIKey(ctx context.Context, keyID string, orgID int64, subjectID string) (apikey.Key, bool, error)
}

type binding struct {
	OrganizationID int64
	Subject        string
	IntentID       string
	Intent         *orgprovisioning.Intent

	VerifyOwnerView bool
}

func (s *APIKeyService) resolveBinding(ctx context.Context, in CreateAPIKeyInput) (binding, error) {
	repo, ok := s.repo.(OrgBindingRepository)
	if !ok {
		return binding{}, ErrOrgBindingUnsupported
	}
	if in.OrganizationID > 0 {
		member, err := repo.IsOrgMember(ctx, in.User.ID, in.OrganizationID)
		if err != nil {
			return binding{}, err
		}
		if !member {
			return binding{}, apikey.ErrNotOrgMember
		}
		return s.bindTo(ctx, repo, in.OrganizationID)
	}
	if active := in.User.ActiveOrganizationID; active > 0 {
		member, err := repo.IsOrgMember(ctx, in.User.ID, active)
		if err != nil {
			return binding{}, err
		}
		if member {
			return s.bindTo(ctx, repo, active)
		}
	}
	orgs, err := repo.ListUserOrganizations(ctx, in.User.ID)
	if err != nil {
		return binding{}, err
	}
	switch len(orgs) {
	case 1:
		return s.bindTo(ctx, repo, orgs[0].ID)
	case 0:
		if workspaceRestricted(repo) {
			return binding{}, apikey.ErrNotOrgMember
		}
		return s.requestPersonalOrg(ctx, repo, in.User.ID)
	default:
		return binding{}, apikey.ErrOrganizationRequired
	}
}

func (s *APIKeyService) bindTo(ctx context.Context, repo OrgBindingRepository, orgID int64) (binding, error) {
	subject, err := repo.ResolveOrgBinding(ctx, orgID)
	if err != nil {
		return binding{}, err
	}
	return binding{OrganizationID: orgID, Subject: subject}, nil
}

func (s *APIKeyService) requestPersonalOrg(ctx context.Context, repo OrgBindingRepository, userID int64) (binding, error) {
	if !s.provisioningEnabled {
		return binding{}, ErrOrgProvisioningNotWired
	}
	eligibility, ok := repo.(interface {
		OnboardingEligible(context.Context, int64) (bool, error)
	})
	if !ok {
		return binding{}, ErrOrgBindingUnsupported
	}
	eligible, err := eligibility.OnboardingEligible(ctx, userID)
	if err != nil {
		return binding{}, err
	}
	if !eligible {
		return binding{}, ErrOnboardingIneligible
	}
	intent, err := repo.EnsureLiveProvisioningIntent(ctx, userID, time.Now().UTC().Add(s.provisioningDeadline))
	if err != nil {
		return binding{}, err
	}

	if billingcontract.ProvisioningUsableForInference(intent.State) {
		subject := strings.TrimSpace(intent.BillingSubjectID)
		if intent.OrganizationID == 0 || subject == "" {
			return binding{}, fmt.Errorf("%w: intent %s is ACTIVE with no resolved organization",
				ErrOrgProvisioningNotWired, intent.ID)
		}
		return binding{OrganizationID: intent.OrganizationID, Subject: subject, VerifyOwnerView: true}, nil
	}

	return binding{IntentID: intent.ID, Intent: &intent}, nil
}

var ErrOrgBindingUnsupported = errors.New("api key org binding is unavailable on this instance")

var ErrOrgProvisioningNotWired = errors.New("personal-organization provisioning is not enabled on this deployment; join or create an organization first")

func (s *APIKeyService) Bind(ctx context.Context, user identity.User, keyID string, orgID int64) (apikey.Key, error) {
	if s == nil || s.repo == nil {
		return apikey.Key{}, ErrAuthDisabled
	}
	repo, ok := s.repo.(OrgBindingRepository)
	if !ok {
		return apikey.Key{}, ErrOrgBindingUnsupported
	}
	key, err := s.findOwnedKey(ctx, user, keyID)
	if err != nil {
		return apikey.Key{}, err
	}
	if key.RevokedAt != nil {
		return apikey.Key{}, apikey.ErrRevoked
	}
	if !key.Unbound() {
		return apikey.Key{}, apikey.ErrBindingImmutable
	}
	if key.BindingState() == billingcontract.BindingPendingOrg {
		return apikey.Key{}, apikey.ErrOrgProvisioningPending
	}
	if orgID <= 0 {
		return apikey.Key{}, apikey.ErrOrganizationRequired
	}
	member, err := repo.IsOrgMember(ctx, user.ID, orgID)
	if err != nil {
		return apikey.Key{}, err
	}
	if !member {
		return apikey.Key{}, apikey.ErrNotOrgMember
	}
	subject, err := repo.ResolveOrgBinding(ctx, orgID)
	if err != nil {
		return apikey.Key{}, err
	}
	bound, ok, err := repo.BindAPIKey(ctx, key.ID, orgID, subject)
	if err != nil {
		return apikey.Key{}, err
	}
	if !ok {
		current, ferr := s.findOwnedKey(ctx, user, key.ID)
		if ferr != nil {
			return apikey.Key{}, ferr
		}
		switch {
		case current.RevokedAt != nil:
			return apikey.Key{}, apikey.ErrRevoked
		case !current.Unbound():
			return apikey.Key{}, apikey.ErrBindingImmutable
		default:
			return apikey.Key{}, apikey.ErrConflict
		}
	}
	return bound, nil
}

func (s *APIKeyService) BindingDeadline() *time.Time {
	if s == nil || s.bindingDeadline == nil {
		return nil
	}
	deadline := *s.bindingDeadline
	return &deadline
}
