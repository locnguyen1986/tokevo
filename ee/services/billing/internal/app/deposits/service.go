package deposits

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/rs/zerolog/log"

	"tokevo/billing/internal/domain/billing"
	"tokevo/billing/internal/domain/money"
	"tokevo/contract/billingcontract"
)

type Config struct {
	ReturnBaseURL      string
	AppReturnURL       string
	CreditLifetime     time.Duration
	RefundWindow       time.Duration
	CallbackTokenTTL   time.Duration
	CheckoutSessionTTL time.Duration
	Currency           string
	TerminalGrace      time.Duration
	BindingSecrets     []string

	CardEntry            billing.CardEntryMode
	ClientConfigured     func(billing.ProviderName) bool
	AutoTopupMaxFailures int
}

func (c Config) withDefaults() Config {
	if c.CreditLifetime == 0 {
		c.CreditLifetime = 365 * 24 * time.Hour
	}
	if c.RefundWindow == 0 {
		c.RefundWindow = 24 * time.Hour
	}
	if c.CallbackTokenTTL == 0 {
		c.CallbackTokenTTL = 48 * time.Hour
	}
	if c.CheckoutSessionTTL == 0 {
		c.CheckoutSessionTTL = time.Hour
	}
	if c.Currency == "" {
		c.Currency = "USD"
	}
	if c.TerminalGrace == 0 {
		c.TerminalGrace = billing.DefaultTerminalGrace
	}
	if c.CardEntry == "" {
		c.CardEntry = billing.CardEntryElements
	}
	if c.AutoTopupMaxFailures <= 0 {
		c.AutoTopupMaxFailures = 2
	}
	return c
}

type Service struct {
	store          billing.DepositStore
	providers      *billing.ProviderRegistry
	disputes       billing.DisputeStore
	refunds        billing.RefundStore
	paymentMethods billing.PaymentMethodStore
	autoTopup      billing.AutoTopupStore
	subjectKind    billing.SubjectKindReader
	cfg            Config
	binder         billing.DepositBinder
	metrics        *Metrics
	now            func() time.Time
}

func New(store billing.DepositStore, providers *billing.ProviderRegistry, cfg Config, metrics *Metrics, now func() time.Time) (*Service, error) {
	if store == nil || providers == nil || providers.Len() == 0 {
		return nil, billing.ErrInternal("the deposit flow needs a store and at least one payment provider", nil)
	}
	cfg = cfg.withDefaults()
	base := strings.TrimRight(strings.TrimSpace(cfg.ReturnBaseURL), "/")
	if base == "" {
		return nil, billing.ErrInternal(
			"TOKEVO_BILLING_CHECKOUT_RETURN_BASE_URL is required: a Checkout session needs a "+
				"success and cancel URL, and billing will not take one from the client", nil)
	}
	if !strings.HasPrefix(base, "https://") && !strings.HasPrefix(base, "http://") {
		return nil, billing.ErrInternal("the checkout return base URL must be absolute", nil)
	}
	cfg.ReturnBaseURL = base
	if app := strings.TrimRight(strings.TrimSpace(cfg.AppReturnURL), "/"); app != "" {
		if !strings.HasPrefix(app, "https://") && !strings.HasPrefix(app, "http://") {
			return nil, billing.ErrInternal("the checkout app return URL must be absolute (http or https)", nil)
		}
		cfg.AppReturnURL = app
	} else {
		cfg.AppReturnURL = ""
	}
	if cfg.CallbackTokenTTL <= cfg.CheckoutSessionTTL {
		return nil, billing.ErrInternal(
			"the checkout callback token TTL must exceed the checkout session TTL", nil)
	}
	if metrics == nil {
		metrics = NewMetrics()
	}
	if now == nil {
		now = func() time.Time { return time.Now().UTC() }
	}
	binder, err := billing.NewDepositBinder(cfg.BindingSecrets)
	if err != nil {
		return nil, err
	}
	if !binder.Enabled() {
		log.Warn().Msg("TOKEVO_BILLING_DEPOSIT_BINDING_SECRETS unset; a provider event that can " +
			"only be attributed through metadata will be REFUSED rather than credited")
	}
	svc := &Service{
		store: store, providers: providers, cfg: cfg,
		binder: binder, metrics: metrics, now: now,
	}
	if ds, ok := store.(billing.DisputeStore); ok {
		svc.disputes = ds
	} else {
		log.Warn().Msg("the deposit store does not implement the dispute port; " +
			"dispute and dashboard-refund events will be recorded and refused")
	}
	if _, ok := store.(billing.DisputeDiscoveryStore); !ok {
		log.Warn().Msg("the deposit store does not implement the dispute discovery port; " +
			"the dispute discovery pass is disabled")
	}
	if rs, ok := store.(billing.RefundStore); ok {
		svc.refunds = rs
	} else {
		log.Warn().Msg("the deposit store does not implement the refund-order port; " +
			"the admin refund verb will answer 503 until the B4b schema is deployed")
	}
	svc.paymentMethods, _ = store.(billing.PaymentMethodStore)
	svc.autoTopup, _ = store.(billing.AutoTopupStore)
	svc.subjectKind, _ = store.(billing.SubjectKindReader)
	if svc.paymentMethods == nil || svc.autoTopup == nil {
		log.Warn().Msg("the deposit store does not implement the saved-card / auto top-up ports; " +
			"those verbs will answer 503 and the auto top-up job will not run")
	}
	return svc, nil
}

type CreateRequest struct {
	SubjectID       string
	ClientOpKey     string
	ReviewedQuoteID string
	Amount          string
	Currency        string

	Mode              string
	PaymentMethodID   string
	SavePaymentMethod bool
	PrincipalEmail    string

	Kind       billing.DepositKind
	Provider   billing.ProviderName
	OffSession bool
}

type CreateResponse struct {
	DepositID     string                `json:"deposit_id"`
	Status        string                `json:"status"`
	Provider      string                `json:"provider"`
	CheckoutURL   string                `json:"checkout_url"`
	HostedLaunch  *billing.HostedLaunch `json:"hosted_launch,omitempty"`
	SessionID     string                `json:"checkout_session_id"`
	Quote         quoteDTO              `json:"quote"`
	Replayed      bool                  `json:"replayed"`
	ExpiresAt     *time.Time            `json:"checkout_expires_at,omitempty"`
	CallbackToken string                `json:"callback_token,omitempty"`

	DepositKind     string `json:"deposit_kind"`
	PaymentIntentID string `json:"payment_intent_id"`
	ClientSecret    string `json:"client_secret,omitempty"`
	RequiresAction  bool   `json:"requires_action"`
	FailureCode     string `json:"failure_code,omitempty"`
	FailureMessage  string `json:"failure_message,omitempty"`
}

type quoteDTO struct {
	FeeScheduleID  string `json:"fee_schedule_id"`
	Currency       string `json:"currency"`
	Principal      string `json:"principal"`
	Fee            string `json:"fee"`
	Tax            string `json:"tax"`
	Gross          string `json:"gross"`
	PrincipalMinor int64  `json:"principal_minor"`
	FeeMinor       int64  `json:"fee_minor"`
	TaxMinor       int64  `json:"tax_minor"`
	GrossMinor     int64  `json:"gross_minor"`
}

func (s *Service) Create(ctx context.Context, req CreateRequest) (CreateResponse, error) {
	if err := billing.ValidateSubjectID(req.SubjectID); err != nil {
		return CreateResponse{}, err
	}
	key := strings.TrimSpace(req.ClientOpKey)
	if key == "" {
		return CreateResponse{}, billing.ErrInvalidRequest(
			"client_operation_key is required: without it a retried request is indistinguishable from a second purchase")
	}
	if len(key) > 255 {
		return CreateResponse{}, billing.ErrInvalidRequest("client_operation_key must be at most 255 characters")
	}
	currency := strings.ToUpper(strings.TrimSpace(req.Currency))
	if currency == "" {
		currency = s.cfg.Currency
	}
	if currency != s.cfg.Currency {
		return CreateResponse{}, billing.ErrInvalidRequest(
			"this deployment sells credit in " + s.cfg.Currency + " only")
	}

	now := s.now()
	kind, providerCardID, provider, err := s.resolveKind(ctx, req)
	if err != nil {
		return CreateResponse{}, err
	}
	req.PaymentMethodID = providerCardID
	schedule, principalMinor, quote, err := s.quoteFor(ctx, req.SubjectID, currency, req.Amount, now)
	if err != nil {
		return CreateResponse{}, err
	}
	if kind.AnchoredOnPaymentIntent() {
		return s.createIntentDeposit(ctx, req, provider, kind, key, currency, schedule, principalMinor, quote, now)
	}

	token, tokenHash, err := billing.NewCapabilityToken()
	if err != nil {
		return CreateResponse{}, err
	}
	tokenExpires := now.Add(s.cfg.CallbackTokenTTL)
	depositID := uuid.NewString()

	checkout := billing.CreateCheckoutInput{
		DepositID:      depositID,
		SubjectID:      req.SubjectID,
		GrossMinor:     quote.GrossMinor,
		Currency:       quote.Currency,
		PrincipalMinor: quote.PrincipalMinor,
		FeeMinor:       quote.FeeMinor,
		Description:    checkoutDescription,
		SuccessURL:     s.successURLFor(provider.Capabilities(), depositID),
		CancelURL:      s.cancelURL(depositID),
		IdempotencyKey: billing.CheckoutIdempotencyKey(depositID),
		Binding: s.binder.Sign(billing.DepositBinding{
			DepositID:    depositID,
			SubjectID:    req.SubjectID,
			GrossMinor:   quote.GrossMinor,
			QuoteVersion: quote.ScheduleID,
		}),
		ExpiresAt:     now.Add(s.cfg.CheckoutSessionTTL),
		CustomerEmail: strings.TrimSpace(req.PrincipalEmail),
	}
	rawCheckout, err := json.Marshal(checkout)
	if err != nil {
		return CreateResponse{}, billing.ErrInternal("encode the provider request", err)
	}

	claim := billing.CreatePurchaseCommand{
		SubjectID:                  req.SubjectID,
		ClientOpKey:                key,
		RequestHash:                billing.HashPurchaseRequest(currency, principalMinor),
		DepositID:                  depositID,
		Provider:                   provider.Name(),
		ProviderIdempotencyKey:     billing.CheckoutIdempotencyKey(depositID),
		ProviderIdempotencyKeySent: sentKeyFor(provider, billing.CheckoutIdempotencyKey(depositID)),
		ProviderRequest:            rawCheckout,
		Kind:                       billing.DepositKindCheckout,
		Quote:                      quote,
		ReviewedQuoteID:            req.ReviewedQuoteID,
		Livemode:                   provider.Livemode(),
		CreditExpiresAt:            s.creditExpiry(now),
		CreditRefundableUntil:      ptrTime(now.Add(s.cfg.RefundWindow)),
		CallbackTokenHash:          tokenHash,
		CallbackTokenExpires:       &tokenExpires,
		Now:                        now,
	}
	claimed, err := s.store.CreatePurchase(ctx, claim)
	if err != nil {
		return CreateResponse{}, err
	}

	if claimed.Replayed {
		return s.replayResponse(ctx, claimed)
	}

	hosted, err := s.startCheckout(ctx, claimed)
	if err != nil {
		return CreateResponse{}, err
	}

	out := hostedCreateResponse(claimed.Deposit, hosted, quoteToDTO(quote, schedule.MinorUnitScale))
	out.CallbackToken = token

	stored := out
	stored.CallbackToken = ""
	body, merr := json.Marshal(stored) //nolint:gosec // G117: the callback token is blanked above; only the single-intent client_secret needed for replay is stored
	if merr != nil {
		return CreateResponse{}, billing.ErrInternal("encode purchase response", merr)
	}
	if serr := s.store.StampPurchaseResponse(ctx, claimed.Operation.ID, body); serr != nil {
		log.Warn().Err(serr).Str("deposit_id", depositID).
			Msg("could not store the purchase response; a replay will be answered from the deposit row")
	}
	return out, nil
}

func hostedCreateResponse(dep billing.Deposit, hosted billing.HostedPayment, quote quoteDTO) CreateResponse {
	out := CreateResponse{
		DepositID:       dep.DepositID,
		Status:          string(billing.PaymentCheckoutCreated),
		Provider:        string(dep.Provider),
		CheckoutURL:     hosted.Launch.URL,
		SessionID:       hosted.SessionID,
		PaymentIntentID: hosted.PaymentIntentID,
		Quote:           quote,
		DepositKind:     string(billing.DepositKindCheckout),
	}
	if hosted.Launch.BrowserLaunched() {
		launch := hosted.Launch
		out.HostedLaunch = &launch
		out.ClientSecret = launch.ClientSecret
	}
	if !hosted.ExpiresAt.IsZero() {
		e := hosted.ExpiresAt
		out.ExpiresAt = &e
	}
	return out
}

const checkoutDescription = "Tokevo API credit"

func (s *Service) startCheckout(ctx context.Context, claimed billing.PurchaseResult) (billing.HostedPayment, error) {
	dep := claimed.Deposit
	provider, err := s.providerFor(dep)
	if err != nil {
		return billing.HostedPayment{}, err
	}
	in, ierr := persistedCheckoutInput(claimed.Operation)
	if ierr != nil {
		return billing.HostedPayment{}, ierr
	}
	customerID, err := s.bindCustomer(ctx, provider, dep.SubjectID, dep.WalletID, in.CustomerEmail)
	if err != nil {
		return billing.HostedPayment{}, err
	}

	in.CustomerID = customerID
	hosted, err := provider.CreateHostedPayment(ctx, in)
	if err != nil {
		return billing.HostedPayment{}, err
	}

	if hosted.AmountTotal != dep.Quote.GrossMinor ||
		!strings.EqualFold(hosted.Currency, dep.Quote.Currency) ||
		hosted.Livemode != dep.Livemode ||
		(hosted.Provider != "" && hosted.Provider != dep.Provider) {
		return billing.HostedPayment{}, billing.ErrInternal(
			"the provider created a hosted payment that disagrees with the quote for deposit "+
				dep.DepositID, nil)
	}
	if hosted.SessionID == "" && hosted.PaymentIntentID == "" {
		return billing.HostedPayment{}, billing.ErrInternal(
			"the provider created a hosted payment with no session and no intent id for deposit "+
				dep.DepositID, nil)
	}
	if lerr := hostedLaunchAgrees(provider.Capabilities(), hosted); lerr != nil {
		return billing.HostedPayment{}, billing.ErrInternal(
			"the provider created a hosted payment whose browser launch disagrees with its anchor for deposit "+
				dep.DepositID+": "+lerr.Error(), nil)
	}

	if _, err := s.store.AdvanceDeposit(ctx, billing.AdvanceDepositCommand{
		DepositID:          dep.DepositID,
		To:                 billing.PaymentCheckoutCreated,
		ProviderCustomerID: customerID,
		ProviderSessionID:  hosted.SessionID,
		ProviderPaymentID:  hosted.PaymentIntentID,
		Now:                s.now(),
	}); err != nil {
		pe := billing.AsProtocolError(err)
		if pe != nil && pe.Code == billing.CodeDepositTerminal {
			log.Info().Str("deposit_id", dep.DepositID).
				Msg("checkout session recorded after the payment already advanced the deposit")
			return hosted, nil
		}
		return billing.HostedPayment{}, err
	}
	return hosted, nil
}

func hostedLaunchAgrees(caps billing.ProviderCapabilities, hosted billing.HostedPayment) error {
	l := hosted.Launch
	if caps.ServerMintedCheckoutURL {
		if strings.TrimSpace(l.URL) == "" {
			return errors.New("no checkout URL")
		}
		if l.IntentID != "" || l.ClientSecret != "" {
			return errors.New("a server-minted checkout also carries a browser launch")
		}
		if hosted.SessionID == "" {
			return errors.New("a server-minted checkout with no session id")
		}
		if l.ForSessionID != hosted.SessionID {
			return errors.New("the checkout URL was minted for session " + l.ForSessionID + " but the payment is session " + hosted.SessionID)
		}
		return nil
	}
	if strings.TrimSpace(l.URL) != "" {
		return errors.New("a browser-launched provider returned a URL")
	}
	if l.IntentID == "" || l.ClientSecret == "" {
		return errors.New("a browser launch needs the intent id and its client secret")
	}
	if l.IntentID != hosted.PaymentIntentID {
		return errors.New("the launch names intent " + l.IntentID + " but the payment is " + hosted.PaymentIntentID)
	}
	return nil
}

func (s *Service) providerFor(dep billing.Deposit) (billing.PaymentProvider, error) {
	return s.providers.Get(dep.Provider)
}

func (s *Service) providerNamed(name billing.ProviderName) (billing.PaymentProvider, error) {
	return s.providers.Get(name)
}

func (s *Service) defaultProvider() (billing.PaymentProvider, error) {
	return s.providers.Default()
}

func (s *Service) Providers() *billing.ProviderRegistry { return s.providers }

func (s *Service) bindCustomer(ctx context.Context, provider billing.PaymentProvider, subjectID, walletID, email string) (string, error) {
	in := billing.CreateCustomerInput{
		WalletID:       walletID,
		SubjectID:      subjectID,
		Email:          email,
		IdempotencyKey: billing.CustomerIdempotencyKey(walletID),
	}
	body, merr := json.Marshal(in)
	if merr != nil {
		return "", billing.ErrInternal("encode the customer request", merr)
	}
	bind := billing.CustomerBinding{
		Create: func(ctx context.Context, persisted []byte) (string, error) {
			request, err := replayCustomerRequest(in, persisted)
			if err != nil {
				return "", err
			}
			return provider.CreateCustomer(ctx, request)
		},
		Request:            body,
		IdempotencyKey:     in.IdempotencyKey,
		IdempotencyKeySent: sentKeyFor(provider, in.IdempotencyKey),
		Policy:             provider.IdempotencyPolicy(),
	}
	if lookup, ok := provider.(customerLookup); ok {
		bind.Lookup = func(ctx context.Context) (string, bool, error) {
			return lookup.LookupCustomer(ctx, walletID)
		}
	}
	customerID, created, err := s.store.EnsureProviderCustomer(ctx, subjectID, provider.Name(), bind)
	if err != nil {
		return "", err
	}
	if created {
		log.Info().Str("wallet_id", walletID).Str("provider", string(provider.Name())).
			Str("provider_customer_id", customerID).
			Bool("with_email", email != "").
			Msg("bound wallet to a new provider customer")
	}
	return customerID, nil
}

func replayCustomerRequest(in billing.CreateCustomerInput, persisted []byte) (billing.CreateCustomerInput, error) {
	if len(persisted) == 0 {
		return in, nil
	}
	var request billing.CreateCustomerInput
	if err := json.Unmarshal(persisted, &request); err != nil {
		return billing.CreateCustomerInput{}, billing.ErrInternal("decode the persisted customer request", err)
	}
	if request.IdempotencyKey == "" {
		request.IdempotencyKey = in.IdempotencyKey
	}
	return request, nil
}

type customerLookup interface {
	LookupCustomer(ctx context.Context, walletID string) (customerID string, found bool, err error)
}

func (s *Service) quoteFor(
	ctx context.Context, subjectID, currency, rawAmount string, now time.Time,
) (billing.FeeSchedule, int64, billing.FeeQuote, error) {
	schedule, err := s.store.ActiveFeeSchedule(ctx, currency, now, s.subjectIsPersonal(ctx, subjectID))
	if err != nil {
		return billing.FeeSchedule{}, 0, billing.FeeQuote{}, err
	}
	amount, err := money.Parse(strings.TrimSpace(rawAmount))
	if err != nil {
		return billing.FeeSchedule{}, 0, billing.FeeQuote{}, billing.ErrInvalidRequest("amount: " + err.Error())
	}
	if !amount.IsPositive() {
		return billing.FeeSchedule{}, 0, billing.FeeQuote{}, billing.ErrInvalidRequest("amount must be positive")
	}
	if !money.IsMinorAligned(amount, schedule.MinorUnitScale) {
		return billing.FeeSchedule{}, 0, billing.FeeQuote{}, &billing.ProtocolError{
			Code: billing.CodeAmountNotCentAligned, Status: http.StatusUnprocessableEntity,
			Message: "amount must be aligned to " + currency + "'s minor unit (whole cents for USD)",
			Rule:    "D4", Alert: billingcontract.AlertNone, NoStore: true,
		}
	}
	principalMinor, err := money.ToMinorExact(amount, schedule.MinorUnitScale)
	if err != nil {
		return billing.FeeSchedule{}, 0, billing.FeeQuote{}, billing.ErrInvalidRequest("amount: " + err.Error())
	}
	quote, err := schedule.Quote(principalMinor, now)
	if err != nil {
		return billing.FeeSchedule{}, 0, billing.FeeQuote{}, err
	}
	return schedule, principalMinor, quote, nil
}

func (s *Service) subjectIsPersonal(ctx context.Context, subjectID string) bool {
	if s.subjectKind == nil {
		return false
	}
	personal, err := s.subjectKind.SubjectIsPersonal(ctx, subjectID)
	if err != nil {
		log.Warn().Err(err).Str("billing_subject_id", subjectID).
			Msg("could not read the subject's kind; pricing against the 'any' fee schedule")
		return false
	}
	return personal
}

func (s *Service) replayResponse(ctx context.Context, claimed billing.PurchaseResult) (CreateResponse, error) {
	if len(claimed.Operation.Response) > 0 {
		var out CreateResponse
		if err := json.Unmarshal(claimed.Operation.Response, &out); err == nil {
			out.Replayed = true
			out.Provider = string(claimed.Deposit.Provider)
			return out, nil
		}
		log.Warn().Str("deposit_id", claimed.Deposit.DepositID).
			Msg("stored purchase response could not be decoded; answering from the deposit row")
	}
	dep := claimed.Deposit
	if !dep.HasProviderObject() && dep.PaymentStatus == billing.PaymentCreated {
		if err := s.redriveAllowed(ctx, dep); err != nil {
			return CreateResponse{}, err
		}
		if dep.Kind.AnchoredOnPaymentIntent() {
			pi, updated, err := s.startPaymentIntent(ctx, claimed)
			if err != nil {
				return CreateResponse{}, err
			}
			out := intentCreateResponse(updated, pi, minorScaleOf(dep.Quote))
			out.Replayed = true
			return out, nil
		}
		hosted, err := s.startCheckout(ctx, claimed)
		if err != nil {
			return CreateResponse{}, err
		}
		out := hostedCreateResponse(dep, hosted, quoteToDTO(dep.Quote, minorScaleOf(dep.Quote)))
		out.Replayed = true
		return out, nil
	}
	return CreateResponse{
		DepositID:       dep.DepositID,
		Status:          string(dep.PaymentStatus),
		Provider:        string(dep.Provider),
		SessionID:       dep.ProviderSessionID,
		PaymentIntentID: dep.ProviderPaymentID,
		Quote:           quoteToDTO(dep.Quote, minorScaleOf(dep.Quote)),
		Replayed:        true,
		DepositKind:     string(dep.Kind),
		FailureCode:     dep.FailureCode,
		FailureMessage:  dep.FailureMessage,
	}, nil
}

func (s *Service) successURLFor(caps billing.ProviderCapabilities, depositID string) string {
	base := s.cfg.ReturnBaseURL + "/v1/billing/checkout/success/" + depositID
	if caps.HostedSessions {
		return base + "?session_id={CHECKOUT_SESSION_ID}"
	}
	return base
}

func (s *Service) cancelURL(depositID string) string {
	return s.cfg.ReturnBaseURL + "/v1/billing/checkout/cancel/" + depositID
}

func (s *Service) CallbackURLWithToken(depositID, token string) string {
	return s.cfg.ReturnBaseURL + "/v1/billing/checkout/success/" + depositID +
		"?token=" + token
}

func (s *Service) AppReturnURL() string { return s.cfg.AppReturnURL }

func (s *Service) Now() time.Time { return s.now() }

func (s *Service) NeedsReconcile(dep billing.Deposit) bool {
	return dep.NeedsReconcile(s.now(), s.cfg.TerminalGrace)
}

func (s *Service) TerminalGrace() time.Duration { return s.cfg.TerminalGrace }

func (s *Service) creditExpiry(now time.Time) *time.Time {
	if s.cfg.CreditLifetime <= 0 {
		return nil
	}
	t := now.Add(s.cfg.CreditLifetime)
	return &t
}

func ptrTime(t time.Time) *time.Time { return &t }

func persistedCheckoutInput(op billing.PurchaseOperation) (billing.CreateCheckoutInput, error) {
	if len(op.ProviderRequest) == 0 {
		return billing.CreateCheckoutInput{}, &billing.ProtocolError{
			Code: billing.CodeOperatorReview, Status: http.StatusConflict,
			Message: "deposit " + op.DepositID + " has no persisted provider request, so a re-drive " +
				"could not present the provider a byte-identical body under the same idempotency key",
			Rule: "B3-redrive-body", Alert: billingcontract.AlertPage, Terminal: true,
		}
	}
	var in billing.CreateCheckoutInput
	if err := json.Unmarshal(op.ProviderRequest, &in); err != nil {
		return billing.CreateCheckoutInput{}, billing.ErrInternal(
			"decode the persisted provider request for deposit "+op.DepositID, err)
	}
	return in, nil
}

func minorScaleOf(q billing.FeeQuote) int {
	if q.MinorUnitScale > 0 {
		return q.MinorUnitScale
	}
	return 2
}

func quoteToDTO(q billing.FeeQuote, scale int) quoteDTO {
	render := func(minor int64) string {
		a, err := money.FromMinor(minor, scale)
		if err != nil {
			return "invalid"
		}
		return a.String()
	}
	return quoteDTO{
		FeeScheduleID:  q.ScheduleID,
		Currency:       q.Currency,
		Principal:      render(q.PrincipalMinor),
		Fee:            render(q.FeeMinor),
		Tax:            render(q.TaxMinor),
		Gross:          render(q.GrossMinor),
		PrincipalMinor: q.PrincipalMinor,
		FeeMinor:       q.FeeMinor,
		TaxMinor:       q.TaxMinor,
		GrossMinor:     q.GrossMinor,
	}
}

func (s *Service) BindParkedCustomer(ctx context.Context, cmd billing.BindProviderCustomerCommand) error {
	binder, ok := s.store.(billing.ProviderCustomerBinder)
	if !ok {
		return &billing.ProtocolError{
			Code: billing.CodeBillingUnavailable, Status: http.StatusServiceUnavailable,
			Message: "this store cannot bind a provider customer by hand", Rule: "MP-10", Retryable: true,
		}
	}
	provider, err := s.providerNamed(cmd.Provider)
	if err != nil {
		return err
	}
	lookup, ok := provider.(customerLookup)
	if !ok {
		return &billing.ProtocolError{
			Code: billing.CodeVerificationFailed, Status: http.StatusConflict,
			Message: "payment provider " + string(cmd.Provider) + " cannot look a customer up by wallet, so an " +
				"operator-supplied customer id cannot be verified and is refused",
			Rule: "MP-10", Alert: billingcontract.AlertNone, Terminal: true,
		}
	}
	wallets, ok := s.store.(interface {
		ReadWallet(ctx context.Context, subjectID string) (billing.Wallet, error)
	})
	if !ok {
		return &billing.ProtocolError{
			Code: billing.CodeBillingUnavailable, Status: http.StatusServiceUnavailable,
			Message: "this store cannot read a wallet by subject", Rule: "MP-10", Retryable: true,
		}
	}
	wallet, err := wallets.ReadWallet(ctx, cmd.SubjectID)
	if err != nil {
		return err
	}
	found, ok, err := lookup.LookupCustomer(ctx, wallet.WalletID)
	if err != nil {
		return err
	}
	offered := strings.TrimSpace(cmd.CustomerID)
	if offered == "" {
		return billing.ErrInvalidRequest("provider_customer_id is required")
	}
	cmd.CustomerID = offered
	if !ok || found != offered {
		log.Error().Str("billing_subject_id", cmd.SubjectID).Str("provider", string(cmd.Provider)).
			Str("offered_customer_id", offered).Str("provider_customer_id", found).
			Msg("refusing an operator-supplied provider customer: the provider does not hold it under this wallet")
		return &billing.ProtocolError{
			Code: billing.CodeVerificationFailed, Status: http.StatusConflict,
			Message: "customer " + offered + " is not the " + string(cmd.Provider) + " customer held under wallet " +
				wallet.WalletID + "'s merchant reference; refusing to bind it",
			Rule: "MP-10", Alert: billingcontract.AlertPage, Terminal: true,
		}
	}
	if err := binder.BindParkedProviderCustomer(ctx, cmd); err != nil {
		return err
	}
	log.Warn().Str("billing_subject_id", cmd.SubjectID).Str("provider", string(cmd.Provider)).
		Str("provider_customer_id", offered).Str("actor", cmd.Actor).
		Msg("an operator bound a verified provider customer to a parked wallet binding")
	return nil
}

func providerIdentity(selected billing.PaymentProvider, got *billing.ProviderName, what string) error {
	if *got == "" {
		*got = selected.Name()
	}
	if *got != selected.Name() {
		return &billing.ProtocolError{
			Code: billing.CodeVerificationFailed, Status: http.StatusConflict,
			Message: "the " + string(selected.Name()) + " adapter answered " + what + " belonging to provider " + string(*got),
			Rule:    "MP-4", Alert: billingcontract.AlertPage, Terminal: true,
		}
	}
	return nil
}
