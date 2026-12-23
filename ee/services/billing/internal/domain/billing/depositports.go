package billing

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"tokevo/billing/internal/domain/money"
	"tokevo/contract/billingcontract"
)

type DepositStore interface {
	ActiveFeeSchedule(ctx context.Context, currency string, at time.Time, isPersonal bool) (FeeSchedule, error)

	EnsureProviderCustomer(ctx context.Context, subjectID string, provider ProviderName,
		bind CustomerBinding) (string, bool, error)

	CreatePurchase(ctx context.Context, cmd CreatePurchaseCommand) (PurchaseResult, error)

	StampPurchaseResponse(ctx context.Context, purchaseOperationID string, response []byte) error

	ReadDeposit(ctx context.Context, depositID string) (Deposit, error)
	AdvanceDeposit(ctx context.Context, cmd AdvanceDepositCommand) (Deposit, error)
	SettleDeposit(ctx context.Context, cmd SettleDepositCommand) (SettleDepositResult, error)
	ListNonterminalDeposits(ctx context.Context, q DepositSweepQuery) ([]Deposit, error)
	ListDepositsBySubject(ctx context.Context, q DepositHistoryQuery) ([]Deposit, error)
	CloseDepositManually(ctx context.Context, cmd CloseDepositCommand) (Deposit, error)
	ParkDeposit(ctx context.Context, cmd ParkDepositCommand) (dep Deposit, parkedNow bool, err error)
	RecordOperatorReconcile(ctx context.Context, cmd OperatorReconcileCommand) (Deposit, error)
	RecordReconcileOutcome(ctx context.Context, depositID string, attempts int, nextAt time.Time, lastErr string) error

	InsertInboxEvent(ctx context.Context, ev PaymentEvent) (duplicate bool, err error)
	ClaimInboxEvents(ctx context.Context, owner string, lease time.Duration, limit int, now time.Time) ([]PaymentEvent, error)
	FinishInboxEvent(ctx context.Context, claim InboxClaim, res InboxResult, now time.Time) error
	FailInboxEvent(ctx context.Context, claim InboxClaim, reason string, nextAt time.Time,
		blockedOnDepositID string) error
	InboxBacklog(ctx context.Context, cutoff time.Time) (count int, oldest time.Time, err error)
	ListInboxEvents(ctx context.Context, q InboxQuery) ([]PaymentEvent, error)
	ReplayInboxEvent(ctx context.Context, providerEventID, actor, onBehalfOf, reason string, now time.Time) (PaymentEvent, error)
}

type CustomerBinding struct {
	Create             func(ctx context.Context, request []byte) (string, error)
	Lookup             func(ctx context.Context) (customerID string, found bool, err error)
	Request            []byte
	IdempotencyKey     string
	IdempotencyKeySent string
	Policy             IdempotencyPolicy
}

const CustomerBindAttempts = 3

func ErrProviderCustomerParked(provider ProviderName, walletID string) *ProtocolError {
	return &ProtocolError{
		Code: CodeBillingUnavailable, Status: http.StatusServiceUnavailable,
		Message: "wallet " + walletID + " could not be bound to a " + string(provider) + " customer after " +
			itoa64(CustomerBindAttempts) + " ambiguous attempts and is parked for an operator; " +
			"supply the customer id through the ops surface",
		Rule: "MP-10", Alert: billingcontract.AlertPage, Retryable: true,
	}
}

type CreatePurchaseCommand struct {
	SubjectID                  string
	ClientOpKey                string
	RequestHash                string
	DepositID                  string
	Provider                   ProviderName
	ProviderIdempotencyKey     string
	ProviderIdempotencyKeySent string
	ProviderRequest            []byte
	Kind                       DepositKind
	Quote                      FeeQuote
	ReviewedQuoteID            string
	Livemode                   bool
	CreditExpiresAt            *time.Time
	CreditRefundableUntil      *time.Time
	CallbackTokenHash          string
	CallbackTokenExpires       *time.Time
	Now                        time.Time
}

type PurchaseResult struct {
	Operation PurchaseOperation
	Deposit   Deposit
	Replayed  bool
}

type AdvanceDepositCommand struct {
	DepositID          string
	To                 PaymentStatus
	From               PaymentStatus
	ProviderCustomerID string
	ProviderSessionID  string
	ProviderPaymentID  string
	FailureCode        string
	FailureMessage     string
	ClearPark          bool
	PaymentIDMustAgree bool
	Now                time.Time
}

type SettleDepositCommand struct {
	DepositID string
	Verified  ProviderPaymentFacts
}

type SettleDepositResult struct {
	DebtRepaid money.Amount
	Spendable  money.Amount
	GrantID    string
	Duplicate  bool
	Deposit    Deposit
	Wallet     Wallet
}

type ProviderPaymentFacts struct {
	Provider             ProviderName
	Paid                 bool
	DepositID            string
	SubjectID            string
	AmountTotalMinor     int64
	Currency             string
	Livemode             bool
	CheckoutSessionID    string
	PaymentIntentID      string
	ChargeID             string
	BalanceTransactionID string
	CustomerID           string
	Binding              string
	AmountRefundedMinor  int64
	Disputed             bool
	ReceiptURL           string
	CardBrand            string
	CardLast4            string
	Source               string

	Status PaymentStatus
}

type ParkDepositCommand struct {
	DepositID string
	Reason    string
	Now       time.Time
}

type OperatorReconcileCommand struct {
	DepositID                string
	Actor                    string
	OnBehalfOf               string
	Reason                   string
	CandidateSessionID       string
	CandidatePaymentIntentID string
	Now                      time.Time
}

type CloseDepositCommand struct {
	DepositID  string
	Actor      string
	OnBehalfOf string
	Reason     string
	Now        time.Time
}

type DepositSweepQuery struct {
	DueBefore             time.Time
	NegativeTerminalSince time.Time
	Now                   time.Time
	CreatedAfter          time.Time
	CreatedBefore         time.Time
	OldestFirst           bool
	IncludeParked         bool
	Limit                 int
}

type DepositHistoryQuery struct {
	SubjectID string
	Before    time.Time
	BeforeID  string
	Limit     int
}

const (
	DefaultDepositHistoryPage = 25
	MaxDepositHistoryPage     = 100
)

func (q DepositHistoryQuery) PageSize() int {
	if q.Limit <= 0 || q.Limit > MaxDepositHistoryPage {
		return DefaultDepositHistoryPage
	}
	return q.Limit
}

type InboxQuery struct {
	States []InboxState
	MinAge time.Duration
	Now    time.Time
	Limit  int
}

func MarshalInboxPayload(raw []byte) (json.RawMessage, error) {
	if !json.Valid(raw) {
		return nil, ErrInvalidRequest("provider event payload is not valid JSON")
	}
	out := make(json.RawMessage, len(raw))
	copy(out, raw)
	return out, nil
}
