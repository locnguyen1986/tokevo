package billing

import (
	"context"
	"fmt"
	"sync"

	"tokevo/core/internal/domain/billing/billingadmission"
	"tokevo/core/internal/domain/billing/billingbreaker"
	"tokevo/core/internal/domain/billing/billingroute"
	"tokevo/core/internal/domain/people/organization"
)

type OrgReader interface {
	GetOrganizationByID(ctx context.Context, id uint) (*organization.Organization, error)
}

type SubjectResolver struct {
	orgs OrgReader

	mu    sync.RWMutex
	cache map[int64]string
}

var _ billingadmission.SubjectResolver = (*SubjectResolver)(nil)

func NewSubjectResolver(orgs OrgReader) *SubjectResolver {
	return &SubjectResolver{orgs: orgs, cache: map[int64]string{}}
}

var ErrSubjectUnresolvable = fmt.Errorf("billing: the principal's organization has no billing subject")

func (r *SubjectResolver) BillingSubject(ctx context.Context, organizationID int64) (string, error) {
	if r == nil || r.orgs == nil {
		return "", fmt.Errorf("billing: no organization reader is configured, so no billing " +
			"subject can be resolved")
	}
	if organizationID <= 0 {
		return "", fmt.Errorf("%w: the principal carries no organization id", ErrSubjectUnresolvable)
	}

	r.mu.RLock()
	cached, ok := r.cache[organizationID]
	r.mu.RUnlock()
	if ok {
		return cached, nil
	}

	org, err := r.orgs.GetOrganizationByID(ctx, uint(organizationID))
	if err != nil {
		return "", fmt.Errorf("billing: resolve billing subject for organization %d: %w",
			organizationID, err)
	}
	if org == nil || org.PublicID == "" {
		return "", fmt.Errorf("billing: organization %d does not resolve to a billing subject",
			organizationID)
	}

	r.mu.Lock()
	if r.cache == nil {
		r.cache = map[int64]string{}
	}
	r.cache[organizationID] = org.PublicID
	r.mu.Unlock()
	return org.PublicID, nil
}

type BreakerGate struct {
	breaker *billingbreaker.Breaker
}

var _ billingadmission.BreakerGate = (*BreakerGate)(nil)

func NewBreakerGate(b *billingbreaker.Breaker) *BreakerGate { return &BreakerGate{breaker: b} }

func (g *BreakerGate) Tripped(ctx context.Context, k billingadmission.BreakerKey) (bool, error) {
	if g == nil || g.breaker == nil {
		return false, nil
	}
	return g.breaker.Tripped(ctx, billingbreaker.Key{
		Producer:       billingroute.Producer(k.Producer),
		Provider:       k.Provider,
		PricingVersion: k.PricingVersion,
	})
}
