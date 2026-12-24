package catalogadmin

import (
	"context"

	domainmodel "tokevo/core/internal/domain/catalog/model"
)

type Repos struct {
	Offerings domainmodel.ProviderModelRepository
	Prices    domainmodel.OfferingPriceRepository
	Discovery domainmodel.DiscoveryRepository
	Catalogs  domainmodel.ModelCatalogRepository
}

type UnitOfWork interface {
	Do(ctx context.Context, fn func(ctx context.Context, r Repos) error) error
}

type Entry struct {
	ActorID    string
	Action     string
	Resource   string
	ResourceID string
	Payload    any
}

type AuditSink interface {
	Log(ctx context.Context, e Entry)
}

type Invalidate func()

type ProviderReader interface {
	GetByIDs(ctx context.Context, ids []uint) (map[uint]*domainmodel.Provider, error)
	ActiveForShare(ctx context.Context, ids []uint) (map[uint]bool, error)
}

type AliasResolver interface {
	Resolve(ctx context.Context, requested string) (string, bool, error)
}
