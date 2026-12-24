package billingattempt

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"tokevo/contract/billingcontract"
)

type ProviderAttemptState string

const (
	ProviderDispatching ProviderAttemptState = "DISPATCHING"

	ProviderAccepted ProviderAttemptState = "ACCEPTED"

	ProviderFailed ProviderAttemptState = "FAILED"
)

type ProviderAttempt struct {
	ExecutionID uuid.UUID

	ChildSeq int

	State ProviderAttemptState

	RequestKey *uuid.UUID

	ProviderKey   string
	ProviderModel *string

	ProviderRequestID *string

	PricingVersion  string
	PricingSnapshot json.RawMessage

	EvidenceKind     billingcontract.EvidenceKind
	RatedActualKnown bool
	RatedActual      *decimal.Decimal

	Billable bool
	Outcome  string

	PromptTokens     *int
	CompletionTokens *int

	StartedAt  time.Time
	FinishedAt *time.Time

	CallLeaseUntil *time.Time

	CallOwner *string
}

type ProviderCallClaim struct {
	ExecutionID uuid.UUID

	ProviderKey string

	OwnerID string

	Now time.Time

	Lease time.Duration
}

func (c ProviderCallClaim) Validate() error {
	if c.ExecutionID == uuid.Nil {
		return fmt.Errorf("a provider-call claim needs an execution_id")
	}
	if c.ProviderKey == "" {
		return fmt.Errorf("a provider-call claim must name the provider it intends to call, or it " +
			"could resume an interaction committed for a different one")
	}
	if c.OwnerID == "" {
		return fmt.Errorf("a provider-call claim must name its owner, or a stuck call cannot be traced")
	}
	if c.Lease <= 0 {
		return fmt.Errorf("a provider-call claim needs a positive lease, or the call it takes over " +
			"is immediately takeable again and the exclusion means nothing")
	}
	return nil
}

func (p *ProviderAttempt) Validate() error {
	if p.ExecutionID == uuid.Nil {
		return fmt.Errorf("a provider attempt must name its parent execution_id")
	}
	if p.ProviderKey == "" {
		return fmt.Errorf("a provider attempt must name its provider")
	}
	if p.PricingVersion == "" {
		return fmt.Errorf("a provider attempt carries its own pricing_version (AT-13)")
	}
	switch p.State {
	case ProviderDispatching, ProviderAccepted, ProviderFailed:
	case "":
		return fmt.Errorf("a provider attempt must name its state")
	default:
		return fmt.Errorf("unknown provider attempt state %q", p.State)
	}
	if p.State == ProviderDispatching && (p.Billable || p.RatedActualKnown) {
		return fmt.Errorf("a DISPATCHING child has no evidence yet, so it cannot be billable or " +
			"carry a rated figure (AT-39)")
	}
	if !p.RatedActualKnown && p.RatedActual != nil && !p.RatedActual.IsZero() {
		return fmt.Errorf("rated_actual must be zero or absent when no rated figure exists (AT-28l)")
	}
	if p.EvidenceKind == billingcontract.EvidenceAbsent && p.RatedActualKnown {
		return fmt.Errorf("evidence_kind absent contradicts a known rated figure (AT-28l)")
	}
	if p.EvidenceKind == billingcontract.EvidenceAuthoritative && !p.RatedActualKnown {
		return fmt.Errorf("evidence_kind authoritative means the provider reported usage, so a " +
			"rated figure must exist (AT-28l)")
	}
	if p.Billable && (!p.RatedActualKnown || p.EvidenceKind == billingcontract.EvidenceAbsent) {
		return fmt.Errorf("a billable child needs durable evidence and a rated figure (AT-39)")
	}
	if p.RatedActual != nil && p.RatedActual.IsNegative() {
		return fmt.Errorf("rated_actual must be non-negative (AT-28c)")
	}
	return nil
}

type ProviderOutcome struct {
	ExecutionID uuid.UUID
	ChildSeq    int

	State ProviderAttemptState

	ProviderRequestID *string

	Outcome string

	At time.Time
}

func (o ProviderOutcome) Validate() error {
	if o.ExecutionID == uuid.Nil {
		return fmt.Errorf("a provider outcome must name its attempt")
	}
	if o.ChildSeq < 0 {
		return fmt.Errorf("a provider outcome must name its child")
	}
	switch o.State {
	case ProviderAccepted, ProviderFailed:
		return nil
	case ProviderDispatching:
		return fmt.Errorf("a child never returns to DISPATCHING: the call has already resolved")
	default:
		return fmt.Errorf("unknown provider outcome state %q", o.State)
	}
}

type ProviderRepository interface {
	AppendProvider(ctx context.Context, p *ProviderAttempt) (int, error)

	ClaimStaleProviderCall(ctx context.Context, c ProviderCallClaim) (*ProviderAttempt, bool, error)

	RecordProviderOutcome(ctx context.Context, o ProviderOutcome) error

	ListProviders(ctx context.Context, executionID uuid.UUID) ([]ProviderAttempt, error)
}
