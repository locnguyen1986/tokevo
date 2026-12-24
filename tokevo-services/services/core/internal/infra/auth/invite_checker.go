package auth

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/rs/zerolog/log"
)

const inviteCheckerBodyLimit = 1024

type InviteChecker struct {
	authBaseURL  string
	serviceToken string
	httpClient   *http.Client
	ttl          time.Duration

	mu    sync.Mutex
	cache map[string]inviteCacheEntry
}

type inviteCacheEntry struct {
	approved  bool
	expiresAt time.Time
}

type inviteApprovedResponse struct {
	Approved bool `json:"approved"`
}

func NewInviteChecker(authBaseURL, serviceToken string) *InviteChecker {
	return &InviteChecker{
		authBaseURL:  strings.TrimRight(strings.TrimSpace(authBaseURL), "/"),
		serviceToken: strings.TrimSpace(serviceToken),
		httpClient:   &http.Client{Timeout: 5 * time.Second},
		ttl:          60 * time.Second,
		cache:        make(map[string]inviteCacheEntry),
	}
}

func (ic *InviteChecker) HasApprovedInvite(ctx context.Context, email string) bool {
	if ic == nil {
		return false
	}
	key := strings.ToLower(strings.TrimSpace(email))
	if key == "" {
		return false
	}
	if v, ok := ic.cachedResult(key); ok {
		return v
	}
	approved, err := ic.fetch(ctx, key)
	if err != nil {
		log.Warn().Err(err).Msg("invite checker: auth lookup failed; denying access (fail-closed)")
		return false
	}
	if approved {
		ic.store(key, approved)
	}
	return approved
}

func (ic *InviteChecker) EnsureApprovedInvite(ctx context.Context, email string) error {
	if ic == nil {
		return fmt.Errorf("invite checker: not configured")
	}
	key := strings.ToLower(strings.TrimSpace(email))
	if key == "" {
		return fmt.Errorf("invite checker: email is required")
	}
	if ic.authBaseURL == "" || ic.serviceToken == "" {
		return fmt.Errorf("invite checker: auth service URL and token are required")
	}
	endpoint := ic.authBaseURL + "/api/auth/internal/invites/ensure-approved"
	payload, err := json.Marshal(map[string]string{"email": key})
	if err != nil {
		return fmt.Errorf("invite checker: encode ensure-approved request: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(string(payload)))
	if err != nil {
		return fmt.Errorf("invite checker: build ensure-approved request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+ic.serviceToken)
	req.Header.Set("Content-Type", "application/json")

	resp, err := ic.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("invite checker: call auth service: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, inviteCheckerBodyLimit))
	if err != nil {
		return fmt.Errorf("invite checker: read auth response: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("invite checker: auth returned %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	ic.store(key, true)
	return nil
}

func (ic *InviteChecker) fetch(ctx context.Context, email string) (bool, error) {
	if ic.authBaseURL == "" || ic.serviceToken == "" {
		return false, fmt.Errorf("invite checker: auth service URL and token are required")
	}
	endpoint := fmt.Sprintf("%s/api/auth/internal/invites/approved?email=%s", ic.authBaseURL, url.QueryEscape(email))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return false, fmt.Errorf("invite checker: build request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+ic.serviceToken)

	resp, err := ic.httpClient.Do(req)
	if err != nil {
		return false, fmt.Errorf("invite checker: call auth service: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, inviteCheckerBodyLimit))
	if err != nil {
		return false, fmt.Errorf("invite checker: read auth response: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return false, fmt.Errorf("invite checker: auth returned %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	var out inviteApprovedResponse
	if err := json.Unmarshal(body, &out); err != nil {
		return false, fmt.Errorf("invite checker: decode auth response: %w", err)
	}
	return out.Approved, nil
}

func (ic *InviteChecker) cachedResult(key string) (bool, bool) {
	ic.mu.Lock()
	defer ic.mu.Unlock()
	e, ok := ic.cache[key]
	if !ok {
		return false, false
	}
	if time.Now().After(e.expiresAt) {
		delete(ic.cache, key)
		return false, false
	}
	return e.approved, true
}

func (ic *InviteChecker) store(key string, approved bool) {
	ic.mu.Lock()
	defer ic.mu.Unlock()
	ic.cache[key] = inviteCacheEntry{approved: approved, expiresAt: time.Now().Add(ic.ttl)}
}
