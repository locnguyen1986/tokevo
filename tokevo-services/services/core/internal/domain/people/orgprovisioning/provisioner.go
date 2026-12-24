package orgprovisioning

import (
	"context"
	"errors"
	"fmt"

	"tokevo/core/internal/domain/people/organization"
)

type OrgServiceProvisioner struct {
	orgs *organization.Service
}

var _ OrgProvisioner = (*OrgServiceProvisioner)(nil)

func NewOrgServiceProvisioner(orgs *organization.Service) *OrgServiceProvisioner {
	if orgs == nil {
		return nil
	}
	return &OrgServiceProvisioner{orgs: orgs}
}

func (p *OrgServiceProvisioner) EnsurePersonalOrg(ctx context.Context, intentID string, ownerUserID uint, knownOrgID uint) (OrgView, error) {
	if p == nil || p.orgs == nil {
		return OrgView{}, ErrProvisionerUnavailable
	}
	org, err := p.orgs.EnsurePersonalOrganization(ctx, intentID, ownerUserID, knownOrgID)
	if err != nil {
		if errors.Is(err, organization.ErrPersonalOrgIncomplete) {
			return viewOf(org), fmt.Errorf("%w: %w", ErrOrgIncomplete, err)
		}
		return OrgView{}, err
	}
	return viewOf(org), nil
}

func (p *OrgServiceProvisioner) OrgByID(ctx context.Context, orgID uint) (OrgView, bool, error) {
	if p == nil || p.orgs == nil {
		return OrgView{}, false, ErrProvisionerUnavailable
	}
	org, err := p.orgs.FindOrganization(ctx, orgID)
	if err != nil {
		return OrgView{}, false, err
	}
	if org == nil {
		return OrgView{}, false, nil
	}
	return viewOf(org), true, nil
}

func viewOf(org *organization.Organization) OrgView {
	if org == nil {
		return OrgView{}
	}
	return OrgView{
		ID:               org.ID,
		BillingSubjectID: org.PublicID,
		Archived:         org.IsArchived(),
	}
}
