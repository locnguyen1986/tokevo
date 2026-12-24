package billing

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/rs/zerolog"

	"tokevo/core/internal/domain/billing/billingoutbox"
)

const lifecyclePath = "/internal/v1/subjects/lifecycle"

type LifecycleSender struct {
	cfg  ClientConfig
	http *http.Client
	log  zerolog.Logger
}

var _ billingoutbox.Sender = (*LifecycleSender)(nil)

func NewLifecycleSender(cfg ClientConfig, log zerolog.Logger) *LifecycleSender {
	cfg.BaseURL = strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/")
	cfg.ServiceToken = strings.TrimSpace(cfg.ServiceToken)
	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = 15 * time.Second
	}
	return &LifecycleSender{
		cfg:  cfg,
		http: &http.Client{Timeout: timeout, Transport: billingTransport},
		log:  log.With().Str("component", "billing-lifecycle-sender").Logger(),
	}
}

type lifecycleBody struct {
	EventID          string          `json:"event_id"`
	Kind             string          `json:"kind"`
	BillingSubjectID string          `json:"billing_subject_id"`
	SubjectVersion   uint64          `json:"subject_version"`
	OccurredAt       string          `json:"occurred_at"`
	Payload          json.RawMessage `json:"payload"`
}

func (s *LifecycleSender) Send(ctx context.Context, e billingoutbox.Event) error {
	if s == nil || s.cfg.BaseURL == "" || s.cfg.ServiceToken == "" {
		return fmt.Errorf("billing lifecycle sender is not configured " +
			"(TOKEVO_BILLING_URL / TOKEVO_BILLING_SERVICE_TOKEN)")
	}

	payload := e.Payload
	if len(payload) == 0 {
		payload = json.RawMessage(`{}`)
	}
	raw, err := json.Marshal(lifecycleBody{
		EventID:          e.EventID.String(),
		Kind:             string(e.Kind),
		BillingSubjectID: e.BillingSubjectID,
		SubjectVersion:   e.SubjectVersion,
		OccurredAt:       e.CreatedAt.UTC().Format(time.RFC3339Nano),
		Payload:          payload,
	})
	if err != nil {
		return fmt.Errorf("marshal lifecycle event: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.cfg.BaseURL+lifecyclePath, bytes.NewReader(raw))
	if err != nil {
		return fmt.Errorf("build lifecycle request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+s.cfg.ServiceToken)

	resp, err := s.http.Do(req)
	if err != nil {
		return fmt.Errorf("lifecycle delivery failed: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return nil
	}

	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	return fmt.Errorf("lifecycle delivery returned %d: %s",
		resp.StatusCode, strings.TrimSpace(string(body)))
}
