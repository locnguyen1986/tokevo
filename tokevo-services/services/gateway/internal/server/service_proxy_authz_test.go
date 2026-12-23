package server

import (
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/golang-jwt/jwt/v5"

	"tokevo/contract"
	pkgdelegation "tokevo/contract/authz/delegation"
)

const (
	testIdentityOrg      = int64(7)
	testIdentitySnapshot = int64(3)
)

type billingAuthStub struct {
	allow            bool
	authorizeStatus  int
	identityStatus   int
	identityGarbage  bool
	respOrg          int64
	respSnapshot     int64
	omitRespOrg      bool
	omitRespSnapshot bool

	mu             sync.Mutex
	authorizeCalls []contract.AuthorizationCheckRequest
	identityCalls  int
}

func (s *billingAuthStub) calls() []contract.AuthorizationCheckRequest {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]contract.AuthorizationCheckRequest(nil), s.authorizeCalls...)
}

func (s *billingAuthStub) identityHits() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.identityCalls
}

func (s *billingAuthStub) start(t *testing.T) string {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/api/auth/identity", func(w http.ResponseWriter, _ *http.Request) {
		s.mu.Lock()
		s.identityCalls++
		s.mu.Unlock()
		if s.identityStatus != 0 {
			http.Error(w, "invalid credential", s.identityStatus)
			return
		}
		if s.identityGarbage {
			w.Header().Set("Content-Type", "application/json")
			if _, err := w.Write([]byte(`{"id": <<not json>>`)); err != nil {
				t.Errorf("write garbage identity: %v", err)
			}
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(identityResponse{
			ID:             "42",
			Email:          "dev@tokevo.local",
			Subject:        "42",
			AuthMethod:     "jwt",
			OrganizationID: testIdentityOrg,
			RBACVersion:    testIdentitySnapshot,
		}); err != nil {
			t.Errorf("encode identity: %v", err)
		}
	})
	mux.HandleFunc("/api/auth/authorize", func(w http.ResponseWriter, r *http.Request) {
		var req contract.AuthorizationCheckRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Errorf("decode authorize request: %v", err)
		}
		s.mu.Lock()
		s.authorizeCalls = append(s.authorizeCalls, req)
		s.mu.Unlock()
		org, snapshot := s.respOrg, s.respSnapshot
		if org == 0 && !s.omitRespOrg {
			org = testIdentityOrg
		}
		if snapshot == 0 && !s.omitRespSnapshot {
			snapshot = testIdentitySnapshot
		}
		if s.omitRespOrg {
			org = 0
		}
		if s.omitRespSnapshot {
			snapshot = 0
		}
		w.Header().Set("Content-Type", "application/json")
		if s.authorizeStatus != 0 {
			w.WriteHeader(s.authorizeStatus)
		}
		if err := json.NewEncoder(w).Encode(contract.AuthorizationCheckResponse{
			Allowed:         s.allow,
			Permission:      req.Permission,
			OrganizationID:  org,
			SnapshotVersion: snapshot,
		}); err != nil {
			t.Errorf("encode authorize response: %v", err)
		}
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv.URL
}

type billingUpstream struct {
	mu     sync.Mutex
	hits   int
	header http.Header
	path   string
}

func (u *billingUpstream) start(t *testing.T) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u.mu.Lock()
		u.hits++
		u.header = r.Header.Clone()
		u.path = r.URL.Path
		u.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		if _, err := w.Write([]byte(`{"ok":true}`)); err != nil {
			t.Errorf("write upstream response: %v", err)
		}
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

func (u *billingUpstream) snapshot() (int, http.Header, string) {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.hits, u.header, u.path
}

func billingGateway(t *testing.T, auth *billingAuthStub, upstream *billingUpstream, mountBilling bool) string {
	t.Helper()
	authURL := auth.start(t)
	billingURL := upstream.start(t)
	if !mountBilling {
		billingURL = ""
	}
	router, _ := testGatewayRouterWithBilling(t, authURL, authURL, billingURL)
	gw := httptest.NewServer(router)
	t.Cleanup(gw.Close)
	return gw.URL
}

func callBilling(t *testing.T, gatewayURL, method, path string, withCredential bool) *http.Response {
	t.Helper()
	req, err := http.NewRequest(method, gatewayURL+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	if withCredential {
		req.Header.Set("Authorization", "Bearer caller-access-token")
		req.Header.Set("X-API-Key", "sk_live_caller")
		req.Header.Set("Cookie", "session=caller-session")
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("do %s %s: %v", method, path, err)
	}
	t.Cleanup(func() { _ = resp.Body.Close() })
	return resp
}

func parseForwardedClaims(t *testing.T, header http.Header) *pkgdelegation.Claims {
	t.Helper()
	auth := header.Get("Authorization")
	if !strings.HasPrefix(auth, "Bearer ") {
		t.Fatalf("forwarded Authorization = %q, want a Bearer token", auth)
	}
	claims := &pkgdelegation.Claims{}
	raw := strings.TrimPrefix(auth, "Bearer ")
	if _, _, err := jwt.NewParser(jwt.WithoutClaimsValidation()).ParseUnverified(raw, claims); err != nil {
		t.Fatalf("parse forwarded token: %v", err)
	}
	return claims
}

func TestBillingProxy_MintsBillingScopedToken(t *testing.T) {
	auth := &billingAuthStub{allow: true}
	upstream := &billingUpstream{}
	gw := billingGateway(t, auth, upstream, true)

	resp := callBilling(t, gw, http.MethodGet, "/v1/billing/ping", true) //nolint:bodyclose // callBilling closes the body in t.Cleanup
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	hits, header, path := upstream.snapshot()
	if hits != 1 {
		t.Fatalf("upstream hits = %d, want 1", hits)
	}
	if path != "/v1/billing/ping" {
		t.Errorf("forwarded path = %q, want /v1/billing/ping", path)
	}
	claims := parseForwardedClaims(t, header)
	if len(claims.Audience) != 1 || claims.Audience[0] != contract.AudienceBilling {
		t.Errorf("aud = %v, want [%s]", claims.Audience, contract.AudienceBilling)
	}
	if claims.TokevoDelegationPurpose != contract.PurposeBillingAccess {
		t.Errorf("purpose = %q, want %q", claims.TokevoDelegationPurpose, contract.PurposeBillingAccess)
	}
	if claims.Issuer != pkgdelegation.Issuer {
		t.Errorf("iss = %q, want %q", claims.Issuer, pkgdelegation.Issuer)
	}
	if claims.Subject != "42" {
		t.Errorf("sub = %q, want the resolved caller id", claims.Subject)
	}
	if claims.TokevoPrincipalOrganizationID != 7 {
		t.Errorf("org = %d, want 7", claims.TokevoPrincipalOrganizationID)
	}
}

func TestBillingProxy_StripsCallerCredentials(t *testing.T) {
	auth := &billingAuthStub{allow: true}
	upstream := &billingUpstream{}
	gw := billingGateway(t, auth, upstream, true)

	resp := callBilling(t, gw, http.MethodGet, "/v1/billing/ping", true) //nolint:bodyclose // callBilling closes the body in t.Cleanup
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	_, header, _ := upstream.snapshot()
	if got := header.Get("Authorization"); got == "Bearer caller-access-token" {
		t.Error("caller Authorization was forwarded verbatim")
	}
	if got := header.Get("X-API-Key"); got != "" {
		t.Errorf("X-API-Key forwarded = %q, want it stripped", got)
	}
	if got := header.Get("Cookie"); got != "" {
		t.Errorf("Cookie forwarded = %q, want it stripped", got)
	}
}

func TestBillingProxy_401WithoutCredential(t *testing.T) {
	auth := &billingAuthStub{allow: true}
	upstream := &billingUpstream{}
	gw := billingGateway(t, auth, upstream, true)

	resp := callBilling(t, gw, http.MethodGet, "/v1/billing/ping", false) //nolint:bodyclose // callBilling closes the body in t.Cleanup
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", resp.StatusCode)
	}
	if hits, _, _ := upstream.snapshot(); hits != 0 {
		t.Errorf("upstream hits = %d, want 0 — an anonymous request must never reach billing", hits)
	}
	if calls := auth.calls(); len(calls) != 0 {
		t.Errorf("authorize calls = %d, want 0", len(calls))
	}
}

func TestBillingProxy_403WhenAuthorizeDenies(t *testing.T) {
	auth := &billingAuthStub{allow: false, authorizeStatus: http.StatusForbidden}
	upstream := &billingUpstream{}
	gw := billingGateway(t, auth, upstream, true)

	resp := callBilling(t, gw, http.MethodGet, "/v1/billing/ping", true) //nolint:bodyclose // callBilling closes the body in t.Cleanup
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", resp.StatusCode)
	}
	if hits, _, _ := upstream.snapshot(); hits != 0 {
		t.Errorf("upstream hits = %d, want 0 — a denied request must never reach billing", hits)
	}
}

func TestBillingProxy_403WhenAuthorizeReturnsNotAllowed(t *testing.T) {
	auth := &billingAuthStub{allow: false}
	upstream := &billingUpstream{}
	gw := billingGateway(t, auth, upstream, true)

	resp := callBilling(t, gw, http.MethodGet, "/v1/billing/ping", true) //nolint:bodyclose // callBilling closes the body in t.Cleanup
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", resp.StatusCode)
	}
	if hits, _, _ := upstream.snapshot(); hits != 0 {
		t.Errorf("upstream hits = %d, want 0", hits)
	}
}

func TestBillingProxy_PermissionPerMethod(t *testing.T) {
	cases := []struct {
		method string
		want   string
	}{
		{http.MethodGet, "org.billing.view"},
		{http.MethodHead, "org.billing.view"},
		{http.MethodPost, "org.billing.manage"},
		{http.MethodPut, "org.billing.manage"},
		{http.MethodPatch, "org.billing.manage"},
		{http.MethodDelete, "org.billing.manage"},
	}
	for _, tc := range cases {
		t.Run(tc.method, func(t *testing.T) {
			auth := &billingAuthStub{allow: true}
			upstream := &billingUpstream{}
			gw := billingGateway(t, auth, upstream, true)

			resp := callBilling(t, gw, tc.method, "/v1/billing/ping", true) //nolint:bodyclose // callBilling closes the body in t.Cleanup
			if resp.StatusCode != http.StatusOK {
				t.Fatalf("status = %d, want 200", resp.StatusCode)
			}
			calls := auth.calls()
			if len(calls) != 1 {
				t.Fatalf("authorize calls = %d, want 1", len(calls))
			}
			if calls[0].Permission != tc.want {
				t.Errorf("permission = %q, want %q", calls[0].Permission, tc.want)
			}
			if calls[0].Service != contract.ServiceBilling {
				t.Errorf("service = %q, want %q", calls[0].Service, contract.ServiceBilling)
			}
			if calls[0].Scope.Kind != contract.ScopeOrg {
				t.Errorf("scope kind = %q, want %q", calls[0].Scope.Kind, contract.ScopeOrg)
			}
		})
	}
}

func TestBillingProxy_OptionsShortCircuits(t *testing.T) {
	auth := &billingAuthStub{allow: true}
	upstream := &billingUpstream{}
	gw := billingGateway(t, auth, upstream, true)

	resp := callBilling(t, gw, http.MethodOptions, "/v1/billing/ping", false) //nolint:bodyclose // callBilling closes the body in t.Cleanup
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("status = %d, want 204", resp.StatusCode)
	}
	hits, _, _ := upstream.snapshot()
	if hits != 0 || len(auth.calls()) != 0 {
		t.Errorf("preflight reached upstream(%d)/auth(%d)", hits, len(auth.calls()))
	}
}

func TestBillingProxy_NotMountedWithoutURL(t *testing.T) {
	auth := &billingAuthStub{allow: true}
	upstream := &billingUpstream{}
	gw := billingGateway(t, auth, upstream, false)

	callBilling(t, gw, http.MethodGet, "/v1/billing/ping", true) //nolint:bodyclose // callBilling closes the body in t.Cleanup
	if hits, _, _ := upstream.snapshot(); hits != 0 {
		t.Errorf("upstream hits = %d, want 0 — billing must not be mounted", hits)
	}
}

func TestBillingProxy_InvalidCredentialIs401BeforeAuthorize(t *testing.T) {
	auth := &billingAuthStub{allow: true, identityStatus: http.StatusUnauthorized}
	upstream := &billingUpstream{}
	gw := billingGateway(t, auth, upstream, true)

	resp := callBilling(t, gw, http.MethodGet, "/v1/billing/ping", true) //nolint:bodyclose // callBilling closes the body in t.Cleanup
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", resp.StatusCode)
	}
	if calls := auth.calls(); len(calls) != 0 {
		t.Errorf("authorize calls = %d, want 0 — an unidentifiable caller must never reach the authorize call", len(calls))
	}
	if hits, _, _ := upstream.snapshot(); hits != 0 {
		t.Errorf("upstream hits = %d, want 0", hits)
	}
}

func TestBillingProxy_AuthFailureIsDependencyFailureNot401(t *testing.T) {
	cases := []struct {
		name string
		auth *billingAuthStub
	}{
		{"auth 500", &billingAuthStub{allow: true, identityStatus: http.StatusInternalServerError}},
		{"auth 502", &billingAuthStub{allow: true, identityStatus: http.StatusBadGateway}},
		{"auth 503", &billingAuthStub{allow: true, identityStatus: http.StatusServiceUnavailable}},
		{"auth returns unparseable 200", &billingAuthStub{allow: true, identityGarbage: true}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			upstream := &billingUpstream{}
			gw := billingGateway(t, tc.auth, upstream, true)

			resp := callBilling(t, gw, http.MethodGet, "/v1/billing/ping", true) //nolint:bodyclose // callBilling closes the body in t.Cleanup
			if resp.StatusCode != http.StatusBadGateway {
				t.Fatalf("status = %d, want 502 — Auth failing is not the caller's credential being bad", resp.StatusCode)
			}
			if calls := tc.auth.calls(); len(calls) != 0 {
				t.Errorf("authorize calls = %d, want 0", len(calls))
			}
			if hits, _, _ := upstream.snapshot(); hits != 0 {
				t.Errorf("upstream hits = %d, want 0", hits)
			}
		})
	}
}

func TestBillingProxy_AuthUnreachableIsDependencyFailure(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	deadAuthURL := "http://" + listener.Addr().String()
	if err := listener.Close(); err != nil {
		t.Fatal(err)
	}

	upstream := &billingUpstream{}
	billingURL := upstream.start(t)
	router, _ := testGatewayRouterWithBilling(t, deadAuthURL, deadAuthURL, billingURL)
	gw := httptest.NewServer(router)
	t.Cleanup(gw.Close)

	resp := callBilling(t, gw.URL, http.MethodGet, "/v1/billing/ping", true) //nolint:bodyclose // callBilling closes the body in t.Cleanup
	if resp.StatusCode != http.StatusBadGateway {
		t.Fatalf("status = %d, want 502 for an unreachable Auth", resp.StatusCode)
	}
	if hits, _, _ := upstream.snapshot(); hits != 0 {
		t.Errorf("upstream hits = %d, want 0", hits)
	}
}

func TestBillingProxy_RejectedCredentialShapesAre401(t *testing.T) {
	for _, status := range []int{http.StatusBadRequest, http.StatusUnauthorized, http.StatusForbidden} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			auth := &billingAuthStub{allow: true, identityStatus: status}
			upstream := &billingUpstream{}
			gw := billingGateway(t, auth, upstream, true)

			resp := callBilling(t, gw, http.MethodGet, "/v1/billing/ping", true) //nolint:bodyclose // callBilling closes the body in t.Cleanup
			if resp.StatusCode != http.StatusUnauthorized {
				t.Fatalf("auth %d: gateway status = %d, want 401", status, resp.StatusCode)
			}
			if calls := auth.calls(); len(calls) != 0 {
				t.Errorf("authorize calls = %d, want 0", len(calls))
			}
			if hits, _, _ := upstream.snapshot(); hits != 0 {
				t.Errorf("upstream hits = %d, want 0", hits)
			}
		})
	}
}

func TestBillingProxy_ResolvesIdentityExactlyOnce(t *testing.T) {
	auth := &billingAuthStub{allow: true}
	upstream := &billingUpstream{}
	gw := billingGateway(t, auth, upstream, true)

	resp := callBilling(t, gw, http.MethodGet, "/v1/billing/ping", true) //nolint:bodyclose // callBilling closes the body in t.Cleanup
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	if got := auth.identityHits(); got != 1 {
		t.Fatalf("identity resolutions = %d, want exactly 1", got)
	}
}

func TestBillingProxy_AuthorizesResolvedOrganization(t *testing.T) {
	auth := &billingAuthStub{allow: true}
	upstream := &billingUpstream{}
	gw := billingGateway(t, auth, upstream, true)

	resp := callBilling(t, gw, http.MethodGet, "/v1/billing/ping", true) //nolint:bodyclose // callBilling closes the body in t.Cleanup
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	calls := auth.calls()
	if len(calls) != 1 {
		t.Fatalf("authorize calls = %d, want 1", len(calls))
	}
	if calls[0].OrganizationID != testIdentityOrg {
		t.Errorf("authorize organization = %d, want the resolved identity's %d", calls[0].OrganizationID, testIdentityOrg)
	}
	_, header, _ := upstream.snapshot()
	claims := parseForwardedClaims(t, header)
	if claims.TokevoPrincipalOrganizationID != testIdentityOrg {
		t.Errorf("token organization = %d, want %d", claims.TokevoPrincipalOrganizationID, testIdentityOrg)
	}
}

func TestBillingProxy_OrganizationMismatchFailsClosed(t *testing.T) {
	auth := &billingAuthStub{allow: true, respOrg: 999}
	upstream := &billingUpstream{}
	gw := billingGateway(t, auth, upstream, true)

	resp := callBilling(t, gw, http.MethodGet, "/v1/billing/ping", true) //nolint:bodyclose // callBilling closes the body in t.Cleanup
	if resp.StatusCode == http.StatusOK {
		t.Fatalf("status = 200, want a failure — org 999 was authorized but the token would say %d", testIdentityOrg)
	}
	if hits, _, _ := upstream.snapshot(); hits != 0 {
		t.Errorf("upstream hits = %d, want 0 — a mismatched decision must never be forwarded", hits)
	}
}

func TestBillingProxy_SnapshotMismatchFailsClosed(t *testing.T) {
	auth := &billingAuthStub{allow: true, respSnapshot: testIdentitySnapshot + 1}
	upstream := &billingUpstream{}
	gw := billingGateway(t, auth, upstream, true)

	resp := callBilling(t, gw, http.MethodGet, "/v1/billing/ping", true) //nolint:bodyclose // callBilling closes the body in t.Cleanup
	if resp.StatusCode == http.StatusOK {
		t.Fatalf("status = 200, want a failure on a snapshot mismatch")
	}
	if hits, _, _ := upstream.snapshot(); hits != 0 {
		t.Errorf("upstream hits = %d, want 0", hits)
	}
}

func TestBillingProxy_NoUpstreamHitOnAnyFailure(t *testing.T) {
	cases := []struct {
		name           string
		auth           *billingAuthStub
		withCredential bool
	}{
		{"no credential", &billingAuthStub{allow: true}, false},
		{"invalid credential", &billingAuthStub{allow: true, identityStatus: http.StatusUnauthorized}, true},
		{"identity unavailable", &billingAuthStub{allow: true, identityStatus: http.StatusBadGateway}, true},
		{"identity unparseable", &billingAuthStub{allow: true, identityGarbage: true}, true},
		{"authorize denies (403)", &billingAuthStub{allow: false, authorizeStatus: http.StatusForbidden}, true},
		{"authorize denies (200 + allowed=false)", &billingAuthStub{allow: false}, true},
		{"authorize errors (500)", &billingAuthStub{allow: false, authorizeStatus: http.StatusInternalServerError}, true},
		{"organization mismatch", &billingAuthStub{allow: true, respOrg: 999}, true},
		{"snapshot mismatch", &billingAuthStub{allow: true, respSnapshot: 99}, true},
		{"decision omits organization", &billingAuthStub{allow: true, omitRespOrg: true}, true},
		{"decision omits snapshot", &billingAuthStub{allow: true, omitRespSnapshot: true}, true},
		{"decision omits both", &billingAuthStub{allow: true, omitRespOrg: true, omitRespSnapshot: true}, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			upstream := &billingUpstream{}
			gw := billingGateway(t, tc.auth, upstream, true)

			resp := callBilling(t, gw, http.MethodGet, "/v1/billing/ping", tc.withCredential) //nolint:bodyclose // callBilling closes the body in t.Cleanup
			if resp.StatusCode == http.StatusOK {
				t.Fatalf("status = 200, want a failure")
			}
			if hits, _, _ := upstream.snapshot(); hits != 0 {
				t.Fatalf("upstream hits = %d, want 0", hits)
			}
		})
	}
}

func TestVerifyDecisionBinding(t *testing.T) {
	identity := identityResponse{ID: "42", OrganizationID: 7, RBACVersion: 3}
	orgScoped := contract.AuthorizationCheckRequest{
		Scope:      contract.ScopeRef{Kind: contract.ScopeOrg},
		Permission: "org.billing.view",
	}
	platformScoped := contract.AuthorizationCheckRequest{
		Scope:      contract.ScopeRef{Kind: contract.ScopePlatform},
		Permission: "admin.workspace.manage",
	}
	synthesized := contract.AuthorizationCheckRequest{Scope: contract.ScopeRef{Kind: contract.ScopeOrg}}

	cases := []struct {
		name      string
		identity  identityResponse
		req       contract.AuthorizationCheckRequest
		resp      contract.AuthorizationCheckResponse
		mintOrgID int64
		wantErr   bool
	}{
		{"agreeing org and snapshot", identity, orgScoped,
			contract.AuthorizationCheckResponse{OrganizationID: 7, SnapshotVersion: 3}, 7, false},
		{"org mismatch", identity, orgScoped,
			contract.AuthorizationCheckResponse{OrganizationID: 999, SnapshotVersion: 3}, 7, true},
		{"snapshot mismatch", identity, orgScoped,
			contract.AuthorizationCheckResponse{OrganizationID: 7, SnapshotVersion: 4}, 7, true},
		{"checked route: decision omits org", identity, orgScoped,
			contract.AuthorizationCheckResponse{SnapshotVersion: 3}, 7, true},
		{"checked route: decision omits snapshot", identity, orgScoped,
			contract.AuthorizationCheckResponse{OrganizationID: 7}, 7, true},
		{"checked route: decision omits both", identity, orgScoped,
			contract.AuthorizationCheckResponse{}, 7, true},
		{"checked route: token carries no org", identity, orgScoped,
			contract.AuthorizationCheckResponse{OrganizationID: 7, SnapshotVersion: 3}, 0, true},
		{"synthesized decision omits both", identity, synthesized,
			contract.AuthorizationCheckResponse{Allowed: true}, 7, false},
		{"platform scope ignores org", identity, platformScoped,
			contract.AuthorizationCheckResponse{OrganizationID: 7, SnapshotVersion: 3}, 0, false},
		{"identity omits snapshot", identityResponse{ID: "42", OrganizationID: 7}, orgScoped,
			contract.AuthorizationCheckResponse{OrganizationID: 7, SnapshotVersion: 9}, 7, false},
		{"no org anywhere", identityResponse{ID: "42", RBACVersion: 3}, orgScoped,
			contract.AuthorizationCheckResponse{SnapshotVersion: 3}, 0, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := verifyDecisionBinding(tc.identity, tc.req, tc.resp, tc.mintOrgID)
			if tc.wantErr {
				if err == nil {
					t.Fatal("expected a binding error")
				}
				if !errors.Is(err, errDecisionIdentityMismatch) {
					t.Fatalf("error %v does not wrap errDecisionIdentityMismatch", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
}
