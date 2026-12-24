package billingadmission

import (
	"context"

	"github.com/shopspring/decimal"
)

type BreakerKey struct {
	Producer       string
	Provider       string
	PricingVersion string
}

type BreakerGate interface {
	Tripped(ctx context.Context, k BreakerKey) (bool, error)
}

type Exposure struct {
	Count int64

	Authorized decimal.Decimal
}

type ExposureReader interface {
	Outstanding(ctx context.Context, billingSubjectID string) (Exposure, error)
}

type SubjectResolver interface {
	BillingSubject(ctx context.Context, organizationID int64) (string, error)
}
