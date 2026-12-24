package billing

import (
	"context"
	"net/http"
	"time"

	"tokevo/billing/internal/domain/money"
	"tokevo/contract/billingcontract"
)

type DisputeState string

const (
	DisputeWarning       DisputeState = "WARNING"
	DisputeWarningClosed DisputeState = "WARNING_CLOSED"
	DisputeNeedsResponse DisputeState = "NEEDS_RESPONSE"
	DisputeUnderReview   DisputeState = "UNDER_REVIEW"
	DisputeWon           DisputeState = "WON"
	DisputeLost          DisputeState = "LOST"
	DisputePrevented     DisputeState = "PREVENTED"
)

func disputeStateRank(s DisputeState) (int, bool) {
	switch s {
	case DisputeWarning:
		return 0, true
	case DisputeWarningClosed:
		return 1, true
	case DisputeNeedsResponse, DisputeUnderReview:
		return 2, true
	case DisputeWon, DisputeLost, DisputePrevented:
		return 3, true
	}
	return 0, false
}

func DisputeStateRank(s DisputeState) (int, bool) { return disputeStateRank(s) }

func AllDisputeStates() []DisputeState {
	return []DisputeState{
		DisputeWarning, DisputeWarningClosed, DisputeNeedsResponse,
		DisputeUnderReview, DisputeWon, DisputeLost, DisputePrevented,
	}
}

func (s DisputeState) Valid() bool {
	_, ok := disputeStateRank(s)
	return ok
}

func (s DisputeState) Open() bool {
	switch s {
	case DisputeWarning, DisputeNeedsResponse, DisputeUnderReview:
		return true
	case DisputeWarningClosed, DisputeWon, DisputeLost, DisputePrevented:
		return false
	}
	return false
}

func (s DisputeState) Terminal() bool {
	switch s {
	case DisputeWon, DisputeLost, DisputePrevented:
		return true
	case DisputeWarning, DisputeWarningClosed, DisputeNeedsResponse, DisputeUnderReview:
		return false
	}
	return false
}

func (s DisputeState) FundsWithdrawn() bool {
	switch s {
	case DisputeNeedsResponse, DisputeUnderReview, DisputeWon, DisputeLost:
		return true
	case DisputeWarning, DisputeWarningClosed, DisputePrevented:
		return false
	}
	return false
}

func (s DisputeState) CompensationDue() bool {
	switch s {
	case DisputeWon, DisputePrevented:
		return true
	case DisputeWarning, DisputeWarningClosed, DisputeNeedsResponse, DisputeUnderReview, DisputeLost:
		return false
	}
	return false
}

func CanTransitionDispute(from, to DisputeState) bool {
	fr, okF := disputeStateRank(from)
	tr, okT := disputeStateRank(to)
	if !okF || !okT {
		return false
	}
	if from == to {
		return true
	}
	if tr > fr {
		return true
	}
	return tr == fr && tr == 2
}

type Dispute struct {
	DisputeID         string
	Provider          ProviderName
	ProviderDisputeID string
	DepositID         string
	WalletID          string
	SubjectID         string
	ChargeID          string
	IntentID          string
	Livemode          bool
	State             DisputeState
	StateAt           time.Time
	ClosedAt          *time.Time
	OpenedAt          time.Time
	EvidenceDue       *time.Time

	ProviderStatus string
	Reason         string
	AmountMinor    int64
	Currency       string
	Amount         money.Amount

	DebitSettledAt     *time.Time
	DebitWalletVersion int64
	DebitedAmount      money.Amount
	PlatformLossAmount money.Amount
	CompensatedAt      *time.Time
	CompensatedAmount  money.Amount

	CreatedAt time.Time
	UpdatedAt time.Time
}

func (d Dispute) Age(now time.Time) time.Duration { return now.Sub(d.OpenedAt) }

func (d Dispute) HoldsWallet() bool {
	return d.State.Open() || (d.State.FundsWithdrawn() && !d.DebitApplied())
}

func (d Dispute) DebitApplied() bool { return d.DebitSettledAt != nil }

func (d Dispute) Compensated() bool { return d.CompensatedAt != nil }

type DisputeReversalPlan struct {
	Reversal     money.Amount
	PlatformLoss money.Amount
}

func PlanDisputeReversal(withdrawn, exposure money.Amount) (DisputeReversalPlan, error) {
	if withdrawn.IsNegative() || exposure.IsNegative() {
		return DisputeReversalPlan{}, ErrInvalidRequest(
			"a reversal plan needs a non-negative withdrawal and a non-negative exposure")
	}
	reversal := money.Min(withdrawn, exposure)
	loss, err := money.Sub(withdrawn, reversal)
	if err != nil {
		return DisputeReversalPlan{}, ErrInternal("dispute reversal split overflowed", err)
	}
	return DisputeReversalPlan{Reversal: reversal, PlatformLoss: loss}, nil
}

func DisputeDebitCommand(disputeID string) string { return "dispute:" + disputeID + ":debit" }

func DisputeReversalCommand(disputeID string) string { return "dispute:" + disputeID + ":reversal" }

func ExternalRefundCommand(chargeID string) string { return "refund:" + chargeID + ":external" }

func ExternalRefundSource(refundID string) string { return ExternalRefundSourcePrefix + refundID }

const ExternalRefundSourcePrefix = "refund:"

type DisputeStore interface {
	SettleDispute(ctx context.Context, cmd SettleDisputeCommand) (SettleDisputeResult, error)
	ApplyExternalRefund(ctx context.Context, cmd ExternalRefundApplyCommand) (ExternalRefundResult, error)
	ReadDispute(ctx context.Context, disputeID string) (Dispute, error)
	ListDisputes(ctx context.Context, q DisputeQuery) ([]DisputeListing, error)
	ListDisputesForReread(ctx context.Context, q DisputeRereadQuery) ([]DisputeListing, error)
	StampDisputeReread(ctx context.Context, disputeID string, now time.Time) error
	DisputeGauges(ctx context.Context) (DisputeGaugeSnapshot, error)
	ReadDepositByCharge(ctx context.Context, provider ProviderName, chargeID string) (Deposit, error)
	InternalRefundExists(ctx context.Context, providerRefundID string) (bool, error)
	AcquireFreezeHold(ctx context.Context, cmd AcquireFreezeHoldCommand) (FreezeResult, error)
	ReleaseFreezeHold(ctx context.Context, cmd ReleaseFreezeHoldCommand) (FreezeResult, error)
	ListFreezeHolds(ctx context.Context, subjectID string, activeOnly bool) ([]FreezeHold, error)
	RecordDisputeOpsAction(ctx context.Context, cmd DisputeOpsAuditCommand) error
}

type SettleDisputeCommand struct {
	Facts     ProviderDisputeFacts
	DepositID string
	Audit     *DisputeOpsAuditCommand
	WriteOff  WriteOffDecision
	Now       time.Time
}

type WriteOffDecision string

const (
	WriteOffCustomerDebt WriteOffDecision = "customer_debt"
	WriteOffPlatformLoss WriteOffDecision = "platform_loss"
)

func (d WriteOffDecision) Valid() bool {
	return d == WriteOffCustomerDebt || d == WriteOffPlatformLoss
}

func (p DisputeReversalPlan) Absorb(amount money.Amount) (DisputeReversalPlan, error) {
	if amount.IsNegative() || amount > p.Reversal {
		return DisputeReversalPlan{}, ErrInvalidRequest("a platform loss cannot exceed the reversal it replaces")
	}
	reversal, err := money.Sub(p.Reversal, amount)
	if err != nil {
		return DisputeReversalPlan{}, ErrInternal("dispute reversal split overflowed", err)
	}
	loss, err := money.Add(p.PlatformLoss, amount)
	if err != nil {
		return DisputeReversalPlan{}, ErrInternal("dispute reversal split overflowed", err)
	}
	return DisputeReversalPlan{Reversal: reversal, PlatformLoss: loss}, nil
}

type SettleDisputeResult struct {
	Dispute                    Dispute
	Wallet                     Wallet
	Created                    bool
	StateChanged               bool
	Debited                    bool
	DebitDeferred              bool
	DebitDeferredBy            money.Amount
	DebitDeferredOnRefundOrder string
	WriteOffReview             money.Amount
	Plan                       DisputeReversalPlan
	Reversal                   ReversalResult
	Compensated                bool
	Compensation               CompensationSummary
	FrozeWallet                bool
	ThawedWallet               bool
	FreezeSuppressed           bool
	RemainingFreezes           int
	TransitionRefused          bool
}

type CompensationSummary struct {
	RestoredInPlace         money.Amount
	RedirectedToReplacement money.Amount
	DebtReduced             money.Amount
	Restitutions            []string
}

type ExternalRefundApplyCommand struct {
	DepositID string
	Charge    ProviderChargeFacts
	Refund    ProviderRefund
	Now       time.Time
}

type ExternalRefundResult struct {
	Deposit  Deposit
	Wallet   Wallet
	Applied  bool
	Settled  bool
	Plan     DisputeReversalPlan
	Reversal ReversalResult
}

type DisputeQuery struct {
	OpenOnly  bool
	MinAge    time.Duration
	SubjectID string
	Now       time.Time
	Limit     int
}

type DisputeRereadQuery struct {
	Now        time.Time
	MinAge     time.Duration
	RetryAfter time.Duration
	Limit      int
}

type DisputeGaugeSnapshot struct {
	OpenDisputes   int
	FrozenWallets  int
	OldestOpenedAt time.Time
}

type DisputeListing struct {
	Dispute           Dispute
	WalletFrozen      bool
	FrozenReason      string
	ActiveFreezeHolds int
	OutstandingDebt   money.Amount
	WriteOffReview    money.Amount
}

type DisputeOpsAuditCommand struct {
	Action     string
	DisputeID  string
	Actor      string
	OnBehalfOf string
	Reason     string
	Detail     map[string]any
	Now        time.Time
}

const (
	CodeDisputeNotFound       = "dispute_not_found"
	CodeDisputeNotInReview    = "dispute_not_in_review"
	CodeDisputeUnattributable = "dispute_unattributable"
	CodeDisputeNotTerminal    = "dispute_not_terminal"
	CodeDisputeTransition     = "dispute_transition_refused"
	CodeFreezeHoldHeld        = "wallet_freeze_still_held"
	CodeRefundAwaitsDispute   = "refund_awaits_dispute"
)

func ErrDisputeTransition(disputeID string, from, to DisputeState) *ProtocolError {
	return &ProtocolError{
		Code: CodeDisputeTransition, Status: http.StatusConflict,
		Message: "dispute " + disputeID + " cannot move from " + string(from) + " to " + string(to) +
			": the dispute state machine is monotone",
		Rule: "B4a-monotone", Alert: billingcontract.AlertWarn,
	}
}

func ErrDisputeNotFound(disputeID string) *ProtocolError {
	return &ProtocolError{
		Code: CodeDisputeNotFound, Status: http.StatusNotFound,
		Message: "no dispute " + disputeID + " is recorded",
		Alert:   billingcontract.AlertNone, NoStore: true,
	}
}

func ErrDisputeUnattributable(kind, providerID, detail string) *ProtocolError {
	return &ProtocolError{
		Code: CodeDisputeUnattributable, Status: http.StatusConflict,
		Message: "provider " + kind + " " + providerID + " does not resolve to any deposit: " + detail +
			"; it is recorded and refused, never applied",
		Rule: "B4a-attribution", Alert: billingcontract.AlertPage, Terminal: true,
	}
}

func ErrDisputeNotTerminal(disputeID, providerStatus string) *ProtocolError {
	return &ProtocolError{
		Code: CodeDisputeNotTerminal, Status: http.StatusConflict,
		Message: "the provider reports dispute " + disputeID + " as " + providerStatus +
			", which is not a terminal verdict; a manual close records a verdict the webhook " +
			"missed, it does not reach one on the provider's behalf",
		Rule: "B4a-manual-close", Alert: billingcontract.AlertNone,
	}
}

func ErrDisputeNotInReview(disputeID string) *ProtocolError {
	return &ProtocolError{
		Code: CodeDisputeNotInReview, Status: http.StatusConflict,
		Message: "dispute " + disputeID + " is not waiting for a decision about written-off credit",
		Rule:    "B4a-write-off", Alert: billingcontract.AlertNone,
	}
}
