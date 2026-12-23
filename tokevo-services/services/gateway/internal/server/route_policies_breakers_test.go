package server

import (
	"net/http"
	"testing"

	"tokevo/contract"
)

func TestPricingBreakerRoutesArePlatformScoped(t *testing.T) {
	for method, path := range map[string]string{
		http.MethodGet:  "/v1/admin/billing/pricing-breakers",
		http.MethodPost: "/v1/admin/billing/pricing-breakers/clear",
	} {
		p, ok := matchRoutePolicy(method, path)
		if !ok || p.PathPrefix != "/v1/admin/billing/pricing-breakers" || p.Service != contract.ServiceCore ||
			p.Permission != "admin.workspace.manage" || p.ScopeKind != contract.ScopePlatform ||
			p.ScopeSource != contract.ScopeStatic || p.Public || p.PurposeBased {
			t.Fatalf("%s %s: unexpected policy %+v", method, path, p)
		}
	}
}
