package realtime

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

func (r *Route) Handler() *Handler { return r.handler }

func (r *Route) RegisterRouter(router gin.IRouter) {
	reg := contract.NewRegistrar(router.Group("/realtime"), nil, contract.ServiceCore, nil)
	policy := contract.RoutePolicy{
		AuthzKind:       contract.AuthzAuthOnly,
		TargetAuthzKind: contract.AuthzAuthOnly,
		ScopeKind:       contract.ScopeNone,
		ScopeSource:     contract.ScopeNotApplicable,
	}
	mw := r.authHandler.RequireAuth()
	reg.Register(http.MethodGet, "", policy, r.handler.Connect, mw)
	reg.Register(http.MethodPost, "/client_secrets", policy, r.handler.ClientSecrets, mw)
	reg.Register(http.MethodPost, "/calls", policy, r.handler.Calls, mw)
	reg.Register(http.MethodPost, "/calls/:callId/hangup", policy, r.handler.Hangup, mw)

	audio := contract.NewRegistrar(router.Group("/audio"), nil, contract.ServiceCore, nil)
	audio.Register(http.MethodPost, "/speech", policy, r.handler.Speech, mw)
}
