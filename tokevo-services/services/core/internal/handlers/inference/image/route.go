package image

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"tokevo/contract"
)

type ImageRoute struct {
	imageHandler *ImageHandler
	authHandler  contract.AuthGate
}

func NewImageRoute(
	imageHandler *ImageHandler,
	authHandler contract.AuthGate,
) *ImageRoute {
	return &ImageRoute{
		imageHandler: imageHandler,
		authHandler:  authHandler,
	}
}

func (r *ImageRoute) RegisterRouter(router gin.IRouter) {
	reg := contract.NewRegistrar(router.Group("/images"), nil, contract.ServiceCore, nil)
	policy := contract.RoutePolicy{
		AuthzKind:       contract.AuthzAuthOnly,
		TargetAuthzKind: contract.AuthzAuthOnly,
		ScopeKind:       contract.ScopeNone,
		ScopeSource:     contract.ScopeNotApplicable,
	}
	mw := r.authHandler.RequireAuth()
	reg.Register(http.MethodPost, "/generations", policy, r.imageHandler.Generate, mw)
	reg.Register(http.MethodPost, "/edits", policy, r.imageHandler.Edit, mw)
}
