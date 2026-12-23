package responses

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"

	"tokevo/contract"
)

type upgradeAuthGate struct{ ran *bool }

func (g upgradeAuthGate) RequireAuth() gin.HandlerFunc {
	return func(c *gin.Context) {
		*g.ran = true
		contract.SetAppUser(c, &contract.AppUser{ID: 7})
		c.Next()
	}
}

func (g upgradeAuthGate) WithAppUserAuthChain(handlers ...gin.HandlerFunc) []gin.HandlerFunc {
	return append([]gin.HandlerFunc{g.RequireAuth()}, handlers...)
}

func realResponsesEngine(t *testing.T) (*gin.Engine, *bool) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	ran := false
	engine := gin.New()
	engine.Use(func(c *gin.Context) {
		contract.SetAuthorizedRequest(c, contract.AuthorizedRequest{Principal: contract.Principal{
			ID: 7, OrgID: 42, Type: contract.PrincipalAPIKey, APIKeyID: "key_ws",
		}})
		c.Next()
	})
	NewResponseRoute(&ResponseHandler{}, upgradeAuthGate{ran: &ran}).RegisterRouter(engine.Group("/v1"))
	return engine, &ran
}

func codexUpgrade() *http.Request {
	req := httptest.NewRequest(http.MethodGet, "/v1/responses", nil)
	req.Header.Set("Connection", "Upgrade")
	req.Header.Set("Upgrade", "websocket")
	req.Header.Set("Sec-WebSocket-Version", "13")
	req.Header.Set("Sec-WebSocket-Key", "dGhlIHNhbXBsZSBub25jZQ==")
	req.Header.Set("Authorization", "Bearer sk_test_xxxxxxxxxxxx")
	return req
}

func TestResponsesWebSocketUpgrade_RealRegistrationAnswers426(t *testing.T) {
	engine, ran := realResponsesEngine(t)
	rec := httptest.NewRecorder()
	engine.ServeHTTP(rec, codexUpgrade())

	if rec.Code != http.StatusUpgradeRequired {
		t.Fatalf("upgrade answered %d, want 426: %s", rec.Code, rec.Body.String())
	}
	if !*ran {
		t.Fatal("the upgrade must pass the route's auth chain like every other frozen route")
	}
	var env ErrorResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatalf("426 body is not JSON: %v (%s)", err, rec.Body.String())
	}
	if env.Error.Code == nil || *env.Error.Code != websocketNotSupported || env.Error.Message == "" {
		t.Fatalf("426 body: %s", rec.Body.String())
	}
	if rec.Header().Get("Upgrade") != "" {
		t.Fatal("core must not offer an upgrade it does not serve")
	}

	for _, v := range []string{"WebSocket", "h2c, websocket"} {
		req := codexUpgrade()
		req.Header.Set("Upgrade", v)
		rec := httptest.NewRecorder()
		engine.ServeHTTP(rec, req)
		if rec.Code != http.StatusUpgradeRequired {
			t.Fatalf("Upgrade: %q answered %d, want 426", v, rec.Code)
		}
	}
}

func TestResponsesGET_NonUpgradeIsUnchanged(t *testing.T) {
	gin.SetMode(gin.TestMode)
	baseline := httptest.NewRecorder()
	gin.New().ServeHTTP(baseline, httptest.NewRequest(http.MethodGet, "/v1/responses", nil))

	engine, _ := realResponsesEngine(t)
	plain := httptest.NewRequest(http.MethodGet, "/v1/responses", nil)
	h2c := httptest.NewRequest(http.MethodGet, "/v1/responses", nil)
	h2c.Header.Set("Connection", "Upgrade")
	h2c.Header.Set("Upgrade", "h2c")
	for name, req := range map[string]*http.Request{"plain GET": plain, "h2c upgrade": h2c} {
		rec := httptest.NewRecorder()
		engine.ServeHTTP(rec, req)
		if rec.Code != baseline.Code || rec.Body.String() != baseline.Body.String() ||
			rec.Header().Get("Content-Type") != baseline.Header().Get("Content-Type") {
			t.Fatalf("%s: got %d %q (%s), want the unregistered answer %d %q (%s)", name,
				rec.Code, rec.Body.String(), rec.Header().Get("Content-Type"),
				baseline.Code, baseline.Body.String(), baseline.Header().Get("Content-Type"))
		}
	}
}

func TestResponsesGET_RegisteredAsFrozen(t *testing.T) {
	realResponsesEngine(t)
	var found bool
	for _, p := range contract.ProcessManifest() {
		if p.Method == http.MethodGet && p.Path == "/v1/responses" {
			found = true
			if !p.Frozen || p.AuthzKind != contract.AuthzAPIKeyOrJWT || p.TargetAuthzKind != contract.AuthzAPIKeyOrJWT {
				t.Fatalf("GET /v1/responses policy: %+v", p)
			}
		}
	}
	if !found {
		t.Fatal("GET /v1/responses is not in the route manifest")
	}
}
