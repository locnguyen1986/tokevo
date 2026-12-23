package responses

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"tokevo/contract"
)

type ResponseRoute struct {
	handler     *ResponseHandler
	authHandler contract.AuthGate
}

func NewResponseRoute(
	handler *ResponseHandler,
	authHandler contract.AuthGate,
) *ResponseRoute {
	return &ResponseRoute{
		handler:     handler,
		authHandler: authHandler,
	}
}

func (r *ResponseRoute) RegisterRouter(router gin.IRouter) {
	reg := contract.NewRegistrar(router.Group("/responses"), nil, contract.ServiceCore, nil)
	policy := contract.RoutePolicy{
		AuthzKind:       contract.AuthzAPIKeyOrJWT,
		TargetAuthzKind: contract.AuthzAPIKeyOrJWT,
		ScopeKind:       contract.ScopeNone,
		ScopeSource:     contract.ScopeNotApplicable,
		Frozen:          true,
	}
	mw := r.authHandler.RequireAuth()

	reg.Register(http.MethodPost, "", policy, r.handler.CreateResponse, mw)
	reg.Register(http.MethodGet, "", policy, WebSocketUpgradeRequired, mw)
	reg.Register(http.MethodGet, "/:response_id", policy, r.handler.GetResponse, mw)
	reg.Register(http.MethodDelete, "/:response_id", policy, r.handler.DeleteResponse, mw)
	reg.Register(http.MethodPost, "/:response_id/cancel", policy, r.handler.CancelResponse, mw)
	reg.Register(http.MethodGet, "/:response_id/input_items", policy, r.handler.ListInputItems, mw)
	reg.Register(http.MethodGet, "/:response_id/items", policy, r.handler.ListInputItems, mw)
}
