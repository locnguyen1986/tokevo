package billing

import (
	"context"
	"time"

	"tokevo/billing/internal/domain/money"
	"tokevo/contract/billingcontract"
)

type Store interface {
	ProvisionWallet(ctx context.Context, subjectID string) (Wallet, bool, error)
	ReadWallet(ctx context.Context, subjectID string) (Wallet, error)
	ReadAuthorization(ctx context.Context, chargeEventID string) (*Authorization, error)
	ReadSubjectStatus(ctx context.Context, subjectID string) (SubjectStatusSnapshot, error)

	CreateGrant(ctx context.Context, cmd CreateGrantCommand) (Grant, error)
	ExpireGrant(ctx context.Context, cmd ExpireGrantCommand) (EffectResult, error)
	ListGrants(ctx context.Context, subjectID string) ([]Grant, error)

	Authorize(ctx context.Context, cmd AuthorizeCommand) (OperationResult, error)
	Resolve(ctx context.Context, cmd ResolveCommand) (OperationResult, error)
	Cancel(ctx context.Context, cmd CancelCommand) (OperationResult, error)
	Strand(ctx context.Context, cmd StrandCommand) (OperationResult, error)

	ApplyReversal(ctx context.Context, cmd ReversalCommand) (ReversalResult, error)
	ApplyLateEvidence(ctx context.Context, cmd LateEvidenceCommand) (LateEvidenceCommandResult, error)

	ApplyLifecycleEvent(ctx context.Context, ev LifecycleEvent) (LifecycleDecision, error)
	SetFreeze(ctx context.Context, cmd FreezeCommand) (Wallet, error)
	ResolveAlias(ctx context.Context, kind AliasKind, value string) (string, AliasResolution, error)
	RecordAlias(ctx context.Context, cmd RecordAliasCommand) error

	CheckWalletInvariants(ctx context.Context, subjectID string) ([]InvariantFailure, error)
}

type CreateGrantCommand struct {
	SubjectID                  string
	SourceKey                  string
	Kind                       GrantKind
	Amount                     money.Amount
	SpendPriority              *int
	ExpiresAt                  *time.Time
	RefundableUntil            *time.Time
	Provenance                 map[string]any
	OriginalLotID              string
	ExpiryExtended             bool
	CountsAsPurchasedPrincipal bool
}

type ExpireGrantCommand struct {
	SubjectID     string
	GrantID       string
	Now           time.Time
	DeferIfFrozen bool
}

type AuthorizeCommand struct {
	ChargeEventID  string
	SubjectID      string
	MaxAmount      money.Amount
	Currency       string
	PricingVersion string
	OperationEpoch time.Time
	OpID           string
	DeadlineAt     *time.Time
	Now            time.Time
}

type ResolveCommand struct {
	ChargeEventID  string
	Resolution     Resolution
	OperationEpoch time.Time
	OpID           string
	Now            time.Time
}

type CancelCommand struct {
	ChargeEventID   string
	CancelReason    string
	NonContactProof string
	OperationEpoch  time.Time
	OpID            string
	Now             time.Time
}

type StrandCommand struct {
	ChargeEventID  string
	StrandReason   string
	OperationEpoch time.Time
	OpID           string
	Now            time.Time
}

type OperationResult struct {
	ChargeEventID string
	State         billingcontract.AuthorizationState
	Code          string
	HTTPStatus    int
	Alert         billingcontract.AlertLevel
	DecidedBy     string
	StoredResult  bool
	NoStore       bool

	Reserved       money.Amount
	Allocations    []Allocation
	Obligations    Obligations
	CustomerCharge money.Amount
	Currency       string
	Wallet         Wallet
	Problem        string
}

type EffectResult struct {
	EffectID  string
	Duplicate bool
	Amount    money.Amount
	Wallet    Wallet
}

type ReversalCommand struct {
	SubjectID  string
	DisputeID  string
	DepositID  string
	Amount     money.Amount
	IncurredAt time.Time
	Origin     ReversalOrigin
	Now        time.Time
}

type ReversalOrigin string

const (
	ReversalOriginDispute        ReversalOrigin = ""
	ReversalOriginExternalRefund ReversalOrigin = "external_refund"
)

func (o ReversalOrigin) Valid() bool {
	switch o {
	case ReversalOriginDispute, ReversalOriginExternalRefund:
		return true
	}
	return false
}

type ReversalResult struct {
	EffectID    string
	Duplicate   bool
	Revoked     money.Amount
	DebtCreated money.Amount
	Wallet      Wallet
}

type LateEvidenceCommand struct {
	Evidence LateEvidence
	Now      time.Time
}

type LateEvidenceCommandResult struct {
	Result         CorrectionResult
	Outcome        CorrectionOutcome
	CreditEffectID string
	Wallet         Wallet
}

type FreezeCommand struct {
	SubjectID string
	Freeze    bool
	Reason    string
	Actor     string
	Force     bool
	Now       time.Time
}

type LifecycleEvent struct {
	Kind           LifecycleEventKind
	SubjectID      string
	EventID        string
	SubjectVersion int64
	IntoSubjectID  string
	IsPersonal     bool
	DisplayName    string
	DisplaySlug    string
	Actor          string
	Payload        map[string]any
	OccurredAt     time.Time
	Now            time.Time
}

type RecordAliasCommand struct {
	Kind      AliasKind
	Value     string
	SubjectID string
	Retired   bool
	Actor     string
	Reason    string
}
