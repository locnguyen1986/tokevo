package billing

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/rs/zerolog"
	"github.com/shopspring/decimal"

	"tokevo/contract/billingcontract"
	"tokevo/core/internal/domain/billing/billingadmission"
)

type ClientConfig struct {
	BaseURL string

	ServiceToken string

	TokenScope string

	Timeout time.Duration
}

const (
	defaultTimeout = 3 * time.Second

	authorizationsPath = "/internal/v1/authorizations"
)

type AuthorizationClient struct {
	cfg  ClientConfig
	http *http.Client
	log  zerolog.Logger

	mismatches atomic.Int64
}

var _ billingadmission.AuthorizationClient = (*AuthorizationClient)(nil)

func NewAuthorizationClient(cfg ClientConfig, log zerolog.Logger) *AuthorizationClient {
	cfg.BaseURL = strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/")
	cfg.ServiceToken = strings.TrimSpace(cfg.ServiceToken)
	if cfg.Timeout <= 0 {
		cfg.Timeout = defaultTimeout
	}
	return &AuthorizationClient{
		cfg:  cfg,
		http: &http.Client{Timeout: cfg.Timeout, Transport: billingTransport},
		log: log.With().
			Str("component", "billing-authorization-client").
			Str("token_scope", cfg.TokenScope).
			Logger(),
	}
}

func (c *AuthorizationClient) Configured() bool {
	return c != nil && c.cfg.BaseURL != "" && c.cfg.ServiceToken != ""
}

const wireScale = billingadmission.CanonicalMoneyScale

var maxWireAmount = decimal.RequireFromString("999999999999.999999999999")

func amountString(a decimal.Decimal) string { return a.StringFixed(wireScale) }

type authorizeBody struct {
	ChargeEventID    string `json:"charge_event_id"`
	BillingSubjectID string `json:"billing_subject_id"`
	MaxAmount        string `json:"max_amount"`
	Currency         string `json:"currency"`
	PricingVersion   string `json:"pricing_version"`
	OperationEpoch   string `json:"operation_epoch"`
	OpID             string `json:"op_id"`
}

type cancelBody struct {
	ChargeEventID   string `json:"charge_event_id"`
	CancelReason    string `json:"cancel_reason"`
	NonContactProof string `json:"non_contact_proof"`
	OperationEpoch  string `json:"operation_epoch"`
	OpID            string `json:"op_id"`
}

type strandBody struct {
	ChargeEventID  string `json:"charge_event_id"`
	StrandReason   string `json:"strand_reason"`
	OperationEpoch string `json:"operation_epoch"`
	OpID           string `json:"op_id"`
}

type protocolResponse struct {
	Code             string `json:"code"`
	AuthorizedAmount string `json:"authorized_amount"`

	Currency string `json:"currency"`

	Message    string `json:"message"`
	RetryAfter int    `json:"retry_after_seconds"`

	Reserved string `json:"reserved"`

	Error *struct {
		Code       string `json:"code"`
		Message    string `json:"message"`
		Rule       string `json:"rule"`
		RetryAfter int    `json:"retry_after_seconds"`
	} `json:"error"`

	State string `json:"state"`
}

func (r protocolResponse) normalize() protocolResponse {
	if r.AuthorizedAmount == "" {
		r.AuthorizedAmount = r.Reserved
	}
	if r.Error != nil {
		if r.Code == "" {
			r.Code = r.Error.Code
		}
		if r.Message == "" {
			r.Message = r.Error.Message
		}
		if r.RetryAfter == 0 {
			r.RetryAfter = r.Error.RetryAfter
		}
	}
	return r
}

func (c *AuthorizationClient) Authorize(ctx context.Context, req billingadmission.AuthorizeRequest) (billingadmission.AuthorizeResult, error) {
	if !c.Configured() {
		return billingadmission.AuthorizeResult{}, fmt.Errorf(
			"%w: TOKEVO_BILLING_URL / TOKEVO_BILLING_SERVICE_TOKEN are not set",
			billingadmission.ErrBillingUnavailable)
	}
	if req.ChargeEventID == uuid.Nil {
		return billingadmission.AuthorizeResult{}, fmt.Errorf(
			"billing: Authorize needs a charge_event_id minted by core (AZ-6)")
	}
	if !req.MaxAmount.IsPositive() {
		return billingadmission.AuthorizeResult{}, fmt.Errorf(
			"billing: max_amount must be positive (AZ-27), got %s", req.MaxAmount)
	}
	if req.MaxAmount.Exponent() < -wireScale {
		return billingadmission.AuthorizeResult{}, fmt.Errorf(
			"billing: max_amount %s carries more precision than the %d-digit canonical scale, so "+
				"it cannot be sent without being rounded", req.MaxAmount, wireScale)
	}
	if req.MaxAmount.GreaterThan(maxWireAmount) {
		return billingadmission.AuthorizeResult{}, fmt.Errorf(
			"billing: max_amount %s exceeds the largest value the canonical numeric(24,%d) "+
				"scale can carry (%s), so the hold could not be stored",
			req.MaxAmount, wireScale, maxWireAmount)
	}
	if strings.TrimSpace(req.Currency) == "" {
		return billingadmission.AuthorizeResult{}, fmt.Errorf(
			"billing: Authorize needs a currency; it is part of the AZ-6 semantic core and the " +
				"grant is validated against it")
	}

	body := authorizeBody{
		ChargeEventID:    req.ChargeEventID.String(),
		BillingSubjectID: req.BillingSubjectID,
		MaxAmount:        amountString(req.MaxAmount),
		Currency:         req.Currency,
		PricingVersion:   req.PricingVersion,
		OperationEpoch:   req.OperationEpoch.UTC().Format(time.RFC3339Nano),
		OpID:             req.OpID.String(),
	}

	status, resp, err := c.post(ctx, authorizationsPath, body)
	if err != nil {
		return billingadmission.AuthorizeResult{}, err
	}

	switch {
	case grantAcknowledged[ackPair{status, resp.Code}]:
		amount, problem, ok := c.grantedCeiling(resp, req)
		if !ok {
			c.alertProtocolMismatch(billingcontract.OpAuthorize, status, resp.Code, problem)
			return billingadmission.AuthorizeResult{}, fmt.Errorf(
				"%w: authorize returned %d code=%q with an unusable grant: %s",
				billingadmission.ErrBillingUnavailable, status, resp.Code, problem)
		}
		return billingadmission.AuthorizeResult{
			Granted:          true,
			AuthorizedAmount: amount,
			Currency:         strings.TrimSpace(resp.Currency),
		}, nil

	case status == http.StatusOK || status == http.StatusCreated:
		c.alertProtocolMismatch(billingcontract.OpAuthorize, status, resp.Code,
			"a 2xx that is not one of the protocol's grant answers")
		return billingadmission.AuthorizeResult{}, fmt.Errorf(
			"%w: authorize returned %d with unexpected code %q",
			billingadmission.ErrBillingUnavailable, status, resp.Code)

	case resp.Code == billingcontract.CodeAuthorizationCancelled:
		return billingadmission.AuthorizeResult{
			Granted: false,
			Refusal: refusal(billingadmission.CodeBillingUnavailable,
				"authorize refused over a cancellation tombstone (AZ-8)"),
		}, nil

	case differentiatedRefusal(status, resp.Code):
		return billingadmission.AuthorizeResult{
			Granted: false,
			Refusal: refusal(resp.Code, resp.detail()),
		}, nil

	default:
		if _, statusIsARefusal := differentiatedRefusalPairs[status]; statusIsARefusal {
			c.alertProtocolMismatch(billingcontract.OpAuthorize, status, resp.Code,
				"a refusal status carrying a code the protocol does not pair with it")
		}
		return billingadmission.AuthorizeResult{}, fmt.Errorf(
			"%w: authorize returned %d code=%q: %s",
			billingadmission.ErrBillingUnavailable, status, resp.Code, resp.detail())
	}
}

func (c *AuthorizationClient) grantedCeiling(
	resp protocolResponse,
	req billingadmission.AuthorizeRequest,
) (decimal.Decimal, string, bool) {
	raw := strings.TrimSpace(resp.AuthorizedAmount)
	amount, err := decimal.NewFromString(raw)
	if err != nil {
		return decimal.Decimal{}, fmt.Sprintf("authorized_amount %q is not a decimal: %v", raw, err), false
	}
	if raw != amountString(amount) {
		return decimal.Decimal{}, fmt.Sprintf(
			"authorized_amount %q is not at the %d-digit canonical scale (%q); ADR-0001 §6 "+
				"compares operations as strings, so the peer's own retry of this operation would "+
				"compare DIVERGENT against it", raw, wireScale, amountString(amount)), false
	}
	if !amount.IsPositive() {
		return decimal.Decimal{}, fmt.Sprintf(
			"the granted ceiling is %s, which bounds nothing (AZ-27, AT-28h)", raw), false
	}
	if got := strings.TrimSpace(resp.Currency); got != req.Currency {
		return decimal.Decimal{}, fmt.Sprintf(
			"the grant is in %q and the request was in %q; a ceiling in another currency does not "+
				"bound this request", got, req.Currency), false
	}
	if !amount.Equal(req.MaxAmount) {
		return decimal.Decimal{}, fmt.Sprintf(
			"billing granted %s for a requested ceiling of %s, and ADR-0001 defines no partial "+
				"authorization", amount, req.MaxAmount), false
	}
	return amount, "", true
}

func (c *AuthorizationClient) Cancel(ctx context.Context, req billingadmission.CancelRequest) error {
	if !c.Configured() {
		return fmt.Errorf("%w: billing client is not configured", billingadmission.ErrBillingUnavailable)
	}
	if req.ChargeEventID == uuid.Nil {
		return fmt.Errorf("billing: Cancel needs a charge_event_id")
	}

	path := fmt.Sprintf("%s/%s/cancel", authorizationsPath, url.PathEscape(req.ChargeEventID.String()))
	status, resp, err := c.post(ctx, path, cancelBody{
		ChargeEventID:   req.ChargeEventID.String(),
		CancelReason:    req.Reason,
		NonContactProof: req.NonContactProof,
		OperationEpoch:  req.OperationEpoch.UTC().Format(time.RFC3339Nano),
		OpID:            req.OpID.String(),
	})
	if err != nil {
		return err
	}
	switch {
	case cancelAcknowledged[ackPair{status, resp.Code}]:
		return nil
	case resp.Code == billingcontract.CodeAlreadyCaptured ||
		resp.Code == billingcontract.CodeCancelOverCapture:
		return fmt.Errorf("billing: cancel refused over a captured authorization (%s): %s",
			resp.Code, resp.detail())
	case resp.Code == billingcontract.CodeStrandedNeedsResolution:
		return fmt.Errorf("billing: cancel refused, authorization is STRANDED and needs "+
			"evidence-based resolution (AZ: post-contact, so non-contact cannot be asserted): %s",
			resp.detail())
	default:
		c.alertProtocolMismatch(billingcontract.OpCancel, status, resp.Code,
			"not one of the protocol's cancel acknowledgements; the hold is presumed LIVE and the "+
				"compensation stays owed")
		return fmt.Errorf("%w: cancel returned %d code=%q: %s",
			billingadmission.ErrBillingUnavailable, status, resp.Code, resp.detail())
	}
}

func (c *AuthorizationClient) Strand(ctx context.Context, req billingadmission.StrandRequest) error {
	if !c.Configured() {
		return fmt.Errorf("%w: billing client is not configured", billingadmission.ErrBillingUnavailable)
	}
	if req.ChargeEventID == uuid.Nil {
		return fmt.Errorf("billing: Strand needs a charge_event_id")
	}

	path := fmt.Sprintf("%s/%s/strand", authorizationsPath, url.PathEscape(req.ChargeEventID.String()))
	status, resp, err := c.post(ctx, path, strandBody{
		ChargeEventID:  req.ChargeEventID.String(),
		StrandReason:   req.Reason,
		OperationEpoch: req.OperationEpoch.UTC().Format(time.RFC3339Nano),
		OpID:           req.OpID.String(),
	})
	if err != nil {
		return err
	}
	if strandAcknowledged[ackPair{status, resp.Code}] {
		return nil
	}
	c.alertProtocolMismatch(billingcontract.OpStrand, status, resp.Code,
		"not one of the protocol's strand acknowledgements; the alarm is presumed UNRAISED and "+
			"strand_pending stays set")
	return fmt.Errorf("%w: strand returned %d code=%q: %s",
		billingadmission.ErrBillingUnavailable, status, resp.Code, resp.detail())
}

func (c *AuthorizationClient) post(ctx context.Context, path string, body any) (int, protocolResponse, error) {
	var out protocolResponse

	raw, err := json.Marshal(body)
	if err != nil {
		return 0, out, fmt.Errorf("billing: marshal request: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.cfg.BaseURL+path, bytes.NewReader(raw))
	if err != nil {
		return 0, out, fmt.Errorf("billing: build request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.cfg.ServiceToken)
	resp, err := c.http.Do(req)
	if err != nil {
		return 0, out, fmt.Errorf("%w: %v", billingadmission.ErrBillingUnavailable, err) //nolint:errorlint // transport/context errors stay out of the billing error chain so callers classify only by the sentinel
	}
	defer func() { _ = resp.Body.Close() }()

	payload, readErr := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if readErr != nil {
		return resp.StatusCode, out, fmt.Errorf("%w: read response: %v",
			billingadmission.ErrBillingUnavailable, readErr) //nolint:errorlint // transport/context errors stay out of the billing error chain so callers classify only by the sentinel
	}
	if len(payload) > 0 {
		if decErr := json.Unmarshal(payload, &out); decErr != nil {
			if resp.StatusCode >= 200 && resp.StatusCode < 300 {
				return resp.StatusCode, out, fmt.Errorf(
					"%w: %d with an undecodable body: %v",
					billingadmission.ErrBillingUnavailable, resp.StatusCode, decErr) //nolint:errorlint // transport/context errors stay out of the billing error chain so callers classify only by the sentinel
			}
			out.Message = strings.TrimSpace(string(payload))
		}
	}
	return resp.StatusCode, out.normalize(), nil
}

func (r protocolResponse) detail() string {
	if r.Message != "" {
		return r.Message
	}
	if r.Code != "" {
		return r.Code
	}
	return "(no detail)"
}

type ackPair struct {
	Status int
	Code   string
}

func acknowledgementPairs(
	op billingcontract.AuthorizationOp,
	discharged func(billingcontract.AuthorizationOutcome) bool,
) map[ackPair]bool {
	out := map[ackPair]bool{}
	for _, from := range billingcontract.AllAuthorizationStates() {
		outcome, ok := billingcontract.TransitionAuthorization(from, op, billingcontract.PayloadEqual)
		if !ok || !discharged(outcome) {
			continue
		}
		out[ackPair{Status: outcome.HTTPStatus, Code: outcome.Code}] = true
	}
	return out
}

var (
	grantAcknowledged = acknowledgementPairs(billingcontract.OpAuthorize,
		func(o billingcontract.AuthorizationOutcome) bool {
			return o.HTTPStatus < 400 && o.Next.HoldsReservation()
		})

	cancelAcknowledged = acknowledgementPairs(billingcontract.OpCancel,
		func(o billingcontract.AuthorizationOutcome) bool {
			return o.HTTPStatus < 400 && !o.Next.HoldsReservation()
		})

	strandAcknowledged = acknowledgementPairs(billingcontract.OpStrand,
		func(o billingcontract.AuthorizationOutcome) bool {
			return o.Next == billingcontract.AuthorizationStranded || o.Next.IsTerminal()
		})
)

func (c *AuthorizationClient) alertProtocolMismatch(op billingcontract.AuthorizationOp, status int, code, problem string) {
	if c == nil {
		return
	}
	c.mismatches.Add(1)
	c.log.Error().
		Str("event", protocolMismatchEvent).
		Str("alert", string(billingcontract.AlertPage)).
		Str("op", string(op)).
		Int("http_status", status).
		Str("code", code).
		Str("problem", problem).
		Int64("mismatches_total", c.mismatches.Load()).
		Msg("billing answered outside the ADR-0001 protocol; failing closed with 503 and leaving " +
			"the obligation owed")
}

const protocolMismatchEvent = "billing_protocol_mismatch"

func (c *AuthorizationClient) ProtocolMismatches() int64 {
	if c == nil {
		return 0
	}
	return c.mismatches.Load()
}

var differentiatedRefusalPairs = map[int]string{
	http.StatusPaymentRequired:     billingadmission.CodeInsufficientCredit,
	http.StatusForbidden:           billingadmission.CodeBillingFrozen,
	http.StatusUnprocessableEntity: billingadmission.CodeNotSafelyBillable,
}

func differentiatedRefusal(status int, code string) bool {
	want, ok := differentiatedRefusalPairs[status]
	return ok && code == want
}

func refusal(code, detail string) *billingadmission.Refusal {
	for _, r := range billingcontract.AdmissionRefusals() {
		if r.Code == code {
			return &billingadmission.Refusal{
				HTTPStatus: r.HTTPStatus,
				Code:       r.Code,
				RetryAfter: r.RetryAfter,
				Detail:     detail,
			}
		}
	}
	return &billingadmission.Refusal{
		HTTPStatus: http.StatusServiceUnavailable,
		Code:       billingadmission.CodeBillingUnavailable,
		RetryAfter: true,
		Detail:     fmt.Sprintf("unclassified refusal code %q: %s", code, detail),
	}
}
