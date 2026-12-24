package server

import (
	"crypto/ed25519"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"testing"

	"tokevo/contract"
	pkgdelegation "tokevo/contract/authz/delegation"
	"tokevo/contract/insightsaccess"
	"tokevo/gateway/internal/delegation"
)

const (
	namedOrg  = 9042
	namedTeam = 9043
)

func policyTestPaths(p gatewayRoutePolicy) []string {
	if p.ExactPath != "" {
		return []string{p.ExactPath}
	}
	base := strings.TrimSuffix(p.PathPrefix, "/")
	if p.ParameterSuffix != "" {
		return []string{base + "/x" + p.ParameterSuffix}
	}
	return []string{base + "/x", fmt.Sprintf("%s/organizations/%d/teams/%d", base, namedOrg, namedTeam)}
}

func TestEveryPolicySignsOnlyTheAuthenticatedOrganization(t *testing.T) {
	type route struct{ method, path string }
	routes := []route{
		{http.MethodGet, "/v1/no-such-policy"},
		{http.MethodPost, "/v1/no-such-policy"},
		{http.MethodGet, fmt.Sprintf("/v1/no-such-policy/organizations/%d", namedOrg)},
		{http.MethodPost, "/api/core/chat/completions"},
	}
	for _, p := range gatewayRoutePolicies {
		if p.Public || p.ExactPath == insightsaccess.Endpoint ||
			strings.HasPrefix(p.ExactPath, "/auth/") || strings.HasPrefix(p.ExactPath, "/api/auth/") ||
			(p.Service == contract.ServiceAuth && p.ExactPath != "/v1/me/permissions") {
			continue
		}
		methods := []string{p.Method}
		if p.Method == "" {
			methods = []string{http.MethodGet, http.MethodPost}
		}
		for _, path := range policyTestPaths(p) {
			for _, method := range methods {
				routes = append(routes, route{method, path})
			}
		}
	}

	for _, identity := range []struct {
		name, payload string
		org           int64
	}{
		{"user without organization", `{"id":"23","auth_method":"jwt","rbac_version":5}`, 0},
		{"key without organization", `{"id":"23","auth_method":"api_key","api_key_id":"k","key_class":"%s","rbac_version":5}`, 0},
		{"user with active organization", `{"id":"23","auth_method":"jwt","active_organization_id":7,"rbac_version":5}`, 7},
	} {
		t.Run(identity.name, func(t *testing.T) {
			keyClass := ""
			auth := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				if r.URL.Path == "/api/auth/identity" {
					payload := identity.payload
					if strings.Contains(payload, "%s") {
						payload = fmt.Sprintf(payload, keyClass)
					}
					_, _ = w.Write([]byte(payload))
					return
				}
				var check contract.AuthorizationCheckRequest
				if err := json.NewDecoder(r.Body).Decode(&check); err != nil {
					t.Error(err)
				}
				if check.OrganizationID == namedOrg || check.Scope.ID == namedOrg || check.Scope.ID == namedTeam {
					t.Errorf("%s %s: Auth was asked about a scope the caller named: %+v", check.Method, check.Path, check)
				}
				_ = json.NewEncoder(w).Encode(contract.AuthorizationCheckResponse{Allowed: true, OrganizationID: identity.org, SnapshotVersion: 5})
			}))
			defer auth.Close()
			var delegated string
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				delegated = strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
				w.Header().Set(contract.ActingOrganizationHeader, "999")
				w.WriteHeader(http.StatusNoContent)
			}))
			defer upstream.Close()
			router, jwks := testGatewayRouterWithBilling(t, auth.URL, upstream.URL, upstream.URL)

			for _, rt := range routes {
				policy, _ := matchRoutePolicy(rt.method, coreAuthorizationPathFor(rt.path))
				keyClass = string(policy.KeyClass)
				for _, source := range []string{"query", "body"} {
					path, body := rt.path, ""
					if source == "query" {
						path += fmt.Sprintf("?organization_id=%d&team_id=%d", namedOrg, namedTeam)
					} else {
						body = fmt.Sprintf(`{"organization_id":%d,"team_id":%d}`, namedOrg, namedTeam)
					}
					delegated = ""
					req := httptest.NewRequest(rt.method, path, strings.NewReader(body))
					req.Header.Set("Content-Type", "application/json")
					req.Header.Set("Authorization", "Bearer test-credential")
					response := httptest.NewRecorder()
					router.ServeHTTP(response, req)
					if response.Code != http.StatusNoContent {
						t.Errorf("%s %s (%s): status=%d body=%s", rt.method, rt.path, source, response.Code, response.Body.String())
						continue
					}
					audience, purpose := contract.AudienceCore, contract.PurposeCoreAccess
					if policy.Service == contract.ServiceBilling {
						audience, purpose = contract.AudienceBilling, contract.PurposeBillingAccess
					}
					claims, err := pkgdelegation.Verify(delegated, pkgdelegation.VerifyOptions{
						AcceptedAudience: audience, AllowedPurposes: []string{purpose},
						PublicKeys: jwks, Revocation: allowAllRevocation{},
					})
					if err != nil {
						t.Errorf("%s %s (%s): %v", rt.method, rt.path, source, err)
						continue
					}
					want := identity.org
					if policy.ScopeKind == contract.ScopePlatform {
						want = 0
					}
					if got := claims.PrincipalOrganizationID(); got != want {
						t.Errorf("%s %s (%s): principal organization=%d want %d", rt.method, rt.path, source, got, want)
					}
					var wantHeader []string
					if want != 0 {
						wantHeader = []string{strconv.FormatInt(want, 10)}
					}
					if got := response.Result().Header.Values(contract.ActingOrganizationHeader); !slices.Equal(got, wantHeader) {
						t.Errorf("%s %s (%s): %s=%v want %v", rt.method, rt.path, source, contract.ActingOrganizationHeader, got, wantHeader)
					}
					if got := claims.TokevoScopeOrganizationID; got != 0 && got != identity.org {
						t.Errorf("%s %s (%s): scope organization=%d", rt.method, rt.path, source, got)
					}
					if claims.TokevoScopeID != 0 || claims.TokevoScopeParentTeamID != 0 {
						t.Errorf("%s %s (%s): caller scope signed: id=%d team=%d", rt.method, rt.path, source, claims.TokevoScopeID, claims.TokevoScopeParentTeamID)
					}
				}
			}
		})
	}
}

func TestSignedScopeKeepsWhatAuthDecided(t *testing.T) {
	allowed := contract.AuthorizationCheckResponse{Allowed: true, OrganizationID: 7}
	orgCheck := contract.AuthorizationCheckRequest{
		Permission: "org.admin", OrganizationID: 42,
		Scope: contract.ScopeRef{Kind: contract.ScopeOrg, ID: 42},
	}
	withoutPermission := orgCheck
	withoutPermission.Permission = ""
	mismatched := orgCheck
	mismatched.OrganizationID = 99
	for _, tc := range []struct {
		name string
		req  contract.AuthorizationCheckRequest
		resp contract.AuthorizationCheckResponse
		want requestScope
	}{
		{"authorized organization", orgCheck, allowed, requestScope{Kind: contract.ScopeOrg, ID: 42, OrganizationID: 42}},
		{"authentication only", withoutPermission, allowed, requestScope{Kind: contract.ScopeOrg}},
		{"denied", orgCheck, contract.AuthorizationCheckResponse{OrganizationID: 7}, requestScope{Kind: contract.ScopeOrg}},
		{"second organization is not verified", mismatched, allowed, requestScope{Kind: contract.ScopeOrg, ID: 42, OrganizationID: 42}},
		{"team scope keeps only the caller's organization",
			contract.AuthorizationCheckRequest{Permission: "team.view", OrganizationID: 99, Scope: contract.ScopeRef{Kind: contract.ScopeTeam, ID: 5}},
			allowed, requestScope{Kind: contract.ScopeTeam, ID: 5, ParentTeamID: 5}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := signedScope(tc.req, tc.resp); got != tc.want {
				t.Fatalf("signedScope = %+v want %+v", got, tc.want)
			}
		})
	}

	publicKey, privateKey, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	minter, err := delegation.NewMinter("test-kid", privateKey)
	if err != nil {
		t.Fatal(err)
	}
	jwks := delegation.NewJWKS(map[string]ed25519.PublicKey{"test-kid": publicKey})
	p := &coreProxy{minter: minter}
	token, orgID, err := p.mintCoreToken(httptest.NewRequest(http.MethodGet, "/v1/example", http.NoBody),
		identityResponse{ID: "23", AuthMethod: "jwt"}, true, orgCheck, contract.AuthorizationCheckResponse{Allowed: true})
	if err != nil {
		t.Fatal(err)
	}
	claims, err := pkgdelegation.Verify(token, pkgdelegation.VerifyOptions{
		AcceptedAudience: contract.AudienceCore, AllowedPurposes: []string{contract.PurposeCoreAccess},
		PublicKeys: jwks, Revocation: allowAllRevocation{},
	})
	if err != nil {
		t.Fatal(err)
	}
	if orgID != 42 || claims.PrincipalOrganizationID() != 42 || claims.TokevoScopeID != 42 {
		t.Fatalf("authorized organization was lost: returned=%d principal=%d scope=%d", orgID, claims.PrincipalOrganizationID(), claims.TokevoScopeID)
	}
}

func TestInternalRoutesNeverCheckAnOrganizationTheCallerNames(t *testing.T) {
	scope := resolveRequestScope(httptest.NewRequest(http.MethodPost, "/v1/internal/sessions/rotate?organization_id=7", http.NoBody))
	req, err := gatewayAuthorizationRequest(contract.ServiceCore, http.MethodPost, "/v1/internal/sessions/rotate", scope)
	if err != nil {
		t.Fatal(err)
	}
	if req.Permission != contract.PurposeCoreAccess || req.Scope != (contract.ScopeRef{Kind: contract.ScopeNone}) || req.OrganizationID != 0 {
		t.Fatalf("purpose-based check carries the caller's scope: %+v", req)
	}
}
