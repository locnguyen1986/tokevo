package serviceauth_test

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	pkgdelegation "tokevo/contract/authz/delegation"
	"tokevo/contract/serviceauth"
)

func b64(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }

// validJWKSDocument produces a JWKS document with one Ed25519 key and
// returns it as both the bytes and the parsed kid/pub.
func validJWKSDocument(t *testing.T) (string, string, ed25519.PublicKey) {
	t.Helper()
	pub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("genkey: %v", err)
	}
	kid := "k1"
	doc := fmt.Sprintf(`{"keys":[{"kid":%q,"kty":"OKP","crv":"Ed25519","alg":"EdDSA","use":"sig","x":%q}]}`, kid, b64(pub))
	return doc, kid, pub
}

func TestJWKSClient_PublicKey_HappyPath(t *testing.T) {
	doc, kid, pub := validJWKSDocument(t)
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(doc))
	}))
	defer ts.Close()

	c, err := serviceauth.NewJWKSClient(ts.URL, time.Minute, nil)
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	got, err := c.PublicKey(kid)
	if err != nil {
		t.Fatalf("public key: %v", err)
	}
	if !pub.Equal(got) {
		t.Fatalf("returned key does not match published key")
	}
}

func TestJWKSClient_PublicKey_SurfacesRefreshError(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "boom", http.StatusInternalServerError)
	}))
	defer ts.Close()

	c, err := serviceauth.NewJWKSClient(ts.URL, time.Minute, nil)
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	_, err = c.PublicKey("anything")
	if err == nil {
		t.Fatalf("expected error when JWKS endpoint returns 500")
	}
	if !errors.Is(err, pkgdelegation.ErrUnknownKey) {
		t.Fatalf("expected ErrUnknownKey wrap, got %v", err)
	}
	if !strings.Contains(err.Error(), "status 500") {
		t.Fatalf("expected underlying status 500 surfaced, got %v", err)
	}
}

func TestJWKSClient_Refresh_RejectsOversizeBody(t *testing.T) {
	// Serve >1 MiB of garbage to trigger the LimitReader cap.
	huge := strings.Repeat("x", (1<<20)+16)
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(huge))
	}))
	defer ts.Close()

	c, err := serviceauth.NewJWKSClient(ts.URL, time.Minute, nil)
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	if err := c.Refresh(t.Context()); err == nil {
		t.Fatalf("expected oversize body to be rejected")
	}
}

func TestJWKSClient_ConcurrentRefreshCoalesces(t *testing.T) {
	doc, _, _ := validJWKSDocument(t)
	var hits int32
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		atomic.AddInt32(&hits, 1)
		time.Sleep(20 * time.Millisecond) // slow enough to overlap callers
		_, _ = w.Write([]byte(doc))
	}))
	defer ts.Close()

	c, err := serviceauth.NewJWKSClient(ts.URL, time.Minute, nil)
	if err != nil {
		t.Fatalf("new: %v", err)
	}

	const goroutines = 20
	var wg sync.WaitGroup
	wg.Add(goroutines)
	for i := 0; i < goroutines; i++ {
		go func() {
			defer wg.Done()
			_ = c.Refresh(t.Context())
		}()
	}
	wg.Wait()

	// Without coalescing each goroutine would hit the server; with the
	// refreshMu serialization the first call populates the cache and the
	// rest short-circuit. We accept up to 2 hits to be robust against
	// scheduler races at the boundary of the time window.
	if got := atomic.LoadInt32(&hits); got > 2 {
		t.Fatalf("expected concurrent refreshes to coalesce (≤2 hits), got %d", got)
	}
}

func TestJWKSClient_RejectsEmptyKeySet(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"keys":[]}`))
	}))
	defer ts.Close()

	c, err := serviceauth.NewJWKSClient(ts.URL, time.Minute, nil)
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	if err := c.Refresh(t.Context()); err == nil {
		t.Fatalf("expected empty key set to be rejected")
	}
}

// rotatingGateway answers with the current kid's key and counts the requests.
type rotatingGateway struct {
	doc  string
	fail bool
	hits int
}

func (g *rotatingGateway) RoundTrip(*http.Request) (*http.Response, error) {
	g.hits++
	if g.fail {
		return nil, errors.New("connection refused")
	}
	return &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(g.doc))}, nil
}

func newRotatingGateway(t *testing.T) (*rotatingGateway, *serviceauth.JWKSClient) {
	t.Helper()
	doc, _, _ := validJWKSDocument(t)
	g := &rotatingGateway{doc: doc}
	c, err := serviceauth.NewJWKSClient("http://gateway.test/jwks", 5*time.Minute, &http.Client{Transport: g})
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Refresh(t.Context()); err != nil {
		t.Fatal(err)
	}
	return g, c
}

func TestJWKSClient_AcceptsANewSigningKeyWhileTheCacheIsFresh(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		g, c := newRotatingGateway(t)
		time.Sleep(10 * time.Second)
		g.doc = strings.ReplaceAll(g.doc, `"k1"`, `"k2"`)
		if _, err := c.PublicKey("k2"); err != nil {
			t.Fatalf("a key the gateway publishes was refused: %v", err)
		}
		if g.hits != 2 {
			t.Fatalf("fetches = %d, want 2", g.hits)
		}
	})
}

func TestJWKSClient_UnknownKidsCannotFloodTheGateway(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		g, c := newRotatingGateway(t)
		time.Sleep(10 * time.Second)
		for i := range 1000 {
			if _, err := c.PublicKey(fmt.Sprintf("junk-%d", i)); !errors.Is(err, pkgdelegation.ErrUnknownKey) {
				t.Fatalf("junk kid: %v", err)
			}
			time.Sleep(10 * time.Millisecond)
		}
		// Ten seconds of junk: at most one fetch a second, plus the first.
		if g.hits < 2 || g.hits > 12 {
			t.Fatalf("fetches = %d", g.hits)
		}
		if _, err := c.PublicKey("k1"); err != nil {
			t.Fatalf("a real key stopped working: %v", err)
		}
	})
}

func TestJWKSClient_ServesAKnownKeyThroughAGatewayOutage(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		g, c := newRotatingGateway(t)
		g.fail = true
		time.Sleep(6 * time.Minute)
		for range 100 {
			if _, err := c.PublicKey("k1"); err != nil {
				t.Fatalf("known key refused: %v", err)
			}
		}
		if g.hits != 2 {
			t.Fatalf("fetches = %d, want one retry", g.hits)
		}
		g.fail = false
		time.Sleep(time.Minute)
		if _, err := c.PublicKey("k1"); err != nil || g.hits != 3 {
			t.Fatalf("no recovery: %v, fetches %d", err, g.hits)
		}
	})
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
	client, err := serviceauth.NewJWKSClient(srv.URL, 0, nil)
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
