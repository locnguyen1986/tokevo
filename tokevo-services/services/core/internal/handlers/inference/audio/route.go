package audio

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"tokevo/contract"
)

type Route struct {
	handler     *Handler
	authHandler contract.AuthGate
}

func NewRoute(handler *Handler, authHandler contract.AuthGate) *Route {
	return &Route{handler: handler, authHandler: authHandler}
}

func (r *Route) RegisterRouter(router gin.IRouter) {
	reg := contract.NewRegistrar(router.Group("/audio"), nil, contract.ServiceCore, nil)
	policy := contract.RoutePolicy{
		AuthzKind:       contract.AuthzAuthOnly,
		TargetAuthzKind: contract.AuthzAuthOnly,
		ScopeKind:       contract.ScopeNone,
		ScopeSource:     contract.ScopeNotApplicable,
	}
	reg.Register(http.MethodPost, "/transcriptions", policy, r.handler.Transcribe, r.authHandler.RequireAuth())
}
