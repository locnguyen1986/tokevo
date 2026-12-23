package server

import (
	"net/http"
	"testing"

	"tokevo/contract"
)

func TestPlatformPeopleFilterReadsArePlatformScoped(t *testing.T) {
	for _, tc := range []struct{ method, path, permission string }{
		{http.MethodGet, "/v1/admin/organizations/7/teams", "admin.workspace.manage"},
		{http.MethodGet, "/v1/admin/organizations/org_abc/teams", "admin.workspace.manage"},
		{http.MethodGet, "/v1/admin/directory/platform-roles", "admin.users.manage"},
		{http.MethodGet, "/v1/admin/users", "admin.users.manage"},
	} {
		t.Run(tc.method+tc.path, func(t *testing.T) {
			p, ok := matchRoutePolicy(tc.method, tc.path)
			if !ok || p.Service != contract.ServiceCore || p.Permission != tc.permission ||
				p.ScopeKind != contract.ScopePlatform || p.ScopeSource != contract.ScopeStatic || p.Public || p.PurposeBased {
				t.Fatalf("unexpected policy: %+v", p)
			}
		})
	}
}
