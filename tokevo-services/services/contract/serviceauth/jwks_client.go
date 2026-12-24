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

type JWKSClient struct {
	url             string
	httpClient      *http.Client
	refreshInterval time.Duration

	mu          sync.RWMutex
	keys        map[string]ed25519.PublicKey
	lastSync    time.Time
	lastAttempt time.Time
	lastErr     error

	refreshMu sync.Mutex
}

const (
	failureBackoff     = 30 * time.Second
	unknownKeyInterval = time.Second
)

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
		if key, known, _, _ = c.lookup(kid); known {
			c.refreshMu.Unlock()
			return key, nil
		}
		if c.tooSoon(arrived) {
			c.refreshMu.Unlock()
			return nil, c.unknownKey()
		}
	}
	_ = c.fetch(context.Background())
	c.refreshMu.Unlock()

	if key, known, _, _ = c.lookup(kid); known {
		return key, nil
	}
	return nil, c.unknownKey()
}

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

var _ pkgdelegation.KeyResolver = (*JWKSClient)(nil)
