package auth

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"tokevo/core/internal/domain/people/persondirectory"
)

func (c *RBACAdminClient) UserAPIKeys(ctx context.Context, userID uint) ([]persondirectory.AuthAPIKey, error) {
	var body struct {
		Data []persondirectory.AuthAPIKey `json:"data"`
	}
	if err := c.directoryGet(ctx, fmt.Sprintf("users/%d/api-keys", userID), &body); err != nil {
		return nil, err
	}
	return body.Data, nil
}

func (c *RBACAdminClient) UserSessions(ctx context.Context, userID uint) (persondirectory.AuthSessions, error) {
	var body persondirectory.AuthSessions
	if err := c.directoryGet(ctx, fmt.Sprintf("users/%d/sessions", userID), &body); err != nil {
		return persondirectory.AuthSessions{}, err
	}
	return body, nil
}

func (c *RBACAdminClient) UserOrganizations(ctx context.Context, userID uint) ([]persondirectory.AuthOrg, error) {
	var body struct {
		Data []persondirectory.AuthOrg `json:"data"`
	}
	if err := c.directoryGet(ctx, fmt.Sprintf("users/%d/organizations", userID), &body); err != nil {
		return nil, err
	}
	return body.Data, nil
}

func (c *RBACAdminClient) DirectorySummaries(ctx context.Context, userIDs []uint) (map[uint]persondirectory.AuthSummary, error) {
	out := make(map[uint]persondirectory.AuthSummary, len(userIDs))
	if c == nil || len(userIDs) == 0 {
		return out, nil
	}
	parts := make([]string, 0, len(userIDs))
	for _, id := range userIDs {
		if id > 0 {
			parts = append(parts, strconv.FormatUint(uint64(id), 10))
		}
	}
	if len(parts) == 0 {
		return out, nil
	}
	var body struct {
		Data []persondirectory.AuthSummary `json:"data"`
	}
	if err := c.directoryGet(ctx, "users/directory?ids="+strings.Join(parts, ","), &body); err != nil {
		return out, err
	}
	for _, s := range body.Data {
		if id, perr := strconv.ParseUint(strings.TrimSpace(s.UserID), 10, 64); perr == nil && id > 0 {
			out[uint(id)] = s
		}
	}
	return out, nil
}

func (c *RBACAdminClient) RevokeUserSessions(ctx context.Context, userID uint) (int64, error) {
	if c == nil || c.authServiceURL == "" || c.authServiceToken == "" {
		return 0, fmt.Errorf("auth directory client not configured (AUTH_SERVICE_URL / AUTH_SERVICE_TOKEN)")
	}
	endpoint := fmt.Sprintf("%s/api/auth/internal/users/%d/sessions/revoke", c.authServiceURL, userID)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, nil)
	if err != nil {
		return 0, fmt.Errorf("build revoke-sessions request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+c.authServiceToken)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return 0, fmt.Errorf("revoke-sessions request failed: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return 0, fmt.Errorf("revoke-sessions returned %d: %s", resp.StatusCode, strings.TrimSpace(string(b)))
	}
	var body struct {
		Revoked int64 `json:"revoked"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<16)).Decode(&body); err != nil {
		return 0, fmt.Errorf("decode revoke-sessions response: %w", err)
	}
	return body.Revoked, nil
}

func (c *RBACAdminClient) ResetSecondFactor(ctx context.Context, userID, actorID uint) (bool, error) {
	if c == nil || c.authServiceURL == "" || c.authServiceToken == "" {
		return false, fmt.Errorf("auth directory client not configured (AUTH_SERVICE_URL / AUTH_SERVICE_TOKEN)")
	}
	endpoint := fmt.Sprintf("%s/api/auth/internal/users/%d/second-factor?actor_id=%d", c.authServiceURL, userID, actorID)
	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, endpoint, nil)
	if err != nil {
		return false, fmt.Errorf("build reset-second-factor request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+c.authServiceToken)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return false, fmt.Errorf("reset-second-factor request failed: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return false, fmt.Errorf("reset-second-factor returned %d: %s", resp.StatusCode, strings.TrimSpace(string(b)))
	}
	var body struct {
		Reset bool `json:"reset"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<16)).Decode(&body); err != nil {
		return false, fmt.Errorf("decode reset-second-factor response: %w", err)
	}
	return body.Reset, nil
}

func (c *RBACAdminClient) directoryGet(ctx context.Context, suffix string, into any) error {
	return c.directoryGetLimit(ctx, suffix, into, 4<<20)
}

func (c *RBACAdminClient) directoryGetLimit(ctx context.Context, suffix string, into any, limit int64) error {
	if c == nil || c.authServiceURL == "" || c.authServiceToken == "" {
		return fmt.Errorf("auth directory client not configured (AUTH_SERVICE_URL / AUTH_SERVICE_TOKEN)")
	}
	endpoint := c.authServiceURL + "/api/auth/internal/" + suffix
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return fmt.Errorf("build auth directory request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+c.authServiceToken)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("auth directory request failed: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("auth directory returned %d: %s", resp.StatusCode, strings.TrimSpace(string(b)))
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, limit)).Decode(into); err != nil {
		return fmt.Errorf("decode auth directory response: %w", err)
	}
	return nil
}

func (c *RBACAdminClient) AllDisabledUserIDs(ctx context.Context) (map[uint]bool, error) {
	out := make(map[uint]bool)
	var body struct {
		DisabledUserIDs []string `json:"disabled_user_ids"`
		Complete        bool     `json:"complete"`
	}
	if err := c.directoryGet(ctx, "users/disabled?all=1", &body); err != nil {
		return out, err
	}
	if !body.Complete {
		return out, fmt.Errorf("auth did not answer the complete disabled set")
	}
	for _, raw := range body.DisabledUserIDs {
		if id, perr := strconv.ParseUint(strings.TrimSpace(raw), 10, 64); perr == nil && id > 0 {
			out[uint(id)] = true
		}
	}
	return out, nil
}

func (c *RBACAdminClient) PlatformRoleHolders(ctx context.Context, roles []string) (map[uint][]string, error) {
	out := make(map[uint][]string)
	var body struct {
		Data []struct {
			UserID string   `json:"user_id"`
			Roles  []string `json:"roles"`
		} `json:"data"`
		Complete bool `json:"complete"`
	}
	suffix := "users/directory/platform-roles"
	if len(roles) > 0 {
		suffix += "?roles=" + url.QueryEscape(strings.Join(roles, ","))
	}
	if err := c.directoryGetLimit(ctx, suffix, &body, 64<<20); err != nil {
		return out, err
	}
	if !body.Complete {
		return out, fmt.Errorf("auth did not answer the complete platform-role holder set")
	}
	for _, h := range body.Data {
		if id, perr := strconv.ParseUint(strings.TrimSpace(h.UserID), 10, 64); perr == nil && id > 0 {
			out[uint(id)] = h.Roles
		}
	}
	return out, nil
}

func (c *RBACAdminClient) PlatformRoleNames(ctx context.Context) ([]string, error) {
	var body struct {
		Data []string `json:"data"`
	}
	if err := c.directoryGet(ctx, "users/directory/platform-role-names", &body); err != nil {
		return nil, err
	}
	return body.Data, nil
}
