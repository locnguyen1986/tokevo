package responses

import (
	"context"
	"net/http"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	domainmodel "tokevo/core/internal/domain/catalog/model"
	"tokevo/core/internal/domain/routing/modelrouter"
	"tokevo/core/internal/domain/routing/orgcredential"
	"tokevo/core/internal/domain/routing/responseroute"
	"tokevo/core/internal/infra/inference"
)

// A stored response stays with the organization that created it: the same
// person acting for another organization gets the answer for an unknown id, and
// neither the platform's nor the organization's key is used.
func TestIDRoutes_AnotherOrganizationOfTheSamePersonIs404(t *testing.T) {
	gin.SetMode(gin.TestMode)
	cred, created, current := int64(5), uint(41), uint(42)
	key := &orgcredential.Route{CredentialID: cred, CredentialPublicID: "opc_x", Kind: orgcredential.KindOpenAI,
		OrganizationID: created, Endpoint: orgcredential.Endpoint{BaseURL: "https://api.openai.com/v1"}}
	routes := &memRoutes{rows: map[string]responseroute.Route{
		routeKey("resp_platform", 7): {ResponseID: "resp_platform", ProviderID: openAI.ID, OrganizationID: &created, UserID: 7},
		routeKey("resp_key", 7):      {ResponseID: "resp_key", OrgCredentialID: &cred, OrganizationID: &created, UserID: 7},
		routeKey("resp_mine", 7):     {ResponseID: "resp_mine", ProviderID: openAI.ID, OrganizationID: &current, UserID: 7},
	}}
	for id, want := range map[string]int{"resp_platform": 404, "resp_key": 404, "resp_mine": 200} {
		for _, call := range []func(*ResponseHandler, *gin.Context){
			(*ResponseHandler).GetResponse, (*ResponseHandler).DeleteResponse, (*ResponseHandler).CancelResponse, (*ResponseHandler).ListInputItems,
		} {
			fwd := &answeringForwarder{}
			h := &ResponseHandler{forwarder: fwd, providers: fakeProviders{}, routes: routes, byok: keyRouter{route: key}}
			c, rec := newCtx(http.MethodGet, "/v1/responses/"+id, "")
			c.Params = gin.Params{{Key: "response_id", Value: id}}
			call(h, c)
			require.Equal(t, want, rec.Code, id)
			require.Equal(t, want == 200, fwd.got.Provider != nil, id)
		}
	}
}

// Nor does it steer where a new request goes.
func TestCreateResponse_AnotherOrganizationsResponseIsNoContinuation(t *testing.T) {
	gin.SetMode(gin.TestMode)
	created := uint(41)
	routes := &memRoutes{rows: map[string]responseroute.Route{
		routeKey("resp_1", 7): {ResponseID: "resp_1", ProviderID: 11, OrganizationID: &created, UserID: 7, ModelPublicID: "openai/gpt"},
	}}
	var got modelrouter.Request
	h := &ResponseHandler{
		forwarder:   &answeringForwarder{},
		resolver:    &fakeResolver{pm: &domainmodel.ProviderModel{ID: 4, ModelPublicID: "openai/gpt", ProviderOriginalModelID: "gpt"}},
		routes:      routes,
		modelRouter: stubRouter{got: &got, decision: &modelrouter.Decision{Requested: modelrouter.VirtualModelID, Model: "openai/gpt"}},
	}
	c, rec := newCtx(http.MethodPost, "/v1/responses", `{"model":"tokevo/auto","previous_response_id":"resp_1","input":"x"}`)
	h.CreateResponse(c)
	require.Equal(t, http.StatusOK, rec.Code)
	require.Nil(t, got.Continuation)
}

// disconnectingForwarder is a client that goes away while the provider answers.
type disconnectingForwarder struct {
	answeringForwarder
	disconnect context.CancelFunc
}

func (d *disconnectingForwarder) ForwardPassthrough(ctx context.Context, w http.ResponseWriter, req inference.PassthroughRequest) (int, *inference.PassthroughUsage, error) {
	d.disconnect()
	return d.answeringForwarder.ForwardPassthrough(ctx, w, req)
}

// The provider keeps the response after a disconnect, so its route is kept too.
func TestCreateResponse_ADisconnectKeepsTheRoute(t *testing.T) {
	gin.SetMode(gin.TestMode)
	c, _ := newCtx(http.MethodPost, "/v1/responses", `{"model":"openai/gpt","input":"hi","store":true}`)
	ctx, cancel := context.WithCancel(c.Request.Context())
	defer cancel()
	c.Request = c.Request.WithContext(ctx)
	routes := &memRoutes{}
	h := &ResponseHandler{
		forwarder: &disconnectingForwarder{answeringForwarder{responseID: "resp_1"}, cancel},
		resolver:  &fakeResolver{pm: &domainmodel.ProviderModel{ID: 1, ModelPublicID: "openai/gpt", ProviderOriginalModelID: "gpt"}},
		providers: fakeProviders{}, routes: routes,
	}
	h.CreateResponse(c)
	require.Error(t, ctx.Err())
	require.Contains(t, routes.rows, routeKey("resp_1", 7))

	h.rememberOrgKey(ctx, &inference.PassthroughUsage{ResponseID: "resp_2"}, 5, "openai/gpt", 7, nil)
	require.Contains(t, routes.rows, routeKey("resp_2", 7))
}
