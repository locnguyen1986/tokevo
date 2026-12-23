package auth

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

// AUTH_CLOCK_SKEW widens both ends of a token's lifetime, and only by itself.
func TestValidatorsApplyTheClockSkew(t *testing.T) {
	signingKey := []byte(strings.Repeat("fixture-", 8))
	hs, err := NewJWTValidator(signingKey, "tokevo", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	idp := newFakeJWKS(t, "key-1")
	rs, err := NewKeycloakValidator(idp.URL, "tokevo", "", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	for _, test := range []struct {
		name          string
		expires, from time.Duration
		valid         bool
	}{
		{"just expired", -30 * time.Second, -time.Hour, true},
		{"long expired", -2 * time.Minute, -time.Hour, false},
		{"valid in a moment", time.Hour, 30 * time.Second, true},
		{"valid later", time.Hour, 2 * time.Minute, false},
	} {
		claims := jwt.MapClaims{"sub": "42", "iss": "tokevo", "type": "access",
			"exp": now.Add(test.expires).Unix(), "nbf": now.Add(test.from).Unix()}
		raw, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(signingKey)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := hs.Validate(context.Background(), raw); (err == nil) != test.valid {
			t.Errorf("%s: own token: %v", test.name, err)
		}
		if _, err := rs.Validate(context.Background(), idp.sign(t, "key-1", claims)); (err == nil) != test.valid {
			t.Errorf("%s: identity provider token: %v", test.name, err)
		}
	}
}

// Tokens with unknown key ids need no credentials to send, so a burst of them
// asks the identity provider once, and an answer that stays unknown is not asked
// for again at once.
func TestUnknownKeyIDsAskTheIdentityProviderOnce(t *testing.T) {
	idp := newFakeJWKS(t, "key-1")
	idp.down.Store(true)
	v, err := NewKeycloakValidator(idp.URL, "tokevo", "", 0)
	if err != nil {
		t.Fatal(err)
	}
	idp.down.Store(false)
	idp.hits.Store(0)
	claims := jwt.MapClaims{"sub": "42", "iss": "tokevo", "exp": time.Now().Add(time.Hour).Unix()}
	burst := func() (failed int64) {
		var failures atomic.Int64
		var wg sync.WaitGroup
		for range 20 {
			raw := idp.sign(t, "unknown", claims)
			wg.Go(func() {
				if _, err := v.Validate(context.Background(), raw); err != nil {
					failures.Add(1)
				}
			})
		}
		wg.Wait()
		return failures.Load()
	}

	burst() // within the pause after the failed fetch at start
	if n := idp.hits.Load(); n != 0 {
		t.Fatalf("%d requests right after a failure, want none", n)
	}
	rewind := func(d time.Duration) {
		v.mu.Lock()
		v.fetchedAt = v.fetchedAt.Add(-d)
		v.mu.Unlock()
	}
	rewind(jwksRetryInterval)
	if failed := burst(); failed != 20 {
		t.Fatalf("%d of 20 unknown keys refused", failed)
	}
	if n := idp.hits.Load(); n != 1 {
		t.Fatalf("%d requests for one burst, want 1", n)
	}
	if _, err := v.Validate(context.Background(), idp.sign(t, "key-1", claims)); err != nil {
		t.Fatalf("a known key: %v", err)
	}

	// A rotated key is found once the interval has passed.
	rewind(jwksRefreshInterval)
	idp.kid.Store("key-2")
	if _, err := v.Validate(context.Background(), idp.sign(t, "key-2", claims)); err != nil {
		t.Fatalf("a rotated key: %v", err)
	}
}

// fakeJWKS is an identity provider's key endpoint.
type fakeJWKS struct {
	*httptest.Server
	key  *rsa.PrivateKey
	kid  atomic.Value
	hits atomic.Int64
	down atomic.Bool
}

func newFakeJWKS(t *testing.T, kid string) *fakeJWKS {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	f := &fakeJWKS{key: key}
	f.kid.Store(kid)
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		f.hits.Add(1)
		if f.down.Load() {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		time.Sleep(20 * time.Millisecond) // long enough for a burst to overlap
		_ = json.NewEncoder(w).Encode(jwksResponse{Keys: []jwksKey{{
			Kid: f.kid.Load().(string), Kty: "RSA", Alg: "RS256", Use: "sig",
			N: base64.RawURLEncoding.EncodeToString(key.N.Bytes()),
			E: base64.RawURLEncoding.EncodeToString(big.NewInt(int64(key.E)).Bytes()),
		}}})
	}))
	t.Cleanup(f.Close)
	return f
}

func (f *fakeJWKS) sign(t *testing.T, kid string, claims jwt.MapClaims) string {
	t.Helper()
	token := jwt.NewWithClaims(jwt.SigningMethodRS256, claims)
	token.Header["kid"] = kid
	raw, err := token.SignedString(f.key)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}
