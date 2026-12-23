package billinggeneration

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
)

type Status string

const (
	StatusFinal Status = "final"

	StatusPending Status = "pending"

	StatusNotBilled Status = "not_billed"

	StatusCancelled Status = "cancelled"
)

type TokenCounts struct {
	PromptTokens     int
	CompletionTokens int
	CacheReadTokens  int
	CacheWriteTokens int
	TotalTokens      int
}

type Money struct {
	Currency string

	CustomerCharge *decimal.Decimal

	RatedActual *decimal.Decimal

	AuthorizedAmount *decimal.Decimal

	PricingVersion          string
	SettlementPolicyVersion string
}

type Generation struct {
	ExecutionID      uuid.UUID
	ClientRequestID  *string
	BillingSubjectID string

	Status     Status
	Resolution string

	AdmissionKind string
	BillingMode   string
	AttemptState  string

	Money Money

	Model         string
	RoutingTarget string

	Provider          string
	ServingProvider   string
	ProviderRequestID string

	Usage    *TokenCounts
	Streamed bool

	CreatedAt              time.Time
	ProviderFirstContactAt *time.Time
	SettledAt              *time.Time

	LatencyMs *int64
}

type Repository interface {
	Get(ctx context.Context, scope Scope, executionID uuid.UUID) (*Generation, error)

	ListByClientRequestID(ctx context.Context, scope Scope, clientRequestID string, limit int) ([]Generation, error)
}

type Scope struct {
	BillingSubjectID string

	OrganizationID uint
}

func (s Scope) Valid() bool {
	return s.BillingSubjectID != "" || s.OrganizationID > 0
}

const DefaultListLimit = 50

const MaxListLimit = 200
