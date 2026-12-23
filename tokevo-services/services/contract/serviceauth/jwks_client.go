// Package serviceauth provides reusable gateway-JWT inbound auth for
// downstream peer services. Core has its
// own copy under internal/handlers/platform/middleware because depguard blocks
// cross-service internal imports; this shared package serves the
// new peer services that have no such fence.
//
// Every peer service that accepts gateway-minted delegation
// JWTs MUST refresh its JWKS at least every 5 minutes, MUST consult a
// revocation checker (fail-closed if unavailable), and MUST verify the
// audience pinned at boot.
package serviceauth

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sync"
	"time"

	pkgdelegation "tokevo/contract/authz/delegation"
)

// JWKSClient resolves a JWS `kid` header to an Ed25519 public key by
// fetching /.well-known/tokevo-authz-jwks.json from the gateway and
// caching the result. Mirrors core's JWKSClient (services/core/internal/
// handlers/platform/auth/jwks_client.go) so the verify semantics stay identical
// across services.
type JWKSClient struct {
	url             string
	httpClient      *http.Client
	refreshInterval time.Duration

	mu          sync.RWMutex
	keys        map[string]ed25519.PublicKey
	lastSync    time.Time // last successful fetch
	lastAttempt time.Time // end of the last fetch, successful or not
	lastErr     error     // result of the last fetch, surfaced to PublicKey on miss

	// refreshMu admits one fetch at a time, so concurrent cache misses
	// share one HTTP request.
	refreshMu sync.Mutex
}

const (
	// failureBackoff is how long a stale key is served after a failed fetch
	// before another request tries again.
	failureBackoff = 30 * time.Second
	// unknownKeyInterval bounds how often unknown kids cause a fetch, so
	// tokens with made-up kids cannot flood the gateway.
	unknownKeyInterval = time.Second
)

// maxJWKSBodyBytes caps the size of a fetched JWKS document to defend
// against a misbehaving / hostile gateway returning a massive response.
// A real JWKS doc is well under 4 KB; 1 MiB is generous.
const maxJWKSBodyBytes = 1 << 20

type jwksDocument struct {
	Keys []jwksKey `json:"keys"`
}

type jwksKey struct {
	Kid string `json:"kid"`
	Kty string `json:"kty"`
	Crv string `json:"crv"`
	X   string `json:"x"`
	Use string `json:"use"`
	Alg string `json:"alg"`
}

// NewJWKSClient builds a fetcher against jwksURL. refreshInterval is
// how long a cached snapshot stays fresh before the next lookup
// triggers a refresh; pass 0 for the 5-minute default.
func NewJWKSClient(jwksURL string, refreshInterval time.Duration, httpClient *http.Client) (*JWKSClient, error) {
	if jwksURL == "" {
		return nil, errors.New("serviceauth.NewJWKSClient: jwksURL required")
	}
	if refreshInterval <= 0 {
		refreshInterval = 5 * time.Minute
	}
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 5 * time.Second}
	}
	return &JWKSClient{
		url:             jwksURL,
		httpClient:      httpClient,
		refreshInterval: refreshInterval,
		keys:            map[string]ed25519.PublicKey{},
	}, nil
}

// PublicKey resolves a kid. An unknown kid causes a fetch, at most once per
// unknownKeyInterval, so a key the gateway has just started signing with is
// accepted at once. A known key past the refresh interval also causes a fetch,
// and is served while the gateway cannot be reached.
//
// When the kid stays unknown and the last fetch failed, that error is wrapped
// beside ErrUnknownKey so a log line shows the cause.
func (c *JWKSClient) PublicKey(kid string) (ed25519.PublicKey, error) {
	key, known, sinceSync, sinceAttempt := c.lookup(kid)
	if known {
		if sinceSync < c.refreshInterval || sinceAttempt < min(failureBackoff, c.refreshInterval) {
			return key, nil
		}
		if !c.refreshMu.TryLock() {
			return key, nil // another request is fetching
		}
	} else {
		arrived := time.Now()
		c.refreshMu.Lock()
		// Another request may have fetched while this one waited.
		if key, known, _, _ = c.lookup(kid); known {
			c.refreshMu.Unlock()
			return key, nil
		}
		if c.tooSoon(arrived) {
			c.refreshMu.Unlock()
			return nil, c.unknownKey()
		}
	}
	_ = c.fetch(context.Background()) // recorded in lastErr
	c.refreshMu.Unlock()

	if key, known, _, _ = c.lookup(kid); known {
		return key, nil
	}
	return nil, c.unknownKey()
}

// tooSoon reports that a kid that is still unknown must not cause a fetch yet.
// Before the first successful fetch the interval does not apply: a service that
// starts ahead of the gateway would refuse the first requests for no reason.
// Requests that waited for a fetch then share its result.
func (c *JWKSClient) tooSoon(arrived time.Time) bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if c.lastSync.IsZero() {
		return c.lastAttempt.After(arrived)
	}
	return time.Since(c.lastAttempt) < unknownKeyInterval
}

func (c *JWKSClient) lookup(kid string) (key ed25519.PublicKey, known bool, sinceSync, sinceAttempt time.Duration) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	key, known = c.keys[kid]
	return key, known, time.Since(c.lastSync), time.Since(c.lastAttempt)
}

func (c *JWKSClient) unknownKey() error {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if c.lastErr != nil {
		return fmt.Errorf("%w: refresh failed: %w", pkgdelegation.ErrUnknownKey, c.lastErr)
	}
	return pkgdelegation.ErrUnknownKey
}

// Refresh fetches the JWKS unless the cached one is still fresh. Services call
// it at start so the first request does not wait for the fetch. Concurrent
// callers share one fetch.
func (c *JWKSClient) Refresh(ctx context.Context) error {
	c.refreshMu.Lock()
	defer c.refreshMu.Unlock()
	c.mu.RLock()
	fresh := len(c.keys) > 0 && time.Since(c.lastSync) < c.refreshInterval
	c.mu.RUnlock()
	if fresh {
		return nil
	}
	return c.fetch(ctx)
}

// fetch replaces the cached keys and records the outcome. The caller holds
// refreshMu. The body is capped at maxJWKSBodyBytes.
func (c *JWKSClient) fetch(ctx context.Context) error {
	next, err := c.download(ctx)
	c.mu.Lock()
	defer c.mu.Unlock()
	c.lastAttempt = time.Now()
	c.lastErr = err
	if err == nil {
		c.keys = next
		c.lastSync = c.lastAttempt
	}
	return err
}

func (c *JWKSClient) download(ctx context.Context) (map[string]ed25519.PublicKey, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("serviceauth.JWKSClient: fetch %s: status %d", c.url, resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxJWKSBodyBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(body)) > maxJWKSBodyBytes {
		return nil, fmt.Errorf("serviceauth.JWKSClient: response body exceeds %d bytes", maxJWKSBodyBytes)
	}
	var doc jwksDocument
	if err := json.Unmarshal(body, &doc); err != nil {
		return nil, fmt.Errorf("serviceauth.JWKSClient: parse: %w", err)
	}
	next := map[string]ed25519.PublicKey{}
	for _, k := range doc.Keys {
		if k.Kty != "OKP" || k.Crv != "Ed25519" || k.Alg != "EdDSA" {
			continue
		}
		raw, err := base64.RawURLEncoding.DecodeString(k.X)
		if err != nil || len(raw) != ed25519.PublicKeySize {
			continue
		}
		next[k.Kid] = ed25519.PublicKey(raw)
	}
	if len(next) == 0 {
		return nil, errors.New("serviceauth.JWKSClient: parsed JWKS contained no Ed25519 keys")
	}
	return next, nil
}

// Compile-time conformance.
var _ pkgdelegation.KeyResolver = (*JWKSClient)(nil)
