package autosetup

import (
	"errors"
	"io"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"

	"tokevo/contract"
	"tokevo/contract/utils/platformerrors"
	"tokevo/core/internal/application/audit"
	"tokevo/core/internal/domain/content/capture"
	domain "tokevo/core/internal/domain/platform/autosetup"
	"tokevo/core/internal/responses"
)

type Handler struct {
	setup   *domain.Service
	audit   *audit.AdminAuditLogger
	capture *capture.Service
}

func NewHandler(setup *domain.Service, auditLogger *audit.AdminAuditLogger, captureSvc *capture.Service) *Handler {
	return &Handler{setup: setup, audit: auditLogger, capture: captureSvc}
}

type routingRequest struct {
	DryRun bool `json:"dry_run"`
}

func bind(c *gin.Context, into any) bool {
	if err := c.ShouldBindJSON(into); err != nil && !errors.Is(err, io.EOF) {
		responses.HandleErrorWithStatus(c, http.StatusBadRequest, platformerrors.NewError(c.Request.Context(), platformerrors.LayerHandler,
			platformerrors.ErrorTypeValidation, "invalid request body", err, "a6d0f3b8-51c7-4e29-9b64-70e2c81fd501"), "invalid request body")
		return false
	}
	return true
}

func (h *Handler) log(c *gin.Context, action, resource, id string, payload any) {
	entry := audit.AdminAuditEntry{Action: action, Resource: resource, ResourceID: id, Payload: payload,
		StatusCode: http.StatusOK, IPAddress: c.ClientIP(), UserAgent: c.Request.UserAgent()}
	if ar, ok := contract.AuthorizedRequestFromContext(c); ok {
		entry.AdminUserID, entry.AdminEmail = strconv.FormatInt(ar.Principal.ID, 10), ar.Principal.Email
	}
	h.audit.Log(c.Request.Context(), entry)
}

// Routing
// @Summary Set up fallback models from the catalog
// @Description Creates `tokevo/best` (strongest first) and `tokevo/fast` (cheapest first) from the live, priced chat models, and a first `tokevo/auto` policy when a classifier model exists. Whatever is already there is kept. Safe to repeat.
// @Tags Admin Setup API
// @Security BearerAuth
// @Accept json
// @Produce json
// @Param payload body routingRequest false "Set dry_run to see the result without saving"
// @Success 200 {object} domain.RoutingResult "What was added, kept or not possible"
// @Failure 403 {object} responses.ErrorResponse "admin.models.manage is required"
// @Router /v1/admin/models/routing-setup [post]
func (h *Handler) Routing(c *gin.Context) {
	var req routingRequest
	if !bind(c, &req) {
		return
	}
	result, err := h.setup.Routing(c.Request.Context(), req.DryRun)
	if err != nil {
		responses.HandleError(c, err, "failed to set up routing")
		return
	}
	if !req.DryRun {
		h.log(c, "setup.routing", "platform", "", result)
	}
	c.JSON(http.StatusOK, result)
}

// Insights
// @Summary Set up Insights for an organization
// @Description Tries the cheapest live chat models until one writes a summary, makes it the organization's internal model, and turns Insights on. Prompt summaries, which read what people type, turn on only when `summaries` is true. A writer already chosen is kept. Never turns anything off. Safe to repeat.
// @Tags Admin Setup API
// @Security BearerAuth
// @Accept json
// @Produce json
// @Param id path int true "Organization ID"
// @Param payload body domain.InsightsInput false "Options"
// @Success 200 {object} domain.InsightsResult "The writer and the features that are on"
// @Failure 403 {object} responses.ErrorResponse "admin.workspace.manage is required"
// @Failure 404 {object} responses.ErrorResponse "No such organization"
// @Router /v1/admin/organizations/{id}/insights-setup [post]
func (h *Handler) Insights(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 32)
	if err != nil || id == 0 {
		responses.HandleNewError(c, platformerrors.ErrorTypeValidation, "invalid organization id", "a6d0f3b8-51c7-4e29-9b64-70e2c81fd502")
		return
	}
	var req domain.InsightsInput
	if !bind(c, &req) {
		return
	}
	result, err := h.setup.Insights(c.Request.Context(), uint(id), req)
	if err != nil {
		responses.HandleError(c, err, "failed to set up insights")
		return
	}
	if !req.DryRun {
		h.capture.Invalidate(uint(id))
		h.log(c, "setup.insights", "organization", c.Param("id"), result)
	}
	c.JSON(http.StatusOK, result)
}
