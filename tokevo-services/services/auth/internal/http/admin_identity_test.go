package httpapi

import (
	"context"
	"testing"
)

func TestPopulateAdminFlags_FromEmailAllowlist(t *testing.T) {
	a := newAuthorizer("", false, []string{"casey@example.com", " ADMIN@CORP.TEST "})
	cases := []struct {
		name  string
		email string
		want  bool
	}{
		{"exact match", "casey@example.com", true},
		{"case-insensitive match", "Casey@Example.COM", true},
		{"whitespace-trimmed allowlist entry", "admin@corp.test", true},
		{"not in allowlist", "alice@example.com", false},
		{"empty email", "", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := a.populateAdminFlags(context.Background(), identityResponse{
				ID:    "0",
				Email: tc.email, EmailVerified: true,
			})
			if got.IsAdmin != tc.want {
				t.Fatalf("is_admin = %v, want %v (email=%q)", got.IsAdmin, tc.want, tc.email)
			}
			if got.HasInternalAccess != tc.want {
				t.Fatalf("has_internal_access: got %v want %v",
					got.HasInternalAccess, tc.want)
			}
		})
	}
}

func TestAllowlistNeedsAVerifiedAddress(t *testing.T) {
	a := newAuthorizer("", false, []string{"casey@example.com"})
	for _, verified := range []bool{true, false} {
		caller := identityResponse{ID: "0", Email: "casey@example.com", EmailVerified: verified}
		if got := a.populateAdminFlags(context.Background(), caller).IsAdmin; got != verified {
			t.Errorf("verified=%v: is_admin=%v", verified, got)
		}
		if got := a.isAllowlistedAdmin(caller); got != verified {
			t.Errorf("verified=%v: allowlisted=%v", verified, got)
		}
	}
}

func TestIsAdminEmail(t *testing.T) {
	a := newAuthorizer("", false, []string{"casey@example.com", " ADMIN@CORP.TEST "})
	cases := []struct {
		name  string
		email string
		want  bool
	}{
		{"exact match", "casey@example.com", true},
		{"case-insensitive match", "Casey@Example.COM", true},
		{"caller whitespace trimmed", "  casey@example.com  ", true},
		{"allowlist entry normalized", "admin@corp.test", true},
		{"not in allowlist", "alice@example.com", false},
		{"empty email", "", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := a.isAdminEmail(tc.email); got != tc.want {
				t.Fatalf("isAdminEmail(%q) = %v, want %v", tc.email, got, tc.want)
			}
		})
	}
}

func TestIsAdminEmail_EmptyAllowlist(t *testing.T) {
	a := newAuthorizer("", false, nil)
	if a.isAdminEmail("anyone@example.com") {
		t.Fatalf("expected false with empty allowlist")
	}
}

func TestPopulateAdminFlags_NoStoreNoEmailMatch_ReturnsFalse(t *testing.T) {
	a := newAuthorizer("", false, nil)
	out := a.populateAdminFlags(context.Background(), identityResponse{
		ID:    "42",
		Email: "alice@example.com",
	})
	if out.IsAdmin {
		t.Fatalf("expected is_admin=false; got true")
	}
	if out.HasInternalAccess {
		t.Fatalf("expected has_internal_access=false; got true")
	}
}

func TestPopulateAdminFlags_IdentityFieldsPreserved(t *testing.T) {
	a := newAuthorizer("", false, []string{"x@y.z"})
	in := identityResponse{
		ID:             "23",
		Subject:        "abc",
		Email:          "x@y.z",
		EmailVerified:  true,
		Name:           "Ms X",
		AuthMethod:     "oidc",
		OrganizationID: 7,
		RBACVersion:    100,
	}
	out := a.populateAdminFlags(context.Background(), in)
	if !out.IsAdmin {
		t.Fatalf("expected admin via email allowlist")
	}
	if out.ID != in.ID || out.Subject != in.Subject || out.Email != in.Email ||
		out.Name != in.Name || out.AuthMethod != in.AuthMethod ||
		out.OrganizationID != in.OrganizationID || out.RBACVersion != in.RBACVersion {
		t.Fatalf("populator must preserve identity fields; got %+v want %+v", out, in)
	}
}
