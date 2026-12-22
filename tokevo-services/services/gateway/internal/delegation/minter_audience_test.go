package delegation

import (
	"crypto/ed25519"
	"crypto/rand"
	"slices"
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

func TestMint_SingleAudienceByDefault(t *testing.T) {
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

func TestMint_AdditionalAudiencesUnioned(t *testing.T) {
	m := newTestMinter(t)
	req := baseReq()
	req.Audience = "tokevo-ads"
	req.AdditionalAudiences = []string{"tokevo-core"}
	signed, err := m.Mint(req)
	if err != nil {
		t.Fatalf("Mint: %v", err)
	}
	aud := parseUnsignedAudience(t, signed)
	if !slices.Contains(aud, "tokevo-ads") {
		t.Fatalf("aud missing primary: %v", aud)
	}
	if !slices.Contains(aud, "tokevo-core") {
		t.Fatalf("aud missing additional: %v", aud)
	}
	if len(aud) != 2 {
		t.Fatalf("aud has %d entries (%v), want 2", len(aud), aud)
	}
}

func TestMint_AdditionalAudiencesDedupesPrimary(t *testing.T) {
	m := newTestMinter(t)
	req := baseReq()
	req.Audience = "tokevo-ads"
	// Primary is duplicated; empty string is ignored.
	req.AdditionalAudiences = []string{"tokevo-ads", "", "tokevo-core"}
	signed, err := m.Mint(req)
	if err != nil {
		t.Fatalf("Mint: %v", err)
	}
	aud := parseUnsignedAudience(t, signed)
	if len(aud) != 2 {
		t.Fatalf("aud = %v (len=%d), want exactly [tokevo-ads tokevo-core]", aud, len(aud))
	}
}
