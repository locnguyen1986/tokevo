package domainmapping

import (
	"context"
	"fmt"
	"strings"

	"tokevo/contract/utils/platformerrors"
)

type Repository interface {
	Create(ctx context.Context, m *DomainMapping) (*DomainMapping, error)
	Delete(ctx context.Context, id uint) error
	List(ctx context.Context) ([]*DomainMapping, error)
	FindBySourceDomain(ctx context.Context, sourceDomain string) (*DomainMapping, error)
	FindMappedDomains(ctx context.Context, domain string) ([]string, error)
}

type Service struct {
	repo Repository
}

func NewService(repo Repository) *Service {
	return &Service{repo: repo}
}

func (s *Service) Create(ctx context.Context, sourceDomain, targetDomain string, createdByUserID uint) (*DomainMapping, error) {
	sourceDomain = strings.ToLower(strings.TrimSpace(sourceDomain))
	targetDomain = strings.ToLower(strings.TrimSpace(targetDomain))

	if err := validateDomain(sourceDomain); err != nil {
		return nil, platformerrors.NewError(ctx,
			platformerrors.LayerDomain,
			platformerrors.ErrorTypeValidation,
			"invalid source domain: "+err.Error(),
			nil,
			"a1b2c3d4-0001-4000-8000-000000000001")
	}
	if err := validateDomain(targetDomain); err != nil {
		return nil, platformerrors.NewError(ctx,
			platformerrors.LayerDomain,
			platformerrors.ErrorTypeValidation,
			"invalid target domain: "+err.Error(),
			nil,
			"a1b2c3d4-0001-4000-8000-000000000002")
	}

	if sourceDomain == targetDomain {
		return nil, platformerrors.NewError(ctx,
			platformerrors.LayerDomain,
			platformerrors.ErrorTypeValidation,
			"source and target domains must be different",
			nil,
			"a1b2c3d4-0001-4000-8000-000000000003")
	}

	if _, err := s.repo.FindBySourceDomain(ctx, sourceDomain); err == nil {
		return nil, platformerrors.NewError(ctx,
			platformerrors.LayerDomain,
			platformerrors.ErrorTypeConflict,
			fmt.Sprintf("a mapping for source domain %q already exists", sourceDomain),
			nil,
			"a1b2c3d4-0001-4000-8000-000000000004")
	}

	if existing, err := s.repo.FindBySourceDomain(ctx, targetDomain); err == nil {
		if existing.TargetDomain == sourceDomain {
			return nil, platformerrors.NewError(ctx,
				platformerrors.LayerDomain,
				platformerrors.ErrorTypeValidation,
				fmt.Sprintf("circular mapping detected: %s → %s already exists", targetDomain, sourceDomain),
				nil,
				"a1b2c3d4-0001-4000-8000-000000000005")
		}
	}

	m := &DomainMapping{
		SourceDomain:    sourceDomain,
		TargetDomain:    targetDomain,
		CreatedByUserID: createdByUserID,
	}
	return s.repo.Create(ctx, m)
}

func (s *Service) Delete(ctx context.Context, id uint) error {
	return s.repo.Delete(ctx, id)
}

func (s *Service) List(ctx context.Context) ([]*DomainMapping, error) {
	return s.repo.List(ctx)
}

func (s *Service) FindMappedDomains(ctx context.Context, domain string) ([]string, error) {
	return s.repo.FindMappedDomains(ctx, strings.ToLower(strings.TrimSpace(domain)))
}

func validateDomain(domain string) error {
	if domain == "" {
		return fmt.Errorf("domain must not be empty")
	}
	if strings.Contains(domain, "@") {
		return fmt.Errorf("domain must not contain @")
	}
	if !strings.Contains(domain, ".") {
		return fmt.Errorf("domain must contain a dot")
	}
	if strings.ContainsAny(domain, " \t\r\n") {
		return fmt.Errorf("domain must not contain whitespace")
	}
	return nil
}
