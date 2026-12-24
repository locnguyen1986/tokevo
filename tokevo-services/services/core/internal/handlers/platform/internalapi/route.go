package internalapi

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"tokevo/contract"
)

type Route struct {
	handler *Handler
}

func NewRoute(h *Handler) *Route {
	return &Route{handler: h}
}

// RegisterRouter mounts every internal endpoint under /v1/internal/.
//
// Each route registers via contract.Registrar with Service==ServiceCore
// + AuthzAuthOnly (the gateway-JWT is the auth; nothing else accepted).
// The handler-level RequireCoreAccessPurpose middleware enforces the
// purpose=core-access constraint of this prefix.
//
// @Tags internal
func (r *Route) RegisterRouter(router gin.IRouter) {
	group := router.Group("/internal")
	reg := contract.NewRegistrar(group, nil, contract.ServiceCore, nil)
	policy := contract.RoutePolicy{
		AuthzKind:       contract.AuthzAuthOnly,
		TargetAuthzKind: contract.AuthzAuthOnly,
		ScopeKind:       contract.ScopeNone,
		ScopeSource:     contract.ScopeNotApplicable,
	}
	guard := RequireCoreAccessPurpose()

	reg.Register(http.MethodGet, "/runtime-config/:service", policy, r.handler.RuntimeConfig, guard)
	reg.Register(http.MethodPost, "/environment-report", policy, r.handler.EnvironmentReport, guard)
}
