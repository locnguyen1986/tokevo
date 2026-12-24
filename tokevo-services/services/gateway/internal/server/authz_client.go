package server

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"strings"
	"time"

	"tokevo/contract"
)

func newAuthHTTPClient(cfg Config) *http.Client {
	dialer := &net.Dialer{
		Timeout:   cfg.UpstreamConnectTimeout,
		KeepAlive: 30 * time.Second,
	}
	return &http.Client{
		Timeout: cfg.AuthTimeout,
		Transport: &http.Transport{
			DialContext:           dialer.DialContext,
			MaxIdleConns:          400,
			MaxIdleConnsPerHost:   cfg.AuthMaxIdleConnsPerHost,
			MaxConnsPerHost:       cfg.AuthMaxConnsPerHost,
			IdleConnTimeout:       cfg.AuthIdleConnTimeout,
			TLSHandshakeTimeout:   5 * time.Second,
			ExpectContinueTimeout: time.Second,
		},
	}
}

type authorizationClient struct {
	authURL string
	client  *http.Client
}

type authorizationError struct {
	StatusCode int
	Message    string
}

func (e authorizationError) Error() string {
	return e.Message
}

func newAuthorizationClient(authURL string, client *http.Client) *authorizationClient {
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	}
	return &authorizationClient{
		authURL: strings.TrimRight(authURL, "/"),
		client:  client,
	}
}

func (c *authorizationClient) Check(ctx context.Context, headers http.Header, req contract.AuthorizationCheckRequest) (contract.AuthorizationCheckResponse, error) {
	var out contract.AuthorizationCheckResponse
	if c.authURL == "" {
		return out, authorizationError{StatusCode: http.StatusBadGateway, Message: "auth url is empty"}
	}
	body := &bytes.Buffer{}
	if err := json.NewEncoder(body).Encode(req); err != nil {
		return out, err
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, c.authURL+"/api/auth/authorize", body)
	if err != nil {
		return out, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	copyCredentialHeaders(httpReq.Header, headers)
	forwardCallerIP(ctx, httpReq.Header)
	resp, err := c.client.Do(httpReq)
	if err != nil {
		recordAuthzDecision("unavailable", req)
		return out, err
	}
	defer resp.Body.Close()
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil && resp.StatusCode >= 200 && resp.StatusCode < 300 {
		recordAuthzDecision("unavailable", req)
		return out, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		message := strings.TrimSpace(out.Reason)
		if message == "" {
			message = fmt.Sprintf("auth authorization returned %d", resp.StatusCode)
		}
		recordAuthzDecision(decisionLabel(resp.StatusCode), req)
		return out, authorizationError{StatusCode: resp.StatusCode, Message: message}
	}
	if !out.Allowed {
		recordAuthzDecision("denied", req)
		return out, authorizationError{StatusCode: http.StatusForbidden, Message: "permission denied"}
	}
	recordAuthzDecision("allowed", req)
	return out, nil
}

func decisionLabel(status int) string {
	switch status {
	case http.StatusForbidden:
		return "denied"
	case http.StatusUnauthorized:
		return "unauthenticated"
	default:
		return "unavailable"
	}
}

func recordAuthzDecision(decision string, req contract.AuthorizationCheckRequest) {
	permission := strings.TrimSpace(req.Permission)
	if permission == "" {
		permission = permissionAuthenticated
	}
	scope := string(req.Scope.Kind)
	if scope == "" {
		scope = "none"
	}
	metricAuthzDecisions.WithLabelValues(decision, permission, scope).Inc()
}
