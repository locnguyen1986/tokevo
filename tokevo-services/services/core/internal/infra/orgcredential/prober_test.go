package orgcredential

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	domain "tokevo/core/internal/domain/routing/orgcredential"
)

func TestCheckModelEscapesTheUpstreamID(t *testing.T) {
	var gotPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.EscapedPath()
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()
	ep := domain.Endpoint{Kind: domain.KindOpenAI, BaseURL: srv.URL + "/v1"}
	NewProber().CheckModel(context.Background(), ep, "sk-test", nil, "../admin?x=1")
	if gotPath != "/v1/models/..%2Fadmin%3Fx=1" {
		t.Fatalf("an owner-supplied id must stay one path segment under /models: %q", gotPath)
	}
}

func TestProbesCarryTheKeysUpstreamHeaders(t *testing.T) {
	var got []http.Header
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = append(got, r.Header.Clone())
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"data":[{"id":"claude-sonnet-5"}]}`))
	}))
	defer srv.Close()
	ep := domain.Endpoint{Kind: domain.KindAnthropic, BaseURL: srv.URL + "/v1"}
	headers := map[string]string{"Anthropic-Workspace-Id": "wrkspc_123", "Anthropic-Version": "2024-01-01"}
	if res := NewProber().ListModels(context.Background(), ep, "sk-ant-test", headers); !res.OK {
		t.Fatalf("listing: %+v", res)
	}
	NewProber().CheckModel(context.Background(), ep, "sk-ant-test", headers, "claude-sonnet-5")
	if len(got) != 2 {
		t.Fatalf("want two probes, got %d", len(got))
	}
	for i, h := range got {
		if h.Get("Anthropic-Workspace-Id") != "wrkspc_123" {
			t.Fatalf("probe %d lost the workspace header: %v", i, h)
		}
		if h.Get("Anthropic-Version") != "2024-01-01" {
			t.Fatalf("probe %d: a configured Anthropic-Version replaces the default: %v", i, h)
		}
		if h.Get("X-Api-Key") != "sk-ant-test" {
			t.Fatalf("probe %d lost the key: %v", i, h)
		}
	}
}

func TestAStoredAuthHeaderNeverReplacesTheKey(t *testing.T) {
	var got http.Header
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.Header.Clone()
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"data":[]}`))
	}))
	defer srv.Close()
	ep := domain.Endpoint{Kind: domain.KindOpenAI, BaseURL: srv.URL + "/v1"}
	// Validation refuses these names; a row that somehow holds one still
	// cannot reach the wire.
	NewProber().ListModels(context.Background(), ep, "sk-real", map[string]string{"Authorization": "Bearer sk-other"})
	if got.Get("Authorization") != "Bearer sk-real" {
		t.Fatalf("the key's own Authorization must win: %q", got.Get("Authorization"))
	}
}
