package responses

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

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

func refusalRouteEngine(h *ResponseHandler, mw ...gin.HandlerFunc) *gin.Engine {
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
	NewResponseRoute(h, refusalAuthGate{}).RegisterRouter(v1)
	return engine
}

func serveRefusedResponse(t *testing.T, mw ...gin.HandlerFunc) *httptest.ResponseRecorder {
	t.Helper()
	fwd := &answeringForwarder{}
	h := &ResponseHandler{
		forwarder:  fwd,
		resolver:   &fakeResolver{pm: &domainmodel.ProviderModel{ID: 4, ModelPublicID: "openai/gpt-5.4", ProviderOriginalModelID: "gpt-5.4"}},
		routes:     &memRoutes{},
		creditGate: refusalgolden.RefusingGate(),
	}
	req := httptest.NewRequest(http.MethodPost, "/v1/responses",
		strings.NewReader(`{"model":"openai/gpt-5.4","max_output_tokens":16,"input":"hi"}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	refusalRouteEngine(h, mw...).ServeHTTP(rec, req)
	if fwd.got.Path != "" {
		t.Fatalf("a refused request reached the provider: %s", fwd.got.Path)
	}
	return rec
}

func TestCreateResponse_RefusalMatchesTheGoldenBody(t *testing.T) {
	rec := serveRefusedResponse(t)
	refusalgolden.Compare(t, refusalgolden.RouteResponses, "billing_principal_provisioning", rec)
}

func TestCreateResponse_DialectRefusalMatchesTheGoldenBody(t *testing.T) {
	rec := serveRefusedResponse(t, refusaldialect.Middleware(refusaldialect.Routes{Responses: true}))
	refusalgolden.Compare(t, refusalgolden.RouteResponses, "billing_principal_provisioning.dialect", rec)
}
