package auth

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"

	"tokevo/core/internal/config"
	"tokevo/core/internal/domain/people/authz"
)

var errAuthRejected = errors.New("auth service rejected the request")

func classifyAuthStatus(statusCode int, err error) error {
	if statusCode >= 400 && statusCode < 500 && statusCode != http.StatusTooManyRequests {
		return fmt.Errorf("%w: %w", errAuthRejected, err)
	}
	return err
}

type AccessClient struct {
	authServiceURL   string
	authServiceToken string
	httpClient       *http.Client
	ttl              time.Duration

	mu        sync.RWMutex
	cache     map[string]cachedAccess
	snapshots map[uint]cachedSnapshot
	group     singleflight.Group
}

type cachedAccess struct {
	access    authz.ScopeAccess
	fetchedAt time.Time
}

type cachedSnapshot struct {
	snapshot  authz.PermissionSnapshot
	fetchedAt time.Time
}

const (
	maxAccessEntries   = 8192
	maxSnapshotEntries = 4096
)

func (c *AccessClient) pruneAccessLocked(now time.Time) {
	if len(c.cache) <= maxAccessEntries {
		return
	}
	cutoff := now.Add(-4 * c.ttl)
	for k, e := range c.cache {
		if e.fetchedAt.Before(cutoff) {
			delete(c.cache, k)
		}
	}
	for len(c.cache) > maxAccessEntries {
		oldestKey := ""
		var oldest time.Time
		for k, e := range c.cache {
			if oldestKey == "" || e.fetchedAt.Before(oldest) {
				oldestKey, oldest = k, e.fetchedAt
			}
		}
		delete(c.cache, oldestKey)
	}
}

func (c *AccessClient) pruneSnapshotsLocked(now time.Time) {
	if len(c.snapshots) <= maxSnapshotEntries {
		return
	}
	cutoff := now.Add(-4 * c.ttl)
	for k, e := range c.snapshots {
		if e.fetchedAt.Before(cutoff) {
			delete(c.snapshots, k)
		}
	}
	for len(c.snapshots) > maxSnapshotEntries {
		oldestKey := uint(0)
		var oldest time.Time
		first := true
		for k, e := range c.snapshots {
			if first || e.fetchedAt.Before(oldest) {
				oldestKey, oldest, first = k, e.fetchedAt, false
			}
		}
		delete(c.snapshots, oldestKey)
	}
}

var _ authz.AccessReader = (*AccessClient)(nil)

func NewAccessClient(cfg *config.Config) *AccessClient {
	authURL, authToken := "", ""
	if cfg != nil {
		authURL = cfg.AuthServiceURL
		authToken = cfg.AuthServiceToken
	}
	return &AccessClient{
		authServiceURL:   strings.TrimRight(strings.TrimSpace(authURL), "/"),
		authServiceToken: strings.TrimSpace(authToken),
		httpClient:       &http.Client{Timeout: 10 * time.Second},
		ttl:              30 * time.Second,
		cache:            map[string]cachedAccess{},
		snapshots:        map[uint]cachedSnapshot{},
	}
}

func (c *AccessClient) ScopeAccess(ctx context.Context, userID uint, scopeKind, permission string, minVersion int64) (authz.ScopeAccess, error) {
	if c == nil || userID == 0 {
		return authz.ScopeAccess{}, fmt.Errorf("authz access client: invalid principal")
	}
	key := fmt.Sprintf("%d|%s|%s", userID, scopeKind, permission)

	if access, ok := c.cached(key, minVersion); ok {
		return access, nil
	}

	access, err := shared(ctx, &c.group, key, minVersion, scopeVersion, func(ctx context.Context) (authz.ScopeAccess, error) {
		if access, ok := c.cached(key, minVersion); ok {
			return access, nil
		}
		access, err := c.fetch(ctx, userID, scopeKind, permission)
		if err != nil {
			return authz.ScopeAccess{}, err
		}
		c.mu.Lock()
		now := time.Now()
		c.cache[key] = cachedAccess{access: access, fetchedAt: now}
		c.pruneAccessLocked(now)
		c.mu.Unlock()
		return access, nil
	})
	if err != nil {
		if !errors.Is(err, errAuthRejected) {
			if access, ok := c.cachedAnyVersion(key); ok {
				return access, nil
			}
		}
		return authz.ScopeAccess{}, err
	}
	return access, nil
}

func scopeVersion(a authz.ScopeAccess) int64           { return a.Version }
func snapshotVersion(s authz.PermissionSnapshot) int64 { return s.Version }

func shared[T any](ctx context.Context, group *singleflight.Group, key string, minVersion int64,
	version func(T) int64, fetch func(context.Context) (T, error)) (T, error) {
	var zero T
	for attempt := 0; ; attempt++ {
		started := false
		results := group.DoChan(key, func() (any, error) {
			started = true
			return fetch(context.WithoutCancel(ctx))
		})
		select {
		case <-ctx.Done():
			return zero, ctx.Err()
		case res := <-results:
			if res.Err != nil {
				return zero, res.Err
			}
			value := res.Val.(T)
			if version(value) >= minVersion || started || attempt > 0 {
				return value, nil
			}
		}
	}
}

func (c *AccessClient) cached(key string, minVersion int64) (authz.ScopeAccess, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	entry, ok := c.cache[key]
	if !ok {
		return authz.ScopeAccess{}, false
	}
	if minVersion > 0 {
		if entry.access.Version >= minVersion {
			return entry.access, true
		}
		return authz.ScopeAccess{}, false
	}
	if time.Since(entry.fetchedAt) <= c.ttl {
		return entry.access, true
	}
	return authz.ScopeAccess{}, false
}

func (c *AccessClient) cachedAnyVersion(key string) (authz.ScopeAccess, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	entry, ok := c.cache[key]
	return entry.access, ok
}

type principalScopesResponse struct {
	ScopeIDs      []uint `json:"scope_ids"`
	AdminOrgIDs   []uint `json:"admin_org_ids"`
	PlatformAdmin bool   `json:"platform_admin"`
	RBACVersion   int64  `json:"rbac_version"`
}

func (c *AccessClient) fetch(ctx context.Context, userID uint, scopeKind, permission string) (authz.ScopeAccess, error) {
	if c.authServiceURL == "" || c.authServiceToken == "" {
		return authz.ScopeAccess{}, fmt.Errorf("authz access client not configured (AUTH_SERVICE_URL / AUTH_SERVICE_TOKEN)")
	}
	endpoint := fmt.Sprintf("%s/api/auth/internal/principals/%d/scopes?kind=%s&permission=%s",
		c.authServiceURL, userID, url.QueryEscape(scopeKind), url.QueryEscape(permission))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return authz.ScopeAccess{}, fmt.Errorf("build principal scopes request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+c.authServiceToken)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return authz.ScopeAccess{}, fmt.Errorf("principal scopes request failed: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return authz.ScopeAccess{}, classifyAuthStatus(resp.StatusCode,
			fmt.Errorf("principal scopes returned %d: %s", resp.StatusCode, strings.TrimSpace(string(b))))
	}
	var payload principalScopesResponse
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return authz.ScopeAccess{}, fmt.Errorf("decode principal scopes: %w", err)
	}

	access := authz.ScopeAccess{
		ScopeIDs:      make(map[uint]bool, len(payload.ScopeIDs)),
		AdminOrgIDs:   make(map[uint]bool, len(payload.AdminOrgIDs)),
		PlatformAdmin: payload.PlatformAdmin,
		Version:       payload.RBACVersion,
	}
	for _, id := range payload.ScopeIDs {
		access.ScopeIDs[id] = true
	}
	for _, id := range payload.AdminOrgIDs {
		access.AdminOrgIDs[id] = true
	}
	return access, nil
}

func (c *AccessClient) PermissionSnapshot(ctx context.Context, userID uint, minVersion int64) (authz.PermissionSnapshot, error) {
	if c == nil || userID == 0 {
		return authz.PermissionSnapshot{}, fmt.Errorf("authz access client: invalid principal")
	}

	if snap, ok := c.cachedSnapshot(userID, minVersion); ok {
		return snap, nil
	}

	key := fmt.Sprintf("snapshot|%d", userID)
	snap, err := shared(ctx, &c.group, key, minVersion, snapshotVersion, func(ctx context.Context) (authz.PermissionSnapshot, error) {
		if snap, ok := c.cachedSnapshot(userID, minVersion); ok {
			return snap, nil
		}
		snap, err := c.fetchSnapshot(ctx, userID)
		if err != nil {
			return authz.PermissionSnapshot{}, err
		}
		c.mu.Lock()
		now := time.Now()
		c.snapshots[userID] = cachedSnapshot{snapshot: snap, fetchedAt: now}
		c.pruneSnapshotsLocked(now)
		c.mu.Unlock()
		return snap, nil
	})
	if err != nil {
		if !errors.Is(err, errAuthRejected) {
			if snap, ok := c.cachedSnapshotAnyVersion(userID); ok {
				return snap, nil
			}
		}
		return authz.PermissionSnapshot{}, err
	}
	return snap, nil
}

func (c *AccessClient) cachedSnapshot(userID uint, minVersion int64) (authz.PermissionSnapshot, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	entry, ok := c.snapshots[userID]
	if !ok {
		return authz.PermissionSnapshot{}, false
	}
	if minVersion > 0 {
		if entry.snapshot.Version >= minVersion {
			return entry.snapshot, true
		}
		return authz.PermissionSnapshot{}, false
	}
	if time.Since(entry.fetchedAt) <= c.ttl {
		return entry.snapshot, true
	}
	return authz.PermissionSnapshot{}, false
}

func (c *AccessClient) cachedSnapshotAnyVersion(userID uint) (authz.PermissionSnapshot, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	entry, ok := c.snapshots[userID]
	return entry.snapshot, ok
}

type permissionSnapshotResponse struct {
	UserID      uint                       `json:"user_id"`
	Permissions map[string]map[string]bool `json:"permissions"`
	Version     int64                      `json:"version"`
}

func (c *AccessClient) fetchSnapshot(ctx context.Context, userID uint) (authz.PermissionSnapshot, error) {
	if c.authServiceURL == "" || c.authServiceToken == "" {
		return authz.PermissionSnapshot{}, fmt.Errorf("authz access client not configured (AUTH_SERVICE_URL / AUTH_SERVICE_TOKEN)")
	}
	endpoint := fmt.Sprintf("%s/api/auth/internal/principals/%d/permission-snapshot", c.authServiceURL, userID)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return authz.PermissionSnapshot{}, fmt.Errorf("build permission snapshot request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+c.authServiceToken)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return authz.PermissionSnapshot{}, fmt.Errorf("permission snapshot request failed: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return authz.PermissionSnapshot{}, classifyAuthStatus(resp.StatusCode,
			fmt.Errorf("permission snapshot returned %d: %s", resp.StatusCode, strings.TrimSpace(string(b))))
	}
	var payload permissionSnapshotResponse
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return authz.PermissionSnapshot{}, fmt.Errorf("decode permission snapshot: %w", err)
	}

	permissions := payload.Permissions
	if permissions == nil {
		permissions = map[string]map[string]bool{}
	}
	return authz.PermissionSnapshot{
		UserID:      userID,
		Permissions: permissions,
		Version:     payload.Version,
	}, nil
}
