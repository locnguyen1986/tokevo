package server

import (
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

func TestGatewayAnonymousRequestTo401Path(t *testing.T) {
	var coreHit int32
	core := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		atomic.AddInt32(&coreHit, 1)
		w.WriteHeader(http.StatusOK)
	}))
	defer core.Close()

	router, _ := testGatewayRouter(t, core.URL, core.URL)
	gw := httptest.NewServer(router)
	defer gw.Close()

	req, _ := http.NewRequest(http.MethodGet, gw.URL+"/v1/pm/teams/tokevo-jan", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("do: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("anonymous gated path must 401, got %d", resp.StatusCode)
	}
	if atomic.LoadInt32(&coreHit) != 0 {
		t.Fatalf("core must NOT be reached on unauth; hits = %d", coreHit)
	}
}

func TestGatewayAuthIdentityFailureReturns401(t *testing.T) {
	auth := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
	}))
	defer auth.Close()

	var adsHit int32
	ads := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		atomic.AddInt32(&adsHit, 1)
		w.WriteHeader(http.StatusAccepted)
	}))
	defer ads.Close()

	router, _ := testGatewayRouterWithADS(t, auth.URL, auth.URL, ads.URL)
	gw := httptest.NewServer(router)
	defer gw.Close()

	req, _ := http.NewRequest(http.MethodGet, gw.URL+"/api/agent-delegations/status/exec_x", nil)
	req.Header.Set("Authorization", "Bearer broken-token")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("do: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("Auth-identity-failure path must 401, got %d", resp.StatusCode)
	}
	if atomic.LoadInt32(&adsHit) != 0 {
		t.Fatalf("the upstream must NOT be reached when Auth identity check fails; hits = %d", adsHit)
	}
}
