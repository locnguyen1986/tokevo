package billing

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

type OpsClient struct {
	baseURL string
	token   string
	http    *http.Client
}

type OpsClientConfig struct {
	BaseURL string
	Token   string
	Timeout time.Duration
}

const defaultOpsTimeout = 15 * time.Second

const maxOpsResponse = 4 << 20

var ErrOpsNotConfigured = fmt.Errorf("billing operator surface not configured")

var ErrOpsUnreachable = fmt.Errorf("billing operator surface unreachable")

func NewOpsClient(cfg OpsClientConfig) *OpsClient {
	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = defaultOpsTimeout
	}
	return &OpsClient{
		baseURL: strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/"),
		token:   strings.TrimSpace(cfg.Token),
		http:    &http.Client{Timeout: timeout, Transport: billingTransport},
	}
}

func (c *OpsClient) Configured() bool {
	return c != nil && c.baseURL != "" && c.token != ""
}

type OpsResponse struct {
	Status      int
	ContentType string
	Body        []byte
}

func (c *OpsClient) Do(ctx context.Context, method, path string, query url.Values, body []byte) (OpsResponse, error) {
	if !c.Configured() {
		return OpsResponse{}, ErrOpsNotConfigured
	}
	target := c.baseURL + "/internal/v1/ops" + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	var rd io.Reader
	if body != nil {
		rd = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, target, rd)
	if err != nil {
		return OpsResponse{}, fmt.Errorf("billing ops: build request: %w", err)
	}
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	resp, err := c.http.Do(req)
	if err != nil {
		return OpsResponse{}, fmt.Errorf("%w: %v", ErrOpsUnreachable, err) //nolint:errorlint // transport/context errors stay out of the billing error chain so callers classify only by the sentinel
	}
	defer func() { _ = resp.Body.Close() }()
	payload, err := io.ReadAll(io.LimitReader(resp.Body, maxOpsResponse))
	if err != nil {
		return OpsResponse{}, fmt.Errorf("%w: read response: %v", ErrOpsUnreachable, err) //nolint:errorlint // transport/context errors stay out of the billing error chain so callers classify only by the sentinel
	}
	return OpsResponse{Status: resp.StatusCode, ContentType: resp.Header.Get("Content-Type"), Body: payload}, nil
}
