package billingadmission

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"tokevo/core/internal/domain/billing/billingattempt"
)

type AuthorizeRequest struct {
	ChargeEventID uuid.UUID

	BillingSubjectID string

	MaxAmount decimal.Decimal

	Currency       string
	PricingVersion string

	OperationEpoch time.Time

	OpID uuid.UUID
}

type AuthorizeResult struct {
	Granted bool

	AuthorizedAmount decimal.Decimal

	Currency string

	Refusal *Refusal
}

const CanonicalMoneyScale = 12

type CancelRequest struct {
	ChargeEventID uuid.UUID
	Reason        string

	NonContactProof string

	OperationEpoch time.Time
	OpID           uuid.UUID
}

type StrandRequest struct {
	ChargeEventID  uuid.UUID
	Reason         string
	OperationEpoch time.Time
	OpID           uuid.UUID
}

type AuthorizationClient interface {
	Authorize(ctx context.Context, req AuthorizeRequest) (AuthorizeResult, error)

	Cancel(ctx context.Context, req CancelRequest) error

	Strand(ctx context.Context, req StrandRequest) error
}

var ErrBillingUnavailable = errors.New("billingadmission: billing is unreachable or gave no durable answer")

type LimitReservation struct {
	GroupID *string

	Allowed bool

	Err error

	Headroom *BudgetHeadroom
}

type BudgetHeadroom struct {
	RemainingUSD decimal.Decimal
	ResetAt      time.Time
}

func (r LimitReservation) Reserved() bool {
	return r.GroupID != nil && *r.GroupID != ""
}

type LimitReserver interface {
	Reserve(ctx context.Context, req LimitReserveRequest) (LimitReservation, error)

	Cancel(ctx context.Context, groupID string) error
}

type LimitReserveRequest struct {
	UserID              uint
	OrganizationID      *uint
	TeamID              *uint
	Provider            string
	Model               string
	Source              string
	EstimatedCostUSD    *decimal.Decimal
	EstimatedInputToks  int64
	EstimatedOutputToks int64
	OrgKey              bool
	Agent               bool
	Tags                []string
	MalformedTagKeys    []string
}

type Activation struct {
	Mode billingattempt.Mode

	Epoch int64

	ValidUntil time.Time
}

func (a Activation) Expired(now time.Time) bool {
	return a.ValidUntil.IsZero() || !now.Before(a.ValidUntil)
}

type ActivationSource interface {
	Resolve(ctx context.Context, billingSubjectID string) (Activation, error)
}

type Clock interface {
	Now() time.Time
}

type IDSource interface {
	NewUUID() uuid.UUID
}
