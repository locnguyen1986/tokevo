package media

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"tokevo/contract"
)

type MediaRoute struct {
	mediaHandler *MediaHandler
	authHandler  contract.AuthGate
}

func NewMediaRoute(
	mediaHandler *MediaHandler,
	authHandler contract.AuthGate,
) *MediaRoute {
	return &MediaRoute{
		mediaHandler: mediaHandler,
		authHandler:  authHandler,
	}
}

func (r *MediaRoute) RegisterRouter(router gin.IRouter) {
	policy := contract.RoutePolicy{
		AuthzKind:       contract.AuthzAuthOnly,
		TargetAuthzKind: contract.AuthzAuthOnly,
		ScopeKind:       contract.ScopeNone,
		ScopeSource:     contract.ScopeStatic,
	}
	mw := r.authHandler.RequireAuth()

	mediaReg := contract.NewRegistrar(router.Group("/media"), nil, contract.ServiceCore, nil)
	mediaReg.Register(http.MethodPost, "", policy, r.mediaHandler.Ingest, mw)
	mediaReg.Register(http.MethodPost, "/upload", policy, r.mediaHandler.DirectUpload, mw)
	mediaReg.Register(http.MethodGet, "/:mediaId", policy, r.mediaHandler.Proxy, mw)
	mediaReg.Register(http.MethodGet, "/:mediaId/metadata", policy, r.mediaHandler.GetMetadata, mw)
	mediaReg.Register(http.MethodGet, "/public/:mediaId", policy, r.mediaHandler.PublicServe, mw)

	filesReg := contract.NewRegistrar(router.Group("/files"), nil, contract.ServiceCore, nil)
	filesReg.Register(http.MethodPost, "", policy, r.mediaHandler.DirectUpload, mw)
	filesReg.Register(http.MethodGet, "/:mediaId", policy, r.mediaHandler.Proxy, mw)
}
