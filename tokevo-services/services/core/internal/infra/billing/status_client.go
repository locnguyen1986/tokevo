package billing

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/rs/zerolog"
	"github.com/shopspring/decimal"

	"tokevo/contract/billingcontract"
	"tokevo/core/internal/domain/billing/billingadmission"
	"tokevo/core/internal/domain/billing/billingattempt"
)

type StatusRefusalError struct {
	Code   string
	Detail string
	Status int
}

func (e *StatusRefusalError) Error() string {
	return fmt.Sprintf("%v: status read returned %d code=%q: %s",
		billingadmission.ErrBillingUnavailable, e.Status, e.Code, e.Detail)
}

func (e *StatusRefusalError) Unwrap() error { return billingadmission.ErrBillingUnavailable }

func (e *StatusRefusalError) RefusalCode() string { return e.Code }

var statusRefusalCodes = map[string]bool{
	"principal_provisioning":                true,
	billingadmission.CodeBillingUnavailable: true,
}

func recognisedRefusalCode(code string) bool {
	if !statusRefusalCodes[code] {
		return false
	}
	for _, r := range billingcontract.AdmissionRefusals() {
		if r.Code == code {
			return true
		}
	}
	return false
}

func subjectStatusPathFor(subject string) string {
	return "/internal/v1/subjects/" + url.PathEscape(subject) + "/status"
}

type SubjectSnapshot struct {
	Activation billingadmission.Activation
	Lease      billingadmission.StatusLease

	LedgerBalance   decimal.Decimal
	Available       decimal.Decimal
	Reserved        decimal.Decimal
	OutstandingDebt decimal.Decimal
}

type StatusClient struct {
	cfg  ClientConfig
	http *http.Client
	log  zerolog.Logger
}

func NewStatusClient(cfg ClientConfig, log zerolog.Logger) *StatusClient {
	cfg.BaseURL = strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/")
	cfg.ServiceToken = strings.TrimSpace(cfg.ServiceToken)
	if cfg.Timeout <= 0 {
		cfg.Timeout = defaultTimeout
	}
	return &StatusClient{
		cfg:  cfg,
		http: &http.Client{Timeout: cfg.Timeout, Transport: billingTransport},
		log:  log.With().Str("component", "billing-status-client").Logger(),
	}
}

func (c *StatusClient) Configured() bool {
	return c != nil && c.cfg.BaseURL != "" && c.cfg.ServiceToken != ""
}

type statusEnvelope struct {
	BillingSubjectID string `json:"billing_subject_id"`

	Activation struct {
		Mode       string     `json:"mode"`
		Epoch      int64      `json:"epoch"`
		ValidUntil *time.Time `json:"valid_until"`
	} `json:"activation"`

	Status struct {
		LeaseID     string     `json:"lease_id"`
		Status      string     `json:"status"`
		FreezeEpoch int64      `json:"freeze_epoch"`
		IssuedAt    *time.Time `json:"issued_at"`
		NotAfter    *time.Time `json:"not_after"`
	} `json:"status"`

	Credits struct {
		LedgerBalance   string `json:"ledger_balance"`
		Available       string `json:"available"`
		Reserved        string `json:"reserved"`
		OutstandingDebt string `json:"outstanding_debt"`
	} `json:"credits"`

	Code       string `json:"code"`
	Message    string `json:"message"`
	RetryAfter int    `json:"retry_after_seconds"`

	Error *struct {
		Code       string `json:"code"`
		Message    string `json:"message"`
		Rule       string `json:"rule"`
		RetryAfter int    `json:"retry_after_seconds"`
	} `json:"error"`
}

func (e statusEnvelope) code() string {
	if e.Code != "" {
		return e.Code
	}
	if e.Error != nil {
		return e.Error.Code
	}
	return ""
}

func (e statusEnvelope) detail() string {
	if e.Message != "" {
		return e.Message
	}
	if e.Error != nil {
		if e.Error.Message != "" {
			return e.Error.Message
		}
		if e.Error.Code != "" {
			return e.Error.Code
		}
	}
	if e.Code != "" {
		return e.Code
	}
	return "(no detail)"
}

func (c *StatusClient) Snapshot(ctx context.Context, billingSubjectID string) (SubjectSnapshot, error) {
	if !c.Configured() {
		return SubjectSnapshot{}, fmt.Errorf(
			"%w: TOKEVO_BILLING_URL / TOKEVO_BILLING_SERVICE_TOKEN are not set",
			billingadmission.ErrBillingUnavailable)
	}
	if strings.TrimSpace(billingSubjectID) == "" {
		return SubjectSnapshot{}, fmt.Errorf(
			"billing: cannot read the status of an empty billing subject")
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet,
		c.cfg.BaseURL+subjectStatusPathFor(billingSubjectID), nil)
	if err != nil {
		return SubjectSnapshot{}, fmt.Errorf("billing: build status request: %w", err)
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.cfg.ServiceToken)

	resp, err := c.http.Do(req)
	if err != nil {
		return SubjectSnapshot{}, fmt.Errorf("%w: %v", billingadmission.ErrBillingUnavailable, err) //nolint:errorlint // transport/context errors stay out of the billing error chain so callers classify only by the sentinel
	}
	defer func() { _ = resp.Body.Close() }()

	payload, readErr := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if readErr != nil {
		return SubjectSnapshot{}, fmt.Errorf("%w: read status response: %v",
			billingadmission.ErrBillingUnavailable, readErr) //nolint:errorlint // transport/context errors stay out of the billing error chain so callers classify only by the sentinel
	}

	var env statusEnvelope
	if len(payload) > 0 {
		if decErr := json.Unmarshal(payload, &env); decErr != nil {
			if resp.StatusCode >= 200 && resp.StatusCode < 300 {
				return SubjectSnapshot{}, fmt.Errorf("%w: %d with an undecodable body: %v",
					billingadmission.ErrBillingUnavailable, resp.StatusCode, decErr) //nolint:errorlint // transport/context errors stay out of the billing error chain so callers classify only by the sentinel
			}
			env.Message = strings.TrimSpace(string(payload))
		}
	}

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		if code := env.code(); code != "" && recognisedRefusalCode(code) {
			return SubjectSnapshot{}, &StatusRefusalError{
				Code:   code,
				Detail: env.detail(),
				Status: resp.StatusCode,
			}
		}
		return SubjectSnapshot{}, fmt.Errorf("%w: status read returned %d code=%q: %s",
			billingadmission.ErrBillingUnavailable, resp.StatusCode, env.code(), env.detail())
	}

	return c.decodeStatus(billingSubjectID, env)
}

func (c *StatusClient) decodeStatus(subject string, env statusEnvelope) (SubjectSnapshot, error) {
	if got := strings.TrimSpace(env.BillingSubjectID); got != subject {
		return SubjectSnapshot{}, fmt.Errorf(
			"%w: asked billing about %q and it answered about %q; a status answer for another "+
				"subject must never be cached or admitted on",
			billingadmission.ErrBillingUnavailable, subject, got)
	}

	mode := billingattempt.Mode(strings.ToUpper(strings.TrimSpace(env.Activation.Mode)))
	if !mode.Valid() {
		return SubjectSnapshot{}, fmt.Errorf(
			"%w: billing reported activation mode %q for %s, which this build does not know; "+
				"failing closed rather than guessing between un-billing an enforced org and "+
				"refusing an unenrolled one",
			billingadmission.ErrBillingUnavailable, env.Activation.Mode, subject)
	}
	if env.Activation.ValidUntil == nil || env.Activation.ValidUntil.IsZero() {
		return SubjectSnapshot{}, fmt.Errorf(
			"%w: billing reported activation for %s with no valid_until; the expiry "+
				"is authority-issued, so core has nothing to bound the cache entry with",
			billingadmission.ErrBillingUnavailable, subject)
	}

	snap := SubjectSnapshot{
		Activation: billingadmission.Activation{
			Mode:       mode,
			Epoch:      env.Activation.Epoch,
			ValidUntil: env.Activation.ValidUntil.UTC(),
		},
	}

	if env.Status.LeaseID != "" {
		issued := int64(0)
		if env.Status.IssuedAt != nil {
			issued = env.Status.IssuedAt.Unix()
		}
		notAfter := int64(0)
		if env.Status.NotAfter != nil {
			notAfter = env.Status.NotAfter.Unix()
		}
		snap.Lease = billingadmission.StatusLease{
			StatusLease: billingcontract.StatusLease{
				LeaseID:          env.Status.LeaseID,
				BillingSubjectID: subject,
				Status:           normalizeSubjectStatus(env.Status.Status),
				FreezeEpoch:      env.Status.FreezeEpoch,
				IssuedAtUnix:     issued,
				NotAfterUnix:     notAfter,
			},
		}
	}

	snap.LedgerBalance = parseWireAmount(env.Credits.LedgerBalance)
	snap.Available = parseWireAmount(env.Credits.Available)
	snap.Reserved = parseWireAmount(env.Credits.Reserved)
	snap.OutstandingDebt = parseWireAmount(env.Credits.OutstandingDebt)
	return snap, nil
}

func normalizeSubjectStatus(raw string) billingcontract.SubjectStatus {
	switch billingcontract.SubjectStatus(strings.ToUpper(strings.TrimSpace(raw))) {
	case billingcontract.SubjectStatusOK:
		return billingcontract.SubjectStatusOK
	case billingcontract.SubjectStatusFrozen:
		return billingcontract.SubjectStatusFrozen
	case billingcontract.SubjectStatusInDebt:
		return billingcontract.SubjectStatusInDebt
	default:
		return billingcontract.SubjectStatusUnknown
	}
}

func parseWireAmount(raw string) decimal.Decimal {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return decimal.Zero
	}
	v, err := decimal.NewFromString(raw)
	if err != nil {
		return decimal.Zero
	}
	return v
}
