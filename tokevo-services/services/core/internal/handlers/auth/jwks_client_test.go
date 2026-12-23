package auth

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	pkgdelegation "tokevo/contract/authz/delegation"
)

func serveJWKS(t *testing.T, keys map[string]ed25519.PublicKey) (*httptest.Server, *int32) {
	t.Helper()
	var hits int32
	doc := jwksDocument{}
	for kid, key := range keys {
		doc.Keys = append(doc.Keys, jwksKey{
			Kid: kid,
			Kty: "OKP",
			Crv: "Ed25519",
			Alg: "EdDSA",
			Use: "sig",
			X:   base64.RawURLEncoding.EncodeToString(key),
		})
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&hits, 1)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(doc)
	}))
	return srv, &hits
}

func TestJWKSClient_FetchAndResolve(t *testing.T) {
	pub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("ed25519: %v", err)
	}
	srv, hits := serveJWKS(t, map[string]ed25519.PublicKey{"kid-1": pub})
	defer srv.Close()

	c, err := NewJWKSClient(srv.URL, time.Minute, nil)
	if err != nil {
		t.Fatalf("NewJWKSClient: %v", err)
	}
	got, err := c.PublicKey("kid-1")
	if err != nil {
		t.Fatalf("PublicKey: %v", err)
	}
	if string(got) != string(pub) {
		t.Fatalf("public key mismatch")
	}
	if atomic.LoadInt32(hits) != 1 {
		t.Fatalf("expected 1 fetch, got %d", atomic.LoadInt32(hits))
	}
	// Second call within refresh interval should be served from cache.
	if _, err := c.PublicKey("kid-1"); err != nil {
		t.Fatalf("PublicKey cached: %v", err)
	}
	if atomic.LoadInt32(hits) != 1 {
		t.Fatalf("expected 1 fetch (cached), got %d", atomic.LoadInt32(hits))
	}
}

func TestJWKSClient_UnknownKid(t *testing.T) {
	pub, _, _ := ed25519.GenerateKey(rand.Reader)
	srv, _ := serveJWKS(t, map[string]ed25519.PublicKey{"kid-1": pub})
	defer srv.Close()
	c, _ := NewJWKSClient(srv.URL, time.Minute, nil)
	if _, err := c.PublicKey("nope"); !errors.Is(err, pkgdelegation.ErrUnknownKey) {
		t.Fatalf("expected ErrUnknownKey, got %v", err)
	}
}

func TestJWKSClient_RefreshExplicit(t *testing.T) {
	pub, _, _ := ed25519.GenerateKey(rand.Reader)
	srv, hits := serveJWKS(t, map[string]ed25519.PublicKey{"kid-1": pub})
	defer srv.Close()
	c, _ := NewJWKSClient(srv.URL, time.Minute, nil)
	if err := c.Refresh(context.Background()); err != nil {
		t.Fatalf("Refresh: %v", err)
	}
	if atomic.LoadInt32(hits) != 1 {
		t.Fatalf("hits = %d", atomic.LoadInt32(hits))
	}
}

func TestJWKSClient_FetchFailureFailsClosed(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()
	c, _ := NewJWKSClient(srv.URL, time.Minute, nil)
	if _, err := c.PublicKey("any"); err == nil {
		t.Fatalf("expected error on 500 + empty cache")
	}
}

func TestJWKSClient_StaticKeyResolver(t *testing.T) {
	pub, _, _ := ed25519.GenerateKey(rand.Reader)
	r := NewStaticKeyResolver(map[string]ed25519.PublicKey{"kid-x": pub})
	got, err := r.PublicKey("kid-x")
	if err != nil {
		t.Fatalf("PublicKey: %v", err)
	}
	if string(got) != string(pub) {
		t.Fatalf("public key mismatch")
	}
	if _, err := r.PublicKey("nope"); !errors.Is(err, pkgdelegation.ErrUnknownKey) {
		t.Fatalf("expected ErrUnknownKey, got %v", err)
	}
}

func TestNewJWKSClient_Validation(t *testing.T) {
	if _, err := NewJWKSClient("", time.Minute, nil); err == nil {
		t.Fatalf("expected error on empty URL")
	}
}

// A gateway that cannot be reached must cost one waiting request at most, not
// one fetch per request.
func TestJWKSClient_FailedRefreshBacksOffAndServesTheCachedKey(t *testing.T) {
	pub, _, _ := ed25519.GenerateKey(rand.Reader)
	var hits int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		atomic.AddInt32(&hits, 1)
		w.WriteHeader(http.StatusBadGateway)
	}))
	defer srv.Close()
	c, _ := NewJWKSClient(srv.URL, time.Minute, nil)
	c.keys["kid-1"] = pub
	c.lastSync = time.Now().Add(-time.Hour)
	for range 5 {
		if _, err := c.PublicKey("kid-1"); err != nil {
			t.Fatalf("cached key: %v", err)
		}
	}
	for range 5 {
		if _, err := c.PublicKey("other"); !errors.Is(err, pkgdelegation.ErrUnknownKey) {
			t.Fatalf("unknown key: %v", err)
		}
	}
	if got := atomic.LoadInt32(&hits); got != 1 {
		t.Fatalf("%d fetches, want 1", got)
	}
}

func TestJWKSClient_StaleKeyIsServedWhileAnotherRequestRefreshes(t *testing.T) {
	pub, _, _ := ed25519.GenerateKey(rand.Reader)
	entered, release := make(chan struct{}), make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		close(entered)
		<-release
		w.WriteHeader(http.StatusBadGateway)
	}))
	defer srv.Close()
	c, _ := NewJWKSClient(srv.URL, time.Minute, nil)
	c.keys["kid-1"] = pub
	c.lastSync = time.Now().Add(-time.Hour)
	done := make(chan struct{})
	go func() { defer close(done); _, _ = c.PublicKey("kid-1") }()
	<-entered
	if _, err := c.PublicKey("kid-1"); err != nil { // would deadlock if it waited
		t.Fatalf("stale key: %v", err)
	}
	close(release)
	<-done
}

// A service can start before the gateway. Its first fetch fails, and the first
// request, moments later, must still be accepted.
func TestJWKSClient_AcceptsTheFirstRequestAfterAFailedStart(t *testing.T) {
	pub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	var up atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if !up.Load() {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		_, _ = fmt.Fprintf(w, `{"keys":[{"kid":"k1","kty":"OKP","crv":"Ed25519","alg":"EdDSA","x":%q}]}`, base64.RawURLEncoding.EncodeToString(pub))
	}))
	defer srv.Close()
	client, err := NewJWKSClient(srv.URL, 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := client.Refresh(context.Background()); err == nil {
		t.Fatal("the gateway is down, so the first fetch must fail")
	}
	up.Store(true)
	if _, err := client.PublicKey("k1"); err != nil {
		t.Fatalf("first request after the gateway came up: %v", err)
	}
}
