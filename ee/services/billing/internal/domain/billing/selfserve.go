package billing

import (
	"context"
	"net/http"
	"strings"
	"time"

	"tokevo/billing/internal/domain/money"
	"tokevo/contract/billingcontract"
)

type DepositKind string

const (
	DepositKindCheckout  DepositKind = "checkout"
	DepositKindElements  DepositKind = "elements"
	DepositKindAutoTopup DepositKind = "auto_topup"
)

func (k DepositKind) Valid() bool {
	switch k {
	case DepositKindCheckout, DepositKindElements, DepositKindAutoTopup:
		return true
	}
	return false
}

func (k DepositKind) AnchoredOnPaymentIntent() bool {
	return k == DepositKindElements || k == DepositKindAutoTopup
}

type CardEntryMode string

const (
	CardEntryElements CardEntryMode = "elements"
	CardEntryCheckout CardEntryMode = "checkout"
)

func ParseCardEntryMode(s string) (CardEntryMode, bool) {
	switch CardEntryMode(strings.ToLower(strings.TrimSpace(s))) {
	case CardEntryElements:
		return CardEntryElements, true
	case CardEntryCheckout:
		return CardEntryCheckout, true
	}
	return "", false
}

type ReceiptMode string

const (
	ReceiptModeBoth     ReceiptMode = "both"
	ReceiptModeProvider ReceiptMode = "provider"
	ReceiptModeTokevo   ReceiptMode = "tokevo"
)

const receiptModeStripeAlias = "stripe"

func ParseReceiptMode(s string) (ReceiptMode, bool) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case string(ReceiptModeBoth), "":
		return ReceiptModeBoth, true
	case string(ReceiptModeProvider), receiptModeStripeAlias:
		return ReceiptModeProvider, true
	case string(ReceiptModeTokevo):
		return ReceiptModeTokevo, true
	}
	return "", false
}

func (m ReceiptMode) WireValue() string {
	if m == ReceiptModeProvider {
		return receiptModeStripeAlias
	}
	return string(m)
}

func (m ReceiptMode) PublishesProviderReceipt() bool {
	return m == ReceiptModeBoth || m == ReceiptModeProvider
}
func (m ReceiptMode) PublishesTokevoReceipt() bool {
	return m == ReceiptModeBoth || m == ReceiptModeTokevo
}

func (m ReceiptMode) PublishesTokevoReceiptFor(providerHasReceipt bool) bool {
	return m.PublishesTokevoReceipt() || !providerHasReceipt
}

const (
	CodePaymentDeclined       = "payment_declined"
	CodeConflict              = "conflict"
	CodePaymentMethodNotFound = "payment_method_not_found"
	CodeCardEntryUnavailable  = "card_entry_unavailable"
	CodeActivationRefused     = "activation_transition_refused"
	CodeCardUnusable          = "card_unusable"
)

func ErrCardUnusable(id string) *ProtocolError {
	return &ProtocolError{
		Code: CodeCardUnusable, Status: http.StatusConflict,
		Message: "payment method " + id + " is saved but the provider reports it as not " +
			"chargeable right now; choose another card or re-verify this one",
		Rule: "MP-13", Alert: billingcontract.AlertNone,
	}
}

func ErrPaymentMethodNotFound(id string) *ProtocolError {
	return &ProtocolError{
		Code: CodePaymentMethodNotFound, Status: http.StatusNotFound,
		Message: "no payment method " + id + " exists",
		Alert:   billingcontract.AlertNone, NoStore: true,
	}
}

func ErrSelfServeConflict(msg string) *ProtocolError {
	return &ProtocolError{
		Code: CodeConflict, Status: http.StatusConflict,
		Message: msg, Alert: billingcontract.AlertNone,
	}
}

func ErrCardEntryUnavailable() *ProtocolError {
	return &ProtocolError{
		Code: CodeCardEntryUnavailable, Status: http.StatusServiceUnavailable,
		Message: "in-page card entry is not configured on this deployment " +
			"(the default provider has no browser credential configured); use checkout mode",
		Rule: "P2-card-entry", Alert: billingcontract.AlertWarn, Retryable: true,
	}
}

type PaymentMethod struct {
	PaymentMethodID         string
	WalletID                string
	SubjectID               string
	Provider                ProviderName
	ProviderPaymentMethodID string
	Brand                   string
	Last4                   string
	ExpMonth                int
	ExpYear                 int
	IsDefault               bool
	AttachedAt              time.Time
	DetachedAt              *time.Time
}

func (p PaymentMethod) Attached() bool { return p.DetachedAt == nil }

type UpsertPaymentMethodCommand struct {
	SubjectID          string
	Card               ProviderPaymentMethod
	MakeDefaultIfFirst bool
	Now                time.Time
}

type SetupIntentClaim struct {
	SubjectID                  string
	WalletID                   string
	ClientOpKey                string
	Provider                   ProviderName
	ProviderIdempotencyKey     string
	ProviderRequest            []byte
	ProviderIdempotencyKeySent string
	Attempts                   int
	SetupIntentID              string
	CreatedAt                  time.Time
}

const SetupClaimAttempts = 3

func (c SetupIntentClaim) Closed(policy IdempotencyPolicy, now time.Time) bool {
	if c.SetupIntentID != "" || c.Attempts == 0 {
		return false
	}
	if !policy.ReDriveAllowed(now.Sub(c.CreatedAt)) {
		return true
	}
	return c.Attempts >= SetupClaimAttempts
}

const CodeSetupClosed = "setup_closed"

func ErrSetupClosed(clientOpKey string) *ProtocolError {
	return &ProtocolError{
		Code: CodeSetupClosed, Status: http.StatusConflict,
		Message: "setup " + clientOpKey + " could not be created at the provider after " +
			itoa64(SetupClaimAttempts) + " attempts and is closed; start a new setup with a new client_operation_key",
		Rule: "MP-10", Alert: billingcontract.AlertWarn,
	}
}

type PaymentMethodStore interface {
	ReadSubjectByProviderCustomer(ctx context.Context, provider ProviderName, customerID string) (string, error)
	UpsertPaymentMethod(ctx context.Context, cmd UpsertPaymentMethodCommand) (PaymentMethod, bool, error)
	ListPaymentMethods(ctx context.Context, subjectID string) ([]PaymentMethod, error)
	ReadPaymentMethod(ctx context.Context, subjectID, paymentMethodID string) (PaymentMethod, error)
	SetDefaultPaymentMethod(ctx context.Context, subjectID, paymentMethodID string, now time.Time) (PaymentMethod, error)
	DetachPaymentMethod(ctx context.Context, subjectID, paymentMethodID string, now time.Time,
		detach func(ctx context.Context, stripePaymentMethodID string) error) (DetachResult, error)
	MarkPaymentMethodDetached(ctx context.Context, provider ProviderName, providerPaymentMethodID string, now time.Time) (PaymentMethod, bool, error)
	ReconcilePaymentMethods(ctx context.Context, subjectID string, provider ProviderName,
		cards []ProviderPaymentMethod, knownBefore []string, now time.Time) ([]PaymentMethod, error)
	ClaimSetupIntent(ctx context.Context, subjectID, clientOpKey string, provider ProviderName,
		providerIdempotencyKey string, now time.Time) (SetupIntentClaim, bool, error)
	PersistSetupRequest(ctx context.Context, subjectID, clientOpKey string, request []byte, keySent string) error
	RecordSetupAttempt(ctx context.Context, subjectID, clientOpKey string) (int, error)
	StampSetupIntent(ctx context.Context, subjectID, clientOpKey, setupIntentID string) error
}

type DetachResult struct {
	Detached        PaymentMethod
	PromotedDefault *PaymentMethod
}

func SetupIntentIdempotencyKey(walletID, clientOpKey string) string {
	return "setup-intent:" + walletID + ":" + hashString(clientOpKey)[:32]
}

type AutoTopupPolicy struct {
	Enabled        bool
	Threshold      money.Amount
	Amount         money.Amount
	Failures       int
	DisabledReason string
	LastAttemptAt  *time.Time
	LastDepositID  string
	DefaultCard    *PaymentMethod
}

const CodeAutoTopupNotEligible = "auto_topup_not_eligible"

const AutoTopupDisabledAmountNotPurchasable = "amount_not_purchasable"

type SetAutoTopupCommand struct {
	SubjectID string
	Enabled   bool
	Threshold money.Amount
	Amount    money.Amount
	Now       time.Time
}

type AutoTopupCandidate struct {
	SubjectID   string
	WalletID    string
	Amount      money.Amount
	DefaultCard PaymentMethod
}

type AutoTopupOutcomeCommand struct {
	SubjectID   string
	DepositID   string
	Failed      bool
	Reason      string
	MaxFailures int
	Permanent   bool
	Now         time.Time
}

type AutoTopupStore interface {
	ReadAutoTopup(ctx context.Context, subjectID string) (AutoTopupPolicy, error)
	SetAutoTopup(ctx context.Context, cmd SetAutoTopupCommand) (AutoTopupPolicy, error)
	ListAutoTopupCandidates(ctx context.Context, now time.Time, limit int) ([]AutoTopupCandidate, error)
	RecordAutoTopupOutcome(ctx context.Context, cmd AutoTopupOutcomeCommand) (AutoTopupPolicy, error)
	CountAutoTopupDisabled(ctx context.Context) (int, error)
}

func AutoTopupClientKey(walletID string, bucket int64) string {
	return "autotopup:" + walletID + ":" + itoa64(bucket)
}

type SetActivationCommand struct {
	SubjectID   string
	State       ActivationState
	EffectiveAt *time.Time
	Reason      string
	Actor       string
	Force       bool
	Now         time.Time
}

func (c SetActivationCommand) Validate() error {
	if err := ValidateSubjectID(c.SubjectID); err != nil {
		return err
	}
	valid := false
	for _, s := range AllActivationStates() {
		if s == c.State {
			valid = true
		}
	}
	if !valid {
		return ErrInvalidRequest("unknown activation state " + string(c.State))
	}
	if strings.TrimSpace(c.Reason) == "" {
		return ErrInvalidRequest("an activation change requires a reason: it is audited")
	}
	if strings.TrimSpace(c.Actor) == "" {
		return ErrInvalidRequest("an activation change requires an actor")
	}
	return nil
}

func ActivationTransitionAllowed(current Wallet, to ActivationState, now time.Time, force bool) error {
	if to != ActivationEnforced || force {
		return nil
	}
	if current.ActivationState == ActivationEnforced {
		return nil
	}
	if current.ActivationState == ActivationEnforcing && current.ActivationEffectiveAt != nil &&
		!current.ActivationEffectiveAt.After(now) {
		return nil
	}
	return &ProtocolError{
		Code: CodeActivationRefused, Status: http.StatusConflict,
		Message: "wallet is " + string(current.ActivationState) + "; ENFORCED is reachable only from " +
			"ENFORCING with a past effective_at (the two-phase rule), or with force=true",
		Rule: "P2-activation", Alert: billingcontract.AlertNone,
	}
}

type ActivationStore interface {
	SetActivation(ctx context.Context, cmd SetActivationCommand) (Wallet, error)
}

type SubjectKindReader interface {
	SubjectIsPersonal(ctx context.Context, subjectID string) (bool, error)
}

func itoa64(v int64) string {
	if v == 0 {
		return "0"
	}
	neg := v < 0
	if neg {
		v = -v
	}
	var buf [20]byte
	i := len(buf)
	for v > 0 {
		i--
		buf[i] = byte('0' + v%10)
		v /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}
