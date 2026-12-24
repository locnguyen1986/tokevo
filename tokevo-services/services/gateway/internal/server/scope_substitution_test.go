package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"tokevo/contract"
	pkgdelegation "tokevo/contract/authz/delegation"
)

func TestResolveRequestScopePathBeatsQuery(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/v1/admin/organizations/3/features?organization_id=42", http.NoBody)

	scope := resolveRequestScope(req)

	if scope.OrganizationID != 3 {
		t.Fatalf("expected the path org (3) to win, got %d", scope.OrganizationID)
	}
}

func TestResolveRequestScopeBodyBeatsQuery(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/v1/admin/rbac/assignments?organization_id=999",
		strings.NewReader(`{"organization_id":7}`))
	req.Header.Set("Content-Type", "application/json")

	scope := resolveRequestScope(req)

	if scope.OrganizationID != 7 {
		t.Fatalf("expected the body org (7) to win over the query (999), got %d", scope.OrganizationID)
	}
}

func TestResolveRequestScopePathBeatsBody(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/v1/admin/organizations/3/features",
		strings.NewReader(`{"organization_id":42}`))
	req.Header.Set("Content-Type", "application/json")

	scope := resolveRequestScope(req)

	if scope.OrganizationID != 3 {
		t.Fatalf("expected the path org (3) to outrank the body org (42), got %d", scope.OrganizationID)
	}
}

func TestResolveRequestScopeStillReadsQueryWhenPathAndBodyAreSilent(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/v1/usage?organization_id=12", http.NoBody)

	scope := resolveRequestScope(req)

	if scope.Kind != contract.ScopeOrg || scope.ID != 12 {
		t.Fatalf("expected org 12 from the query string, got %q/%d", scope.Kind, scope.ID)
	}
}

func TestResolveRequestScopePathSettlesOnMostSpecific(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/v1/organization/3/teams/7", http.NoBody)

	scope := resolveRequestScope(req)

	if scope.Kind != contract.ScopeTeam || scope.ID != 7 {
		t.Fatalf("expected team 7, got %q/%d", scope.Kind, scope.ID)
	}
	if scope.OrganizationID != 3 {
		t.Fatalf("expected org 3 context, got %d", scope.OrganizationID)
	}
}

func TestStaticScopePolicyStripsRequestSuppliedOrganization(t *testing.T) {
	scope := resolveRequestScope(httptest.NewRequest(http.MethodPut,
		"/v1/admin/active-org/members/1001?organization_id=42", http.NoBody))
	if scope.OrganizationID != 42 {
		t.Fatalf("precondition: expected the query org to be resolved, got %d", scope.OrganizationID)
	}

	authzReq, err := gatewayAuthorizationRequest(contract.ServiceCore,
		http.MethodPut, "/v1/admin/active-org/members/1001", scope)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if authzReq.Permission != "org.admin" {
		t.Fatalf("expected the org.admin gate, got %q", authzReq.Permission)
	}
	if authzReq.Scope.Kind != contract.ScopeOrg {
		t.Fatalf("expected org scope kind, got %q", authzReq.Scope.Kind)
	}
	if authzReq.Scope.ID != 0 {
		t.Fatalf("expected no scope id on a static-scope route, got %d", authzReq.Scope.ID)
	}
	if authzReq.OrganizationID != 0 {
		t.Fatalf("expected the request-supplied organization_id to be stripped, got %d", authzReq.OrganizationID)
	}
	if authzReq.ParentTeamID != 0 {
		t.Fatalf("expected the request-supplied team id to be stripped, got %d", authzReq.ParentTeamID)
	}
}

func TestStaticScopePolicyStripsOrganizationOnRBACAdmin(t *testing.T) {
	scope := resolveRequestScope(httptest.NewRequest(http.MethodPost,
		"/v1/admin/rbac/assignments?organization_id=42", http.NoBody))

	authzReq, err := gatewayAuthorizationRequest(contract.ServiceCore,
		http.MethodPost, "/v1/admin/rbac/assignments", scope)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if authzReq.OrganizationID != 0 {
		t.Fatalf("expected organization_id to be stripped, got %d", authzReq.OrganizationID)
	}
}

func TestUnmatchedRouteDropsTheCallersScope(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/v1/conversations?organization_id=7", http.NoBody)
	scope := resolveRequestScope(req)

	authzReq, err := gatewayAuthorizationRequest(contract.ServiceCore,
		http.MethodGet, "/v1/conversations", scope)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if authzReq.OrganizationID != 0 || authzReq.Scope.ID != 0 || authzReq.Scope.Kind != contract.ScopeNone {
		t.Fatalf("an unverified scope survived on a policy-less route: %+v", authzReq)
	}
}

func TestStaticScopeStripSurvivesIntoTheMintedScope(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/v1/models?organization_id=42", http.NoBody)
	scope := resolveRequestScope(req)
	if scope.OrganizationID != 42 {
		t.Fatalf("precondition: expected the query org to resolve, got %d", scope.OrganizationID)
	}

	authzReq, err := gatewayAuthorizationRequest(contract.ServiceCore,
		http.MethodGet, "/v1/models", scope)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if authzReq.OrganizationID != 0 {
		t.Fatalf("the request-supplied org must be stripped, got %d", authzReq.OrganizationID)
	}

	minted := requestScope{
		Kind:           authzReq.Scope.Kind,
		ID:             authzReq.Scope.ID,
		OrganizationID: authzReq.OrganizationID,
		ParentTeamID:   authzReq.ParentTeamID,
	}
	if minted.OrganizationID != 0 {
		t.Fatalf("the minted scope must not carry the caller's chosen org, got %d", minted.OrganizationID)
	}
}

func TestMediaScopeUsesOnlyAuthenticatedOrganization(t *testing.T) {
	for _, identity := range []struct {
		name, payload string
		org           int64
	}{
		{"orgless_user", `{"id":"23","auth_method":"jwt"}`, 0},
		{"orgless_key", `{"id":"23","auth_method":"api_key","api_key_id":"test-key","key_class":"inference"}`, 0},
		{"active_user", `{"id":"23","auth_method":"jwt","active_organization_id":7}`, 7},
		{"bound_key", `{"id":"23","auth_method":"api_key","api_key_id":"test-key","key_class":"inference","organization_id":9,"active_organization_id":7}`, 9},
		{"agent_key", `{"id":"23","auth_method":"api_key","api_key_id":"test-key","key_class":"inference","organization_id":9,"active_organization_id":7,"service_account_id":"sa_00000001"}`, 9},
	} {
		t.Run(identity.name, func(t *testing.T) {
			authStub := &classedAuthStub{identity: identity.payload}
			auth := authStub.server(t)
			defer auth.Close()
			var delegated string
			core := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				delegated = strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
				w.WriteHeader(http.StatusNoContent)
			}))
			defer core.Close()
			router, jwks := testGatewayRouter(t, auth.URL, core.URL)
			for _, route := range []struct{ method, path string }{
				{http.MethodPost, "/media"}, {http.MethodPost, "/media/upload"},
				{http.MethodGet, "/media/owned"}, {http.MethodGet, "/media/owned/metadata"},
				{http.MethodGet, "/media/public/owned"}, {http.MethodPost, "/files"}, {http.MethodGet, "/files/owned"},
			} {
				for _, prefix := range []string{"/v1", "/api/core"} {
					for _, source := range []string{"query", "body"} {
						t.Run(route.method+prefix+route.path+"/"+source, func(t *testing.T) {
							path, body := prefix+route.path, ""
							if source == "query" {
								path += "?organization_id=42&team_id=43&project_id=44"
							} else {
								body = `{"organization_id":42,"team_id":43,"project_id":44,"source":{"type":"data_url","data_url":"data:text/plain;base64,Zml4dHVyZQ=="}}`
							}
							req := httptest.NewRequest(route.method, path, strings.NewReader(body))
							req.Header.Set("Content-Type", "application/json")
							req.Header.Set("Authorization", "Bearer test-credential")
							response := httptest.NewRecorder()
							router.ServeHTTP(response, req)
							if response.Code != http.StatusNoContent {
								t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
							}
							claims, err := pkgdelegation.Verify(delegated, pkgdelegation.VerifyOptions{
								AcceptedAudience: contract.AudienceCore,
								AllowedPurposes:  []string{contract.PurposeCoreAccess},
								PublicKeys:       jwks,
								Revocation:       allowAllRevocation{},
							})
							if err != nil {
								t.Fatal(err)
							}
							if got := claims.PrincipalOrganizationID(); got != identity.org {
								t.Errorf("principal organization=%d, want authenticated organization %d", got, identity.org)
							}
							if claims.TokevoScopeKind != string(contract.ScopeNone) || claims.TokevoScopeID != 0 || claims.TokevoScopeOrganizationID != 0 || claims.TokevoScopeParentTeamID != 0 {
								t.Errorf("caller scope reached delegation: kind=%s id=%d org=%d team=%d", claims.TokevoScopeKind, claims.TokevoScopeID, claims.TokevoScopeOrganizationID, claims.TokevoScopeParentTeamID)
							}
						})
					}
				}
			}
			if atomic.LoadInt32(&authStub.authorizeHit) != 0 {
				t.Fatal("media must remain auth-only without a new RBAC permission")
			}
		})
	}
}
