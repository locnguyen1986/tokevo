package server

import (
	"net/http"
	"strings"
	"testing"

	"tokevo/contract"
)

func TestRoutePolicyInvariants(t *testing.T) {
	for _, p := range gatewayRoutePolicies {
		name := p.ExactPath + p.PathPrefix
		if p.ExactPath == "" && p.PathPrefix == "" {
			t.Errorf("policy with neither ExactPath nor PathPrefix: %+v", p)
		}
		if p.Public && (p.Permission != "" || p.PurposeBased) {
			t.Errorf("%s: Public excludes Permission/PurposeBased", name)
		}
		if strings.HasPrefix(name, "/v1/admin") {
			if p.Public {
				t.Errorf("%s: admin route marked Public", name)
			}
			if p.Permission == "" && !p.PurposeBased {
				t.Errorf("%s: admin route without a permission gate", name)
			}
		}
		if strings.HasPrefix(name, "/v1/internal/") && (!p.PurposeBased || p.Public) {
			t.Errorf("%s: internal route must be PurposeBased and not Public", name)
		}
		if p.Permission != "" && p.ScopeKind == "" {
			t.Errorf("%s: permission %q without a ScopeKind", name, p.Permission)
		}
		if p.KeyClass != contract.KeyClassUnset && p.Public {
			t.Errorf("%s: KeyClass %q on a Public route", name, p.KeyClass)
		}
		switch p.KeyClass {
		case contract.KeyClassUnset, contract.KeyClassInference, contract.KeyClassManagement:
		default:
			t.Errorf("%s: unknown KeyClass %q", name, p.KeyClass)
		}
	}
}

func TestInferenceRoutesDeclareKeyClass(t *testing.T) {
	inference := []struct{ method, path string }{
		{http.MethodPost, "/v1/chat/completions"},
		{http.MethodPost, "/v1/messages"},
		{http.MethodPost, "/v1/messages/count_tokens"},
		{http.MethodPost, "/v1/responses"},
		{http.MethodGet, "/v1/responses/resp_1"},
		{http.MethodPost, "/v1/responses/resp_1/cancel"},
		{http.MethodPost, "/v1/images/generations"},
		{http.MethodPost, "/v1/images/edits"},
		{http.MethodPost, "/v1/images/variations"},
		{http.MethodPost, "/v1/systemone"},
	}
	for _, tc := range inference {
		policy, ok := matchRoutePolicy(tc.method, tc.path)
		if !ok {
			t.Errorf("%s %s: no policy matched", tc.method, tc.path)
			continue
		}
		if policy.KeyClass != contract.KeyClassInference {
			t.Errorf("%s %s: KeyClass = %q, want %q", tc.method, tc.path, policy.KeyClass, contract.KeyClassInference)
		}
	}

	for _, tc := range []struct{ method, path string }{
		{http.MethodGet, "/v1/models"},
		{http.MethodGet, "/v1/admin/users"},
		{http.MethodGet, "/v1/me/identity"},
		{http.MethodGet, "/v1/billing/credits"},
		{http.MethodGet, "/v1/billing/deposits/dep_1/receipt"},
		{http.MethodHead, "/v1/billing/credits"},
		{http.MethodGet, "/v1/billing/config"},
	} {
		policy, ok := matchRoutePolicy(tc.method, tc.path)
		if !ok {
			t.Errorf("%s %s: no policy matched", tc.method, tc.path)
			continue
		}
		if policy.KeyClass != contract.KeyClassUnset {
			t.Errorf("%s %s: KeyClass = %q, want unset", tc.method, tc.path, policy.KeyClass)
		}
	}
}

func TestRoutePolicyCoverage(t *testing.T) {
	cases := []struct {
		method, path string
		wantPublic   bool
		wantPurpose  bool
		wantPerm     string
	}{
		{http.MethodGet, "/v1/auth-config", true, false, ""},
		{http.MethodGet, "/v1/status", true, false, ""},
		{http.MethodGet, "/v1/admin/status", false, false, "admin.settings.manage"},
		{http.MethodPost, "/v1/auth/oidc/token", true, false, ""},
		{http.MethodGet, "/v1/me/identity", false, false, ""},
		{http.MethodGet, "/v1/me/organizations", false, false, ""},
		{http.MethodGet, "/v1/internal/principals/1/access-snapshot", false, true, ""},
		{http.MethodGet, "/v1/admin/rbac/roles", false, false, "org.admin"},
		{http.MethodGet, "/v1/admin/active-org/members", false, false, "org.members.view"},
		{http.MethodGet, "/v1/admin/users", false, false, "admin.users.manage"},
		{http.MethodGet, "/v1/admin/organizations", false, false, "admin.workspace.manage"},
		{http.MethodGet, "/v1/admin/models", false, false, "admin.models.manage"},
		{http.MethodGet, "/v1/admin/whatever-new", false, false, "admin.workspace.manage"},
	}
	for _, tc := range cases {
		policy, ok := matchRoutePolicy(tc.method, tc.path)
		if !ok {
			t.Errorf("%s %s: no policy matched", tc.method, tc.path)
			continue
		}
		if policy.Public != tc.wantPublic || policy.PurposeBased != tc.wantPurpose || policy.Permission != tc.wantPerm {
			t.Errorf("%s %s: got public=%v purpose=%v perm=%q, want public=%v purpose=%v perm=%q",
				tc.method, tc.path, policy.Public, policy.PurposeBased, policy.Permission,
				tc.wantPublic, tc.wantPurpose, tc.wantPerm)
		}
	}
}
