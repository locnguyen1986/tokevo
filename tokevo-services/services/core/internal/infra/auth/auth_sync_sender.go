package auth

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"tokevo/core/internal/config"
	"tokevo/core/internal/domain/people/authsync"
)

type SyncSender struct {
	authServiceURL   string
	authServiceToken string
	httpClient       *http.Client
}

var _ authsync.Sender = (*SyncSender)(nil)

func NewSyncSender(cfg *config.Config) *SyncSender {
	authURL, authToken := "", ""
	if cfg != nil {
		authURL = cfg.AuthServiceURL
		authToken = cfg.AuthServiceToken
	}
	return &SyncSender{
		authServiceURL:   strings.TrimRight(strings.TrimSpace(authURL), "/"),
		authServiceToken: strings.TrimSpace(authToken),
		httpClient:       &http.Client{Timeout: 15 * time.Second},
	}
}

func (s *SyncSender) configured() bool {
	return s.authServiceURL != "" && s.authServiceToken != ""
}

func (s *SyncSender) Send(ctx context.Context, event authsync.Event) error {
	if !s.configured() {
		return fmt.Errorf("authsync sender not configured (AUTH_SERVICE_URL / AUTH_SERVICE_TOKEN)")
	}
	method, path, err := s.route(event)
	if err != nil {
		return fmt.Errorf("%w: %w", authsync.ErrPermanent, err)
	}
	body, err := authsync.StampSubjectVersion(event)
	if err != nil {
		return fmt.Errorf("%w: %w", authsync.ErrPermanent, err)
	}
	return s.do(ctx, method, s.authServiceURL+path, body)
}

const OrgLifecyclePath = "/api/auth/internal/organizations/lifecycle/"

func (s *SyncSender) route(event authsync.Event) (method, path string, err error) {
	switch event.Kind {
	case authsync.KindOrgUpsert:
		return http.MethodPost, "/api/auth/internal/organizations", nil
	case authsync.KindOrgMemberUpsert:
		var p authsync.OrgMemberUpsertPayload
		if err := authsync.DecodePayload(event, &p); err != nil {
			return "", "", err
		}
		return http.MethodPost, fmt.Sprintf("/api/auth/internal/organizations/%d/members", p.OrgID), nil
	case authsync.KindOrgMemberRemove:
		var p authsync.OrgMemberRemovePayload
		if err := authsync.DecodePayload(event, &p); err != nil {
			return "", "", err
		}
		return http.MethodDelete, fmt.Sprintf("/api/auth/internal/organizations/%d/members/%d", p.OrgID, p.UserID), nil
	case authsync.KindTeamOwnerUpsert:
		var p authsync.TeamOwnerUpsertPayload
		if err := authsync.DecodePayload(event, &p); err != nil {
			return "", "", err
		}
		return http.MethodPost, fmt.Sprintf("/api/auth/internal/teams/%d/owner", p.TeamID), nil
	case authsync.KindTeamMemberUpsert:
		var p authsync.TeamMemberUpsertPayload
		if err := authsync.DecodePayload(event, &p); err != nil {
			return "", "", err
		}
		return http.MethodPost, fmt.Sprintf("/api/auth/internal/teams/%d/members", p.TeamID), nil
	case authsync.KindTeamMemberRemove:
		var p authsync.TeamMemberRemovePayload
		if err := authsync.DecodePayload(event, &p); err != nil {
			return "", "", err
		}
		return http.MethodDelete, fmt.Sprintf("/api/auth/internal/teams/%d/members/%d", p.TeamID, p.UserID), nil
	case authsync.KindScopePurge:
		return http.MethodPost, "/api/auth/internal/scopes/purge", nil
	case authsync.KindOrgArchived, authsync.KindOrgUnarchived,
		authsync.KindOrgDeleted, authsync.KindOrgMerged:
		return http.MethodPost, OrgLifecyclePath + string(event.Kind), nil
	default:
		return "", "", fmt.Errorf("unknown auth sync event kind %q", event.Kind)
	}
}

func (s *SyncSender) do(ctx context.Context, method, endpoint string, body []byte) error {
	var reader io.Reader
	if method != http.MethodDelete {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, reader)
	if err != nil {
		return fmt.Errorf("%w: build request: %w", authsync.ErrPermanent, err)
	}
	if reader != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Authorization", "Bearer "+s.authServiceToken)

	resp, err := s.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("auth sync request failed: %w", err)
	}
	defer resp.Body.Close()

	switch {
	case resp.StatusCode < 300:
		return nil
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		return fmt.Errorf("auth sync unauthorized (%d): check AUTH_SERVICE_TOKEN", resp.StatusCode)
	case resp.StatusCode >= 400 && resp.StatusCode < 500:
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		return fmt.Errorf("%w: auth returned %d: %s", authsync.ErrPermanent, resp.StatusCode, strings.TrimSpace(string(b)))
	default:
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		return fmt.Errorf("auth sync returned %d: %s", resp.StatusCode, strings.TrimSpace(string(b)))
	}
}
