package billing

import (
	"crypto/sha256"
	"encoding/hex"
	"time"
)

type CreatePaymentIntentInput struct {
	DepositID        string
	SubjectID        string
	CustomerID       string
	GrossMinor       int64
	Currency         string
	PrincipalMinor   int64
	FeeMinor         int64
	Description      string
	IdempotencyKey   string
	Binding          string
	PaymentMethodID  string
	SaveForFutureUse bool
	OffSession       bool
	CustomerEmail    string `json:",omitempty"`
}

type PaymentIntent struct {
	Provider        ProviderName
	ID              string
	ClientSecret    string
	Status          string
	State           PaymentIntentState
	Livemode        bool
	AmountMinor     int64
	Currency        string
	CustomerID      string
	PaymentMethodID string
	LatestChargeID  string
	Declined        bool
	FailureCode     string
	FailureMessage  string
}

func (p PaymentIntent) RequiresAction() bool { return p.State == PaymentIntentRequiresAction }

func (p PaymentIntent) Succeeded() bool { return p.State == PaymentIntentSucceeded }

func (p PaymentIntent) PaymentStatus() PaymentStatus { return p.State.PaymentStatus() }

func PaymentIntentIdempotencyKey(depositID string) string {
	return "deposit-payment-intent:" + depositID
}

type CreateSetupIntentInput struct {
	WalletID       string
	SubjectID      string
	CustomerID     string
	IdempotencyKey string
}

type SetupIntent struct {
	Provider        ProviderName
	ID              string
	ClientSecret    string
	Status          string
	State           SetupState
	CustomerID      string
	PaymentMethodID string
	Livemode        bool
}

func (s SetupIntent) Succeeded() bool { return s.State == SetupSucceeded }

type ProviderPaymentMethod struct {
	Provider   ProviderName
	ID         string
	CustomerID string
	Usable     bool
	Brand      string
	Last4      string
	ExpMonth   int
	ExpYear    int
	Livemode   bool
	Created    time.Time
}

func hashString(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}
