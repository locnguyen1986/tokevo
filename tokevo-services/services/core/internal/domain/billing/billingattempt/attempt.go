package billingattempt

import (
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"tokevo/contract/billingcontract"
	"tokevo/core/internal/domain/billing/billingroute"
)

type Mode string

const (
	ModeDisabled Mode = "DISABLED"

	ModeShadow Mode = "SHADOW"

	ModeEnforcing Mode = "ENFORCING"

	ModeEnforced Mode = "ENFORCED"

	ModePausedClosed Mode = "PAUSED_CLOSED"
)

func AllModes() []Mode {
	return []Mode{ModeDisabled, ModeShadow, ModeEnforcing, ModeEnforced, ModePausedClosed}
}

func (m Mode) Valid() bool {
	for _, k := range AllModes() {
		if k == m {
			return true
		}
	}
	return false
}

type Attempt struct {
	ExecutionID uuid.UUID

	ChargeEventID *uuid.UUID

	BillingSubjectID string

	CredentialID string

	ClientRequestID *string

	AdmissionKind   billingcontract.AdmissionKind
	BillingMode     Mode
	ActivationEpoch int64

	AuthorizedAmount *decimal.Decimal
	Currency         string

	RouteProducer           billingroute.Producer
	PricingVersion          string
	SettlementPolicyVersion string

	UsageLimitReservationGroupID *string

	UsageUserID         uint
	UsageOrganizationID *uint
	UsageModel          string
	UsageProvider       string

	State          billingcontract.AttemptState
	StateChangedAt time.Time

	StaleAfter *time.Time

	EvidenceWindowUntil *time.Time

	SettlementFenceToken int64
	SettlementOwner      *string
	SettlementLeaseUntil *time.Time

	CompensationAttempts int
	CompensationNextAt   *time.Time
	LastError            string

	CompensationClaimedAt *time.Time
	CompensationOwner     *string

	StrandPending bool

	ProviderFirstContactAt *time.Time

	CreatedAt time.Time
	UpdatedAt time.Time
}

var (
	ErrNotFound = errors.New("billingattempt: no attempt row")

	ErrIllegalTransition = errors.New("billingattempt: illegal lifecycle transition")

	ErrStateConflict = errors.New("billingattempt: attempt is in an unexpected state")

	ErrFenceLost = errors.New("billingattempt: settlement fence was taken by a higher token")

	ErrCompensationClaimed = errors.New(
		"billingattempt: the attempt is claimed for compensation, so its hold may already have " +
			"been released and it must not be dispatched")

	ErrImmutable = errors.New("billingattempt: field is immutable after the transaction that wrote it")
)

func (a *Attempt) Validate() error {
	if a.ExecutionID == uuid.Nil {
		return fmt.Errorf("execution_id is required (A0 EX-1)")
	}
	if a.BillingSubjectID == "" {
		return fmt.Errorf("billing_subject_id is required (A0 BS-1)")
	}
	if a.CredentialID == "" {
		return fmt.Errorf("credential_id is required (A0 PB-7)")
	}
	if !a.BillingMode.Valid() {
		return fmt.Errorf("unknown billing_mode %q", a.BillingMode)
	}
	if a.RouteProducer == "" {
		return fmt.Errorf("route_producer is required: an attempt with no classification is " +
			"unmetered spend (AT-41)")
	}
	if a.PricingVersion == "" || a.SettlementPolicyVersion == "" {
		return fmt.Errorf("pricing_version and settlement_policy_version are required (AT-12, AT-40)")
	}
	if a.Currency == "" {
		return fmt.Errorf("currency is required")
	}

	hasCharge := a.ChargeEventID != nil && *a.ChargeEventID != uuid.Nil
	if a.AdmissionKind.RequiresChargeEventID() != hasCharge {
		return fmt.Errorf("charge_event_id must be present if and only if admission_kind is "+
			"CREDIT_AUTHORIZED (AT-3); kind=%q present=%v", a.AdmissionKind, hasCharge)
	}

	if a.AuthorizedAmount != nil {
		if !a.AdmissionKind.RequiresChargeEventID() {
			return fmt.Errorf("only a CREDIT_AUTHORIZED attempt has a ceiling to record (AT-12)")
		}
		if a.AuthorizedAmount.IsNegative() {
			return fmt.Errorf("authorized_amount must be non-negative (AT-28c)")
		}
	}
	return nil
}

func (a *Attempt) CompensationClaimed() bool {
	return a != nil && a.CompensationClaimedAt != nil
}

func IsBornState(s billingcontract.AttemptState) bool {
	return s == billingcontract.AttemptCreated || s == billingcontract.AttemptLimitReserved
}

func BornState(reservedLimit bool) billingcontract.AttemptState {
	if reservedLimit {
		return billingcontract.AttemptLimitReserved
	}
	return billingcontract.AttemptCreated
}

func (a *Attempt) ProviderContactPossible() bool {
	return a.State.ProviderContactPossible()
}

func (a *Attempt) HoldsAuthorization() bool {
	if a.AdmissionKind != billingcontract.AdmissionCreditAuthorized {
		return false
	}
	return !a.State.IsTerminal()
}
