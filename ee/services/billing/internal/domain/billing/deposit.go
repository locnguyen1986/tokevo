package billing

import (
	"net/http"
	"time"

	"tokevo/billing/internal/domain/money"
	"tokevo/contract/billingcontract"
)

type PaymentStatus string

const (
	PaymentCreated         PaymentStatus = "CREATED"
	PaymentCheckoutCreated PaymentStatus = "CHECKOUT_CREATED"
	PaymentProcessing      PaymentStatus = "PROCESSING"
	PaymentRequiresAction  PaymentStatus = "REQUIRES_ACTION"
	PaymentSucceeded       PaymentStatus = "SUCCEEDED"
	PaymentFailed          PaymentStatus = "FAILED"
	PaymentCancelled       PaymentStatus = "CANCELLED"
)

func paymentStatusRank(s PaymentStatus) (int, bool) {
	switch s {
	case PaymentCreated:
		return 0, true
	case PaymentCheckoutCreated:
		return 1, true
	case PaymentProcessing, PaymentRequiresAction:
		return 2, true
	case PaymentFailed, PaymentCancelled:
		return 3, true
	case PaymentSucceeded:
		return 4, true
	}
	return 0, false
}

func (s PaymentStatus) IsTerminal() bool {
	switch s {
	case PaymentSucceeded, PaymentFailed, PaymentCancelled:
		return true
	case PaymentCreated, PaymentCheckoutCreated, PaymentProcessing, PaymentRequiresAction:
		return false
	}
	return false
}

func (s PaymentStatus) Valid() bool {
	_, ok := paymentStatusRank(s)
	return ok
}

func CanTransition(from, to PaymentStatus) bool {
	fr, okF := paymentStatusRank(from)
	tr, okT := paymentStatusRank(to)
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

type Deposit struct {
	DepositID       string
	WalletID        string
	SubjectID       string
	PaymentStatus   PaymentStatus
	PaymentStatusAt time.Time
	FailureCode     string
	FailureMessage  string

	CreditedPrincipal        money.Amount
	CreditedAt               *time.Time
	DebtRepaidAmount         money.Amount
	GrantID                  string
	RefundedTotal            money.Amount
	ReversedTotal            money.Amount
	ReversalCompensatedTotal money.Amount
	ReversibleExposure       money.Amount

	Quote FeeQuote

	CreditExpiresAt       *time.Time
	CreditRefundableUntil *time.Time

	Kind DepositKind

	Provider ProviderName

	Livemode             bool
	ProviderCustomerID   string
	ProviderSessionID    string
	ProviderPaymentID    string
	ProviderChargeID     string
	ProviderSettlementID string
	ProviderReceiptURL   string
	CardBrand            string
	CardLast4            string

	CallbackTokenHash      string
	CallbackTokenExpiresAt *time.Time

	ReconcileAttempts int
	NextReconcileAt   time.Time
	LastReconciledAt  *time.Time
	LastError         string
	ManuallyClosedAt  *time.Time
	ManualCloseReason string
	ManualCloseActor  string

	ParkedAt   *time.Time
	ParkReason string

	CreatedAt time.Time
	UpdatedAt time.Time
}

func (d Deposit) Nonterminal() bool {
	return !d.PaymentStatus.IsTerminal() && d.ManuallyClosedAt == nil
}

const DefaultTerminalGrace = 72 * time.Hour

func (d Deposit) InTerminalGrace(now time.Time, grace time.Duration) bool {
	if grace <= 0 || d.ManuallyClosedAt != nil || !d.CreditedPrincipal.IsZero() {
		return false
	}
	switch d.PaymentStatus {
	case PaymentFailed, PaymentCancelled:
	default:
		return false
	}
	return now.Sub(d.PaymentStatusAt) < grace
}

func (d Deposit) Parked() bool { return d.ParkedAt != nil }

func (d Deposit) HasProviderObject() bool {
	return d.ProviderSessionID != "" || d.ProviderPaymentID != ""
}

type AnchorKind string

const (
	AnchorNone          AnchorKind = ""
	AnchorSession       AnchorKind = "session"
	AnchorPaymentIntent AnchorKind = "payment_intent"
)

type DepositAnchor struct {
	Kind AnchorKind
	ID   string
}

func (d Deposit) Anchor() DepositAnchor {
	switch {
	case d.ProviderSessionID != "":
		return DepositAnchor{Kind: AnchorSession, ID: d.ProviderSessionID}
	case d.ProviderPaymentID != "":
		return DepositAnchor{Kind: AnchorPaymentIntent, ID: d.ProviderPaymentID}
	}
	return DepositAnchor{}
}

func (d Deposit) AnchoredOnPaymentIntent() bool {
	return d.Anchor().Kind == AnchorPaymentIntent
}

func (d Deposit) NeedsReconcile(now time.Time, grace time.Duration) bool {
	if d.Parked() {
		return false
	}
	return d.Nonterminal() || d.InTerminalGrace(now, grace)
}

func (d Deposit) DisplayStatus() string {
	switch {
	case d.ManuallyClosedAt != nil && d.CreditedPrincipal.IsZero():
		return "closed"
	case d.CreditedPrincipal.IsPositive() && d.RefundedTotal == d.CreditedPrincipal:
		return "refunded"
	case d.CreditedPrincipal.IsPositive() && d.RefundedTotal.IsPositive():
		return "partially_refunded"
	case d.CreditedPrincipal.IsPositive() && d.ReversedTotal.IsPositive() &&
		d.ReversedTotal != d.ReversalCompensatedTotal:
		if d.ReversibleExposure.IsZero() {
			return "charged_back"
		}
		return "partially_charged_back"
	case d.CreditedPrincipal.IsPositive():
		return "credited"
	case d.PaymentStatus == PaymentSucceeded:
		return "paid_pending_credit"
	case d.PaymentStatus == PaymentFailed:
		return "failed"
	case d.PaymentStatus == PaymentCancelled:
		return "cancelled"
	default:
		return "pending"
	}
}

func ErrDepositTransition(depositID string, from, to PaymentStatus) *ProtocolError {
	return &ProtocolError{
		Code: CodeDepositTerminal, Status: http.StatusConflict,
		Message: "deposit " + depositID + " cannot move from " + string(from) + " to " + string(to) +
			": payment status is monotone",
		Rule: "B3-monotone", Alert: billingcontract.AlertWarn,
	}
}

func (d Deposit) ProvenanceConflict(facts ProviderPaymentFacts) error {
	for _, c := range []struct {
		object, claimed, bound string
	}{
		{"payment provider", string(facts.Provider), string(d.Provider)},
		{"checkout session", facts.CheckoutSessionID, d.ProviderSessionID},
		{"payment intent", facts.PaymentIntentID, d.ProviderPaymentID},
		{"charge", facts.ChargeID, d.ProviderChargeID},
		{"balance transaction", facts.BalanceTransactionID, d.ProviderSettlementID},
		{"customer", facts.CustomerID, d.ProviderCustomerID},
	} {
		if c.claimed == "" || c.bound == "" || c.claimed == c.bound {
			continue
		}
		return ErrProviderProvenanceConflict(d.DepositID, c.object, c.claimed, c.bound)
	}
	return nil
}

func ErrProviderProvenanceConflict(depositID, object, claimed, bound string) *ProtocolError {
	return &ProtocolError{
		Code: CodeVerificationFailed, Status: http.StatusConflict,
		Message: "the provider facts name " + object + " " + claimed + " but deposit " +
			depositID + " is bound to " + bound +
			"; two provider objects for one deposit is either two payments or a foreign event",
		Rule: "B3-provenance", Alert: billingcontract.AlertPage, Terminal: true,
	}
}

func ErrUnconfirmablePayment(depositID, detail string) *ProtocolError {
	return &ProtocolError{
		Code: CodeVerificationFailed, Status: http.StatusConflict,
		Message: "cannot confirm the provider payment for deposit " + depositID +
			" against the configured provider account: " + detail,
		Rule: "B3-confirm", Alert: billingcontract.AlertPage, Terminal: true,
	}
}

func ErrDepositNotFound(depositID string) *ProtocolError {
	return &ProtocolError{
		Code: CodeDepositNotFound, Status: http.StatusNotFound,
		Message: "no deposit " + depositID + " exists",
		Alert:   billingcontract.AlertNone, NoStore: true,
	}
}
