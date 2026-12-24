package dbschema

import (
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
	"gorm.io/datatypes"

	"tokevo/contract/billingcontract"
	"tokevo/core/internal/domain/billing/billingattempt"
	"tokevo/core/internal/domain/billing/billingroute"
)

type BillingAttempt struct {
	ExecutionID   uuid.UUID  `gorm:"column:execution_id;type:uuid;primaryKey"`
	ChargeEventID *uuid.UUID `gorm:"column:charge_event_id;type:uuid"`

	BillingSubjectID string  `gorm:"column:billing_subject_id;size:64;not null"`
	CredentialID     string  `gorm:"column:credential_id;size:128;not null"`
	ClientRequestID  *string `gorm:"column:client_request_id;size:255"`

	AdmissionKind   string `gorm:"column:admission_kind;size:24;not null"`
	BillingMode     string `gorm:"column:billing_mode;size:16;not null"`
	ActivationEpoch int64  `gorm:"column:activation_epoch;not null"`

	AuthorizedAmount *decimal.Decimal `gorm:"column:authorized_amount;type:numeric(24,12)"`
	Currency         string           `gorm:"column:currency;size:3;not null"`

	RouteProducer           string `gorm:"column:route_producer;size:64;not null"`
	PricingVersion          string `gorm:"column:pricing_version;size:64;not null"`
	SettlementPolicyVersion string `gorm:"column:settlement_policy_version;size:64;not null"`

	UsageLimitReservationGroupID *string `gorm:"column:usage_limit_reservation_group_id;type:uuid"`

	UsageUserID         int64  `gorm:"column:usage_user_id;not null"`
	UsageOrganizationID *int64 `gorm:"column:usage_organization_id"`
	UsageModel          string `gorm:"column:usage_model;size:255;not null"`
	UsageProvider       string `gorm:"column:usage_provider;size:255;not null"`

	State          string    `gorm:"column:state;size:24;not null"`
	StateChangedAt time.Time `gorm:"column:state_changed_at;not null"`

	StaleAfter          *time.Time `gorm:"column:stale_after"`
	EvidenceWindowUntil *time.Time `gorm:"column:evidence_window_until"`

	SettlementFenceToken int64      `gorm:"column:settlement_fence_token;not null"`
	SettlementOwner      *string    `gorm:"column:settlement_owner;size:128"`
	SettlementLeaseUntil *time.Time `gorm:"column:settlement_lease_until"`

	CompensationAttempts  int        `gorm:"column:compensation_attempts;not null"`
	CompensationNextAt    *time.Time `gorm:"column:compensation_next_at"`
	LastError             string     `gorm:"column:last_error;type:text;not null"`
	CompensationClaimedAt *time.Time `gorm:"column:compensation_claimed_at"`
	CompensationOwner     *string    `gorm:"column:compensation_owner;size:128"`
	StrandPending         bool       `gorm:"column:strand_pending;not null"`

	ProviderFirstContactAt *time.Time `gorm:"column:provider_first_contact_at"`

	CreatedAt time.Time `gorm:"column:created_at;not null"`
	UpdatedAt time.Time `gorm:"column:updated_at;not null"`
}

func (BillingAttempt) TableName() string { return "billing_attempts" }

func (e *BillingAttempt) EtoD() billingattempt.Attempt {
	return billingattempt.Attempt{
		ExecutionID:                  e.ExecutionID,
		ChargeEventID:                e.ChargeEventID,
		BillingSubjectID:             e.BillingSubjectID,
		CredentialID:                 e.CredentialID,
		ClientRequestID:              e.ClientRequestID,
		AdmissionKind:                billingcontract.AdmissionKind(e.AdmissionKind),
		BillingMode:                  billingattempt.Mode(e.BillingMode),
		ActivationEpoch:              e.ActivationEpoch,
		AuthorizedAmount:             e.AuthorizedAmount,
		Currency:                     e.Currency,
		RouteProducer:                billingroute.Producer(e.RouteProducer),
		PricingVersion:               e.PricingVersion,
		SettlementPolicyVersion:      e.SettlementPolicyVersion,
		UsageLimitReservationGroupID: e.UsageLimitReservationGroupID,
		UsageUserID:                  uint(e.UsageUserID), //nolint:gosec // G115: database IDs are non-negative identity values
		UsageOrganizationID:          uintPtr(e.UsageOrganizationID),
		UsageModel:                   e.UsageModel,
		UsageProvider:                e.UsageProvider,
		State:                        billingcontract.AttemptState(e.State),
		StateChangedAt:               e.StateChangedAt,
		StaleAfter:                   e.StaleAfter,
		EvidenceWindowUntil:          e.EvidenceWindowUntil,
		SettlementFenceToken:         e.SettlementFenceToken,
		SettlementOwner:              e.SettlementOwner,
		SettlementLeaseUntil:         e.SettlementLeaseUntil,
		CompensationAttempts:         e.CompensationAttempts,
		CompensationNextAt:           e.CompensationNextAt,
		LastError:                    e.LastError,
		CompensationClaimedAt:        e.CompensationClaimedAt,
		CompensationOwner:            e.CompensationOwner,
		StrandPending:                e.StrandPending,
		ProviderFirstContactAt:       e.ProviderFirstContactAt,
		CreatedAt:                    e.CreatedAt,
		UpdatedAt:                    e.UpdatedAt,
	}
}

func DtoEBillingAttempt(a *billingattempt.Attempt) BillingAttempt {
	return BillingAttempt{
		ExecutionID:                  a.ExecutionID,
		ChargeEventID:                a.ChargeEventID,
		BillingSubjectID:             a.BillingSubjectID,
		CredentialID:                 a.CredentialID,
		ClientRequestID:              a.ClientRequestID,
		AdmissionKind:                string(a.AdmissionKind),
		BillingMode:                  string(a.BillingMode),
		ActivationEpoch:              a.ActivationEpoch,
		AuthorizedAmount:             a.AuthorizedAmount,
		Currency:                     a.Currency,
		RouteProducer:                string(a.RouteProducer),
		PricingVersion:               a.PricingVersion,
		SettlementPolicyVersion:      a.SettlementPolicyVersion,
		UsageLimitReservationGroupID: a.UsageLimitReservationGroupID,
		UsageUserID:                  int64(a.UsageUserID), //nolint:gosec // G115: database IDs are positive identity values far below 2^63
		UsageOrganizationID:          int64Ptr(a.UsageOrganizationID),
		UsageModel:                   a.UsageModel,
		UsageProvider:                a.UsageProvider,
		State:                        string(a.State),
		StateChangedAt:               a.StateChangedAt,
		StaleAfter:                   a.StaleAfter,
		EvidenceWindowUntil:          a.EvidenceWindowUntil,
		SettlementFenceToken:         a.SettlementFenceToken,
		SettlementOwner:              a.SettlementOwner,
		SettlementLeaseUntil:         a.SettlementLeaseUntil,
		CompensationAttempts:         a.CompensationAttempts,
		CompensationNextAt:           a.CompensationNextAt,
		LastError:                    a.LastError,
		CompensationClaimedAt:        a.CompensationClaimedAt,
		CompensationOwner:            a.CompensationOwner,
		StrandPending:                a.StrandPending,
		ProviderFirstContactAt:       a.ProviderFirstContactAt,
		CreatedAt:                    a.CreatedAt,
		UpdatedAt:                    a.UpdatedAt,
	}
}

type BillingAttemptProvider struct {
	ID          uint       `gorm:"column:id;primarykey"`
	ExecutionID uuid.UUID  `gorm:"column:execution_id;type:uuid;not null"`
	ChildSeq    int        `gorm:"column:child_seq;not null"`
	State       string     `gorm:"column:state;size:24;not null"`
	RequestKey  *uuid.UUID `gorm:"column:provider_request_key;type:uuid"`

	ProviderKey       string  `gorm:"column:provider_key;size:128;not null"`
	ProviderModel     *string `gorm:"column:provider_model;size:255"`
	ProviderRequestID *string `gorm:"column:provider_request_id;size:255"`

	PricingVersion  string         `gorm:"column:pricing_version;size:64;not null"`
	PricingSnapshot datatypes.JSON `gorm:"column:pricing_snapshot;type:jsonb;not null"`

	EvidenceKind     string           `gorm:"column:evidence_kind;size:16;not null"`
	RatedActualKnown bool             `gorm:"column:rated_actual_known;not null"`
	RatedActual      *decimal.Decimal `gorm:"column:rated_actual;type:numeric(24,12)"`

	Billable bool   `gorm:"column:billable;not null"`
	Outcome  string `gorm:"column:outcome;size:32;not null"`

	PromptTokens     *int `gorm:"column:prompt_tokens"`
	CompletionTokens *int `gorm:"column:completion_tokens"`

	StartedAt  time.Time  `gorm:"column:started_at;not null"`
	FinishedAt *time.Time `gorm:"column:finished_at"`

	CallLeaseUntil *time.Time `gorm:"column:call_lease_until"`
	CallOwner      *string    `gorm:"column:call_owner;size:128"`
}

func (BillingAttemptProvider) TableName() string { return "billing_attempt_providers" }

func (e *BillingAttemptProvider) EtoD() billingattempt.ProviderAttempt {
	return billingattempt.ProviderAttempt{
		ExecutionID:       e.ExecutionID,
		ChildSeq:          e.ChildSeq,
		State:             billingattempt.ProviderAttemptState(e.State),
		RequestKey:        e.RequestKey,
		ProviderKey:       e.ProviderKey,
		ProviderModel:     e.ProviderModel,
		ProviderRequestID: e.ProviderRequestID,
		PricingVersion:    e.PricingVersion,
		PricingSnapshot:   []byte(e.PricingSnapshot),
		EvidenceKind:      billingcontract.EvidenceKind(e.EvidenceKind),
		RatedActualKnown:  e.RatedActualKnown,
		RatedActual:       e.RatedActual,
		Billable:          e.Billable,
		Outcome:           e.Outcome,
		PromptTokens:      e.PromptTokens,
		CompletionTokens:  e.CompletionTokens,
		StartedAt:         e.StartedAt,
		FinishedAt:        e.FinishedAt,
		CallLeaseUntil:    e.CallLeaseUntil,
		CallOwner:         e.CallOwner,
	}
}

func uintPtr(v *int64) *uint {
	if v == nil {
		return nil
	}
	out := uint(*v) //nolint:gosec // G115: database IDs are non-negative identity values
	return &out
}

func int64Ptr(v *uint) *int64 {
	if v == nil {
		return nil
	}
	out := int64(*v) //nolint:gosec // G115: database IDs are positive identity values far below 2^63
	return &out
}
