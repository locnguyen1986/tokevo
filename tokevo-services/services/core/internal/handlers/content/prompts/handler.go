package prompts

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"

	"tokevo/contract"
	"tokevo/contract/utils/platformerrors"
	"tokevo/core/internal/application/audit"
	"tokevo/core/internal/domain/content/promptregistry"
	"tokevo/core/internal/responses"
)

const maxBody = 1 << 20

type Handler struct {
	service *promptregistry.Service
	auth    contract.AuthGate
	audit   *audit.AdminAuditLogger
}

func NewHandler(service *promptregistry.Service, auth contract.AuthGate, auditLogger *audit.AdminAuditLogger) *Handler {
	return &Handler{service: service, auth: auth, audit: auditLogger}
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
	reg.Register(http.MethodGet, "/prompts", policy, h.List, mw)
	reg.Register(http.MethodGet, "/prompts/:name", policy, h.Get, mw)
	reg.Register(http.MethodGet, "/prompts/:name/versions", policy, h.Versions, mw)
}

func (h *Handler) RegisterAdminRouter(reg *contract.Registrar, policy contract.RoutePolicy, mw ...gin.HandlerFunc) {
	reg.Register(http.MethodPost, "/active-org/prompts", policy, h.Create, mw...)
	reg.Register(http.MethodPost, "/active-org/prompts/:name/versions", policy, h.AddVersion, mw...)
	reg.Register(http.MethodPut, "/active-org/prompts/:name/live", policy, h.SetLive, mw...)
	reg.Register(http.MethodDelete, "/active-org/prompts/:name", policy, h.Delete, mw...)
}

type CreateRequest struct {
	Name        string `json:"name" example:"support-agent"`
	Description string `json:"description,omitempty"`
	Text        string `json:"text" example:"You help the customers of {{company}}."`
	Note        string `json:"note,omitempty"`
}

type VersionRequest struct {
	Text string `json:"text" example:"You help the customers of {{company}}."`
	Note string `json:"note,omitempty"`
	// Live makes the new version live at once.
	Live bool `json:"live"`
}

type LiveRequest struct {
	Version int `json:"version" example:"2"`
}

type ListResponse struct {
	Data []promptregistry.Prompt `json:"data"`
}

type VersionsResponse struct {
	Prompt promptregistry.Prompt    `json:"prompt"`
	Data   []promptregistry.Version `json:"data"`
}

func organization(c *gin.Context) (uint, bool) {
	ar, ok := contract.AuthorizedRequestFromContext(c)
	if !ok || ar.Principal.OrgID <= 0 {
		responses.HandleNewError(c, platformerrors.ErrorTypeForbidden, "no active organization", "e13f8b52-0c7d-4a96-b2e4-71d9c5f06a01")
		return 0, false
	}
	return uint(ar.Principal.OrgID), true
}

func author(c *gin.Context) (id, email string) {
	ar, ok := contract.AuthorizedRequestFromContext(c)
	if !ok || ar.Principal.ID <= 0 {
		return "", ""
	}
	id, email = strconv.FormatInt(ar.Principal.ID, 10), ar.Principal.Email
	if email == "" {
		email = "user:" + id
	}
	return id, email
}

func refuse(c *gin.Context, err error, message string) {
	switch {
	case errors.Is(err, promptregistry.ErrInvalid):
		responses.HandleNewError(c, platformerrors.ErrorTypeValidation, err.Error(), "e13f8b52-0c7d-4a96-b2e4-71d9c5f06a02")
	case errors.Is(err, promptregistry.ErrNameTaken):
		responses.HandleNewError(c, platformerrors.ErrorTypeConflict, err.Error(), "e13f8b52-0c7d-4a96-b2e4-71d9c5f06a03")
	case errors.Is(err, promptregistry.ErrNotFound):
		responses.HandleNewError(c, platformerrors.ErrorTypeNotFound, err.Error(), "e13f8b52-0c7d-4a96-b2e4-71d9c5f06a04")
	default:
		responses.HandleError(c, err, message)
	}
}

func bind(c *gin.Context, into any) bool {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxBody)
	if err := c.ShouldBindJSON(into); err != nil {
		responses.HandleErrorWithStatus(c, http.StatusBadRequest, err, "Invalid request body")
		return false
	}
	return true
}

func (h *Handler) finish(c *gin.Context, action, name string, status int, saved *promptregistry.Prompt, err error) {
	if err != nil {
		refuse(c, err, "Failed to change the prompt")
		status = c.Writer.Status()
	} else if saved != nil {
		c.JSON(status, saved)
	} else {
		c.Status(status)
	}
	if h.audit == nil {
		return
	}
	id, email := author(c)
	var versions any
	if saved != nil {
		versions = map[string]int{"live_version": saved.LiveVersion, "latest_version": saved.LatestVersion}
	}
	h.audit.Log(c.Request.Context(), audit.AdminAuditEntry{AdminUserID: id, AdminEmail: email, Action: action, Resource: "organization_prompts",
		ResourceID: name, Payload: versions, StatusCode: status, IPAddress: c.ClientIP(), UserAgent: c.Request.UserAgent(), Error: err})
}

// List
// @Summary List prompts
// @Description The prompts of the active organization, with their live and latest version numbers.
// @Tags Prompts API
// @Security BearerAuth
// @Produce json
// @Success 200 {object} prompts.ListResponse "Prompts"
// @Router /v1/prompts [get]
func (h *Handler) List(c *gin.Context) {
	orgID, ok := organization(c)
	if !ok {
		return
	}
	all, err := h.service.List(c.Request.Context(), orgID)
	if err != nil {
		refuse(c, err, "Failed to list the prompts")
		return
	}
	c.JSON(http.StatusOK, ListResponse{Data: all})
}

// Get
// @Summary Get a prompt
// @Description Answers the live version, or the one in `version`. The caller fills in the variables and sends the text with its own model request; `tag` in `X-Tokevo-Tag` lets Analytics show the cost of each version.
// @Tags Prompts API
// @Security BearerAuth
// @Produce json
// @Param name path string true "Prompt name"
// @Param version query int false "A version number instead of the live version"
// @Success 200 {object} promptregistry.Version "The prompt"
// @Failure 404 {object} responses.ErrorResponse "No such prompt or version"
// @Router /v1/prompts/{name} [get]
func (h *Handler) Get(c *gin.Context) {
	orgID, ok := organization(c)
	if !ok {
		return
	}
	version := 0
	if raw := c.Query("version"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 {
			responses.HandleNewError(c, platformerrors.ErrorTypeValidation, "version must be a number from 1", "e13f8b52-0c7d-4a96-b2e4-71d9c5f06a05")
			return
		}
		version = n
	}
	found, err := h.service.Get(c.Request.Context(), orgID, c.Param("name"), version)
	if err != nil {
		refuse(c, err, "Failed to read the prompt")
		return
	}
	c.Header("Cache-Control", "private, max-age=60")
	c.JSON(http.StatusOK, found)
}

// Versions
// @Summary List the versions of a prompt
// @Description The newest 200 versions, newest first.
// @Tags Prompts API
// @Security BearerAuth
// @Produce json
// @Param name path string true "Prompt name"
// @Success 200 {object} prompts.VersionsResponse "Versions"
// @Failure 404 {object} responses.ErrorResponse "No such prompt"
// @Router /v1/prompts/{name}/versions [get]
func (h *Handler) Versions(c *gin.Context) {
	orgID, ok := organization(c)
	if !ok {
		return
	}
	prompt, versions, err := h.service.Versions(c.Request.Context(), orgID, c.Param("name"))
	if err != nil {
		refuse(c, err, "Failed to list the versions")
		return
	}
	c.JSON(http.StatusOK, VersionsResponse{Prompt: *prompt, Data: versions})
}

// Create
// @Summary Create a prompt
// @Description Its text becomes version 1, which is live.
// @Tags Prompts API
// @Security BearerAuth
// @Accept json
// @Produce json
// @Param payload body prompts.CreateRequest true "Prompt"
// @Success 201 {object} promptregistry.Prompt "Created"
// @Failure 400 {object} responses.ErrorResponse "Invalid name or text"
// @Failure 409 {object} responses.ErrorResponse "The name is taken"
// @Router /v1/admin/active-org/prompts [post]
func (h *Handler) Create(c *gin.Context) {
	orgID, ok := organization(c)
	var req CreateRequest
	if !ok || !bind(c, &req) {
		return
	}
	_, email := author(c)
	saved, err := h.service.Create(c.Request.Context(), orgID, req.Name, req.Description, promptregistry.Draft{Text: req.Text, Note: req.Note, CreatedBy: email})
	h.finish(c, "prompt.create", req.Name, http.StatusCreated, saved, err)
}

// AddVersion
// @Summary Add a version to a prompt
// @Description A version never changes after it is saved. Text equal to the latest version adds nothing, so a pipeline can send the same prompt again.
// @Tags Prompts API
// @Security BearerAuth
// @Accept json
// @Produce json
// @Param name path string true "Prompt name"
// @Param payload body prompts.VersionRequest true "Version"
// @Success 200 {object} promptregistry.Prompt "The prompt after the change"
// @Failure 400 {object} responses.ErrorResponse "Invalid text"
// @Failure 404 {object} responses.ErrorResponse "No such prompt"
// @Router /v1/admin/active-org/prompts/{name}/versions [post]
func (h *Handler) AddVersion(c *gin.Context) {
	orgID, ok := organization(c)
	var req VersionRequest
	if !ok || !bind(c, &req) {
		return
	}
	_, email := author(c)
	saved, err := h.service.AddVersion(c.Request.Context(), orgID, c.Param("name"), promptregistry.Draft{Text: req.Text, Note: req.Note, CreatedBy: email}, req.Live)
	h.finish(c, "prompt.version", c.Param("name"), http.StatusOK, saved, err)
}

// SetLive
// @Summary Choose the live version of a prompt
// @Description An older number is a rollback. Callers that keep a prompt for the advised minute see the change after it.
// @Tags Prompts API
// @Security BearerAuth
// @Accept json
// @Produce json
// @Param name path string true "Prompt name"
// @Param payload body prompts.LiveRequest true "Version"
// @Success 200 {object} promptregistry.Prompt "The prompt after the change"
// @Failure 404 {object} responses.ErrorResponse "No such prompt or version"
// @Router /v1/admin/active-org/prompts/{name}/live [put]
func (h *Handler) SetLive(c *gin.Context) {
	orgID, ok := organization(c)
	var req LiveRequest
	if !ok || !bind(c, &req) {
		return
	}
	saved, err := h.service.SetLive(c.Request.Context(), orgID, c.Param("name"), req.Version)
	h.finish(c, "prompt.live", c.Param("name"), http.StatusOK, saved, err)
}

// Delete
// @Summary Delete a prompt and all its versions
// @Tags Prompts API
// @Security BearerAuth
// @Param name path string true "Prompt name"
// @Success 204 "Deleted"
// @Failure 404 {object} responses.ErrorResponse "No such prompt"
// @Router /v1/admin/active-org/prompts/{name} [delete]
func (h *Handler) Delete(c *gin.Context) {
	orgID, ok := organization(c)
	if !ok {
		return
	}
	err := h.service.Delete(c.Request.Context(), orgID, c.Param("name"))
	h.finish(c, "prompt.delete", c.Param("name"), http.StatusNoContent, nil, err)
}
