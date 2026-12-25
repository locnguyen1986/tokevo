package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestIdentityRefusalsReachTheCallerUnchanged(t *testing.T) {
	for _, refusal := range []struct {
		code       string
		status     int
		retryAfter string
	}{
		{"sso_required", http.StatusForbidden, ""},
		{"ip_not_allowed", http.StatusForbidden, ""},
		{"sso_domain_mismatch", http.StatusForbidden, ""},
		{"org_provisioning_pending", http.StatusServiceUnavailable, "5"},
	} {
		auth := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			if refusal.retryAfter != "" {
				w.Header().Set("Retry-After", refusal.retryAfter)
			}
			w.WriteHeader(refusal.status)
			_, _ = w.Write([]byte(`{"error":"refused","code":"` + refusal.code + `"}`))
		}))
		upstream := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
			t.Error("a refused identity must not reach the upstream")
		}))
		router, _ := testGatewayRouterWithBilling(t, auth.URL, upstream.URL, upstream.URL)
		for _, target := range []struct{ method, path string }{
			{http.MethodPost, "/v1/me/bootstrap"},
			{http.MethodGet, "/v1/billing/credits"},
		} {
			req := httptest.NewRequest(target.method, target.path, http.NoBody)
			req.Header.Set("Authorization", "Bearer session")
			response := httptest.NewRecorder()
			router.ServeHTTP(response, req)
			if response.Code != refusal.status || response.Header().Get("Retry-After") != refusal.retryAfter ||
				!strings.Contains(response.Body.String(), `"code":"`+refusal.code+`"`) {
				t.Errorf("%s on %s: status=%d retry-after=%q body=%s", refusal.code, target.path,
					response.Code, response.Header().Get("Retry-After"), response.Body.String())
			}
		}
		upstream.Close()
		auth.Close()
	}
}

func TestTheCallersAddressReachesAuth(t *testing.T) {
	seen := map[string]string{}
	auth := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen[r.URL.Path] = r.Header.Get("X-Forwarded-For")
		_, _ = w.Write([]byte(`{"id":"7","auth_method":"api_key","key_class":"management","allowed":true,"organization_id":42}`))
	}))
	defer auth.Close()
	ingested := ""
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/v1/logs") {
			ingested = r.Header.Get("X-Forwarded-For")
		}
		_, _ = w.Write([]byte(`{}`))
	}))
	defer upstream.Close()
	router, _ := testGatewayRouterWithBilling(t, auth.URL, upstream.URL, upstream.URL)
	gateway := httptest.NewServer(router)
	defer gateway.Close()
	for _, target := range []struct{ method, path string }{
		{http.MethodGet, "/v1/admin/active-org/usage/analytics/summary"},
		{http.MethodPost, "/v1/metrics/task-1/v1/logs"},
	} {
		req, err := http.NewRequest(target.method, gateway.URL+target.path, http.NoBody)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer sk_live_x")
		req.Header.Set("X-Forwarded-For", "203.0.113.9")
		response, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = response.Body.Close()
	}
	for _, path := range []string{"/api/auth/identity", "/api/auth/authorize"} {
		if seen[path] != "127.0.0.1" {
			t.Errorf("%s was told %q, want the caller's address", path, seen[path])
		}
	}
	if first, _, _ := strings.Cut(ingested, ","); first != "127.0.0.1" {
		t.Errorf("telemetry was told %q, want the caller's address first", ingested)
	}
}
