package delegation

import (
	"crypto/ed25519"
	"crypto/rand"
	"testing"

	"github.com/golang-jwt/jwt/v5"

	pkgdelegation "tokevo/contract/authz/delegation"
)

func newTestMinter(t *testing.T) *Minter {
	t.Helper()
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("ed25519: %v", err)
	}
	m, err := NewMinter("kid-test", priv)
	if err != nil {
		t.Fatalf("NewMinter: %v", err)
	}
	return m
}

func parseUnsignedAudience(t *testing.T, raw string) jwt.ClaimStrings {
	t.Helper()
	parser := jwt.NewParser(jwt.WithoutClaimsValidation())
	claims := &pkgdelegation.Claims{}
	_, _, err := parser.ParseUnverified(raw, claims)
	if err != nil {
		t.Fatalf("parse unverified: %v", err)
	}
	return claims.Audience
}

func baseReq() MintRequest {
	return MintRequest{
		Subject:     "42",
		Type:        pkgdelegation.PrincipalUser,
		Audience:    "tokevo-ads",
		Purpose:     "ads-access",
		Permissions: []string{"ads-access"},
		RequestID:   "req-1",
	}
}

func TestMint_SingleAudience(t *testing.T) {
	m := newTestMinter(t)
	req := baseReq()
	req.Audience = "tokevo-ads"
	signed, err := m.Mint(req)
	if err != nil {
		t.Fatalf("Mint: %v", err)
	}
	aud := parseUnsignedAudience(t, signed)
	if len(aud) != 1 || aud[0] != "tokevo-ads" {
		t.Fatalf("aud = %v, want [tokevo-ads]", aud)
	}
}

// Core and billing read the principal's organization as authenticated, so a
// scope the caller may have named must never fill it in.
func TestMint_ScopeNeverBecomesThePrincipalOrganization(t *testing.T) {
	req := baseReq()
	req.ScopeKind = "org"
	req.ScopeID = 42
	req.ScopeOrganizationID = 42
	signed, err := newTestMinter(t).Mint(req)
	if err != nil {
		t.Fatalf("Mint: %v", err)
	}
	claims := &pkgdelegation.Claims{}
	if _, _, err := jwt.NewParser(jwt.WithoutClaimsValidation()).ParseUnverified(signed, claims); err != nil {
		t.Fatalf("parse unverified: %v", err)
	}
	if got := claims.PrincipalOrganizationID(); got != 0 {
		t.Fatalf("principal organization = %d, want none", got)
	}
}
