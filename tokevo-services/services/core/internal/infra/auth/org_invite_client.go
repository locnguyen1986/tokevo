package auth

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"tokevo/contract"
	"tokevo/core/internal/config"
)

const orgInviteBodyLimit = 64 * 1024

type OrgInviteClient struct {
	authBaseURL  string
	serviceToken string
	httpClient   *http.Client
}

func NewOrgInviteClient(cfg *config.Config) *OrgInviteClient {
	authURL, authToken := "", ""
	if cfg != nil {
		authURL = cfg.AuthServiceURL
		authToken = cfg.AuthServiceToken
	}
	return &OrgInviteClient{
		authBaseURL:  strings.TrimRight(strings.TrimSpace(authURL), "/"),
		serviceToken: strings.TrimSpace(authToken),
		httpClient:   &http.Client{Timeout: 10 * time.Second},
	}
}

type OrgInviteError struct {
	Status  int
	Code    string
	Message string
}

func (e *OrgInviteError) OrgInviteCode() string {
	if e == nil {
		return ""
	}
	return e.Code
}

func (e *OrgInviteError) Error() string {
	if e == nil {
		return ""
	}
	return fmt.Sprintf("org invite: auth returned %d (%s): %s", e.Status, e.Code, e.Message)
}

func (c *OrgInviteClient) configured() error {
	if c == nil || c.authBaseURL == "" || c.serviceToken == "" {
		return fmt.Errorf("org invite client: auth service URL and token are required")
	}
	return nil
}

func (c *OrgInviteClient) do(ctx context.Context, method, endpoint string, payload any, out any) error {
	if err := c.configured(); err != nil {
		return err
	}
	var body io.Reader
	if payload != nil {
		encoded, err := json.Marshal(payload)
		if err != nil {
			return fmt.Errorf("org invite client: encode request: %w", err)
		}
		body = bytes.NewReader(encoded)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.authBaseURL+endpoint, body)
	if err != nil {
		return fmt.Errorf("org invite client: build request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+c.serviceToken)
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("org invite client: call auth service: %w", err)
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, orgInviteBodyLimit))
	if err != nil {
		return fmt.Errorf("org invite client: read auth response: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		var errBody struct {
			Code  string `json:"code"`
			Error string `json:"error"`
		}
		_ = json.Unmarshal(raw, &errBody)
		message := errBody.Error
		if message == "" {
			message = strings.TrimSpace(string(raw))
		}
		return &OrgInviteError{Status: resp.StatusCode, Code: errBody.Code, Message: message}
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return fmt.Errorf("org invite client: decode auth response: %w", err)
	}
	return nil
}

func (c *OrgInviteClient) Create(ctx context.Context, orgID int64, email, role string, invitedBy int64, options contract.OrgInviteOptions) (contract.OrgInvite, error) {
	var out struct {
		Data contract.OrgInvite `json:"data"`
	}
	err := c.do(ctx, http.MethodPost, "/api/auth/internal/org-invites", map[string]any{
		"organization_name":  options.OrganizationName,
		"team_ids":           options.TeamIDs,
		"email":              email,
		"organization_id":    orgID,
		"role":               role,
		"invited_by_user_id": invitedBy,
	}, &out)
	return out.Data, err
}

func (c *OrgInviteClient) List(ctx context.Context, orgID int64) ([]contract.OrgInvite, error) {
	var out struct {
		Data []contract.OrgInvite `json:"data"`
	}
	endpoint := fmt.Sprintf("/api/auth/internal/org-invites?organization_id=%d", orgID)
	err := c.do(ctx, http.MethodGet, endpoint, nil, &out)
	return out.Data, err
}

func (c *OrgInviteClient) Revoke(ctx context.Context, orgID int64, id string) error {
	endpoint := fmt.Sprintf("/api/auth/internal/org-invites/revoke/%s?organization_id=%d", url.PathEscape(id), orgID)
	return c.do(ctx, http.MethodDelete, endpoint, nil, nil)
}

func (c *OrgInviteClient) Lookup(ctx context.Context, token string) (contract.OrgInvite, error) {
	var out struct {
		Data contract.OrgInvite `json:"data"`
	}
	endpoint := "/api/auth/internal/org-invites/lookup?token=" + url.QueryEscape(token)
	err := c.do(ctx, http.MethodGet, endpoint, nil, &out)
	return out.Data, err
}

func (c *OrgInviteClient) Accept(ctx context.Context, token, email string, userID int64) (contract.OrgInvite, error) {
	var out struct {
		Data contract.OrgInvite `json:"data"`
	}
	err := c.do(ctx, http.MethodPost, "/api/auth/internal/org-invites/accept", map[string]any{
		"token":   token,
		"email":   email,
		"user_id": userID,
	}, &out)
	return out.Data, err
}

func (c *OrgInviteClient) Complete(ctx context.Context, token string, userID int64) error {
	return c.do(ctx, http.MethodPost, "/api/auth/internal/org-invites/complete", map[string]any{"token": token, "user_id": userID}, nil)
}
func (c *OrgInviteClient) UpdateTeams(ctx context.Context, orgID int64, id string, teamIDs []int64) (contract.OrgInvite, error) {
	var out struct {
		Data contract.OrgInvite `json:"data"`
	}
	endpoint := fmt.Sprintf("/api/auth/internal/org-invites/teams/%s?organization_id=%d", url.PathEscape(id), orgID)
	err := c.do(ctx, http.MethodPatch, endpoint, map[string]any{"team_ids": teamIDs}, &out)
	return out.Data, err
}
func (c *OrgInviteClient) Deliver(ctx context.Context, orgID int64, id string) (contract.OrgInvite, error) {
	var out struct {
		Data contract.OrgInvite `json:"data"`
	}
	endpoint := fmt.Sprintf("/api/auth/internal/org-invites/deliver/%s?organization_id=%d", url.PathEscape(id), orgID)
	err := c.do(ctx, http.MethodPost, endpoint, nil, &out)
	return out.Data, err
}
