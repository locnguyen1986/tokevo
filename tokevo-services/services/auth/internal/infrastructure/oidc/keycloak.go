package oidc

import (
	"context"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

type Claims struct {
	Subject           string
	Issuer            string
	PreferredUsername string
	Email             string
	EmailVerified     bool
	HostedDomain      string
	Nonce             string
	Name              string
	Picture           string
	Roles             []string
	Scopes            []string
	ExpiresAt         time.Time
	IssuedAt          time.Time
	NotBefore         time.Time
	TokenID           string
	AuthorizedParty   string
	Audience          []string
	IdentityProvider  string
}

var ErrNotConfigured = errors.New("oidc validator: not configured")

var ErrKeysUnavailable = errors.New("oidc validator: signing keys unavailable")

type Config struct {
	JWKSURL   string
	Issuer    string
	ClientID  string
	ClockSkew time.Duration
}

type Validator struct {
	cfg             Config
	alternateIssuer string
	mu              sync.RWMutex
	keys            map[string]*rsa.PublicKey
	fetched         time.Time

	httpClient *http.Client
}

func NewValidator(cfg Config) (*Validator, error) {
	if strings.TrimSpace(cfg.JWKSURL) == "" && strings.TrimSpace(cfg.Issuer) == "" {
		return nil, nil
	}
	if strings.TrimSpace(cfg.JWKSURL) == "" {
		return nil, errors.New("oidc validator: JWKS URL is required")
	}
	if strings.TrimSpace(cfg.Issuer) == "" {
		return nil, errors.New("oidc validator: issuer is required")
	}
	if cfg.ClockSkew <= 0 {
		cfg.ClockSkew = 60 * time.Second
	}
	v := &Validator{
		cfg:        cfg,
		keys:       map[string]*rsa.PublicKey{},
		httpClient: &http.Client{Timeout: 10 * time.Second},
	}
	_ = v.refreshKeys(context.Background())
	return v, nil
}

func (v *Validator) Ready() bool {
	if v == nil {
		return false
	}
	v.mu.RLock()
	defer v.mu.RUnlock()
	return len(v.keys) > 0
}

func (v *Validator) Validate(ctx context.Context, rawToken string) (Claims, error) {
	if v == nil {
		return Claims{}, ErrNotConfigured
	}
	parser := jwt.NewParser(jwt.WithValidMethods([]string{"RS256"}), jwt.WithLeeway(v.cfg.ClockSkew))
	token, err := parser.Parse(rawToken, func(t *jwt.Token) (any, error) {
		kid, ok := t.Header["kid"].(string)
		if !ok || kid == "" {
			return nil, errors.New("token missing kid header")
		}
		key := v.getKey(kid)
		if key == nil {
			if err := v.refreshKeys(ctx); err != nil {
				return nil, fmt.Errorf("%w: %w", ErrKeysUnavailable, err)
			}
			key = v.getKey(kid)
			if key == nil {
				return nil, fmt.Errorf("unknown signing key: %s", kid)
			}
		}
		return key, nil
	})
	if err != nil {
		return Claims{}, fmt.Errorf("parse oidc token: %w", err)
	}
	if !token.Valid {
		return Claims{}, errors.New("invalid oidc token")
	}
	mapClaims, ok := token.Claims.(jwt.MapClaims)
	if !ok {
		return Claims{}, errors.New("invalid oidc claims format")
	}
	iss := claimString(mapClaims["iss"])
	if iss != v.cfg.Issuer && (iss == "" || iss != v.alternateIssuer) {
		return Claims{}, fmt.Errorf("issuer mismatch: got %q, want %q", iss, v.cfg.Issuer)
	}
	sub := claimString(mapClaims["sub"])
	if sub == "" {
		return Claims{}, errors.New("sub claim missing")
	}
	expires := numericTime(mapClaims["exp"])
	issued := numericTime(mapClaims["iat"])
	notBefore := numericTime(mapClaims["nbf"])
	if v.cfg.ClientID != "" {
		azp := claimString(mapClaims["azp"])
		if !audienceContains(mapClaims["aud"], v.cfg.ClientID) && azp != v.cfg.ClientID {
			return Claims{}, fmt.Errorf("audience/azp mismatch: expected %q", v.cfg.ClientID)
		}
	}
	var roles []string
	if realmAccess, ok := mapClaims["realm_access"].(map[string]any); ok {
		roles = stringSlice(realmAccess["roles"])
	}
	var scopes []string
	if scopeStr, ok := mapClaims["scope"].(string); ok && scopeStr != "" {
		scopes = strings.Fields(scopeStr)
	}
	return Claims{
		Subject:           sub,
		Issuer:            iss,
		PreferredUsername: claimString(mapClaims["preferred_username"]),
		Email:             claimString(mapClaims["email"]),
		EmailVerified:     claimBool(mapClaims["email_verified"]),
		HostedDomain:      claimString(mapClaims["hd"]),
		Nonce:             claimString(mapClaims["nonce"]),
		Name:              claimString(mapClaims["name"]),
		Picture:           claimString(mapClaims["picture"]),
		Roles:             roles,
		Scopes:            scopes,
		ExpiresAt:         expires,
		IssuedAt:          issued,
		NotBefore:         notBefore,
		TokenID:           claimString(mapClaims["jti"]),
		AuthorizedParty:   claimString(mapClaims["azp"]),
		Audience:          audienceList(mapClaims["aud"]),
		IdentityProvider:  claimString(mapClaims["identity_provider"]),
	}, nil
}

func (v *Validator) getKey(kid string) *rsa.PublicKey {
	v.mu.RLock()
	defer v.mu.RUnlock()
	return v.keys[kid]
}

func (v *Validator) refreshKeys(ctx context.Context) error {
	v.mu.RLock()
	if time.Since(v.fetched) < time.Minute {
		v.mu.RUnlock()
		return nil
	}
	v.mu.RUnlock()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, v.cfg.JWKSURL, nil)
	if err != nil {
		return fmt.Errorf("build JWKS request: %w", err)
	}
	resp, err := v.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("fetch JWKS: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("JWKS endpoint returned status %d", resp.StatusCode)
	}
	var doc struct {
		Keys []struct {
			Kid string `json:"kid"`
			Kty string `json:"kty"`
			Use string `json:"use"`
			N   string `json:"n"`
			E   string `json:"e"`
		} `json:"keys"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&doc); err != nil {
		return fmt.Errorf("decode JWKS: %w", err)
	}
	keys := make(map[string]*rsa.PublicKey, len(doc.Keys))
	for _, k := range doc.Keys {
		if k.Kty != "RSA" || (k.Use != "" && k.Use != "sig") {
			continue
		}
		pub, err := decodeRSAPublicKey(k.N, k.E)
		if err != nil {
			continue
		}
		keys[k.Kid] = pub
	}
	if len(keys) == 0 {
		return errors.New("no usable RSA signing keys in JWKS response")
	}
	v.mu.Lock()
	v.keys = keys
	v.fetched = time.Now()
	v.mu.Unlock()
	return nil
}

func PeekAlgorithm(rawToken string) (string, error) {
	parts := strings.SplitN(rawToken, ".", 3)
	if len(parts) < 2 {
		return "", errors.New("invalid JWT format")
	}
	headerJSON, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return "", fmt.Errorf("decode header: %w", err)
	}
	var hdr struct {
		Alg string `json:"alg"`
	}
	if err := json.Unmarshal(headerJSON, &hdr); err != nil {
		return "", fmt.Errorf("parse header: %w", err)
	}
	if strings.TrimSpace(hdr.Alg) == "" {
		return "", errors.New("JWT header missing alg")
	}
	return hdr.Alg, nil
}

func decodeRSAPublicKey(n, e string) (*rsa.PublicKey, error) {
	nBytes, err := base64.RawURLEncoding.DecodeString(n)
	if err != nil {
		return nil, fmt.Errorf("decode modulus: %w", err)
	}
	eBytes, err := base64.RawURLEncoding.DecodeString(e)
	if err != nil {
		return nil, fmt.Errorf("decode exponent: %w", err)
	}
	return &rsa.PublicKey{
		N: new(big.Int).SetBytes(nBytes),
		E: int(new(big.Int).SetBytes(eBytes).Int64()),
	}, nil
}

func claimString(value any) string {
	if s, ok := value.(string); ok {
		return s
	}
	return ""
}

func claimBool(value any) bool {
	b, ok := value.(bool)
	return ok && b
}

func numericTime(value any) time.Time {
	switch v := value.(type) {
	case float64:
		return time.Unix(int64(v), 0).UTC()
	case int64:
		return time.Unix(v, 0).UTC()
	case json.Number:
		if unixTime, err := v.Int64(); err == nil {
			return time.Unix(unixTime, 0).UTC()
		}
	}
	return time.Time{}
}

func stringSlice(value any) []string {
	switch raw := value.(type) {
	case []any:
		out := make([]string, 0, len(raw))
		for _, item := range raw {
			if s, ok := item.(string); ok {
				out = append(out, s)
			}
		}
		return out
	case []string:
		return raw
	}
	return nil
}

func audienceContains(value any, expected string) bool {
	switch aud := value.(type) {
	case string:
		return aud == expected
	case []any:
		for _, item := range aud {
			if s, ok := item.(string); ok && s == expected {
				return true
			}
		}
	case []string:
		for _, s := range aud {
			if s == expected {
				return true
			}
		}
	}
	return false
}

func audienceList(value any) []string {
	switch aud := value.(type) {
	case string:
		if aud != "" {
			return []string{aud}
		}
	case []any:
		out := make([]string, 0, len(aud))
		for _, item := range aud {
			if s, ok := item.(string); ok && s != "" {
				out = append(out, s)
			}
		}
		return out
	case []string:
		return aud
	}
	return nil
}
