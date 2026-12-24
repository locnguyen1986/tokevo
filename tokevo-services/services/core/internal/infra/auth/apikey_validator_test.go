package auth

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

func TestAPIKeyValidatorValidKeyAndCache(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.URL.Path != "/api/auth/validate-api-key" || r.Method != http.MethodPost {
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"615","subject":"uuid-615","email":"ish@example.com","api_key_id":"key-1","api_key_source":"cli","is_system":false}`))
	}))
	defer srv.Close()

	v := NewAPIKeyValidator(srv.URL)
	info, ok, err := v.ValidateAPIKey(context.Background(), "sk_live_abc", "203.0.113.9")
	if err != nil || !ok {
		t.Fatalf("ok=%v err=%v, want valid", ok, err)
	}
	if info.UserID != "615" || info.KeyID != "key-1" {
		t.Fatalf("identity not mapped: %+v", info)
	}

	if _, ok, err := v.ValidateAPIKey(context.Background(), "sk_live_abc", "203.0.113.9"); err != nil || !ok {
		t.Fatalf("cached call: ok=%v err=%v", ok, err)
	}
	if hits.Load() != 1 {
		t.Fatalf("auth hits = %d, want 1 (cache miss leak)", hits.Load())
	}
}

func TestAPIKeyValidatorRejection(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer srv.Close()

	v := NewAPIKeyValidator(srv.URL)
	info, ok, err := v.ValidateAPIKey(context.Background(), "sk_live_bad", "203.0.113.9")
	if err != nil || ok || info != nil {
		t.Fatalf("want clean rejection, got info=%v ok=%v err=%v", info, ok, err)
	}
	if _, ok, err := v.ValidateAPIKey(context.Background(), "sk_live_bad", "203.0.113.9"); err != nil || ok {
		t.Fatalf("cached rejection: ok=%v err=%v", ok, err)
	}
	if hits.Load() != 1 {
		t.Fatalf("auth hits = %d, want 1", hits.Load())
	}
}

func TestAPIKeyValidatorServerErrorIsTransport(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
	}))
	defer srv.Close()

	v := NewAPIKeyValidator(srv.URL)
	if _, _, err := v.ValidateAPIKey(context.Background(), "sk_live_x", "203.0.113.9"); err == nil {
		t.Fatal("5xx must surface as an error so the caller answers a retryable 503")
	}
}

func TestAPIKeyValidatorMissingIDIsError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"email":"x@example.com"}`))
	}))
	defer srv.Close()

	v := NewAPIKeyValidator(srv.URL)
	if _, _, err := v.ValidateAPIKey(context.Background(), "sk_live_x", "203.0.113.9"); err == nil {
		t.Fatal("identity without principal id must not validate")
	}
}

func TestAPIKeyValidatorSendsTheCallerAndKeepsItsAnswersApart(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Forwarded-For") != "203.0.113.9" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		_, _ = w.Write([]byte(`{"id":"615","api_key_id":"key-1"}`))
	}))
	defer srv.Close()

	v := NewAPIKeyValidator(srv.URL)
	for _, step := range []struct {
		ip   string
		want bool
	}{{"203.0.113.9", true}, {"198.51.100.4", false}, {"203.0.113.9", true}, {"", false}} {
		if _, ok, err := v.ValidateAPIKey(context.Background(), "sk_live_abc", step.ip); err != nil || ok != step.want {
			t.Fatalf("%q: ok=%v err=%v, want %v", step.ip, ok, err, step.want)
		}
	}
}
