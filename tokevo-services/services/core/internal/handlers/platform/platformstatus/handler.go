package platformstatus

import (
	"context"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	domain "tokevo/core/internal/domain/platform/platformstatus"
)

const (
	adminMaxAge        = 15 * time.Second
	adminRefreshMaxAge = 2 * time.Second
	publicMaxAge       = 30 * time.Second
)

type Source interface {
	Snapshot(ctx context.Context, maxAge time.Duration) domain.Snapshot
}

type Handler struct {
	source Source
}

func NewHandler(source Source) *Handler {
	return &Handler{source: source}
}

// Admin godoc
// @Summary      Deployment status (platform)
// @Description  Every feature and integration of this deployment: whether it is enabled, configured and working, with the evidence behind each answer. Secrets are never included.
// @Tags         Platform status
// @Produce      json
// @Param        refresh  query  bool  false  "Collect a fresh snapshot instead of one up to 15 seconds old"
// @Success      200 {object} map[string]any
// @Router       /v1/admin/status [get]
func (h *Handler) Admin(ctx *gin.Context) {
	maxAge := adminMaxAge
	if ctx.Query("refresh") == "true" {
		maxAge = adminRefreshMaxAge
	}
	ctx.Header("Cache-Control", "no-store")
	ctx.JSON(http.StatusOK, h.source.Snapshot(ctx.Request.Context(), maxAge))
}

// Public godoc
// @Summary      Deployment status (public)
// @Description  Component-level status for a status page: overall state, environment and one line per component. Carries no settings, versions or check details. Always 200; read the status field.
// @Tags         Platform status
// @Produce      json
// @Success      200 {object} map[string]any
// @Router       /v1/status [get]
func (h *Handler) Public(ctx *gin.Context) {
	ctx.Header("Cache-Control", "public, max-age=30")
	ctx.JSON(http.StatusOK, domain.Public(h.source.Snapshot(ctx.Request.Context(), publicMaxAge)))
}
