package middlewares

import (
	"context"
	"net/http"
	"testing"

	"tokevo/contract"
)

func TestRequireInternalOrInvitedSignupAdmission(t *testing.T) {
	tests := []struct {
		name      string
		principal contract.Principal
		want      int
	}{
		{"verified eligible customer", contract.Principal{Type: contract.PrincipalUser, EmailVerified: true, OnboardingEligible: true}, http.StatusOK},
		{"unverified customer", contract.Principal{Type: contract.PrincipalUser, OnboardingEligible: true}, http.StatusForbidden},
		{"ineligible customer", contract.Principal{Type: contract.PrincipalUser, EmailVerified: true}, http.StatusForbidden},
		{"api key cannot claim signup", contract.Principal{Type: contract.PrincipalAPIKey, EmailVerified: true, OnboardingEligible: true}, http.StatusForbidden},
		{"service cannot claim signup", contract.Principal{Type: contract.PrincipalService, EmailVerified: true, OnboardingEligible: true}, http.StatusForbidden},
		{"unknown principal", contract.Principal{EmailVerified: true, OnboardingEligible: true}, http.StatusForbidden},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			request := &contract.AuthorizedRequest{Principal: test.principal}
			if status := runGate(t, RequireInternalOrInvited(nil), request); status != test.want {
				t.Fatalf("status = %d, want %d", status, test.want)
			}
			if status := runGate(t, RequireInternalEmail(), request); status != http.StatusForbidden {
				t.Fatalf("internal-only status = %d, want forbidden", status)
			}
		})
	}
	if status := runGate(t, RequireInternalOrInvited(nil), nil); status != http.StatusForbidden {
		t.Fatalf("undelegated status = %d, want forbidden", status)
	}
}

type invited string

func (i invited) HasApprovedInvite(_ context.Context, email string) bool { return email == string(i) }

// An internal domain or an invitation admits the person who proved the address,
// in a session or with their own API key. The address alone admits nobody.
func TestAnAddressAdmitsOnlyWhenVerified(t *testing.T) {
	t.Setenv("ENABLE_PREVIEW_BYPASS", "true")
	gate := RequireInternalOrInvited(invited("casey@example.com"))
	for _, kind := range []contract.PrincipalType{contract.PrincipalUser, contract.PrincipalAPIKey} {
		for _, email := range []string{"casey@example.com", "preview@tokevo.local"} {
			for verified, want := range map[bool]int{true: http.StatusOK, false: http.StatusForbidden} {
				request := &contract.AuthorizedRequest{Principal: contract.Principal{Type: kind, Email: email, EmailVerified: verified}}
				if status := runGate(t, gate, request); status != want {
					t.Errorf("%s %s verified=%v = %d, want %d", kind, email, verified, status, want)
				}
			}
		}
		internal := &contract.AuthorizedRequest{Principal: contract.Principal{Type: kind, Email: "preview@tokevo.local", EmailVerified: true}}
		if status := runGate(t, RequireInternalEmail(), internal); status != http.StatusOK {
			t.Errorf("%s: verified internal address = %d, want admitted", kind, status)
		}
		internal.Principal.EmailVerified = false
		if status := runGate(t, RequireInternalEmail(), internal); status != http.StatusForbidden {
			t.Errorf("%s: unverified internal address = %d, want 403", kind, status)
		}
	}
}
