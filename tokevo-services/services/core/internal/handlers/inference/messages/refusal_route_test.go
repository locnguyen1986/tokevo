package messages

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/rs/zerolog"

	"tokevo/contract"
	domainmodel "tokevo/core/internal/domain/catalog/model"
	"tokevo/core/internal/handlers/inference/refusaldialect"
	"tokevo/core/internal/testhelpers/refusalgolden"
)

type refusalAuthGate struct{}

func (refusalAuthGate) RequireAuth() gin.HandlerFunc {
	return func(c *gin.Context) {
		contract.SetAppUser(c, &contract.AppUser{ID: 7})
		c.Next()
	}
}

func (g refusalAuthGate) WithAppUserAuthChain(handlers ...gin.HandlerFunc) []gin.HandlerFunc {
	return append([]gin.HandlerFunc{g.RequireAuth()}, handlers...)
}

func refusalEngine(h *MessagesHandler, mw ...gin.HandlerFunc) *gin.Engine {
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	engine.Use(func(c *gin.Context) {
		contract.SetAuthorizedRequest(c, contract.AuthorizedRequest{Principal: contract.Principal{
			ID: 7, OrgID: 42, Type: contract.PrincipalAPIKey, APIKeyID: "key_golden",
		}})
		c.Next()
	})
	v1 := engine.Group("/v1")
	v1.Use(mw...)
	NewMessagesRoute(h, refusalAuthGate{}, zerolog.Nop()).RegisterRouter(v1)
	return engine
}

func serveRefusedMessage(t *testing.T, mw ...gin.HandlerFunc) *httptest.ResponseRecorder {
	t.Helper()
	fwd := &recordingForwarder{}
	h := &MessagesHandler{
		forwarder: fwd,
		resolver: &fakeResolver{byModel: map[string]*domainmodel.ProviderModel{
			"anthropic/claude-x": {ID: 3, ModelPublicID: "anthropic/claude-x", ProviderOriginalModelID: "claude-x-20250901"},
		}},
		creditGate: refusalgolden.RefusingGate(),
	}
	req := httptest.NewRequest(http.MethodPost, "/v1/messages",
		strings.NewReader(`{"model":"anthropic/claude-x","max_tokens":16,"messages":[{"role":"user","content":"hi"}]}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	refusalEngine(h, mw...).ServeHTTP(rec, req)
	if fwd.got.Path != "" {
		t.Fatalf("a refused request reached the provider: %s", fwd.got.Path)
	}
	return rec
}

func TestCreateMessage_RefusalMatchesTheGoldenBody(t *testing.T) {
	rec := serveRefusedMessage(t)
	refusalgolden.Compare(t, refusalgolden.RouteMessages, "billing_principal_provisioning", rec)
}

func TestCreateMessage_DialectRefusalMatchesTheGoldenBody(t *testing.T) {
	rec := serveRefusedMessage(t, refusaldialect.Middleware(refusaldialect.Routes{Messages: true}))
	refusalgolden.Compare(t, refusalgolden.RouteMessages, "billing_principal_provisioning.dialect", rec)
}
