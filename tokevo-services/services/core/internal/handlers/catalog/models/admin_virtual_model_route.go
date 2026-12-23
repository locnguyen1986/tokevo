package models

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"tokevo/contract"
	"tokevo/contract/utils/platformerrors"
	domainmodel "tokevo/core/internal/domain/catalog/model"
	requestmodels "tokevo/core/internal/requests/models"
	"tokevo/core/internal/responses"
	modelresponses "tokevo/core/internal/responses/model"
)

// registerVirtualModelRoutes mounts /v1/admin/models/virtual (ADR-0005) under
// the admin model surface's platform-scope policy. The id is a wildcard
// because virtual model ids contain '/'.
func (route *AdminModelRoute) registerVirtualModelRoutes(reg *contract.Registrar, policy contract.RoutePolicy) {
	vReg := reg.Group("virtual")
	vReg.Register(http.MethodGet, "", policy, route.ListVirtualModels)
	vReg.Register(http.MethodPost, "", policy, route.CreateVirtualModel)
	vReg.Register(http.MethodGet, "/*virtualModelId", policy, route.GetVirtualModel)
	vReg.Register(http.MethodPut, "/*virtualModelId", policy, route.UpdateVirtualModel)
	vReg.Register(http.MethodDelete, "/*virtualModelId", policy, route.DeleteVirtualModel)
}

func virtualModelIDParam(reqCtx *gin.Context) string {
	return strings.TrimSpace(strings.TrimPrefix(reqCtx.Param("virtualModelId"), "/"))
}

func (route *AdminModelRoute) virtualModelsConfigured(reqCtx *gin.Context) bool {
	if route.virtualModelService == nil {
		responses.HandleNewError(reqCtx, platformerrors.ErrorTypeInternal, "virtual models are not configured", "7b4e1c90-2a6d-4f3e-9c58-1d0b8e7a6f01")
		return false
	}
	return true
}

func virtualModelInputOf(req requestmodels.VirtualModelRequest) domainmodel.VirtualModelInput {
	return domainmodel.VirtualModelInput{
		PublicID:    req.ID,
		DisplayName: req.DisplayName,
		Description: req.Description,
		Enabled:     req.Enabled,
		Candidates:  req.Candidates,
		FallbackOn:  req.FallbackOn,
		MaxAttempts: req.MaxAttempts,
	}
}

func bindVirtualModelRequest(reqCtx *gin.Context) (requestmodels.VirtualModelRequest, bool) {
	var request requestmodels.VirtualModelRequest
	if err := reqCtx.ShouldBindJSON(&request); err != nil {
		responses.HandleErrorWithStatus(reqCtx, http.StatusBadRequest, platformerrors.NewError(reqCtx.Request.Context(), platformerrors.LayerHandler, platformerrors.ErrorTypeValidation,
			"Invalid request body", err, "7b4e1c90-2a6d-4f3e-9c58-1d0b8e7a6f02"), "Invalid request body")
		return request, false
	}
	return request, true
}

// ListVirtualModels
// @Summary List virtual models
// @Description Lists every virtual model: a model id that names an ordered chain of catalog models, served with fallback down the chain (ADR-0005).
// @Tags Admin Model API
// @Security BearerAuth
// @Produce json
// @Success 200 {object} modelresponses.VirtualModelListResponse "Virtual models"
// @Failure 500 {object} responses.ErrorResponse "Internal server error"
// @Router /v1/admin/models/virtual [get]
func (route *AdminModelRoute) ListVirtualModels(reqCtx *gin.Context) {
	if route.virtualModelService == nil {
		reqCtx.JSON(http.StatusOK, modelresponses.BuildVirtualModelListResponse(nil))
		return
	}
	list, err := route.virtualModelService.List(reqCtx.Request.Context())
	if err != nil {
		responses.HandleError(reqCtx, err, "Failed to list virtual models")
		return
	}
	reqCtx.JSON(http.StatusOK, modelresponses.BuildVirtualModelListResponse(list))
}

// CreateVirtualModel
// @Summary Create a virtual model
// @Description Creates a virtual model. Candidates are catalog model ids in fallback order; fallback_on defaults to 429, 500, 502, 503, 504 and 529; max_attempts defaults to the chain length.
// @Tags Admin Model API
// @Security BearerAuth
// @Accept json
// @Produce json
// @Param payload body requestmodels.VirtualModelRequest true "Virtual model"
// @Success 201 {object} modelresponses.VirtualModelResponse "Created virtual model"
// @Failure 400 {object} responses.ErrorResponse "Invalid virtual model"
// @Failure 409 {object} responses.ErrorResponse "The id collides with a model, an alias or another virtual model"
// @Failure 500 {object} responses.ErrorResponse "Internal server error"
// @Router /v1/admin/models/virtual [post]
func (route *AdminModelRoute) CreateVirtualModel(reqCtx *gin.Context) {
	if !route.virtualModelsConfigured(reqCtx) {
		return
	}
	request, ok := bindVirtualModelRequest(reqCtx)
	if !ok {
		return
	}
	vm, err := route.virtualModelService.Create(reqCtx.Request.Context(), virtualModelInputOf(request))
	if err != nil {
		responses.HandleError(reqCtx, err, "Failed to create virtual model")
		return
	}
	reqCtx.JSON(http.StatusCreated, modelresponses.BuildVirtualModelResponse(vm))
}

// GetVirtualModel
// @Summary Get a virtual model
// @Tags Admin Model API
// @Security BearerAuth
// @Produce json
// @Param virtual_model_id path string true "Virtual model id (contains a slash)"
// @Success 200 {object} modelresponses.VirtualModelResponse "Virtual model"
// @Failure 404 {object} responses.ErrorResponse "Not found"
// @Router /v1/admin/models/virtual/{virtual_model_id} [get]
func (route *AdminModelRoute) GetVirtualModel(reqCtx *gin.Context) {
	if !route.virtualModelsConfigured(reqCtx) {
		return
	}
	vm, err := route.virtualModelService.Get(reqCtx.Request.Context(), virtualModelIDParam(reqCtx))
	if err != nil {
		responses.HandleError(reqCtx, err, "Failed to load virtual model")
		return
	}
	reqCtx.JSON(http.StatusOK, modelresponses.BuildVirtualModelResponse(vm))
}

// UpdateVirtualModel
// @Summary Replace a virtual model
// @Description Replaces the chain, fallback statuses, limits, name and state. The id cannot change.
// @Tags Admin Model API
// @Security BearerAuth
// @Accept json
// @Produce json
// @Param virtual_model_id path string true "Virtual model id (contains a slash)"
// @Param payload body requestmodels.VirtualModelRequest true "Virtual model"
// @Success 200 {object} modelresponses.VirtualModelResponse "Saved virtual model"
// @Failure 400 {object} responses.ErrorResponse "Invalid virtual model"
// @Failure 404 {object} responses.ErrorResponse "Not found"
// @Router /v1/admin/models/virtual/{virtual_model_id} [put]
func (route *AdminModelRoute) UpdateVirtualModel(reqCtx *gin.Context) {
	if !route.virtualModelsConfigured(reqCtx) {
		return
	}
	request, ok := bindVirtualModelRequest(reqCtx)
	if !ok {
		return
	}
	vm, err := route.virtualModelService.Update(reqCtx.Request.Context(), virtualModelIDParam(reqCtx), virtualModelInputOf(request))
	if err != nil {
		responses.HandleError(reqCtx, err, "Failed to update virtual model")
		return
	}
	reqCtx.JSON(http.StatusOK, modelresponses.BuildVirtualModelResponse(vm))
}

// DeleteVirtualModel
// @Summary Delete a virtual model
// @Description Requests that name it stop resolving.
// @Tags Admin Model API
// @Security BearerAuth
// @Param virtual_model_id path string true "Virtual model id (contains a slash)"
// @Success 204 "Deleted"
// @Failure 404 {object} responses.ErrorResponse "Not found"
// @Router /v1/admin/models/virtual/{virtual_model_id} [delete]
func (route *AdminModelRoute) DeleteVirtualModel(reqCtx *gin.Context) {
	if !route.virtualModelsConfigured(reqCtx) {
		return
	}
	if err := route.virtualModelService.Delete(reqCtx.Request.Context(), virtualModelIDParam(reqCtx)); err != nil {
		responses.HandleError(reqCtx, err, "Failed to delete virtual model")
		return
	}
	reqCtx.Status(http.StatusNoContent)
}
