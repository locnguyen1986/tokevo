package billing

import (
	"encoding/json"
	"net/http"
	"sort"
	"strings"
	"time"

	"tokevo/contract/billingcontract"
)

type ProviderName string

const (
	ProviderStripe    ProviderName = "stripe"
	ProviderAirwallex ProviderName = "airwallex"
)

func KnownProviders() []ProviderName {
	return []ProviderName{ProviderStripe, ProviderAirwallex}
}

func (p ProviderName) Valid() bool {
	for _, k := range KnownProviders() {
		if p == k {
			return true
		}
	}
	return false
}

func ParseProviderName(s string) (ProviderName, bool) {
	p := ProviderName(strings.ToLower(strings.TrimSpace(s)))
	if p.Valid() {
		return p, true
	}
	return "", false
}

const providerKeySeparator = ":"

func ProviderKey(provider ProviderName, id string) string {
	id = strings.TrimSpace(id)
	if id == "" {
		return ""
	}
	if provider == "" || provider == ProviderStripe {
		return id
	}
	return string(provider) + providerKeySeparator + id
}

func SplitProviderKey(key string) (ProviderName, string) {
	if i := strings.IndexByte(key, ':'); i > 0 {
		if p, ok := ParseProviderName(key[:i]); ok && p != ProviderStripe {
			return p, key[i+1:]
		}
	}
	return ProviderStripe, key
}

type ProviderCapabilities struct {
	HostedSessions          bool
	ServerMintedCheckoutURL bool
	ProviderReceiptURL      bool
	ProviderDefaultCard     bool
	LivemodeOnEvents        bool
	FundsWithdrawnEvents    bool
	SettlementID            bool
	SeparateConfirm         bool
	DisputeListingByTime    bool
	SaveCardDuringPayment   bool
	PausableCards           bool
}

type IdempotencyPolicy struct {
	MaxKeyLen       int
	RetentionWindow time.Duration
}

func (p IdempotencyPolicy) ReDriveAllowed(age time.Duration) bool {
	return p.RetentionWindow > 0 && age >= 0 && age < p.RetentionWindow
}

type WebhookEnvelope struct {
	Headers    map[string][]string
	Body       []byte
	ReceivedAt time.Time
}

func (e WebhookEnvelope) Header(name string) string {
	for k, vs := range e.Headers {
		if strings.EqualFold(k, name) && len(vs) > 0 {
			return vs[0]
		}
	}
	return ""
}

type ProviderEvent struct {
	Provider   ProviderName
	ID         string
	Type       string
	Livemode   bool
	APIVersion string
	Payload    json.RawMessage
	ReceivedAt time.Time
}

func (e ProviderEvent) Key() string { return ProviderKey(e.Provider, e.ID) }

type EventKind string

const (
	EventKindPayment       EventKind = "payment"
	EventKindDispute       EventKind = "dispute"
	EventKindRefund        EventKind = "refund"
	EventKindPaymentMethod EventKind = "payment_method"
)

type PaymentMethodAction string

const (
	PaymentMethodAttach PaymentMethodAction = "attach"
	PaymentMethodDetach PaymentMethodAction = "detach"
)

type EventClassification struct {
	Kind                EventKind
	PaymentMethodAction PaymentMethodAction
	ReReadRequested     bool
	SettlementCommand   string
	DisputeID           string
	DisputeStatusHint   string
	SetupIntentID       string
	PaymentMethodID     string
	CustomerID          string
	RefundID            string
	DepositID           string
	SubjectID           string
	Binding             string
	SessionID           string
	PaymentIntentID     string
	ChargeID            string
	StatusHint          PaymentStatus
	PaidClaim           bool
	FailureCode         string
	FailureMsg          string
	Actionable          bool
}

type HostedPayment struct {
	Provider        ProviderName
	SessionID       string
	PaymentIntentID string
	Launch          HostedLaunch
	Status          string
	PaymentStatus   string
	State           PaymentStatus
	Livemode        bool
	AmountTotal     int64
	Currency        string
	ExpiresAt       time.Time
}

type HostedLaunch struct {
	URL          string `json:"url,omitempty"`
	IntentID     string `json:"intent_id,omitempty"`
	ClientSecret string `json:"client_secret,omitempty"`
	ForSessionID string `json:"-"`
}

func (l HostedLaunch) BrowserLaunched() bool { return l.URL == "" && l.IntentID != "" }

type ConfirmPaymentIntentInput struct {
	DepositID       string
	PaymentIntentID string
	PaymentMethodID string
	OffSession      bool
	IdempotencyKey  string
}

func ConfirmIdempotencyKey(depositID string) string {
	return PaymentIntentIdempotencyKey(depositID) + ":confirm"
}

type ProviderDisputeListing struct {
	Disputes []ProviderDisputeFacts
	Complete bool
}

type PaymentIntentState string

const (
	PaymentIntentRequiresPaymentMethod PaymentIntentState = "requires_payment_method"
	PaymentIntentRequiresAction        PaymentIntentState = "requires_action"
	PaymentIntentProcessing            PaymentIntentState = "processing"
	PaymentIntentSucceeded             PaymentIntentState = "succeeded"
	PaymentIntentCanceled              PaymentIntentState = "canceled"
	PaymentIntentFailed                PaymentIntentState = "failed"
)

func (s PaymentIntentState) Valid() bool {
	switch s {
	case PaymentIntentRequiresPaymentMethod, PaymentIntentRequiresAction, PaymentIntentProcessing,
		PaymentIntentSucceeded, PaymentIntentCanceled, PaymentIntentFailed:
		return true
	}
	return false
}

func (s PaymentIntentState) PaymentStatus() PaymentStatus {
	switch s {
	case PaymentIntentSucceeded:
		return PaymentSucceeded
	case PaymentIntentCanceled:
		return PaymentCancelled
	case PaymentIntentFailed:
		return PaymentFailed
	case PaymentIntentRequiresAction:
		return PaymentRequiresAction
	case PaymentIntentRequiresPaymentMethod:
		return PaymentCheckoutCreated
	case PaymentIntentProcessing:
		return PaymentProcessing
	}
	return PaymentProcessing
}

type SetupState string

const (
	SetupRequiresAction SetupState = "requires_action"
	SetupProcessing     SetupState = "processing"
	SetupSucceeded      SetupState = "succeeded"
	SetupCanceled       SetupState = "canceled"
	SetupFailed         SetupState = "failed"
)

type RefundState string

const (
	RefundPending   RefundState = "pending"
	RefundSucceeded RefundState = "succeeded"
	RefundFailed    RefundState = "failed"
	RefundCanceled  RefundState = "canceled"
)

func (s RefundState) Valid() bool {
	switch s {
	case RefundPending, RefundSucceeded, RefundFailed, RefundCanceled:
		return true
	}
	return false
}

func (s RefundState) Terminal() bool {
	switch s {
	case RefundSucceeded, RefundFailed, RefundCanceled:
		return true
	case RefundPending:
		return false
	}
	return false
}

type ProviderAvailability interface {
	Available() bool
}

type ProviderRegistry struct {
	byName       map[ProviderName]PaymentProvider
	defaultName  ProviderName
	ordered      []ProviderName
	defaultKnown bool
}

func NewProviderRegistry(defaultProvider ProviderName, providers ...PaymentProvider) (*ProviderRegistry, error) {
	r := &ProviderRegistry{byName: map[ProviderName]PaymentProvider{}}
	for _, p := range providers {
		if p == nil {
			continue
		}
		name := p.Name()
		if !name.Valid() {
			return nil, ErrInternal("provider registry: adapter reports unknown provider name "+string(name), nil)
		}
		if _, dup := r.byName[name]; dup {
			return nil, ErrInternal("provider registry: provider "+string(name)+" registered twice", nil)
		}
		if p.Capabilities().DisputeListingByTime {
			if _, ok := p.(DisputeDiscoverer); !ok {
				return nil, ErrInternal("provider registry: adapter "+string(name)+
					" declares DisputeListingByTime but implements no DiscoverDisputes", nil)
			}
		}
		r.byName[name] = p
		r.ordered = append(r.ordered, name)
	}
	sort.Slice(r.ordered, func(i, j int) bool { return r.ordered[i] < r.ordered[j] })
	if len(r.byName) == 0 {
		if defaultProvider != "" {
			return nil, ErrInternal("provider registry: TOKEVO_BILLING_DEFAULT_PAYMENT_PROVIDER names "+
				string(defaultProvider)+" but no provider is configured", nil)
		}
		return r, nil
	}
	if defaultProvider == "" {
		return nil, ErrInternal("provider registry: TOKEVO_BILLING_DEFAULT_PAYMENT_PROVIDER is required "+
			"whenever a payment provider is configured, and it has no default (MP-5)", nil)
	}
	if _, ok := r.byName[defaultProvider]; !ok {
		return nil, ErrInternal("provider registry: TOKEVO_BILLING_DEFAULT_PAYMENT_PROVIDER="+
			string(defaultProvider)+" is not a configured provider (configured: "+r.namesText()+")", nil)
	}
	r.defaultName, r.defaultKnown = defaultProvider, true
	return r, nil
}

func (r *ProviderRegistry) namesText() string {
	out := make([]string, 0, len(r.ordered))
	for _, n := range r.ordered {
		out = append(out, string(n))
	}
	return strings.Join(out, ", ")
}

func (r *ProviderRegistry) Names() []ProviderName {
	out := make([]ProviderName, len(r.ordered))
	copy(out, r.ordered)
	return out
}

func (r *ProviderRegistry) Len() int { return len(r.byName) }

func (r *ProviderRegistry) DefaultName() ProviderName { return r.defaultName }

func (r *ProviderRegistry) Default() (PaymentProvider, error) {
	if !r.defaultKnown {
		return nil, ErrProviderNotConfigured("")
	}
	return r.Get(r.defaultName)
}

func (r *ProviderRegistry) Get(name ProviderName) (PaymentProvider, error) {
	if name == "" {
		return nil, ErrProviderNotConfigured(name)
	}
	p, ok := r.byName[name]
	if !ok {
		return nil, ErrProviderNotConfigured(name)
	}
	if a, ok := p.(ProviderAvailability); ok && !a.Available() {
		return nil, ErrProviderUnavailable(name)
	}
	return p, nil
}

func (r *ProviderRegistry) Has(name ProviderName) bool {
	_, ok := r.byName[name]
	return ok
}

func (r *ProviderRegistry) Each(fn func(PaymentProvider)) {
	for _, n := range r.ordered {
		fn(r.byName[n])
	}
}

const CodeProviderNotConfigured = "provider_not_configured"

func ErrProviderNotConfigured(name ProviderName) *ProtocolError {
	msg := "no payment provider is configured"
	if name != "" {
		msg = "payment provider " + string(name) + " is not configured on this deployment; " +
			"the row is left as it is rather than routed to another provider"
	}
	return &ProtocolError{
		Code: CodeProviderNotConfigured, Status: http.StatusConflict,
		Message: msg, Rule: "MP-4", Alert: billingcontract.AlertPage, Terminal: true,
	}
}

func ErrProviderUnavailable(name ProviderName) *ProtocolError {
	return &ProtocolError{
		Code: CodeBillingUnavailable, Status: http.StatusServiceUnavailable,
		Message: "payment provider " + string(name) + " is unavailable: it could not be reached " +
			"at boot and is being retried in the background",
		Rule: "MP-12", Alert: billingcontract.AlertWarn, Retryable: true,
	}
}
