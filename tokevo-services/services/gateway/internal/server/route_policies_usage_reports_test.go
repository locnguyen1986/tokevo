package server

import (
	"net/http"
	"testing"

	"tokevo/contract"
)

func TestUsageReportRoutesNeedOrgAdmin(t *testing.T) {
	for _, tc := range []struct{ method, path string }{
		{http.MethodGet, "/v1/admin/active-org/usage-reports"},
		{http.MethodPost, "/v1/admin/active-org/usage-reports"},
		{http.MethodGet, "/v1/admin/active-org/usage-reports/6f1c2a7e-0d4b-4e8a-9b2c-3f5d6e7a8b9c"},
		{http.MethodGet, "/v1/admin/active-org/usage-reports/6f1c2a7e-0d4b-4e8a-9b2c-3f5d6e7a8b9c/report.html"},
		{http.MethodGet, "/v1/admin/active-org/usage-reports/6f1c2a7e-0d4b-4e8a-9b2c-3f5d6e7a8b9c/report.zip"},
		{http.MethodGet, "/v1/admin/active-org/usage-report-settings"},
		{http.MethodPut, "/v1/admin/active-org/usage-report-settings"},
	} {
		policy, ok := matchRoutePolicy(tc.method, tc.path)
		if !ok {
			t.Fatalf("%s %s: no policy matched", tc.method, tc.path)
		}
		if policy.Permission != "org.admin" || policy.ScopeKind != contract.ScopeOrg || policy.ScopeSource != contract.ScopeStatic {
			t.Errorf("%s %s: permission = %q scope = %s/%s, want org.admin org/static", tc.method, tc.path,
				policy.Permission, policy.ScopeKind, policy.ScopeSource)
		}
		if policy.KeyClass != contract.KeyClassManagement {
			t.Errorf("%s %s: key class = %q, want management", tc.method, tc.path, policy.KeyClass)
		}
	}
	policy, ok := matchRoutePolicy(http.MethodGet, "/v1/admin/active-org/usage/analytics/summary")
	if !ok || policy.Permission != "org.usage_limits.manage" {
		t.Fatalf("usage analytics permission = %q, want org.usage_limits.manage", policy.Permission)
	}
}
