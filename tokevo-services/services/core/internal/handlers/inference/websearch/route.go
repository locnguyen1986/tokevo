package websearch

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"tokevo/contract"
)

type Route struct {
	handler *Handler
	auth    contract.AuthGate
}

func NewRoute(handler *Handler, auth contract.AuthGate) *Route {
	return &Route{handler: handler, auth: auth}
}

func (r *Route) RegisterRouter(router gin.IRouter) {
	reg := contract.NewRegistrar(router, nil, contract.ServiceCore, nil)
	policy := contract.RoutePolicy{
		AuthzKind:       contract.AuthzAuthOnly,
		TargetAuthzKind: contract.AuthzAuthOnly,
		ScopeKind:       contract.ScopeNone,
		ScopeSource:     contract.ScopeNotApplicable,
	}
	mw := r.auth.RequireAuth()
	reg.Register(http.MethodPost, "/web_search", policy, r.handler.Search, mw)
	reg.Register(http.MethodPost, "/web_fetch", policy, r.handler.Fetch, mw)
}
