package auth

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	"tokevo/core/internal/domain/people/user"
)

func derefString(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func (c *RBACAdminClient) RegisterPrincipal(ctx context.Context, identity user.Identity) (uint, error) {
	if c == nil || c.authServiceURL == "" || c.authServiceToken == "" {
		return 0, fmt.Errorf("principal registrar not configured (AUTH_SERVICE_URL / AUTH_SERVICE_TOKEN)")
	}
	payload := map[string]string{
		"auth_provider": identity.Provider,
		"issuer":        identity.Issuer,
		"subject":       identity.Subject,
		"username":      derefString(identity.Username),
		"email":         derefString(identity.Email),
		"name":          derefString(identity.Name),
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return 0, fmt.Errorf("marshal register principal payload: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		c.authServiceURL+"/api/auth/internal/principals/register", bytes.NewReader(body))
	if err != nil {
		return 0, fmt.Errorf("build register principal request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.authServiceToken)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return 0, fmt.Errorf("register principal request failed: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusCreated && resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return 0, fmt.Errorf("register principal returned %d: %s", resp.StatusCode, strings.TrimSpace(string(b)))
	}
	var out struct {
		ID uint `json:"id"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return 0, fmt.Errorf("decode register principal response: %w", err)
	}
	if out.ID == 0 {
		return 0, fmt.Errorf("register principal returned id 0")
	}
	return out.ID, nil
}

var _ user.PrincipalRegistrar = (*RBACAdminClient)(nil)

func (c *RBACAdminClient) ReassignPrincipalGrants(ctx context.Context, fromUserID, toUserID uint) (int64, error) {
	if c == nil || c.authServiceURL == "" || c.authServiceToken == "" {
		return 0, fmt.Errorf("rbac admin client not configured (AUTH_SERVICE_URL / AUTH_SERVICE_TOKEN)")
	}
	body, err := json.Marshal(map[string]uint{"from_user_id": fromUserID, "to_user_id": toUserID})
	if err != nil {
		return 0, fmt.Errorf("marshal reassign payload: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		c.authServiceURL+"/api/auth/internal/rbac/reassign-grants", bytes.NewReader(body))
	if err != nil {
		return 0, fmt.Errorf("build reassign request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.authServiceToken)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return 0, fmt.Errorf("reassign grants request failed: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return 0, fmt.Errorf("reassign grants returned %d: %s", resp.StatusCode, strings.TrimSpace(string(b)))
	}
	var out struct {
		Moved int64 `json:"moved"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return 0, fmt.Errorf("decode reassign response: %w", err)
	}
	return out.Moved, nil
}
