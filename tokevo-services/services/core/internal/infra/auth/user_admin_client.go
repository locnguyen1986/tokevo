package auth

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
)

func (c *RBACAdminClient) SetUserDisabled(ctx context.Context, userID uint, disabled bool) error {
	action := "activate"
	if disabled {
		action = "deactivate"
	}
	return c.do(ctx, http.MethodPost,
		"/api/auth/internal/users/"+strconv.FormatUint(uint64(userID), 10)+"/"+action, nil, nil, nil)
}

func (c *RBACAdminClient) DisabledUserIDs(ctx context.Context, userIDs []uint) (map[uint]bool, error) {
	out := make(map[uint]bool)
	if c == nil || c.authServiceURL == "" || c.authServiceToken == "" || len(userIDs) == 0 {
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
	endpoint := fmt.Sprintf("%s/api/auth/internal/users/disabled?ids=%s",
		c.authServiceURL, strings.Join(parts, ","))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return out, fmt.Errorf("build disabled-users request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+c.authServiceToken)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return out, fmt.Errorf("disabled-users request failed: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return out, fmt.Errorf("disabled-users returned %d: %s", resp.StatusCode, strings.TrimSpace(string(b)))
	}
	var body struct {
		DisabledUserIDs []string `json:"disabled_user_ids"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&body); err != nil {
		return out, fmt.Errorf("decode disabled-users response: %w", err)
	}
	for _, raw := range body.DisabledUserIDs {
		if id, perr := strconv.ParseUint(strings.TrimSpace(raw), 10, 64); perr == nil && id > 0 {
			out[uint(id)] = true
		}
	}
	return out, nil
}
