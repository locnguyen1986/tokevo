package delegation

import (
	"testing"
	delegation "tokevo/contract/authz/delegation"
)

func TestMintOnboardingRequiresVerifiedHuman(t *testing.T) {
	minter := newTestMinter(t)
	for _, kind := range []delegation.PrincipalType{delegation.PrincipalUser, delegation.PrincipalAPIKey, delegation.PrincipalService} {
		for _, verified := range []bool{false, true} {
			request := baseReq()
			request.Type, request.EmailVerified, request.OnboardingEligible = kind, verified, true
			raw, err := minter.Mint(request)
			if err != nil {
				t.Fatal(err)
			}
			claims := parseUnsignedClaims(t, raw)
			if claims.TokevoOnboardingEligible != (kind == delegation.PrincipalUser && verified) {
				t.Fatalf("unsafe eligibility: %+v", claims)
			}
		}
	}
}

// Core admits a caller by address only when the token says the address is
// theirs: a person's session or key, never an agent's key or a service.
func TestMintVerifiedEmailBelongsToAPerson(t *testing.T) {
	minter := newTestMinter(t)
	for _, test := range []struct {
		name     string
		kind     delegation.PrincipalType
		agent    bool
		verified bool
		want     bool
	}{
		{"session", delegation.PrincipalUser, false, true, true},
		{"unverified session", delegation.PrincipalUser, false, false, false},
		{"personal key", delegation.PrincipalAPIKey, false, true, true},
		{"unverified personal key", delegation.PrincipalAPIKey, false, false, false},
		{"agent key", delegation.PrincipalAPIKey, true, true, false},
		{"service", delegation.PrincipalService, false, true, false},
	} {
		request := baseReq()
		request.Type, request.EmailVerified = test.kind, test.verified
		if test.agent {
			request.ServiceAccountID = "sa_0123456789abcdef0123"
		}
		raw, err := minter.Mint(request)
		if err != nil {
			t.Fatal(err)
		}
		if got := parseUnsignedClaims(t, raw).TokevoEmailVerified; got != test.want {
			t.Errorf("%s: email_verified = %v, want %v", test.name, got, test.want)
		}
	}
}
