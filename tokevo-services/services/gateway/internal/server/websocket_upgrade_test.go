package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCoreProxy_RelaysA426WebSocketRefusal(t *testing.T) {
	var sawUpgrade, sawConnection string
	core := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sawUpgrade = r.Header.Get("Upgrade")
		sawConnection = r.Header.Get("Connection")
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusUpgradeRequired)
		_, _ = w.Write([]byte(`{"error":{"message":"no websocket","type":"invalid_request_error","param":null,"code":"websocket_not_supported"}}`))
	}))
	defer core.Close()

	p, err := newCoreProxy(Config{CoreURL: core.URL, AuthURL: "http://auth:8092"}.normalize(), testMinter(t))
	if err != nil {
		t.Fatalf("newCoreProxy: %v", err)
	}
	req := httptest.NewRequest(http.MethodGet, "/v1/responses", nil)
	req.Header.Set("Connection", "Upgrade")
	req.Header.Set("Upgrade", "websocket")
	req.Header.Set("Sec-WebSocket-Version", "13")
	req.Header.Set("Sec-WebSocket-Key", "dGhlIHNhbXBsZSBub25jZQ==")
	rec := httptest.NewRecorder()
	p.proxy.ServeHTTP(rec, req)

	if !strings.EqualFold(sawUpgrade, "websocket") || !strings.Contains(strings.ToLower(sawConnection), "upgrade") {
		t.Fatalf("core saw Upgrade=%q Connection=%q; the upgrade must survive the hop", sawUpgrade, sawConnection)
	}
	if rec.Code != http.StatusUpgradeRequired {
		t.Fatalf("client got %d, want core's 426: %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "websocket_not_supported") {
		t.Fatalf("426 body not relayed: %s", rec.Body.String())
	}
}
