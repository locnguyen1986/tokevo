package airwallexgw

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/rs/zerolog/log"

	"tokevo/billing/internal/domain/billing"
	"tokevo/contract/billingcontract"
)

type Environment string

const (
	EnvDemo Environment = "demo"
	EnvProd Environment = "prod"
)

const (
	demoBaseURL = "https://api-demo.airwallex.com"
	prodBaseURL = "https://api.airwallex.com"
)

func ParseEnvironment(s string) (Environment, error) {
	switch Environment(strings.ToLower(strings.TrimSpace(s))) {
	case EnvDemo:
		return EnvDemo, nil
	case EnvProd:
		return EnvProd, nil
	case "":
		return "", errors.New("airwallexgw: TOKEVO_BILLING_AIRWALLEX_ENV is required with an Airwallex key and has no default")
	}
	return "", fmt.Errorf("airwallexgw: unknown environment %q: expected \"demo\" or \"prod\"", s)
}

var ErrBandMismatch = errors.New("the deployment band disagrees with the Airwallex environment")

type Config struct {
	ClientID          string
	APIKey            string
	Env               Environment
	Live              bool
	BaseURL           string
	WebhookSecret     string
	IdempotencyWindow time.Duration
	Currency          string
	HTTPClient        *http.Client
	Now               func() time.Time
	BootTimeout       time.Duration
	RetryContext      context.Context
}

type Gateway struct {
	cfg              Config
	activatedAt      time.Time
	baseURL          string
	http             *http.Client
	now              func() time.Time
	discoveryTimeout time.Duration

	mu         sync.Mutex
	token      string
	expiresAt  time.Time
	refreshing bool
	refreshed  chan struct{}

	availMu   sync.RWMutex
	available bool
}

const tokenRefreshLead = 2 * time.Minute

func New(cfg Config) (*Gateway, error) {
	if strings.TrimSpace(cfg.ClientID) == "" || strings.TrimSpace(cfg.APIKey) == "" {
		return nil, errors.New("airwallexgw: TOKEVO_BILLING_AIRWALLEX_CLIENT_ID and _API_KEY are both required")
	}
	if cfg.Env != EnvDemo && cfg.Env != EnvProd {
		return nil, errors.New("airwallexgw: TOKEVO_BILLING_AIRWALLEX_ENV must be \"demo\" or \"prod\"")
	}
	if cfg.Env == EnvProd && !cfg.Live {
		return nil, fmt.Errorf("%w: a test deployment with the prod environment charges real customers", ErrBandMismatch)
	}
	if cfg.Env == EnvDemo && cfg.Live {
		return nil, fmt.Errorf("%w: a live deployment with the demo environment records revenue that does not exist", ErrBandMismatch)
	}
	if strings.TrimSpace(cfg.BaseURL) != "" && cfg.Live {
		return nil, errors.New("airwallexgw: the API base URL may not be overridden on the live band; " +
			"a live credential must talk to Airwallex")
	}
	_, ok := CurrencyScale(cfg.Currency)
	if !ok {
		return nil, fmt.Errorf("airwallexgw: currency %q has no ISO 4217 exponent in this adapter's table; "+
			"refusing to guess a minor unit for money", cfg.Currency)
	}
	base := strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/")
	if base == "" {
		base = demoBaseURL
		if cfg.Env == EnvProd {
			base = prodBaseURL
		}
	}
	client := cfg.HTTPClient
	if client != nil {
		c := *client
		c.CheckRedirect = refuseRedirect
		client = &c
	}
	if client == nil {
		client = &http.Client{Timeout: 20 * time.Second, CheckRedirect: refuseRedirect}
	}
	nowFn := cfg.Now
	if nowFn == nil {
		nowFn = func() time.Time { return time.Now().UTC() }
	}
	if cfg.IdempotencyWindow < 0 {
		cfg.IdempotencyWindow = 0
	}
	g := &Gateway{cfg: cfg, baseURL: base, http: client, now: nowFn, activatedAt: nowFn(),
		discoveryTimeout: discoveryPassTimeout}

	timeout := cfg.BootTimeout
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	if err := g.login(ctx); err != nil {
		var pe *billing.ProtocolError
		if errors.As(err, &pe) && pe.Terminal {
			return nil, fmt.Errorf("airwallexgw: the configured credential was rejected by the %s environment; "+
				"refusing to boot: %w", cfg.Env, err)
		}
		log.Error().Err(err).Str("env", string(cfg.Env)).
			Msg("airwallexgw: Airwallex is unreachable at boot; the adapter is registered as UNAVAILABLE and " +
				"its purchase surface answers 503 until a background login succeeds")
		g.setAvailable(false)
		go g.retryLogin(cfg.RetryContext)
		return g, nil
	}
	g.setAvailable(true)
	return g, nil
}

func (g *Gateway) Name() billing.ProviderName { return billing.ProviderAirwallex }

func (g *Gateway) Capabilities() billing.ProviderCapabilities {
	return billing.ProviderCapabilities{
		HostedSessions:          false,
		ServerMintedCheckoutURL: false,
		ProviderReceiptURL:      false,
		ProviderDefaultCard:     false,
		LivemodeOnEvents:        false,
		FundsWithdrawnEvents:    false,
		SettlementID:            false,
		SeparateConfirm:         true,
		DisputeListingByTime:    true,
		SaveCardDuringPayment:   false,
		PausableCards:           true,
	}
}

func (g *Gateway) IdempotencyPolicy() billing.IdempotencyPolicy {
	return billing.IdempotencyPolicy{MaxKeyLen: 64, RetentionWindow: g.cfg.IdempotencyWindow}
}

func (g *Gateway) Livemode() bool { return g.cfg.Env == EnvProd }

func (g *Gateway) Available() bool {
	g.availMu.RLock()
	defer g.availMu.RUnlock()
	return g.available
}

func (g *Gateway) setAvailable(v bool) {
	g.availMu.Lock()
	g.available = v
	g.availMu.Unlock()
}

func (g *Gateway) WebhookConfigured() bool { return strings.TrimSpace(g.cfg.WebhookSecret) != "" }

func (g *Gateway) Environment() Environment { return g.cfg.Env }

func (g *Gateway) DerivedIdempotencyKey(persisted string) string {
	return DerivedRequestID(persisted)
}

func DerivedRequestID(persisted string) string {
	sum := sha256.Sum256([]byte(persisted))
	return "awx1-" + hex.EncodeToString(sum[:])[:56]
}

type loginResponse struct {
	Token     string `json:"token"`
	ExpiresAt string `json:"expires_at"`
}

func (g *Gateway) login(ctx context.Context) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, g.baseURL+"/api/v1/authentication/login", nil)
	if err != nil {
		return billing.ErrInternal("airwallexgw: build login request", err)
	}
	req.Header.Set("x-client-id", g.cfg.ClientID)
	req.Header.Set("x-api-key", g.cfg.APIKey)
	req.Header.Set("Content-Type", "application/json")
	resp, err := g.http.Do(req)
	if err != nil {
		return providerError("login", 0, nil, err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return &billing.ProtocolError{
			Code: billing.CodeProviderUnavailable, Status: http.StatusBadGateway,
			Message: "airwallex rejected the configured credential (HTTP " + fmt.Sprint(resp.StatusCode) + ")",
			Rule:    "MP-12", Terminal: true,
		}
	}
	if resp.StatusCode/100 != 2 {
		return providerError("login", resp.StatusCode, body, nil)
	}
	var out loginResponse
	if err := decodeJSON(body, &out); err != nil {
		return providerError("login", resp.StatusCode, body, err)
	}
	if strings.TrimSpace(out.Token) == "" {
		return providerError("login", resp.StatusCode, body, errors.New("no token in the login response"))
	}
	expires, perr := parseAirwallexTime(out.ExpiresAt)
	if perr != nil {
		expires = g.now().Add(10 * time.Minute)
	}
	g.mu.Lock()
	g.token, g.expiresAt = out.Token, expires
	g.mu.Unlock()
	return nil
}

func (g *Gateway) retryLogin(ctx context.Context) {
	if ctx == nil {
		ctx = context.Background()
	}
	delay := 5 * time.Second
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(delay):
		}
		lctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		err := g.login(lctx)
		cancel()
		if err == nil {
			g.setAvailable(true)
			log.Warn().Msg("airwallexgw: Airwallex became reachable; the adapter is available")
			return
		}
		var pe *billing.ProtocolError
		if errors.As(err, &pe) && pe.Terminal {
			log.Error().Err(err).Msg("PAGE: airwallexgw: the configured credential is rejected; the adapter stays unavailable")
			return
		}
		log.Warn().Err(err).Dur("next_retry", delay).Msg("airwallexgw: login retry failed")
		if delay < 5*time.Minute {
			delay *= 2
		}
	}
}

func (g *Gateway) bearer(ctx context.Context) (string, error) {
	g.mu.Lock()
	if g.token != "" && g.now().Before(g.expiresAt.Add(-tokenRefreshLead)) {
		tok := g.token
		g.mu.Unlock()
		return tok, nil
	}
	if g.refreshing {
		ch := g.refreshed
		g.mu.Unlock()
		select {
		case <-ch:
		case <-ctx.Done():
			return "", ctx.Err()
		}
		g.mu.Lock()
		tok := g.token
		g.mu.Unlock()
		if tok == "" {
			return "", billing.ErrUnavailable("airwallexgw: token refresh failed")
		}
		return tok, nil
	}
	g.refreshing = true
	g.refreshed = make(chan struct{})
	g.mu.Unlock()
	err := g.login(ctx)
	g.mu.Lock()
	g.refreshing = false
	close(g.refreshed)
	tok := g.token
	g.mu.Unlock()
	if err != nil {
		return "", err
	}
	return tok, nil
}

func (g *Gateway) call(ctx context.Context, op, method, path string, body any, out any) error {
	if !g.Available() {
		return billing.ErrProviderUnavailable(billing.ProviderAirwallex)
	}
	var payload []byte
	if body != nil {
		var err error
		payload, err = json.Marshal(body)
		if err != nil {
			return billing.ErrInternal("airwallexgw: encode "+op, err)
		}
	}
	for attempt := 0; attempt < 2; attempt++ {
		tok, err := g.bearer(ctx)
		if err != nil {
			return err
		}
		var reader io.Reader
		if payload != nil {
			reader = bytes.NewReader(payload)
		}
		req, err := http.NewRequestWithContext(ctx, method, g.baseURL+path, reader)
		if err != nil {
			return billing.ErrInternal("airwallexgw: build "+op, err)
		}
		req.Header.Set("Authorization", "Bearer "+tok)
		req.Header.Set("Accept", "application/json")
		if payload != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		resp, err := g.http.Do(req)
		if err != nil {
			return providerError(op, 0, nil, err)
		}
		respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
		_ = resp.Body.Close()
		if resp.StatusCode == http.StatusUnauthorized && attempt == 0 {
			g.mu.Lock()
			g.token, g.expiresAt = "", time.Time{}
			g.mu.Unlock()
			continue
		}
		if resp.StatusCode/100 != 2 {
			return providerError(op, resp.StatusCode, respBody, nil)
		}
		if out == nil {
			return nil
		}
		if err := decodeJSON(respBody, out); err != nil {
			return providerError(op, resp.StatusCode, respBody, err)
		}
		return nil
	}
	return providerError(op, http.StatusUnauthorized, nil, errors.New("re-login did not clear a 401"))
}

func decodeJSON(body []byte, out any) error {
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber()
	return dec.Decode(out)
}

type apiError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Source  string `json:"source"`
}

type providerAPIError struct {
	code string
	err  error
}

func (e *providerAPIError) Error() string { return e.err.Error() }
func (e *providerAPIError) Unwrap() error { return e.err }

const providerReadTimeout = 20 * time.Second

func providerError(op string, status int, body []byte, cause error) error {
	var ae apiError
	if len(body) > 0 {
		_ = json.Unmarshal(body, &ae)
	}
	detail := ae.Code
	if ae.Message != "" {
		detail += " (" + ae.Message + ")"
	}
	ambiguous := status == http.StatusRequestTimeout || status == http.StatusConflict ||
		status == http.StatusTooManyRequests
	if status >= 400 && status < 500 && !ambiguous {
		return &providerAPIError{code: ae.Code, err: &billing.ProtocolError{
			Code:    billing.CodeProviderUnavailable,
			Status:  http.StatusBadGateway,
			Message: "airwallex refused " + op + ": HTTP " + fmt.Sprint(status) + " " + detail,
			Rule:    "B3-provider", Terminal: true,
		}}
	}
	msg := "airwallex is unavailable (" + op + ")"
	if status != 0 {
		msg += ": HTTP " + fmt.Sprint(status) + " " + detail
	}
	if cause != nil {
		msg += ": " + cause.Error()
	}
	return &providerAPIError{code: ae.Code, err: &billing.ProtocolError{
		Code:      billing.CodeProviderUnavailable,
		Status:    http.StatusServiceUnavailable,
		Message:   msg,
		Rule:      "B3-provider",
		Retryable: true,
	}}
}

func apiErrorCode(err error) string {
	var apiErr *providerAPIError
	if errors.As(err, &apiErr) {
		return apiErr.code
	}
	return ""
}

func parseAirwallexTime(s string) (time.Time, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return time.Time{}, errors.New("empty time")
	}
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02T15:04:05-0700", "2006-01-02T15:04:05Z0700", "2006-01-02T15:04:05"} {
		if t, err := time.Parse(layout, s); err == nil {
			return t.UTC(), nil
		}
	}
	return time.Time{}, fmt.Errorf("unparseable time %q", s)
}

func (g *Gateway) minorOf(field string, n json.Number, currency string) (int64, error) {
	cur := strings.TrimSpace(currency)
	if cur == "" {
		return 0, &billing.ProtocolError{
			Code: billing.CodeVerificationFailed, Status: http.StatusConflict,
			Message: "airwallexgw: " + field + " carries no currency, so its exponent is unknown",
			Rule:    "MP-9", Alert: billingcontract.AlertPage, Terminal: true,
		}
	}
	scale, ok := CurrencyScale(cur)
	if !ok {
		return 0, &billing.ProtocolError{
			Code: billing.CodeVerificationFailed, Status: http.StatusConflict,
			Message: "airwallexgw: " + field + " is in currency " + cur + ", whose minor-unit exponent this adapter does not know",
			Rule:    "MP-9", Alert: billingcontract.AlertPage, Terminal: true,
		}
	}
	return decimalToMinor(field, n, scale)
}

func (g *Gateway) decimalOf(minor int64, currency string) (string, error) {
	cur := strings.TrimSpace(currency)
	if cur == "" {
		return "", &billing.ProtocolError{
			Code: billing.CodeVerificationFailed, Status: http.StatusConflict,
			Message: "airwallexgw: an amount carries no currency, so its exponent is unknown",
			Rule:    "MP-9", Terminal: true,
		}
	}
	scale, ok := CurrencyScale(cur)
	if !ok {
		return "", &billing.ProtocolError{
			Code: billing.CodeVerificationFailed, Status: http.StatusConflict,
			Message: "airwallexgw: currency " + cur + " has no ISO 4217 exponent in the adapter's table",
			Rule:    "MP-9", Terminal: true,
		}
	}
	return minorToDecimal(minor, scale), nil
}

func verificationRefused(field, detail string) error {
	return &billing.ProtocolError{
		Code: billing.CodeVerificationFailed, Status: http.StatusConflict,
		Message: "airwallex reported " + field + " that is not minor-aligned: " + detail,
		Rule:    "MP-9", Terminal: true,
	}
}

func (g *Gateway) ActivatedAt() time.Time { return g.activatedAt }

func refuseRedirect(req *http.Request, _ []*http.Request) error {
	return errors.New("airwallexgw: refusing to follow a redirect from the provider API to " + req.URL.Redacted())
}
