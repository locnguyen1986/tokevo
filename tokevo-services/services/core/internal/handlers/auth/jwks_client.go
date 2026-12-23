// Package auth resolves the gateway's signing keys for the middleware that
// accepts gateway-minted tokens (handlers/middleware).
package auth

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

	"github.com/rs/zerolog/log"

	pkgdelegation "tokevo/contract/authz/delegation"
)

// JWKSClient resolves a JWS kid to an Ed25519 public key by fetching
// /.well-known/tokevo-authz-jwks.json from a remote gateway and
// caching the result for refreshInterval. Implements
// pkgdelegation.KeyResolver.
//
// The client is fail-closed: with no cached key for a kid it returns
// ErrUnknownKey and the verifier answers 401. A cached key is served past the
// refresh interval while the gateway cannot be reached, because briefly
// accepting a retired key is better than refusing every request during a
// JWKS outage.
//
// Only one fetch runs at a time. While it runs, and for failureBackoff after
// it fails, requests with a cached key use that key without waiting.
type JWKSClient struct {
	url             string
	httpClient      *http.Client
	refreshInterval time.Duration

	// refreshMu admits one fetch at a time. It is never held together with mu
	// across a network call.
	refreshMu sync.Mutex

	mu          sync.RWMutex
	keys        map[string]ed25519.PublicKey
	lastSync    time.Time // last successful fetch
	lastAttempt time.Time // end of the last fetch, successful or not
}

const (
	// failureBackoff is how long a stale key is served after a failed fetch
	// before another request tries again.
	failureBackoff = 30 * time.Second
	// unknownKeyInterval bounds how often unknown kids cause a fetch.
	unknownKeyInterval = time.Second
)

// jwksDocument matches the RFC 7517 JWKS shape served by
// internal/gateway/delegation/jwks.go.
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

// NewJWKSClient builds a fetcher against jwksURL. refreshInterval is how long
// a cached snapshot stays fresh; the first lookup after that fetches again.
// 0 means 5 minutes. A nil httpClient uses one with a 5 second timeout.
func NewJWKSClient(jwksURL string, refreshInterval time.Duration, httpClient *http.Client) (*JWKSClient, error) {
	if jwksURL == "" {
		return nil, errors.New("auth.NewJWKSClient: jwksURL required")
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

// PublicKey resolves a kid, or returns ErrUnknownKey.
func (c *JWKSClient) PublicKey(kid string) (ed25519.PublicKey, error) {
	key, known, sinceSync, sinceAttempt := c.lookup(kid)
	if known {
		if sinceSync < c.refreshInterval || sinceAttempt < min(failureBackoff, c.refreshInterval) {
			return key, nil
		}
		if !c.refreshMu.TryLock() {
			return key, nil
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
			return nil, pkgdelegation.ErrUnknownKey
		}
	}
	err := c.Refresh(context.Background())
	c.refreshMu.Unlock()
	if err != nil {
		log.Warn().Err(err).Msg("could not refresh the gateway's signing keys")
	}

	if key, known, _, _ = c.lookup(kid); known {
		return key, nil
	}
	return nil, pkgdelegation.ErrUnknownKey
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

// Refresh fetches and parses the JWKS, replacing the in-memory cache
// on success. Exported so cmd/core's startup can do an eager fetch
// before serving requests (so the very first inbound is not penalised
// by the network round-trip).
func (c *JWKSClient) Refresh(ctx context.Context) error {
	defer func() {
		c.mu.Lock()
		c.lastAttempt = time.Now()
		c.mu.Unlock()
	}()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.url, nil)
	if err != nil {
		return err
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("auth.JWKSClient: fetch %s: status %d", c.url, resp.StatusCode)
	}
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}
	var doc jwksDocument
	if err := json.Unmarshal(body, &doc); err != nil {
		return fmt.Errorf("auth.JWKSClient: parse: %w", err)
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
		return errors.New("auth.JWKSClient: parsed JWKS contained no Ed25519 keys")
	}
	c.mu.Lock()
	c.keys = next
	c.lastSync = time.Now()
	c.mu.Unlock()
	return nil
}

// LastRefreshAge returns the wall-clock age of the most recent
// successful JWKS fetch. Used by the metrics exporter to surface
// tokevo_gateway_jwks_last_refresh_seconds_ago.
// Returns -1 if no refresh has happened yet.
func (c *JWKSClient) LastRefreshAge() time.Duration {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if c.lastSync.IsZero() {
		return -1
	}
	return time.Since(c.lastSync)
}

// staticResolver is used by tests to inject a fixed key set without
// running an HTTP server.
type staticResolver struct {
	keys map[string]ed25519.PublicKey
}

// NewStaticKeyResolver returns a KeyResolver backed by an in-memory
// map. Useful for unit tests; production wires JWKSClient.
func NewStaticKeyResolver(keys map[string]ed25519.PublicKey) pkgdelegation.KeyResolver {
	cp := map[string]ed25519.PublicKey{}
	for k, v := range keys {
		cp[k] = v
	}
	return &staticResolver{keys: cp}
}

func (s *staticResolver) PublicKey(kid string) (ed25519.PublicKey, error) {
	if k, ok := s.keys[kid]; ok {
		return k, nil
	}
	return nil, pkgdelegation.ErrUnknownKey
}

// Compile-time conformance check.
var _ pkgdelegation.KeyResolver = (*JWKSClient)(nil)
