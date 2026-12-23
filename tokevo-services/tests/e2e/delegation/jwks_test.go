package delegation_test

import (
	"net/http"
	"testing"

	"github.com/locnguyen1986/tokevo/tests/e2e/internal/testclient"
)

func TestJWKSPublished(t *testing.T) {
	testclient.SkipIfNoAPI(t)
	resp, body := testclient.DoWithToken(t, http.MethodGet, "/.well-known/tokevo-authz-jwks.json", nil, "-")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("jwks doc want 200, got %d body=%s", resp.StatusCode, string(body))
	}
	doc := testclient.ParseJSON(t, body)
	keys, ok := doc["keys"].([]interface{})
	if !ok || len(keys) == 0 {
		t.Fatalf("expected at least one key in JWKS, body=%s", string(body))
	}
	first, ok := keys[0].(map[string]interface{})
	if !ok {
		t.Fatalf("first key not an object: %v", keys[0])
	}
	if first["kty"] != "OKP" || first["crv"] != "Ed25519" || first["alg"] != "EdDSA" {
		t.Fatalf("expected OKP/Ed25519/EdDSA, got %v", first)
	}
	if first["kid"] == "" || first["x"] == "" {
		t.Fatalf("kid and x must be non-empty: %v", first)
	}
}
