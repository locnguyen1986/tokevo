package generation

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
		ScopeKind:       contract.ScopeOrg,
		ScopeSource:     contract.ScopeStatic,
	}
	mw := r.auth.RequireAuth()

	reg.Register(http.MethodGet, "/generation", policy, r.handler.GetGeneration, mw)
	reg.Register(http.MethodGet, "/generations", policy, r.handler.ListGenerations, mw)
}
