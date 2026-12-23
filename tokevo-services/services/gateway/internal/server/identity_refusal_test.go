package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// A refusal Auth expressed with a code reaches the caller unchanged on every
// surface, core and billing alike.
func TestIdentityRefusalsReachTheCallerUnchanged(t *testing.T) {
	for _, refusal := range []struct {
		code       string
		status     int
		retryAfter string
	}{
		{"sso_required", http.StatusForbidden, ""},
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
