package httpapi

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func dispatchCtx(method, path string) (*gin.Context, *httptest.ResponseRecorder) {
	gin.SetMode(gin.TestMode)
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(method, path, strings.NewReader(""))
	return c, rec
}

func TestHandleSelfIdentityRoutes_Dispatch(t *testing.T) {
	authz := newAuthorizer("", false, nil)

	for _, tc := range []struct {
		name        string
		method      string
		path        string
		wantHandled bool
	}{
		{"authorize", http.MethodPost, "/api/auth/authorize", true},
		{"identity v1", http.MethodGet, "/v1/me/identity", true},
		{"identity api", http.MethodGet, "/api/auth/identity", true},
		{"list organizations", http.MethodGet, "/v1/me/organizations", true},
		{"set active organization", http.MethodPut, "/v1/me/active-organization", true},
		{"deprecated me redirect", http.MethodGet, "/auth/me", true},
		{"deprecated me redirect (api)", http.MethodGet, "/api/auth/me", true},
		{"validate api key", http.MethodPost, "/api/auth/validate-api-key", true},
		{"unknown path falls through", http.MethodGet, "/totally/unknown", false},
		{"identity wrong method falls through", http.MethodDelete, "/v1/me/identity", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, _ := dispatchCtx(tc.method, tc.path)
			if got := handleSelfIdentityRoutes(c, authz, nil); got != tc.wantHandled {
				t.Fatalf("handleSelfIdentityRoutes(%s %s) = %v, want %v", tc.method, tc.path, got, tc.wantHandled)
			}
		})
	}
}

func TestHandleSelfIdentityRoutes_IdentityFallsThroughToProxy(t *testing.T) {
	authz := newAuthorizer("", false, nil)
	noopProxy := gin.HandlerFunc(func(*gin.Context) {})

	for _, path := range []string{"/v1/me/identity", "/api/auth/validate-api-key"} {
		method := http.MethodGet
		if strings.Contains(path, "validate") {
			method = http.MethodPost
		}
		c, _ := dispatchCtx(method, path)
		if handleSelfIdentityRoutes(c, authz, noopProxy) {
			t.Fatalf("%s: expected fall-through (false) when a proxy is configured and identity declines", path)
		}
	}
}

func TestNewAuthProxy_DispatchAndFallthrough(t *testing.T) {
	proxy := newAuthProxy(authProxyDeps{authz: newAuthorizer("", false, nil)})

	t.Run("self route handled (deprecated me redirect)", func(t *testing.T) {
		c, rec := dispatchCtx(http.MethodGet, "/auth/me")
		proxy(c)
		if rec.Code != http.StatusPermanentRedirect {
			t.Fatalf("status = %d, want 308; body=%s", rec.Code, rec.Body.String())
		}
		if loc := rec.Header().Get("Location"); loc != "/v1/me/identity" {
			t.Fatalf("Location = %q, want /v1/me/identity", loc)
		}
	})

	t.Run("unknown path falls through to 404", func(t *testing.T) {
		c, rec := dispatchCtx(http.MethodGet, "/totally/unknown")
		proxy(c)
		if rec.Code != http.StatusNotFound {
			t.Fatalf("status = %d, want 404; body=%s", rec.Code, rec.Body.String())
		}
	})
}
