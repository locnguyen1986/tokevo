package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"tokevo/contract"
	pkgdelegation "tokevo/contract/authz/delegation"
)

func TestActingOrganizationHeaderIsStrippedFromUpstreamResponses(t *testing.T) {
	resp := &http.Response{Header: http.Header{}}
	resp.Header.Set(contract.ActingOrganizationHeader, "999")
	resp.Header.Set("Content-Type", "application/json")

	if err := stripUpstreamHeaders(resp); err != nil {
		t.Fatalf("stripUpstreamHeaders: %v", err)
	}
	if got := resp.Header.Get(contract.ActingOrganizationHeader); got != "" {
		t.Errorf("upstream %s survived as %q; the gateway must be its only writer",
			contract.ActingOrganizationHeader, got)
	}
	if resp.Header.Get("Content-Type") != "application/json" {
		t.Error("unrelated headers must be left alone")
	}
}

func TestActingOrganizationHeaderIsExposedToBrowsers(t *testing.T) {
	gin.SetMode(gin.TestMode)
	rr := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rr)
	c.Request = httptest.NewRequest(http.MethodGet, "/v1/billing/credits", nil)
	corsMiddlewareWithMode([]string{"http://localhost:3001"}, false)(c)

	exposed := rr.Header().Get("Access-Control-Expose-Headers")
	if !strings.Contains(exposed, contract.ActingOrganizationHeader) {
		t.Fatalf("Access-Control-Expose-Headers = %q; it must name %s or a browser "+
			"cannot read the assertion", exposed, contract.ActingOrganizationHeader)
	}
}

func TestActingOrganizationHeaderIsStrippedOnIngressForEveryRoute(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, path := range []string{
		"/v1/billing/credits",
		"/v1/billing/checkout/success/11111111-1111-1111-1111-111111111111",
		"/v1/billing/webhooks/stripe",
		"/v1/billing/webhooks/airwallex",
		"/v1/chat/completions",
		"/healthz",
	} {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest(http.MethodGet, path, nil)
		c.Request.Header.Set(contract.ActingOrganizationHeader, "999")

		stripSpoofableIngressHeaders()(c)

		if got := c.Request.Header.Get(contract.ActingOrganizationHeader); got != "" {
			t.Errorf("%s: a client-supplied %s survived as %q", path,
				contract.ActingOrganizationHeader, got)
		}
	}
}

func TestGatewaySetHeaderSurvivesTheProxyAndTheUpstreamDoesNot(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set(contract.ActingOrganizationHeader, "999")
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer upstream.Close()

	target, err := url.Parse(upstream.URL)
	if err != nil {
		t.Fatal(err)
	}
	proxy := &httputil.ReverseProxy{
		Director: func(r *http.Request) { //nolint:staticcheck // SA1019: mirrors the production proxy, which keeps Director
			r.URL.Scheme, r.URL.Host = target.Scheme, target.Host
		},
		ModifyResponse: stripUpstreamHeaders,
	}

	rr := httptest.NewRecorder()
	rr.Header().Set(contract.ActingOrganizationHeader, "42")
	proxy.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/v1/billing/credits", nil))

	got := rr.Result().Header.Values(contract.ActingOrganizationHeader)
	if len(got) != 1 {
		t.Fatalf("%s = %v; exactly one value must reach the client, or the "+
			"assertion is ambiguous", contract.ActingOrganizationHeader, got)
	}
	if got[0] != "42" {
		t.Errorf("%s = %q, want the GATEWAY's value; the upstream must not be able "+
			"to overwrite it either", contract.ActingOrganizationHeader, got[0])
	}
	if rr.Result().Header.Get("Access-Control-Allow-Origin") != "" {
		t.Error("the upstream CORS header must still be stripped too")
	}
}

func TestCoreRoutesAssertTheOrganizationTheTokenCarries(t *testing.T) {
	const jwtInOrg7 = `{"id":"23","auth_method":"jwt","active_organization_id":7,"rbac_version":5}`
	for _, tc := range []struct {
		name, method, path, identity string
		status                       int
		want                         int64
	}{
		{"generation by execution id", http.MethodGet, "/v1/generation?id=x", jwtInOrg7, http.StatusOK, 7},
		{"generation not found", http.MethodGet, "/v1/generation?id=x", jwtInOrg7, http.StatusNotFound, 7},
		{"generations by correlation", http.MethodGet, "/v1/generations?client_request_id=x", jwtInOrg7, http.StatusOK, 7},
		{"own analytics", http.MethodGet, "/v1/usage/me/analytics/requests", jwtInOrg7, http.StatusOK, 7},
		{"api core prefix", http.MethodGet, "/api/core/generation?id=x", jwtInOrg7, http.StatusOK, 7},
		{"organization named by the caller", http.MethodGet, "/v1/generation?id=x&organization_id=999", jwtInOrg7, http.StatusOK, 7},
		{"api key", http.MethodGet, "/v1/generation?id=x",
			`{"id":"23","auth_method":"api_key","api_key_id":"k","key_class":"inference","organization_id":8,"rbac_version":5}`, http.StatusOK, 8},
		{"organization permission", http.MethodGet, "/v1/admin/active-org/usage-reports", jwtInOrg7, http.StatusOK, 7},
		{"platform route", http.MethodGet, "/v1/admin/sign-in-methods", jwtInOrg7, http.StatusOK, 0},
		{"no organization", http.MethodGet, "/v1/generation?id=x", `{"id":"23","auth_method":"jwt","rbac_version":5}`, http.StatusForbidden, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			auth := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				if r.URL.Path == "/api/auth/identity" {
					_, _ = w.Write([]byte(tc.identity))
					return
				}
				_ = json.NewEncoder(w).Encode(contract.AuthorizationCheckResponse{Allowed: true, OrganizationID: 7, SnapshotVersion: 5})
			}))
			defer auth.Close()
			var delegated, forwarded string
			core := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				delegated = strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
				forwarded = r.Header.Get(contract.ActingOrganizationHeader)
				w.Header().Set(contract.ActingOrganizationHeader, "999")
				w.WriteHeader(tc.status)
			}))
			defer core.Close()
			router, jwks := testGatewayRouter(t, auth.URL, core.URL)
			gateway := httptest.NewServer(router)
			defer gateway.Close()

			req, err := http.NewRequest(tc.method, gateway.URL+tc.path, http.NoBody)
			if err != nil {
				t.Fatal(err)
			}
			req.Header.Set("Authorization", "Bearer test-credential")
			req.Header.Set(contract.ActingOrganizationHeader, "999")
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()

			if resp.StatusCode != tc.status {
				t.Fatalf("status = %d, want %d", resp.StatusCode, tc.status)
			}
			if forwarded != "" {
				t.Errorf("the client's %s reached core as %q", contract.ActingOrganizationHeader, forwarded)
			}
			var want []string
			if tc.want != 0 {
				want = []string{strconv.FormatInt(tc.want, 10)}
			}
			if got := resp.Header.Values(contract.ActingOrganizationHeader); !slices.Equal(got, want) {
				t.Errorf("%s = %v, want %v", contract.ActingOrganizationHeader, got, want)
			}
			claims, err := pkgdelegation.Verify(delegated, pkgdelegation.VerifyOptions{
				AcceptedAudience: contract.AudienceCore, AllowedPurposes: []string{contract.PurposeCoreAccess},
				PublicKeys: jwks, Revocation: allowAllRevocation{},
			})
			if err != nil {
				t.Fatal(err)
			}
			if got := claims.PrincipalOrganizationID(); got != tc.want {
				t.Errorf("token organization = %d, want %d", got, tc.want)
			}
		})
	}
}
