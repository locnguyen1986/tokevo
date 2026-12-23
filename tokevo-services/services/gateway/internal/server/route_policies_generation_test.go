package server

import (
	"net/http"
	"testing"

	"tokevo/contract"
)

func TestGenerationReadsAreAuthedOrgScopedAndUnpermissioned(t *testing.T) {
	for _, path := range []string{"/v1/generation", "/v1/generations"} {
		policy, ok := matchRoutePolicy(http.MethodGet, path)
		if !ok {
			t.Fatalf("GET %s: no gateway policy matched — the route would be forwarded "+
				"with no permission check at all, or refused outright", path)
		}
		if policy.Public {
			t.Errorf("GET %s: marked Public; it publishes a customer charge", path)
		}
		if policy.PurposeBased {
			t.Errorf("GET %s: marked PurposeBased; it is a caller-facing read, not an "+
				"internal delegation surface", path)
		}
		if policy.Permission != "" {
			t.Errorf("GET %s: gated on %q. Parity requires the inference credential to "+
				"reach it, and an API key's delegation carries no billing permission; org "+
				"isolation is core's WHERE clause, not a permission",
				path, policy.Permission)
		}
		if policy.ScopeKind != contract.ScopeOrg {
			t.Errorf("GET %s: scope %q, want %q — core filters generations by the caller's "+
				"organization and needs it resolved", path, policy.ScopeKind, contract.ScopeOrg)
		}
		if policy.Service != contract.ServiceCore {
			t.Errorf("GET %s: routed to %q, want core", path, policy.Service)
		}
	}
}

func TestGenerationEntriesDoNotSwallowNeighbouringPaths(t *testing.T) {
	for _, path := range []string{
		"/v1/generation/extra",
		"/v1/generations/123",
		"/v1/generationsomething",
	} {
		if policy, ok := matchRoutePolicy(http.MethodGet, path); ok {
			if policy.ExactPath == "/v1/generation" || policy.ExactPath == "/v1/generations" {
				t.Errorf("GET %s matched the generation entry %q; the entries must be exact",
					path, policy.ExactPath)
			}
		}
	}
}

func TestGenerationWritesAreNotCoveredByTheGenerationEntries(t *testing.T) {
	for _, method := range []string{http.MethodPost, http.MethodPut, http.MethodDelete, http.MethodPatch} {
		if policy, ok := matchRoutePolicy(method, "/v1/generation"); ok {
			if policy.ExactPath == "/v1/generation" {
				t.Errorf("%s /v1/generation matched the read entry; the entry must be GET-only",
					method)
			}
		}
	}
}
