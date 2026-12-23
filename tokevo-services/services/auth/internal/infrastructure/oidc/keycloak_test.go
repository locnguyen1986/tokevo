package oidc

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"errors"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

func TestPeekAlgorithm(t *testing.T) {
	for _, tc := range []struct {
		raw  string
		want string
		err  bool
	}{
		{base64Header(`{"alg":"RS256","typ":"JWT"}`) + ".body.sig", "RS256", false},
		{base64Header(`{"alg":"HS256"}`) + ".body.sig", "HS256", false},
		{"not-a-jwt", "", true},
		{base64Header(`{"typ":"JWT"}`) + ".body.sig", "", true},
	} {
		got, err := PeekAlgorithm(tc.raw)
		if tc.err {
			if err == nil {
				t.Fatalf("PeekAlgorithm(%q): expected error", tc.raw)
			}
			continue
		}
		if err != nil {
			t.Fatalf("PeekAlgorithm(%q): unexpected error: %v", tc.raw, err)
		}
		if got != tc.want {
			t.Fatalf("PeekAlgorithm(%q) = %q, want %q", tc.raw, got, tc.want)
		}
	}
}

func TestNewValidatorReturnsNilWhenDisabled(t *testing.T) {
	v, err := NewValidator(Config{})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if v != nil {
		t.Fatalf("validator must be nil when JWKS URL + issuer both empty")
	}
}

func TestNewValidatorRejectsMissingFields(t *testing.T) {
	if _, err := NewValidator(Config{JWKSURL: "https://example.com/jwks"}); err == nil {
		t.Fatal("expected issuer-required error")
	}
	if _, err := NewValidator(Config{Issuer: "https://example.com"}); err == nil {
		t.Fatal("expected jwks-url-required error")
	}
}

func TestValidateRoundTrip(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("gen key: %v", err)
	}
	jwks := jwksResponse(&key.PublicKey, "test-kid")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(jwks)
	}))
	t.Cleanup(server.Close)

	v, err := NewValidator(Config{
		JWKSURL:   server.URL,
		Issuer:    "https://test/realms/tokevo",
		ClientID:  "tokevo-web",
		ClockSkew: 5 * time.Second,
	})
	if err != nil {
		t.Fatalf("new validator: %v", err)
	}
	if !v.Ready() {
		t.Fatal("validator must be ready after fetching JWKS")
	}

	now := time.Now()
	token := signToken(t, key, "test-kid", jwt.MapClaims{
		"iss":                "https://test/realms/tokevo",
		"sub":                "user-1",
		"azp":                "tokevo-web",
		"email":              "alice@corp.test",
		"preferred_username": "alice",
		"name":               "Alice",
		"iat":                now.Add(-time.Minute).Unix(),
		"exp":                now.Add(time.Hour).Unix(),
		"realm_access":       map[string]any{"roles": []any{"admin", "user"}},
		"scope":              "openid email profile",
	})

	claims, err := v.Validate(context.Background(), token)
	if err != nil {
		t.Fatalf("validate: %v", err)
	}
	if claims.Subject != "user-1" {
		t.Fatalf("subject = %q", claims.Subject)
	}
	if claims.Email != "alice@corp.test" {
		t.Fatalf("email = %q", claims.Email)
	}
	if len(claims.Roles) != 2 || claims.Roles[0] != "admin" {
		t.Fatalf("roles = %v", claims.Roles)
	}
	if len(claims.Scopes) != 3 {
		t.Fatalf("scopes = %v", claims.Scopes)
	}
}

func TestValidateRejectsExpired(t *testing.T) {
	key, _ := rsa.GenerateKey(rand.Reader, 2048)
	jwks := jwksResponse(&key.PublicKey, "kid")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(jwks)
	}))
	t.Cleanup(server.Close)

	v, _ := NewValidator(Config{JWKSURL: server.URL, Issuer: "iss", ClockSkew: 0})
	token := signToken(t, key, "kid", jwt.MapClaims{
		"iss": "iss",
		"sub": "u",
		"iat": time.Now().Add(-time.Hour).Unix(),
		"exp": time.Now().Add(-time.Minute).Unix(),
	})
	if _, err := v.Validate(context.Background(), token); err == nil || !strings.Contains(err.Error(), "expired") {
		t.Fatalf("expected expired error, got %v", err)
	}
}

func TestValidateAppliesTheClockAllowance(t *testing.T) {
	key, _ := rsa.GenerateKey(rand.Reader, 2048)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(jwksResponse(&key.PublicKey, "kid"))
	}))
	t.Cleanup(server.Close)
	v, _ := NewValidator(Config{JWKSURL: server.URL, Issuer: "iss", ClockSkew: time.Minute})
	for name, tc := range map[string]struct {
		exp, nbf time.Duration
		ok       bool
	}{
		"just expired":   {-30 * time.Second, -time.Hour, true},
		"long expired":   {-2 * time.Minute, -time.Hour, false},
		"starts shortly": {time.Hour, 30 * time.Second, true},
		"starts later":   {time.Hour, 2 * time.Minute, false},
	} {
		token := signToken(t, key, "kid", jwt.MapClaims{"iss": "iss", "sub": "u",
			"exp": time.Now().Add(tc.exp).Unix(), "nbf": time.Now().Add(tc.nbf).Unix()})
		if _, err := v.Validate(context.Background(), token); (err == nil) != tc.ok {
			t.Errorf("%s: err=%v, want accepted=%v", name, err, tc.ok)
		}
	}
}

// A provider that cannot be reached has not refused the token.
func TestValidateReportsUnreachableKeys(t *testing.T) {
	key, _ := rsa.GenerateKey(rand.Reader, 2048)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
	}))
	t.Cleanup(server.Close)
	v, _ := NewValidator(Config{JWKSURL: server.URL, Issuer: "iss"})
	token := signToken(t, key, "kid", jwt.MapClaims{"iss": "iss", "sub": "u", "exp": time.Now().Add(time.Hour).Unix()})
	if _, err := v.Validate(context.Background(), token); !errors.Is(err, ErrKeysUnavailable) {
		t.Fatalf("err = %v, want ErrKeysUnavailable", err)
	}
}

func TestValidateRejectsWrongIssuer(t *testing.T) {
	key, _ := rsa.GenerateKey(rand.Reader, 2048)
	jwks := jwksResponse(&key.PublicKey, "kid")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(jwks)
	}))
	t.Cleanup(server.Close)

	v, _ := NewValidator(Config{JWKSURL: server.URL, Issuer: "expected-issuer"})
	token := signToken(t, key, "kid", jwt.MapClaims{
		"iss": "different-issuer",
		"sub": "u",
		"exp": time.Now().Add(time.Hour).Unix(),
	})
	if _, err := v.Validate(context.Background(), token); err == nil || !strings.Contains(err.Error(), "issuer mismatch") {
		t.Fatalf("expected issuer mismatch error, got %v", err)
	}
}

func TestValidateRejectsAudienceMismatch(t *testing.T) {
	key, _ := rsa.GenerateKey(rand.Reader, 2048)
	jwks := jwksResponse(&key.PublicKey, "kid")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(jwks)
	}))
	t.Cleanup(server.Close)

	v, _ := NewValidator(Config{JWKSURL: server.URL, Issuer: "iss", ClientID: "tokevo"})
	token := signToken(t, key, "kid", jwt.MapClaims{
		"iss": "iss",
		"sub": "u",
		"aud": "different-client",
		"azp": "different-client",
		"exp": time.Now().Add(time.Hour).Unix(),
	})
	if _, err := v.Validate(context.Background(), token); err == nil || !strings.Contains(err.Error(), "audience") {
		t.Fatalf("expected audience error, got %v", err)
	}
}

func base64Header(payload string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(payload))
}

func jwksResponse(pub *rsa.PublicKey, kid string) map[string]any {
	return map[string]any{
		"keys": []map[string]any{{
			"kid": kid,
			"kty": "RSA",
			"use": "sig",
			"alg": "RS256",
			"n":   base64.RawURLEncoding.EncodeToString(pub.N.Bytes()),
			"e":   base64.RawURLEncoding.EncodeToString(big.NewInt(int64(pub.E)).Bytes()),
		}},
	}
}

func signToken(t *testing.T, key *rsa.PrivateKey, kid string, claims jwt.MapClaims) string {
	t.Helper()
	tok := jwt.NewWithClaims(jwt.SigningMethodRS256, claims)
	tok.Header["kid"] = kid
	signed, err := tok.SignedString(key)
	if err != nil {
		t.Fatalf("sign token: %v", err)
	}
	return signed
}
