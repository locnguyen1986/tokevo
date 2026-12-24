package billing

import (
	"context"
	"sort"
	"time"
)

type PaymentProvider interface {
	Name() ProviderName
	Capabilities() ProviderCapabilities
	IdempotencyPolicy() IdempotencyPolicy

	Livemode() bool

	VerifyWebhook(env WebhookEnvelope) (ProviderEvent, error)
	Classify(ev ProviderEvent) (EventClassification, error)

	CreateCustomer(ctx context.Context, in CreateCustomerInput) (string, error)

	CreateHostedPayment(ctx context.Context, in CreateCheckoutInput) (HostedPayment, error)

	ReadPayment(ctx context.Context, checkoutSessionID string) (ProviderPaymentFacts, error)

	ReadDispute(ctx context.Context, disputeID string) (ProviderDisputeFacts, error)

	ReadCharge(ctx context.Context, chargeID string) (ProviderChargeFacts, error)

	ListChargeDisputes(ctx context.Context, chargeID string) (ProviderDisputeListing, error)

	ReadRefund(ctx context.Context, refundID string) (ProviderRefundFacts, error)

	RefundPayment(ctx context.Context, in RefundPaymentInput) (ProviderRefundResult, error)

	CreatePaymentIntent(ctx context.Context, in CreatePaymentIntentInput) (PaymentIntent, error)
	ConfirmPaymentIntent(ctx context.Context, in ConfirmPaymentIntentInput) (PaymentIntent, error)
	ReadPaymentIntent(ctx context.Context, intentID string) (ProviderPaymentFacts, error)
	CancelPaymentIntent(ctx context.Context, intentID string) (ProviderPaymentFacts, error)
	CreateSetupIntent(ctx context.Context, in CreateSetupIntentInput) (SetupIntent, error)
	ReadSetupIntent(ctx context.Context, setupIntentID string) (SetupIntent, error)
	ListPaymentMethods(ctx context.Context, customerID string) ([]ProviderPaymentMethod, error)
	ReadPaymentMethod(ctx context.Context, paymentMethodID string) (ProviderPaymentMethod, error)
	DetachPaymentMethod(ctx context.Context, paymentMethodID string) error
	SetCustomerDefaultPaymentMethod(ctx context.Context, customerID, paymentMethodID string) error
}

type RefundPaymentInput struct {
	RefundOrderID   string
	DepositID       string
	ChargeID        string
	PaymentIntentID string
	AmountMinor     int64
	Currency        string
	Reason          string
	IdempotencyKey  string
}

type ProviderRefundResult struct {
	Refund          ProviderRefund
	ChargeID        string
	IntentID        string
	Livemode        bool
	AlreadyRefunded bool
	Source          string
}

type ProviderRefundFacts struct {
	Provider ProviderName
	Refund   ProviderRefund
	ChargeID string
	IntentID string
	Livemode bool
	Source   string
}

type ProviderDisputeFacts struct {
	Provider    ProviderName
	DisputeID   string
	ChargeID    string
	IntentID    string
	Status      string
	State       DisputeState
	Reason      string
	AmountMinor int64
	Currency    string
	Livemode    bool
	OpenedAt    time.Time
	EvidenceDue *time.Time
	DepositID   string
	SubjectID   string
	Binding     string
	Source      string
}

func (f ProviderDisputeFacts) Key() string { return ProviderKey(f.Provider, f.DisputeID) }

type ProviderRefund struct {
	Provider    ProviderName
	RefundID    string
	AmountMinor int64
	Currency    string
	Status      string
	State       RefundState
	Reason      string
	Created     time.Time
	Metadata    map[string]string
}

func (r ProviderRefund) Key() string { return ProviderKey(r.Provider, r.RefundID) }

func (r ProviderRefund) SucceededStatus() bool { return r.State == RefundSucceeded }

func (r ProviderRefund) TerminalStatus() bool { return r.State.Terminal() }

func (r ProviderRefund) NamesRefundOrder(refundOrderID string) bool {
	if refundOrderID == "" || len(r.Metadata) == 0 {
		return false
	}
	return r.Metadata[RefundOrderMetadataKey] == refundOrderID
}

type ProviderChargeFacts struct {
	Provider             ProviderName
	ChargeID             string
	IntentID             string
	CustomerID           string
	BalanceTransactionID string
	AmountMinor          int64
	AmountRefundedMinor  int64
	Refunded             bool
	Disputed             bool
	Currency             string
	Livemode             bool
	DepositID            string
	SubjectID            string
	Binding              string
	Refunds              []ProviderRefund
	RefundsComplete      bool
	Source               string
}

func (f ProviderChargeFacts) SucceededRefunds() []ProviderRefund {
	out := make([]ProviderRefund, 0, len(f.Refunds))
	for _, r := range f.Refunds {
		if r.SucceededStatus() {
			out = append(out, r)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if !out[i].Created.Equal(out[j].Created) {
			return out[i].Created.Before(out[j].Created)
		}
		return out[i].RefundID < out[j].RefundID
	})
	return out
}

type CreateCustomerInput struct {
	WalletID       string
	SubjectID      string
	Email          string
	Name           string
	IdempotencyKey string
}

type CreateCheckoutInput struct {
	DepositID      string
	SubjectID      string
	CustomerID     string
	GrossMinor     int64
	Currency       string
	PrincipalMinor int64
	FeeMinor       int64
	Description    string
	SuccessURL     string
	CancelURL      string
	IdempotencyKey string
	Binding        string
	ExpiresAt      time.Time
	CustomerEmail  string `json:",omitempty"`
}
