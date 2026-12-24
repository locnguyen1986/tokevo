package server

import (
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"tokevo/contract"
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
