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

type JWKSClient struct {
	url             string
	httpClient      *http.Client
	refreshInterval time.Duration

	refreshMu sync.Mutex

	mu          sync.RWMutex
	keys        map[string]ed25519.PublicKey
	lastSync    time.Time
	lastAttempt time.Time
}

const (
	failureBackoff     = 30 * time.Second
	unknownKeyInterval = time.Second
)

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

func (c *JWKSClient) LastRefreshAge() time.Duration {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if c.lastSync.IsZero() {
		return -1
	}
	return time.Since(c.lastSync)
}

type staticResolver struct {
	keys map[string]ed25519.PublicKey
}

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

var _ pkgdelegation.KeyResolver = (*JWKSClient)(nil)
