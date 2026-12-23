package billingsettle

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"tokevo/core/internal/domain/billing/billingcharge"
	"tokevo/core/internal/domain/billing/billingroute"
)

type Resolutions interface {
	Insert(ctx context.Context, r Resolution) error

	Get(ctx context.Context, executionID uuid.UUID) (*Resolution, error)
}

type Observations interface {
	Record(ctx context.Context, o Observation) error
}

type UsageWriter interface {
	Record(ctx context.Context, u UsageRow) error
}

type LimitFinalizer interface {
	Finalize(ctx context.Context, groupID string, tokens int, cost decimal.Decimal) error
}

type BreakerTripper interface {
	Trip(ctx context.Context, producer billingroute.Producer, provider, pricingVersion string,
		excess decimal.Decimal, reason string) error
}

type Outbox interface {
	Append(ctx context.Context, row billingcharge.Row) error
}

type BreakerWork interface {
	Enqueue(ctx context.Context, items []PendingTrip) error

	ClaimPending(ctx context.Context, now time.Time, limit int) ([]PendingTrip, error)

	Discharge(ctx context.Context, executionID uuid.UUID, childSeq int, at time.Time,
		trip func(context.Context) error) (bool, error)
	Defer(ctx context.Context, executionID uuid.UUID, childSeq int, reason string,
		nextAttemptAt time.Time) error

	PendingCount(ctx context.Context) (int64, error)
}

type PendingTrip struct {
	ExecutionID uuid.UUID
	ChildSeq    int

	RouteProducer  billingroute.Producer
	ProviderKey    string
	PricingVersion string
	Excess         decimal.Decimal
	Reason         string

	Attempts int
}

type ProviderEvidence interface {
	Lookup(ctx context.Context, providerKey, providerRequestID string) (
		observed Observed, queryable, found bool, err error)
}

type Clock interface {
	Now() time.Time
}
