package modelrouter

import (
	"context"
	"errors"
	"fmt"
	"time"

	"tokevo/contract/utils/platformerrors"
	domainmodel "tokevo/core/internal/domain/catalog/model"
)

type Repository interface {
	Get(ctx context.Context, organizationID *uint) (*Policy, error)
	List(ctx context.Context) ([]*Policy, error)
	Upsert(ctx context.Context, p *Policy) (*Policy, error)
	Delete(ctx context.Context, organizationID uint) (bool, error)
}

type Catalog interface {
	ProviderKind(ctx context.Context, modelPublicID string) (domainmodel.ProviderKind, bool, error)
}

const effectiveCacheTTL = 15 * time.Second

type Service struct {
	repo      Repository
	catalog   Catalog
	effective *ttlCache[uint, *Policy]
}

func NewService(repo Repository, catalog Catalog) *Service {
	return &Service{repo: repo, catalog: catalog, effective: newTTLCache[uint, *Policy](4096, effectiveCacheTTL, nil)}
}

func (s *Service) Effective(ctx context.Context, organizationID uint) (*Policy, error) {
	if p, ok := s.effective.get(organizationID); ok {
		return p, nil
	}
	var p *Policy
	var err error
	if organizationID != 0 {
		id := organizationID
		if p, err = s.repo.Get(ctx, &id); err != nil {
			return nil, err
		}
	}
	if p == nil {
		if p, err = s.repo.Get(ctx, nil); err != nil {
			return nil, err
		}
	}
	s.effective.put(organizationID, p)
	return p, nil
}

func (s *Service) Get(ctx context.Context, organizationID *uint) (*Policy, error) {
	return s.repo.Get(ctx, organizationID)
}

func (s *Service) List(ctx context.Context) ([]*Policy, error) {
	return s.repo.List(ctx)
}

func (s *Service) Save(ctx context.Context, p *Policy) (*Policy, error) {
	if p == nil {
		return nil, platformerrors.NewError(ctx, platformerrors.LayerDomain, platformerrors.ErrorTypeValidation,
			"policy is required", nil, "5b1f0e6a-2c7d-4e83-9a41-7d0c3b8e2f10")
	}
	if err := s.Check(ctx, p); err != nil {
		return nil, err
	}
	saved, err := s.repo.Upsert(ctx, p)
	if err != nil {
		return nil, err
	}
	s.effective.purge()
	return saved, nil
}

func (s *Service) Delete(ctx context.Context, organizationID uint) error {
	removed, err := s.repo.Delete(ctx, organizationID)
	if err != nil {
		return err
	}
	s.effective.purge()
	if !removed {
		return platformerrors.NewError(ctx, platformerrors.LayerDomain, platformerrors.ErrorTypeNotFound,
			"the organization has no routing policy of its own", nil, "5b1f0e6a-2c7d-4e83-9a41-7d0c3b8e2f11")
	}
	return nil
}

func (s *Service) Check(ctx context.Context, p *Policy) error {
	p.Normalize()
	if err := p.Validate(); err != nil {
		return platformerrors.NewError(ctx, platformerrors.LayerDomain, platformerrors.ErrorTypeValidation,
			err.Error(), err, "5b1f0e6a-2c7d-4e83-9a41-7d0c3b8e2f12")
	}
	if s.catalog == nil {
		return nil
	}
	kind, found, err := s.catalog.ProviderKind(ctx, p.ClassifierModel)
	if err != nil {
		return err
	}
	if !found {
		return validation(ctx, fmt.Sprintf("classifier_model %q is not in the catalog; register a Jev (TypeSafe) provider first", p.ClassifierModel))
	}
	if kind != domainmodel.ProviderJev {
		return validation(ctx, fmt.Sprintf("classifier_model %q is served by a %q provider; the classifier must be a Jev (TypeSafe) System One model", p.ClassifierModel, kind))
	}
	for _, t := range p.Tiers {
		for _, m := range t.Models {
			kind, found, err := s.catalog.ProviderKind(ctx, m)
			if err != nil {
				return err
			}
			if !found {
				return validation(ctx, fmt.Sprintf("tier %q: model %q is not in the catalog", t.Name, m))
			}
			if kind == domainmodel.ProviderJev {
				return validation(ctx, fmt.Sprintf("tier %q: %q is a System One classifier and cannot serve a generation", t.Name, m))
			}
		}
	}
	return nil
}

func validation(ctx context.Context, msg string) error {
	return platformerrors.NewError(ctx, platformerrors.LayerDomain, platformerrors.ErrorTypeValidation,
		msg, errors.New(msg), "5b1f0e6a-2c7d-4e83-9a41-7d0c3b8e2f13")
}
