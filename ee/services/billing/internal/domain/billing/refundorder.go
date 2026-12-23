package billing

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"tokevo/billing/internal/domain/money"
	"tokevo/contract/billingcontract"
)

type RefundOrderState string

const (
	RefundOrderPending           RefundOrderState = "PENDING"
	RefundOrderProviderRequested RefundOrderState = "PROVIDER_REQUESTED"
	RefundOrderSucceeded         RefundOrderState = "SUCCEEDED"
	RefundOrderFailed            RefundOrderState = "FAILED"
)

func AllRefundOrderStates() []RefundOrderState {
	return []RefundOrderState{
		RefundOrderPending, RefundOrderProviderRequested,
		RefundOrderSucceeded, RefundOrderFailed,
	}
}

func (s RefundOrderState) Valid() bool {
	switch s {
	case RefundOrderPending, RefundOrderProviderRequested,
		RefundOrderSucceeded, RefundOrderFailed:
		return true
	}
	return false
}

func (s RefundOrderState) Terminal() bool {
	switch s {
	case RefundOrderSucceeded, RefundOrderFailed:
		return true
	case RefundOrderPending, RefundOrderProviderRequested:
		return false
	}
	return false
}

func (s RefundOrderState) HoldsReservation() bool {
	switch s {
	case RefundOrderPending, RefundOrderProviderRequested:
		return true
	case RefundOrderSucceeded, RefundOrderFailed:
		return false
	}
	return false
}

func CanTransitionRefundOrder(from, to RefundOrderState) bool {
	if !from.Valid() || !to.Valid() {
		return false
	}
	if from == to {
		return true
	}
	switch from {
	case RefundOrderPending:
		return to == RefundOrderProviderRequested || to == RefundOrderFailed
	case RefundOrderProviderRequested:
		return to == RefundOrderSucceeded || to == RefundOrderFailed
	case RefundOrderSucceeded, RefundOrderFailed:
		return false
	}
	return false
}

type RefundOrder struct {
	RefundOrderID string
	DepositID     string
	WalletID      string
	SubjectID     string
	Provider      ProviderName
	GrantID       string

	State   RefundOrderState
	StateAt time.Time

	Amount      money.Amount
	AmountMinor int64
	Currency    string

	ProviderIdempotencyKey     string
	ProviderIdempotencyKeySent string
	ProviderRequest            json.RawMessage
	ProviderRefundID           string
	ProviderRefundStatus       string
	ProviderRefundState        RefundState
	RequestedAt                *time.Time
	LastAttemptAt              *time.Time
	Attempts                   int

	SettledAt     *time.Time
	EffectID      string
	FailedAt      *time.Time
	FailureReason string

	Actor      string
	Reason     string
	OnBehalfOf string

	CreatedAt time.Time
	UpdatedAt time.Time
}

func (o RefundOrder) Age(now time.Time) time.Duration { return now.Sub(o.CreatedAt) }

func (o RefundOrder) InFlight() bool { return !o.State.Terminal() }

func (o RefundOrder) ClaimsProviderRefund(refundID string) bool {
	return refundID != "" && o.ProviderRefundID == refundID
}

func RefundIdempotencyKey(refundOrderID string) string {
	return "refund:" + refundOrderID + ":v1"
}

func RefundDebitSource(refundOrderID string) string { return refundOrderID }

type RefundStore interface {
	ReserveRefund(ctx context.Context, cmd ReserveRefundCommand) (RefundOrderResult, error)
	MarkRefundRequested(ctx context.Context, cmd RefundOrderStepCommand) (RefundOrder, error)
	BindProviderRefund(ctx context.Context, cmd BindProviderRefundCommand) (RefundOrder, error)
	SettleRefund(ctx context.Context, cmd SettleRefundCommand) (RefundOrderResult, error)
	CancelRefundReservation(ctx context.Context, cmd CancelRefundCommand) (RefundOrderResult, error)

	ReadRefundOrder(ctx context.Context, refundOrderID string) (RefundOrder, error)
	RefundOrdersForDeposit(ctx context.Context, depositID string) ([]RefundOrder, error)
	LatestRefundOrders(ctx context.Context, depositIDs []string) (map[string]RefundOrder, error)
	ListRefundOrders(ctx context.Context, q RefundOrderQuery) ([]RefundOrder, error)
	ListRefundOrdersForResume(ctx context.Context, q RefundOrderResumeQuery) ([]RefundOrder, error)
	StampRefundOrderAttempt(ctx context.Context, refundOrderID string, now time.Time) error
	RefundGauges(ctx context.Context) (RefundGaugeSnapshot, error)
	RecordRefundOpsAction(ctx context.Context, cmd RefundOpsAuditCommand) error
}

type ReserveRefundCommand struct {
	RefundOrderID              string
	DepositID                  string
	Actor                      string
	OnBehalfOf                 string
	Reason                     string
	RequestedAmount            money.Amount
	RequestedAmountMinor       int64
	Currency                   string
	ProviderRequest            []byte
	ProviderIdempotencyKeySent string
	Now                        time.Time
}

type RefundOrderStepCommand struct {
	RefundOrderID string
	Now           time.Time
}

type BindProviderRefundCommand struct {
	RefundOrderID    string
	ProviderRefundID string
	Status           string
	State            RefundState
	Now              time.Time
}

type SettleRefundCommand struct {
	RefundOrderID    string
	ProviderRefundID string
	ProviderStatus   string
	ProviderState    RefundState
	Audit            *RefundOpsAuditCommand
	Now              time.Time
}

type CancelRefundCommand struct {
	RefundOrderID string
	Reason        string
	Audit         *RefundOpsAuditCommand
	Now           time.Time
}

type RefundOrderResult struct {
	Order    RefundOrder
	Wallet   Wallet
	Created  bool
	Applied  bool
	Reserved money.Amount
	Effect   EffectResult
}

type RefundOrderQuery struct {
	InFlightOnly bool
	SubjectID    string
	DepositID    string
	MinAge       time.Duration
	Now          time.Time
	Limit        int
}

type RefundOrderResumeQuery struct {
	Now        time.Time
	MinAge     time.Duration
	RetryAfter time.Duration
	Limit      int
}

type RefundGaugeSnapshot struct {
	InFlight        int
	Reserved        money.Amount
	OldestCreatedAt time.Time
}

type RefundOpsAuditCommand struct {
	Action     string
	TargetID   string
	Actor      string
	OnBehalfOf string
	Reason     string
	Detail     map[string]any
	Now        time.Time
}

const (
	CodeRefundNotEligible               = "refund_not_eligible"
	CodeRefundOrderNotFound             = "refund_order_not_found"
	CodeRefundPartialUnsupported        = "refund_partial_unsupported"
	CodeRefundAwaitsOrder               = "refund_awaits_refund_order"
	CodeRefundOrderConflict             = "refund_order_conflict"
	CodeRefundOrderNeedsOperator        = "refund_order_requires_operator_review"
	CodeRefundOrderAwaitsProviderRefund = "refund_order_awaits_provider_refund"
)

const (
	RefundB4bDepositCredited     = "B4b_deposit_credited" //nolint:gosec // G101: a rule identifier, not a credential
	RefundB4bDepositNotReversed  = "B4b_deposit_not_partly_reversed"
	RefundB4bAmountEqualsQuote   = "B4b_amount_equals_quoted_principal"
	RefundB4bGrantBelongsDeposit = "B4b_grant_belongs_to_deposit"
	RefundB4bDepositHasCharge    = "B4b_deposit_has_charge"
)

var refundConditionText = map[string]string{
	billingcontract.RefundArithmetic:        "the credit lot's own totals do not reduce to a remaining figure",
	billingcontract.RefundR1WithinWindow:    "the 24-hour unused-refund window has closed (or this lot never had one)",
	billingcontract.RefundR2NoSettledSpend:  "credit from this purchase has already been spent",
	billingcontract.RefundR3NoActiveHolds:   "an in-flight request is holding credit from this purchase",
	billingcontract.RefundR4NoRefundReserve: "another refund is already reserved against this purchase",
	billingcontract.RefundR5FullOnly:        "refunds are full-only: the amount must be the lot's entire remaining principal",
	billingcontract.RefundR6NotFrozen:       "the wallet is frozen while money is in dispute",
	billingcontract.RefundR7NoDebt:          "the wallet has outstanding debt",
	billingcontract.RefundR8NoDebtRepayment: "this deposit repaid debt when it landed, so part of it was consumed on arrival",
	RefundB4bDepositCredited:                "the deposit was never credited, so there is no principal to give back",
	RefundB4bDepositNotReversed:             "part of this payment has already been refunded or charged back",
	RefundB4bAmountEqualsQuote:              "the lot's remaining principal is not the deposit's quoted principal",
	RefundB4bGrantBelongsDeposit:            "the credit lot named is not the one this deposit created",
	RefundB4bDepositHasCharge: "the deposit has no charge bound, so crash recovery could never " +
		"answer whether a refund happened — reconcile the deposit first",
}

func ExplainRefundConditions(codes []string) string {
	parts := make([]string, 0, len(codes))
	for _, c := range codes {
		if text, ok := refundConditionText[c]; ok {
			parts = append(parts, c+" ("+text+")")
			continue
		}
		parts = append(parts, c)
	}
	return strings.Join(parts, "; ")
}

func ErrRefundNotEligible(depositID string, conditions []string) *ProtocolError {
	return &ProtocolError{
		Code: CodeRefundNotEligible, Status: http.StatusConflict,
		Message: "deposit " + depositID + " is not refundable: " +
			ExplainRefundConditions(conditions),
		Rule: "LG-22", Alert: billingcontract.AlertNone, NoStore: true,
		Conditions: conditions,
	}
}

func ErrRefundOrderNotFound(refundOrderID string) *ProtocolError {
	return &ProtocolError{
		Code: CodeRefundOrderNotFound, Status: http.StatusNotFound,
		Message: "no refund order " + refundOrderID + " is recorded",
		Alert:   billingcontract.AlertNone, NoStore: true,
	}
}

func ErrRefundPartialUnsupported(requested, full money.Amount) *ProtocolError {
	return &ProtocolError{
		Code: CodeRefundPartialUnsupported, Status: http.StatusUnprocessableEntity,
		Message: "refunds are full-only at launch: asked for " + requested.String() +
			" but this purchase's entire refundable principal is " + full.String() +
			"; partial refunds are phase 2",
		Rule: "LG-22", Alert: billingcontract.AlertNone, NoStore: true,
		Conditions: []string{billingcontract.RefundR5FullOnly},
	}
}

func ErrRefundAwaitsOrder(depositID string, order RefundOrder) *ProtocolError {
	return &ProtocolError{
		Code: CodeRefundAwaitsOrder, Status: http.StatusConflict,
		BlockedOnDepositID: depositID,
		Message: "refund order " + order.RefundOrderID + " on deposit " + depositID +
			" is " + string(order.State) + " and still holds a reservation: whether a provider " +
			"refund on this charge is ours or external cannot be decided until it resolves",
		Rule: "B4b-claim", Alert: billingcontract.AlertNone, Retryable: true,
	}
}

func ErrRefundOrderNeedsOperator(refundOrderID, detail string) *ProtocolError {
	return &ProtocolError{
		Code: CodeRefundOrderNeedsOperator, Status: http.StatusConflict,
		Message: "refund order " + refundOrderID + " needs an operator: " + detail,
		Rule:    "B4b-redrive", Alert: billingcontract.AlertPage, Terminal: true,
	}
}
