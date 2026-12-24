package auth

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"tokevo/core/internal/config"
	"tokevo/core/internal/domain/people/orgdomain"
)

const ssoConnectionsPath = "/api/auth/internal/sso-connections/"

type SSOClient struct {
	authServiceURL   string
	authServiceToken string
	httpClient       *http.Client
}

var _ orgdomain.DomainReleaser = (*SSOClient)(nil)

func NewSSOClient(cfg *config.Config) *SSOClient {
	authURL, authToken := "", ""
	if cfg != nil {
		authURL, authToken = cfg.AuthServiceURL, cfg.AuthServiceToken
	}
	return &SSOClient{
		authServiceURL:   strings.TrimRight(strings.TrimSpace(authURL), "/"),
		authServiceToken: strings.TrimSpace(authToken),
		httpClient:       &http.Client{Timeout: 45 * time.Second},
	}
}

func (c *SSOClient) Configured() bool {
	return c != nil && c.authServiceURL != "" && c.authServiceToken != ""
}

func (c *SSOClient) Do(ctx context.Context, method string, organizationID uint, suffix string, payload any) (int, []byte, error) {
	if !c.Configured() {
		return 0, nil, fmt.Errorf("auth service is not configured")
	}
	var body io.Reader
	if payload != nil {
		raw, err := json.Marshal(payload)
		if err != nil {
			return 0, nil, err
		}
		body = bytes.NewReader(raw)
	}
	endpoint := c.authServiceURL + ssoConnectionsPath + strconv.FormatUint(uint64(organizationID), 10) + suffix
	req, err := http.NewRequestWithContext(ctx, method, endpoint, body)
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.authServiceToken)
	req.Header.Set("Accept", "application/json")
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	return resp.StatusCode, raw, err
}

func (c *SSOClient) ReleaseDomain(ctx context.Context, organizationID uint, domain string) error {
	if !c.Configured() {
		return nil
	}
	status, raw, err := c.Do(ctx, http.MethodDelete, organizationID, "/domains/"+url.PathEscape(domain), nil)
	if err != nil {
		return fmt.Errorf("release domain from SSO: %w", err)
	}
	if status != http.StatusNoContent && status != http.StatusNotFound {
		return fmt.Errorf("release domain from SSO: auth answered %d: %s", status, strings.TrimSpace(string(raw)))
	}
	return nil
}
