package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"tokevo/contract"
	pkgdelegation "tokevo/contract/authz/delegation"
	"tokevo/gateway/internal/delegation"
)

type identityStub struct {
	payload      string
	authorizeHit int32
}

func (s *identityStub) server(t *testing.T) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/auth/identity":
			_, _ = w.Write([]byte(s.payload))
		case "/api/auth/authorize":
			atomic.AddInt32(&s.authorizeHit, 1)
			_, _ = w.Write([]byte(`{"allowed":true}`))
		default:
			http.NotFound(w, r)
		}
	}))
}

type upstreamStub struct {
	hits      int32
	delegated string
}

func (u *upstreamStub) server(t *testing.T) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&u.hits, 1)
		u.delegated = strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		w.WriteHeader(http.StatusNoContent)
	}))
}

func (u *upstreamStub) claims(t *testing.T, jwks *delegation.JWKS) *pkgdelegation.Claims {
	t.Helper()
	if u.delegated == "" {
		t.Fatal("upstream received no delegated token")
	}
	claims, err := pkgdelegation.Verify(u.delegated, pkgdelegation.VerifyOptions{
		AcceptedAudience: contract.AudienceCore,
		AllowedPurposes:  []string{contract.PurposeCoreAccess},
		PublicKeys:       jwks,
		Revocation:       allowAllRevocation{},
	})
	if err != nil {
		t.Fatalf("verify delegated token: %v", err)
	}
	return claims
}

func TestGatewayRefusesManagementKeyOnInferenceRoutes(t *testing.T) {
	for _, tc := range []struct{ method, path string }{
		{http.MethodPost, "/v1/chat/completions"},
		{http.MethodPost, "/v1/messages"},
		{http.MethodPost, "/v1/messages/count_tokens"},
		{http.MethodPost, "/v1/responses"},
		{http.MethodGet, "/v1/responses/resp_123"},
		{http.MethodPost, "/v1/images/generations"},
		{http.MethodPost, "/v1/systemone"},
		{http.MethodPost, "/api/core/chat/completions"},
	} {
		t.Run(tc.method+" "+tc.path, func(t *testing.T) {
			ident := &identityStub{payload: `{"id":"23","auth_method":"api_key","api_key_id":"a1b2c3","key_class":"management","organization_id":7,"rbac_version":9}`}
			auth := ident.server(t)
			defer auth.Close()
			core := &upstreamStub{}
			upstream := core.server(t)
			defer upstream.Close()

			router, _ := testGatewayRouter(t, auth.URL, upstream.URL)
			gateway := httptest.NewServer(router)
			defer gateway.Close()

			req, err := http.NewRequest(tc.method, gateway.URL+tc.path, nil)
			if err != nil {
				t.Fatal(err)
			}
			req.Header.Set("X-API-Key", "sk_live_management")
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()

			if resp.StatusCode != http.StatusForbidden {
				t.Fatalf("status = %d, want 403", resp.StatusCode)
			}
			body := readBody(t, resp)
			if !strings.Contains(body, keyClassRefusedCode) {
				t.Fatalf("body %q missing stable code %q", body, keyClassRefusedCode)
			}
			if got := atomic.LoadInt32(&core.hits); got != 0 {
				t.Fatalf("upstream hits = %d, want 0 (refusal must cost no upstream call)", got)
			}
			if got := atomic.LoadInt32(&ident.authorizeHit); got != 0 {
				t.Fatalf("authorize hits = %d, want 0 (refusal must precede the RBAC gate)", got)
			}
		})
	}
}

func TestGatewayAllowsInferenceKeyAndMintsAPIKeyID(t *testing.T) {
	ident := &identityStub{payload: `{"id":"23","auth_method":"api_key","api_key_id":"a1b2c3","key_class":"inference","organization_id":7,"rbac_version":9}`}
	auth := ident.server(t)
	defer auth.Close()
	core := &upstreamStub{}
	upstream := core.server(t)
	defer upstream.Close()

	router, jwks := testGatewayRouter(t, auth.URL, upstream.URL)
	gateway := httptest.NewServer(router)
	defer gateway.Close()

	req, err := http.NewRequest(http.MethodPost, gateway.URL+"/v1/chat/completions", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("X-API-Key", "sk_live_inference")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("status = %d, want 204", resp.StatusCode)
	}
	if got := atomic.LoadInt32(&core.hits); got != 1 {
		t.Fatalf("upstream hits = %d, want 1", got)
	}
	claims := core.claims(t, jwks)
	if claims.TokevoPrincipalType != pkgdelegation.PrincipalAPIKey {
		t.Fatalf("principal type = %q, want api_key", claims.TokevoPrincipalType)
	}
	if claims.TokevoPrincipalAPIKeyID != "a1b2c3" {
		t.Fatalf("api_key_id claim = %q, want a1b2c3", claims.TokevoPrincipalAPIKeyID)
	}
}

func TestGatewayMintsNoAPIKeyIDForSessionCaller(t *testing.T) {
	ident := &identityStub{payload: `{"id":"23","email":"user@corp.test","auth_method":"jwt","api_key_id":"leaked","key_class":"management","organization_id":7,"rbac_version":9}`}
	auth := ident.server(t)
	defer auth.Close()
	core := &upstreamStub{}
	upstream := core.server(t)
	defer upstream.Close()

	router, jwks := testGatewayRouter(t, auth.URL, upstream.URL)
	gateway := httptest.NewServer(router)
	defer gateway.Close()

	req, err := http.NewRequest(http.MethodPost, gateway.URL+"/v1/chat/completions", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer session-token")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("status = %d, want 204 (a session caller must not be class-gated)", resp.StatusCode)
	}
	claims := core.claims(t, jwks)
	if claims.TokevoPrincipalType != pkgdelegation.PrincipalUser {
		t.Fatalf("principal type = %q, want user", claims.TokevoPrincipalType)
	}
	if claims.TokevoPrincipalAPIKeyID != "" {
		t.Fatalf("api_key_id claim = %q, want empty for a session caller", claims.TokevoPrincipalAPIKeyID)
	}
}

func TestGatewayRefusesAPIKeyWithNoClassOnInferenceRoute(t *testing.T) {
	ident := &identityStub{payload: `{"id":"23","auth_method":"api_key","api_key_id":"a1b2c3","organization_id":7,"rbac_version":9}`}
	auth := ident.server(t)
	defer auth.Close()
	core := &upstreamStub{}
	upstream := core.server(t)
	defer upstream.Close()

	router, _ := testGatewayRouter(t, auth.URL, upstream.URL)
	gateway := httptest.NewServer(router)
	defer gateway.Close()

	req, err := http.NewRequest(http.MethodPost, gateway.URL+"/v1/chat/completions", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("X-API-Key", "sk_live_unclassed")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", resp.StatusCode)
	}
	body := readBody(t, resp)
	if !strings.Contains(body, keyClassUnverifiedCode) {
		t.Fatalf("body %q missing %q", body, keyClassUnverifiedCode)
	}
	if got := atomic.LoadInt32(&core.hits); got != 0 {
		t.Fatalf("upstream hits = %d, want 0", got)
	}

	req, err = http.NewRequest(http.MethodGet, gateway.URL+"/v1/models", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("X-API-Key", "sk_live_unclassed")
	resp2, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp2.Body.Close()
	if resp2.StatusCode != http.StatusNoContent {
		t.Fatalf("unclassed route status = %d, want 204", resp2.StatusCode)
	}
}

func TestGatewayAllowsManagementKeyOnUnclassifiedRoute(t *testing.T) {
	ident := &identityStub{payload: `{"id":"23","auth_method":"api_key","api_key_id":"a1b2c3","key_class":"management","organization_id":7,"rbac_version":9}`}
	auth := ident.server(t)
	defer auth.Close()
	core := &upstreamStub{}
	upstream := core.server(t)
	defer upstream.Close()

	router, _ := testGatewayRouter(t, auth.URL, upstream.URL)
	gateway := httptest.NewServer(router)
	defer gateway.Close()

	req, err := http.NewRequest(http.MethodGet, gateway.URL+"/v1/models", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("X-API-Key", "sk_live_management")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("status = %d, want 204", resp.StatusCode)
	}
	if got := atomic.LoadInt32(&core.hits); got != 1 {
		t.Fatalf("upstream hits = %d, want 1", got)
	}
}

func TestEnforceKeyClassUnknownClassFailsClosed(t *testing.T) {
	ident := &identityStub{payload: `{"id":"23","auth_method":"api_key","api_key_id":"a1b2c3","key_class":"something-new","organization_id":7}`}
	auth := ident.server(t)
	defer auth.Close()
	core := &upstreamStub{}
	upstream := core.server(t)
	defer upstream.Close()

	router, _ := testGatewayRouter(t, auth.URL, upstream.URL)
	gateway := httptest.NewServer(router)
	defer gateway.Close()

	req, err := http.NewRequest(http.MethodPost, gateway.URL+"/v1/chat/completions", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("X-API-Key", "sk_live_weird")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", resp.StatusCode)
	}
	if got := atomic.LoadInt32(&core.hits); got != 0 {
		t.Fatalf("upstream hits = %d, want 0", got)
	}
}

func readBody(t *testing.T, resp *http.Response) string {
	t.Helper()
	var sb strings.Builder
	buf := make([]byte, 512)
	for {
		n, err := resp.Body.Read(buf)
		sb.Write(buf[:n])
		if err != nil {
			break
		}
	}
	return sb.String()
}
