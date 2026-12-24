package computers

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"tokevo/contract"
	"tokevo/contract/utils/platformerrors"
	"tokevo/core/internal/domain/routing/computer"
	"tokevo/core/internal/responses"
)

const (
	pollFor       = 20 * time.Second
	secretHeader  = "X-Tokevo-Computer-Secret" // #nosec G101 -- a header name
	jobHeader     = "X-Tokevo-Job"
	methodHeader  = "X-Tokevo-Job-Method"
	pathHeader    = "X-Tokevo-Job-Path"
	forwardPrefix = "X-Tokevo-Job-Header-"
)

type Handler struct {
	service *computer.Service
	auth    contract.AuthGate
}

func NewHandler(service *computer.Service, auth contract.AuthGate) *Handler {
	return &Handler{service: service, auth: auth}
}

func (h *Handler) RegisterRouter(router gin.IRouter) {
	reg := contract.NewRegistrar(router, nil, contract.ServiceCore, nil)
	policy := contract.RoutePolicy{
		AuthzKind:       contract.AuthzAuthOnly,
		TargetAuthzKind: contract.AuthzAuthOnly,
		ScopeKind:       contract.ScopeOrg,
		ScopeSource:     contract.ScopeStatic,
	}
	mw := h.auth.RequireAuth()
	reg.Register(http.MethodPost, "/connect/computers", policy, h.Register, mw)
	reg.Register(http.MethodGet, "/connect/computers/:computerId/next", policy, h.Next, mw)
	reg.Register(http.MethodPost, "/connect/computers/:computerId/jobs/:jobId", policy, h.Answer, mw)
}

func (h *Handler) RegisterAdminRouter(reg *contract.Registrar, policy contract.RoutePolicy, mw ...gin.HandlerFunc) {
	g := reg.Group("models/computers")
	g.Register(http.MethodGet, "", policy, h.List, mw...)
	g.Register(http.MethodDelete, "/:computerId", policy, h.Delete, mw...)
}

type RegisterRequest struct {
	Name string `json:"name" example:"studio-mac"`
	// Models are the ids the computer is willing to serve.
	Models []string `json:"models" example:"qwen3:8b"`
}

type RegisterResponse struct {
	computer.Computer
	// Secret proves later that a call comes from this computer. It is shown once, on the first registration.
	Secret string `json:"secret,omitempty"`
}

type ListResponse struct {
	Data []computer.Computer `json:"data"`
}

func owner(c *gin.Context) (computer.Owner, bool) {
	ar, ok := contract.AuthorizedRequestFromContext(c)
	if !ok || ar.Principal.OrgID <= 0 || ar.Principal.ID <= 0 {
		responses.HandleNewError(c, platformerrors.ErrorTypeForbidden, "no active organization", "9a4c6e21-d870-4b35-8f12-5c7be0a3d101")
		return computer.Owner{}, false
	}
	return computer.Owner{OrganizationID: uint(ar.Principal.OrgID), UserID: uint(ar.Principal.ID)}, true
}

func refuse(c *gin.Context, err error, message string) {
	switch {
	case errors.Is(err, computer.ErrInvalid), errors.Is(err, computer.ErrTooMany):
		responses.HandleNewError(c, platformerrors.ErrorTypeValidation, err.Error(), "9a4c6e21-d870-4b35-8f12-5c7be0a3d102")
	case errors.Is(err, computer.ErrNameTaken):
		responses.HandleNewError(c, platformerrors.ErrorTypeConflict, err.Error(), "9a4c6e21-d870-4b35-8f12-5c7be0a3d103")
	case errors.Is(err, computer.ErrUnknown), errors.Is(err, computer.ErrNoJob):
		responses.HandleNewError(c, platformerrors.ErrorTypeNotFound, err.Error(), "9a4c6e21-d870-4b35-8f12-5c7be0a3d104")
	default:
		responses.HandleError(c, err, message)
	}
}

// Register
// @Summary Register a computer that serves local models
// @Description Used by `tokevo connect`. A new name registers the computer and answers its secret once; the same name with that secret updates its models. Nothing is routed to a computer until a platform administrator adds a provider with its `base_url`.
// @Tags Connect API
// @Security BearerAuth
// @Accept json
// @Produce json
// @Param X-Tokevo-Computer-Secret header string false "The secret from the first registration"
// @Param payload body computers.RegisterRequest true "Computer"
// @Success 200 {object} computers.RegisterResponse "Registered"
// @Failure 400 {object} responses.ErrorResponse "Invalid name or models"
// @Failure 409 {object} responses.ErrorResponse "Another computer has this name"
// @Router /v1/connect/computers [post]
func (h *Handler) Register(c *gin.Context) {
	who, ok := owner(c)
	if !ok {
		return
	}
	var req RegisterRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		responses.HandleErrorWithStatus(c, http.StatusBadRequest, err, "Invalid request body")
		return
	}
	saved, secret, err := h.service.Register(c.Request.Context(), who, req.Name, c.GetHeader(secretHeader), req.Models)
	if err != nil {
		refuse(c, err, "Failed to register the computer")
		return
	}
	c.JSON(http.StatusOK, RegisterResponse{Computer: saved, Secret: secret})
}

// Next
// @Summary Wait for the next request for a computer
// @Description Waits up to 20 seconds. A request comes back as its raw body, with its id, method, path and headers in `X-Tokevo-Job*` response headers.
// @Tags Connect API
// @Security BearerAuth
// @Param computerId path string true "Computer id"
// @Param X-Tokevo-Computer-Secret header string true "The computer's secret"
// @Success 200 {string} string "A request to run"
// @Success 204 "Nothing to do; ask again"
// @Failure 404 {object} responses.ErrorResponse "The computer is not registered"
// @Router /v1/connect/computers/{computerId}/next [get]
func (h *Handler) Next(c *gin.Context) {
	who, ok := owner(c)
	if !ok {
		return
	}
	job, err := h.service.Next(c.Request.Context(), who, c.Param("computerId"), c.GetHeader(secretHeader), pollFor)
	if err != nil {
		refuse(c, err, "Failed to wait for a request")
		return
	}
	if job == nil {
		c.Status(http.StatusNoContent)
		return
	}
	c.Header(jobHeader, job.ID)
	c.Header(methodHeader, job.Method)
	c.Header(pathHeader, job.Path)
	for name := range job.Header {
		c.Header(forwardPrefix+name, job.Header.Get(name))
	}
	c.Data(http.StatusOK, "application/octet-stream", job.Body)
}

type stream struct {
	*http.Request
	control *http.ResponseController
}

func (s stream) Read(p []byte) (int, error)         { return s.Body.Read(p) }
func (s stream) SetReadDeadline(at time.Time) error { return s.control.SetReadDeadline(at) }

// Answer
// @Summary Send a computer's answer
// @Description The body is sent as it is produced: any number of empty lines while the model starts, one line of JSON with `status` and `headers`, then the answer itself. The call ends when the answer ends. It answers 404 when nobody waits for the answer any more.
// @Tags Connect API
// @Security BearerAuth
// @Accept octet-stream
// @Param computerId path string true "Computer id"
// @Param jobId path string true "Id of the request being answered"
// @Param X-Tokevo-Computer-Secret header string true "The computer's secret"
// @Success 204 "Delivered"
// @Failure 404 {object} responses.ErrorResponse "The computer is not registered, or nobody waits any more"
// @Router /v1/connect/computers/{computerId}/jobs/{jobId} [post]
func (h *Handler) Answer(c *gin.Context) {
	who, ok := owner(c)
	if !ok {
		return
	}
	body := stream{Request: c.Request, control: http.NewResponseController(c.Writer)}
	err := h.service.Answer(c.Request.Context(), who, c.Param("computerId"), c.GetHeader(secretHeader), strings.TrimSpace(c.Param("jobId")), body)
	if err != nil {
		c.Header("Connection", "close")
		refuse(c, err, "Failed to pass on the answer")
		return
	}
	c.Status(http.StatusNoContent)
}

// List
// @Summary List connected computers
// @Description Every computer that registered with `tokevo connect`, with whether it is connected now. A computer gets no traffic until a provider with its `base_url` exists.
// @Tags Admin Model API
// @Security BearerAuth
// @Produce json
// @Success 200 {object} computers.ListResponse "Computers"
// @Failure 500 {object} responses.ErrorResponse "Internal server error"
// @Router /v1/admin/models/computers [get]
func (h *Handler) List(c *gin.Context) {
	all, err := h.service.List(c.Request.Context())
	if err != nil {
		responses.HandleError(c, err, "Failed to list connected computers")
		return
	}
	c.JSON(http.StatusOK, ListResponse{Data: all})
}

// Delete
// @Summary Remove a connected computer
// @Description The computer is disconnected and has to register again. Its provider, if any, stays and answers 503 until it is removed.
// @Tags Admin Model API
// @Security BearerAuth
// @Param computerId path string true "Computer id"
// @Success 204 "Removed"
// @Failure 404 {object} responses.ErrorResponse "No such computer"
// @Router /v1/admin/models/computers/{computerId} [delete]
func (h *Handler) Delete(c *gin.Context) {
	found, err := h.service.Delete(c.Request.Context(), c.Param("computerId"))
	if err != nil {
		responses.HandleError(c, err, "Failed to remove the computer")
		return
	}
	if !found {
		refuse(c, computer.ErrUnknown, "")
		return
	}
	c.Status(http.StatusNoContent)
}
