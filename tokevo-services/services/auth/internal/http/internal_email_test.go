package httpapi

import (
	"context"
	"testing"
)

func TestPopulateAdminFlags_InternalEmailGrantsAccessWithoutAdmin(t *testing.T) {
	t.Setenv("INTERNAL_EMAIL", "acme.test,corp.test")
	a := newAuthorizer("", false, nil)

	cases := []struct {
		name               string
		email              string
		wantAdmin          bool
		wantInternalAccess bool
	}{
		{"internal corp.test, not admin", "tokevo-pool@corp.test", false, true},
		{"internal acme.test, not admin", "alice@acme.test", false, true},
		{"internal domain case-insensitive", "Bob@Corp.TEST", false, true},
		{"external domain, not admin", "carol@gmail.com", false, false},
		{"subdomain is not internal", "dave@sub.corp.test", false, false},
		{"empty email", "", false, false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			out := a.populateAdminFlags(context.Background(), identityResponse{
				ID:    "0",
				Email: tc.email, EmailVerified: true,
			})
			if out.IsAdmin != tc.wantAdmin {
				t.Fatalf("is_admin = %v, want %v (email=%q)", out.IsAdmin, tc.wantAdmin, tc.email)
			}
			if out.HasInternalAccess != tc.wantInternalAccess {
				t.Fatalf("has_internal_access = %v, want %v (email=%q)",
					out.HasInternalAccess, tc.wantInternalAccess, tc.email)
			}
		})
	}
}

func TestPopulateAdminFlags_UnverifiedInternalEmailGrantsNothing(t *testing.T) {
	t.Setenv("INTERNAL_EMAIL", "corp.test")
	out := newAuthorizer("", false, nil).populateAdminFlags(context.Background(), identityResponse{ID: "0", Email: "alice@corp.test"})
	if out.HasInternalAccess || out.IsAdmin || len(out.Roles) != 0 {
		t.Fatalf("unverified address got %+v", out)
	}
}

func TestEmailInDomains(t *testing.T) {
	domains := []string{"acme.test", "corp.test"}
	cases := []struct {
		email string
		want  bool
	}{
		{"a@corp.test", true},
		{"a@acme.test", true},
		{"A@CORP.TEST", true},
		{"  a@corp.test  ", true},
		{"a@example.com", false},
		{"a@sub.corp.test", false},
		{"corp.test", false},
		{"", false},
	}
	for _, tc := range cases {
		if got := emailInDomains(tc.email, domains); got != tc.want {
			t.Errorf("emailInDomains(%q) = %v, want %v", tc.email, got, tc.want)
		}
	}
}

func TestSplitDomainsNormalizesAndDropsBlanks(t *testing.T) {
	got := splitDomains(" Acme.TEST , , corp.test ,")
	want := []string{"acme.test", "corp.test"}
	if len(got) != len(want) {
		t.Fatalf("splitDomains len = %d (%v), want %d (%v)", len(got), got, len(want), want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("splitDomains[%d] = %q, want %q", i, got[i], want[i])
		}
	}
}

func TestInternalEmailDomainsDefault(t *testing.T) {
	t.Setenv("INTERNAL_EMAIL", "")
	for _, email := range []string{"x@corp.test", "x@acme.test", "x@example.com"} {
		if isInternalEmail(email) {
			t.Fatalf("expected %s to be non-internal when INTERNAL_EMAIL is unset", email)
		}
	}
}

func TestInternalEmailDomainsEnvOverride(t *testing.T) {
	t.Setenv("INTERNAL_EMAIL", "acme.test")
	if !isInternalEmail("x@acme.test") {
		t.Fatal("expected acme.test to be internal when set via INTERNAL_EMAIL")
	}
	if isInternalEmail("x@corp.test") {
		t.Fatal("expected corp.test to be non-internal when INTERNAL_EMAIL excludes it")
	}
}
