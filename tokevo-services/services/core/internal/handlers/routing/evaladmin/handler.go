package evaladmin

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"tokevo/contract"
	"tokevo/contract/utils/platformerrors"
	"tokevo/core/internal/domain/routing/evalrun"
	"tokevo/core/internal/responses"
)

const (
	defaultLimit = 50
	maxLimit     = 200
	maxBody      = 8 << 20
)

type Handler struct {
	runs evalrun.Repository
}

func NewHandler(runs evalrun.Repository) *Handler {
	return &Handler{runs: runs}
}

func (h *Handler) RegisterRouter(reg *contract.Registrar, policy contract.RoutePolicy, mw ...gin.HandlerFunc) {
	g := reg.Group("models/evals")
	g.Register(http.MethodGet, "", policy, h.List, mw...)
	g.Register(http.MethodPost, "", policy, h.Create, mw...)
	g.Register(http.MethodGet, "/:evalId", policy, h.Get, mw...)
	g.Register(http.MethodDelete, "/:evalId", policy, h.Delete, mw...)
}

// RunListResponse is the newest runs, without their results.
type RunListResponse struct {
	Data []evalrun.Run `json:"data"`
}

// List
// @Summary List evaluations
// @Description The newest saved runs of test sets, with each candidate's score and cost and without the results of single cases.
// @Tags Admin Model API
// @Security BearerAuth
// @Produce json
// @Param name query string false "Only runs of this test set"
// @Param limit query int false "How many (default 50, at most 200)"
// @Success 200 {object} evaladmin.RunListResponse "Runs"
// @Failure 500 {object} responses.ErrorResponse "Internal server error"
// @Router /v1/admin/models/evals [get]
func (h *Handler) List(c *gin.Context) {
	limit, err := strconv.Atoi(c.DefaultQuery("limit", strconv.Itoa(defaultLimit)))
	if err != nil || limit < 1 || limit > maxLimit {
		responses.HandleNewError(c, platformerrors.ErrorTypeValidation, "limit must be 1 to 200", "c1f7a2d4-58e0-4b93-a6c7-3e9d0b5f8a01")
		return
	}
	runs, err := h.runs.List(c.Request.Context(), strings.TrimSpace(c.Query("name")), limit)
	if err != nil {
		responses.HandleError(c, err, "Failed to list evaluations")
		return
	}
	c.JSON(http.StatusOK, RunListResponse{Data: runs})
}

// Create
// @Summary Save an evaluation
// @Description Saves the results of a test set that was run through the inference API, as `tokevo admin eval --save` does. Scores and costs are added up from the results; totals in the request are ignored. Prompts and answers are not part of a run.
// @Tags Admin Model API
// @Security BearerAuth
// @Accept json
// @Produce json
// @Param payload body evalrun.Run true "Run"
// @Success 201 {object} evalrun.Run "Saved run"
// @Failure 400 {object} responses.ErrorResponse "Invalid run"
// @Failure 500 {object} responses.ErrorResponse "Internal server error"
// @Router /v1/admin/models/evals [post]
func (h *Handler) Create(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxBody)
	var run evalrun.Run
	if err := c.ShouldBindJSON(&run); err != nil {
		responses.HandleErrorWithStatus(c, http.StatusBadRequest, err, "Invalid request body")
		return
	}
	if err := run.Prepare(); err != nil {
		responses.HandleNewError(c, platformerrors.ErrorTypeValidation, err.Error(), "c1f7a2d4-58e0-4b93-a6c7-3e9d0b5f8a02")
		return
	}
	run.ID = "evl_" + strings.ReplaceAll(uuid.NewString(), "-", "")[:20]
	run.CreatedAt, run.CreatedBy = time.Now().UTC().Truncate(time.Microsecond), nil
	if ar, ok := contract.AuthorizedRequestFromContext(c); ok && ar.Principal.ID > 0 {
		actor := uint(ar.Principal.ID)
		run.CreatedBy = &actor
	}
	if err := h.runs.Create(c.Request.Context(), &run); err != nil {
		responses.HandleError(c, err, "Failed to save the evaluation")
		return
	}
	c.JSON(http.StatusCreated, run)
}

// Get
// @Summary Read one evaluation
// @Tags Admin Model API
// @Security BearerAuth
// @Produce json
// @Param evalId path string true "Run id"
// @Success 200 {object} evalrun.Run "Run with the result of every case"
// @Failure 404 {object} responses.ErrorResponse "No such run"
// @Failure 500 {object} responses.ErrorResponse "Internal server error"
// @Router /v1/admin/models/evals/{evalId} [get]
func (h *Handler) Get(c *gin.Context) {
	run, err := h.runs.Get(c.Request.Context(), c.Param("evalId"))
	if err != nil {
		responses.HandleError(c, err, "Failed to read the evaluation")
		return
	}
	if run == nil {
		h.missing(c)
		return
	}
	c.JSON(http.StatusOK, run)
}

// Delete
// @Summary Delete an evaluation
// @Tags Admin Model API
// @Security BearerAuth
// @Param evalId path string true "Run id"
// @Success 204 "Deleted"
// @Failure 404 {object} responses.ErrorResponse "No such run"
// @Failure 500 {object} responses.ErrorResponse "Internal server error"
// @Router /v1/admin/models/evals/{evalId} [delete]
func (h *Handler) Delete(c *gin.Context) {
	found, err := h.runs.Delete(c.Request.Context(), c.Param("evalId"))
	if err != nil {
		responses.HandleError(c, err, "Failed to delete the evaluation")
		return
	}
	if !found {
		h.missing(c)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *Handler) missing(c *gin.Context) {
	responses.HandleNewError(c, platformerrors.ErrorTypeNotFound, "no such evaluation", "c1f7a2d4-58e0-4b93-a6c7-3e9d0b5f8a03")
}
