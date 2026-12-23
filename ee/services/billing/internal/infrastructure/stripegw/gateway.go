package stripegw

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	stripe "github.com/stripe/stripe-go/v84"

	"tokevo/billing/internal/domain/billing"
)

type Gateway struct {
	client            *stripe.Client
	band              Band
	webhookSecret     string
	idempotencyWindow time.Duration
	sessionTTL        time.Duration
	now               func() time.Time
}

type Config struct {
	SecretKey         string
	WebhookSecret     string
	IdempotencyWindow time.Duration
	Band              Band
	SessionTTL        time.Duration
	HTTPClient        *http.Client
	BaseURL           string
	Now               func() time.Time
}

const minSessionTTL = 30 * time.Minute

const maxSessionTTL = 24 * time.Hour

func New(cfg Config) (*Gateway, error) {
	key := strings.TrimSpace(cfg.SecretKey)
	if key == "" {
		return nil, errors.New("stripegw: a Stripe secret key is required")
	}
	if err := VerifyBandAgainstKey(cfg.Band, key); err != nil {
		return nil, err
	}
	if strings.TrimSpace(cfg.BaseURL) != "" && cfg.Band == BandLive {
		return nil, errors.New("stripegw: the API base URL may not be overridden on the live band; " +
			"a live credential must talk to Stripe")
	}
	ttl := cfg.SessionTTL
	if ttl == 0 {
		ttl = time.Hour
	}
	if ttl < minSessionTTL || ttl > maxSessionTTL {
		return nil, fmt.Errorf("stripegw: checkout session TTL %s is outside Stripe's [%s, %s] window",
			ttl, minSessionTTL, maxSessionTTL)
	}
	nowFn := cfg.Now
	if nowFn == nil {
		nowFn = time.Now
	}

	var opts []stripe.ClientOption
	if cfg.HTTPClient != nil || cfg.BaseURL != "" {
		backendCfg := &stripe.BackendConfig{HTTPClient: cfg.HTTPClient}
		if cfg.BaseURL != "" {
			backendCfg.URL = stripe.String(cfg.BaseURL)
		}
		if cfg.BaseURL != "" {
			backendCfg.MaxNetworkRetries = stripe.Int64(0)
		}
		api := stripe.GetBackendWithConfig(stripe.APIBackend, backendCfg)
		opts = append(opts, stripe.WithBackends(&stripe.Backends{
			API: api, Connect: api, Uploads: api, MeterEvents: api,
		}))
	}

	window := cfg.IdempotencyWindow
	switch {
	case window == 0:
		window = defaultIdempotencyWindow
	case window < 0:
		window = 0
	}
	return &Gateway{
		client:            stripe.NewClient(key, opts...),
		band:              cfg.Band,
		webhookSecret:     strings.TrimSpace(cfg.WebhookSecret),
		idempotencyWindow: window,
		sessionTTL:        ttl,
		now:               nowFn,
	}, nil
}

const defaultIdempotencyWindow = 24 * time.Hour

func (g *Gateway) Name() billing.ProviderName { return billing.ProviderStripe }

func (g *Gateway) Capabilities() billing.ProviderCapabilities {
	return billing.ProviderCapabilities{
		HostedSessions:          true,
		ServerMintedCheckoutURL: true,
		ProviderReceiptURL:      true,
		ProviderDefaultCard:     true,
		LivemodeOnEvents:        true,
		FundsWithdrawnEvents:    true,
		SettlementID:            true,
		SeparateConfirm:         false,
		DisputeListingByTime:    false,
		SaveCardDuringPayment:   true,
	}
}

func (g *Gateway) IdempotencyPolicy() billing.IdempotencyPolicy {
	return billing.IdempotencyPolicy{MaxKeyLen: 255, RetentionWindow: g.idempotencyWindow}
}

func (g *Gateway) WebhookConfigured() bool { return g.webhookSecret != "" }

func (g *Gateway) Livemode() bool { return g.band == BandLive }

func (g *Gateway) Band() Band { return g.band }

func (g *Gateway) CreateCustomer(ctx context.Context, in billing.CreateCustomerInput) (string, error) {
	if strings.TrimSpace(in.IdempotencyKey) == "" {
		return "", errors.New("stripegw: refusing to create a customer without an idempotency key")
	}
	params := &stripe.CustomerCreateParams{
		Metadata: map[string]string{
			"tokevo_wallet_id":          in.WalletID,
			"tokevo_billing_subject_id": in.SubjectID,
		},
	}
	if email := strings.TrimSpace(in.Email); email != "" {
		params.Email = stripe.String(email)
	}
	if name := strings.TrimSpace(in.Name); name != "" {
		params.Name = stripe.String(name)
	}
	params.SetIdempotencyKey(in.IdempotencyKey)
	cust, err := g.client.V1Customers.Create(ctx, params)
	if err != nil {
		return "", providerError("create customer", err)
	}
	if cust == nil || cust.ID == "" {
		return "", errors.New("stripegw: customer create returned no id")
	}
	return cust.ID, nil
}

func (g *Gateway) CreateHostedPayment(ctx context.Context, in billing.CreateCheckoutInput) (billing.HostedPayment, error) {
	if strings.TrimSpace(in.IdempotencyKey) == "" {
		return billing.HostedPayment{}, errors.New("stripegw: refusing to create a checkout session without an idempotency key")
	}
	if in.GrossMinor <= 0 {
		return billing.HostedPayment{}, errors.New("stripegw: checkout amount must be positive")
	}
	currency := strings.ToLower(strings.TrimSpace(in.Currency))
	if currency == "" {
		return billing.HostedPayment{}, errors.New("stripegw: checkout currency is required")
	}
	expires := in.ExpiresAt
	if expires.IsZero() {
		expires = g.now().Add(g.sessionTTL)
	}

	meta := map[string]string{
		"tokevo_deposit_id":         in.DepositID,
		"tokevo_billing_subject_id": in.SubjectID,
		"tokevo_principal_minor":    itoa(in.PrincipalMinor),
		"tokevo_fee_minor":          itoa(in.FeeMinor),
	}
	if in.Binding != "" {
		meta[billing.BindingMetadataKey] = in.Binding
	}

	params := &stripe.CheckoutSessionCreateParams{
		Mode:               stripe.String(string(stripe.CheckoutSessionModePayment)),
		SuccessURL:         stripe.String(in.SuccessURL),
		CancelURL:          stripe.String(in.CancelURL),
		Customer:           stripe.String(in.CustomerID),
		PaymentMethodTypes: stripe.StringSlice([]string{"card"}),
		AdaptivePricing:    &stripe.CheckoutSessionCreateAdaptivePricingParams{Enabled: stripe.Bool(false)},
		LineItems: []*stripe.CheckoutSessionCreateLineItemParams{{
			Quantity: stripe.Int64(1),
			PriceData: &stripe.CheckoutSessionCreateLineItemPriceDataParams{
				Currency:   stripe.String(currency),
				UnitAmount: stripe.Int64(in.GrossMinor),
				ProductData: &stripe.CheckoutSessionCreateLineItemPriceDataProductDataParams{
					Name: stripe.String(in.Description),
				},
			},
		}},
		Metadata: meta,
		PaymentIntentData: &stripe.CheckoutSessionCreatePaymentIntentDataParams{
			Metadata: meta,
		},
		ClientReferenceID: stripe.String(in.DepositID),
		ExpiresAt:         stripe.Int64(expires.Unix()),
	}
	params.SetIdempotencyKey(in.IdempotencyKey)

	sess, err := g.client.V1CheckoutSessions.Create(ctx, params)
	if err != nil {
		return billing.HostedPayment{}, providerError("create checkout session", err)
	}
	return sessionToDomain(sess), nil
}

func (g *Gateway) ReadPayment(ctx context.Context, checkoutSessionID string) (billing.ProviderPaymentFacts, error) {
	if strings.TrimSpace(checkoutSessionID) == "" {
		return billing.ProviderPaymentFacts{}, errors.New("stripegw: a checkout session id is required")
	}
	sess, err := g.client.V1CheckoutSessions.Retrieve(ctx, checkoutSessionID,
		&stripe.CheckoutSessionRetrieveParams{
			Expand: []*string{
				stripe.String("payment_intent"),
				stripe.String("payment_intent.latest_charge"),
				stripe.String("payment_intent.latest_charge.balance_transaction"),
			},
		})
	if err != nil {
		return billing.ProviderPaymentFacts{}, providerError("retrieve checkout session", err)
	}
	facts := factsFromSession(sess)
	facts.Source = "reconcile:checkout.session.retrieve"
	return facts, nil
}

func SessionStatusToPayment(status, paymentStatus string) billing.PaymentStatus {
	switch strings.ToLower(paymentStatus) {
	case "paid", "no_payment_required":
		return billing.PaymentSucceeded
	}
	switch strings.ToLower(status) {
	case "expired":
		return billing.PaymentCancelled
	case "open":
		return billing.PaymentCheckoutCreated
	}
	return billing.PaymentProcessing
}

func sessionToDomain(s *stripe.CheckoutSession) billing.HostedPayment {
	if s == nil {
		return billing.HostedPayment{}
	}
	out := billing.HostedPayment{
		Provider:      billing.ProviderStripe,
		SessionID:     s.ID,
		Launch:        billing.HostedLaunch{URL: s.URL, ForSessionID: s.ID},
		Status:        string(s.Status),
		PaymentStatus: string(s.PaymentStatus),
		State:         SessionStatusToPayment(string(s.Status), string(s.PaymentStatus)),
		Livemode:      s.Livemode,
		AmountTotal:   s.AmountTotal,
		Currency:      strings.ToUpper(string(s.Currency)),
	}
	if s.PaymentIntent != nil {
		out.PaymentIntentID = s.PaymentIntent.ID
	}
	if s.ExpiresAt != 0 {
		out.ExpiresAt = time.Unix(s.ExpiresAt, 0).UTC()
	}
	return out
}

func factsFromSession(s *stripe.CheckoutSession) billing.ProviderPaymentFacts {
	if s == nil {
		return billing.ProviderPaymentFacts{}
	}
	f := billing.ProviderPaymentFacts{
		Provider: billing.ProviderStripe,
		Paid: s.PaymentStatus == stripe.CheckoutSessionPaymentStatusPaid ||
			s.PaymentStatus == stripe.CheckoutSessionPaymentStatusNoPaymentRequired,
		Status:            SessionStatusToPayment(string(s.Status), string(s.PaymentStatus)),
		DepositID:         s.Metadata["tokevo_deposit_id"],
		SubjectID:         s.Metadata["tokevo_billing_subject_id"],
		Binding:           s.Metadata[billing.BindingMetadataKey],
		AmountTotalMinor:  s.AmountTotal,
		Currency:          strings.ToUpper(string(s.Currency)),
		Livemode:          s.Livemode,
		CheckoutSessionID: s.ID,
	}
	if s.Customer != nil {
		f.CustomerID = s.Customer.ID
	}
	if pi := s.PaymentIntent; pi != nil {
		f.PaymentIntentID = pi.ID
		if ch := pi.LatestCharge; ch != nil {
			f.ChargeID = ch.ID
			f.AmountRefundedMinor = ch.AmountRefunded
			f.Disputed = ch.Disputed
			if bt := ch.BalanceTransaction; bt != nil {
				f.BalanceTransactionID = bt.ID
			}
			applyChargeReceiptFacts(&f, ch)
		}
	}
	return f
}

func providerError(op string, err error) error {
	var serr *stripe.Error
	if errors.As(err, &serr) {
		retryable := serr.HTTPStatusCode >= 500 ||
			serr.HTTPStatusCode == http.StatusTooManyRequests ||
			serr.HTTPStatusCode == http.StatusRequestTimeout ||
			serr.HTTPStatusCode == http.StatusConflict ||
			serr.Type == stripe.ErrorTypeAPI
		if !retryable {
			return &billing.ProtocolError{
				Code:   billing.CodeProviderUnavailable,
				Status: http.StatusBadGateway,
				Message: "the payment provider refused " + op + ": " + string(serr.Code) +
					" (" + serr.Msg + ")",
				Rule: "B3-provider", Terminal: true,
			}
		}
	}
	return &billing.ProtocolError{
		Code:      billing.CodeProviderUnavailable,
		Status:    http.StatusServiceUnavailable,
		Message:   "the payment provider is unavailable (" + op + "): " + err.Error(),
		Rule:      "B3-provider",
		Retryable: true,
	}
}

func itoa(v int64) string {
	if v == 0 {
		return "0"
	}
	neg := v < 0
	var buf [20]byte
	i := len(buf)
	u := uint64(v) //nolint:gosec // G115: wraps for negatives only to be overwritten by the neg branch below
	if neg {
		u = uint64(-v)
	}
	for u > 0 {
		i--
		buf[i] = byte('0' + u%10)
		u /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}
