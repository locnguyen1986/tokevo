package inference

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"tokevo/core/internal/domain/routing/credentialsource"
)

// ADR-0005 VM-5: a 429 first moves to the credential source's next account of
// the same provider; the attempt is handed back for a virtual model's fallback
// only when the source declines to rotate.
func TestForwardPassthrough_RotatesCredentialsBeforeAbandoning(t *testing.T) {
	var keys []string
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		keys = append(keys, r.Header.Get("Authorization"))
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"type":"error","error":{"type":"rate_limit_error","message":"slow down"}}`))
	}))
	defer ts.Close()

	pooled := &credentialsource.Credential{Secret: "pool-b", Scheme: credentialsource.SchemeBearer, Source: credentialsource.SourcePool}
	rotations := 0
	var abandonAsked []int
	rec := httptest.NewRecorder()
	_, _, err := NewInferenceProvider(nil).ForwardPassthrough(context.Background(), rec, PassthroughRequest{
		Provider: newPassthroughProvider(ts.URL), Path: "/messages", Method: http.MethodPost, Body: []byte(`{}`),
		Credential: &credentialsource.Credential{Secret: "pool-a", Scheme: credentialsource.SchemeBearer, Source: credentialsource.SourcePool},
		RetryCredential: func(int, http.Header, string) (*credentialsource.Credential, bool) {
			rotations++
			if rotations == 1 {
				return pooled, true
			}
			return nil, false // the pool is exhausted
		},
		AbandonOnRejection: func(status int) bool {
			abandonAsked = append(abandonAsked, status)
			return true
		},
	})
	var abandoned *AbandonedError
	if !errors.As(err, &abandoned) || abandoned.Status != http.StatusTooManyRequests {
		t.Fatalf("want the exhausted pool's 429 handed back, got %v", err)
	}
	if len(keys) != 2 || keys[0] != "Bearer pool-a" || keys[1] != "Bearer pool-b" {
		t.Fatalf("both pooled accounts must be tried before falling back: %v", keys)
	}
	if len(abandonAsked) != 1 {
		t.Fatalf("abandon is asked once, after the pool declined: %v", abandonAsked)
	}
	if rec.Body.Len() != 0 {
		t.Fatalf("nothing may reach the client: %q", rec.Body.String())
	}
}

// A 503 is not a credential rejection: it is handed back at once.
func TestForwardPassthrough_AbandonsAServerErrorWithoutRotating(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer ts.Close()
	rotated := false
	_, _, err := NewInferenceProvider(nil).ForwardPassthrough(context.Background(), httptest.NewRecorder(), PassthroughRequest{
		Provider: newPassthroughProvider(ts.URL), Path: "/messages", Method: http.MethodPost, Body: []byte(`{}`),
		Credential: credentialsource.ProviderKey("k"),
		RetryCredential: func(int, http.Header, string) (*credentialsource.Credential, bool) {
			rotated = true
			return nil, false
		},
		AbandonOnRejection: func(int) bool { return true },
	})
	var abandoned *AbandonedError
	if !errors.As(err, &abandoned) || abandoned.Status != http.StatusServiceUnavailable || rotated {
		t.Fatalf("want 503 handed back without a rotation: err=%v rotated=%v", err, rotated)
	}
}
