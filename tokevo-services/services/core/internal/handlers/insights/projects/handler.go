package projects

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/shopspring/decimal"

	"tokevo/contract"
	"tokevo/contract/utils/platformerrors"
	"tokevo/core/internal/application/audit"
	"tokevo/core/internal/domain/insights/projectcost"
	"tokevo/core/internal/domain/people/organization"
	"tokevo/core/internal/domain/usage/usagereport"
	"tokevo/core/internal/responses"
)

const maxBody = 64 << 10

type Handler struct {
	service  *projectcost.Service
	weekly   *usagereport.WeeklyService
	spend    *usagereport.SpendAlertService
	features usagereport.FeatureSource
	auth     contract.AuthGate
	audit    *audit.AdminAuditLogger
}

func NewHandler(service *projectcost.Service, weekly *usagereport.WeeklyService, spend *usagereport.SpendAlertService, orgs *organization.Service, auth contract.AuthGate, auditLogger *audit.AdminAuditLogger) *Handler {
	return &Handler{service: service, weekly: weekly, spend: spend, features: orgs, auth: auth, audit: auditLogger}
}

func (h *Handler) RegisterRouter(router gin.IRouter) {
	reg := contract.NewRegistrar(router, nil, contract.ServiceCore, nil)
	policy := contract.RoutePolicy{
		AuthzKind:       contract.AuthzAuthOnly,
		TargetAuthzKind: contract.AuthzAuthOnly,
		ScopeKind:       contract.ScopeOrg,
		ScopeSource:     contract.ScopeStatic,
	}
	reg.Register(http.MethodGet, "/usage/active-org/projects", policy, h.Mine, h.auth.RequireAuth())
}

func (h *Handler) RegisterAdminRouter(reg *contract.Registrar, policy contract.RoutePolicy, mw ...gin.HandlerFunc) {
	reg.Register(http.MethodGet, "/active-org/projects", policy, h.List, mw...)
	reg.Register(http.MethodPost, "/active-org/projects", policy, h.Create, mw...)
	reg.Register(http.MethodGet, "/active-org/projects/costs", policy, h.Costs, mw...)
	reg.Register(http.MethodGet, "/active-org/projects/suggestions", policy, h.Suggestions, mw...)
	reg.Register(http.MethodPut, "/active-org/projects/:projectId", policy, h.Update, mw...)
	reg.Register(http.MethodPost, "/active-org/projects/:projectId/archive", policy, h.Archive, mw...)
	reg.Register(http.MethodPost, "/active-org/projects/:projectId/unarchive", policy, h.Unarchive, mw...)
	reg.Register(http.MethodGet, "/active-org/projects/:projectId/costs", policy, h.Breakdown, mw...)
	reg.Register(http.MethodGet, "/active-org/weekly-summary", policy, h.Week, mw...)
	reg.Register(http.MethodPut, "/active-org/weekly-summary/settings", policy, h.SaveWeekSettings, mw...)
}

type ProjectRequest struct {
	Name string `json:"name" example:"Web shop"`
	// MonthlyBudgetUSD is only compared with the cost. Leave it out for no budget.
	MonthlyBudgetUSD *decimal.Decimal     `json:"monthly_budget_usd,omitempty" swaggertype:"string" example:"500"`
	Sources          []projectcost.Source `json:"sources"`
}

func (r ProjectRequest) draft() projectcost.Draft {
	return projectcost.Draft{Name: r.Name, MonthlyBudgetUSD: r.MonthlyBudgetUSD, Sources: r.Sources}
}

type ListResponse struct {
	Data []projectcost.Project `json:"data"`
}

type SuggestionsResponse struct {
	Data []projectcost.Suggestion `json:"data"`
}

type WeekSettings struct {
	// EmailAdmins sends owners and admins a link to the summary every Monday. The email has no figures.
	EmailAdmins bool `json:"email_admins"`
	// EmailUnusualDays sends owners and admins an email when a day costs far more than usual. Left out, the setting stays as it is.
	EmailUnusualDays *bool `json:"email_unusual_days,omitempty"`
}

type WeekResponse struct {
	projectcost.Week
	EmailAdmins      bool `json:"email_admins"`
	EmailUnusualDays bool `json:"email_unusual_days"`
	// EmailConfigured says whether this server can send email.
	EmailConfigured bool `json:"email_configured"`
}

func principal(c *gin.Context) (org uint, user int64, ok bool) {
	ar, found := contract.AuthorizedRequestFromContext(c)
	if !found || ar.Principal.OrgID <= 0 {
		responses.HandleNewError(c, platformerrors.ErrorTypeForbidden, "no active organization", "a86c4c1e-7d53-4a0b-8c0e-2f6b9d1e4a01")
		return 0, 0, false
	}
	return uint(ar.Principal.OrgID), ar.Principal.ID, true
}

func refuse(c *gin.Context, err error, message string) {
	switch {
	case errors.Is(err, projectcost.ErrInvalid):
		responses.HandleNewError(c, platformerrors.ErrorTypeValidation, err.Error(), "a86c4c1e-7d53-4a0b-8c0e-2f6b9d1e4a02")
	case errors.Is(err, projectcost.ErrNameTaken), errors.Is(err, projectcost.ErrSourceIn):
		responses.HandleNewError(c, platformerrors.ErrorTypeConflict, err.Error(), "a86c4c1e-7d53-4a0b-8c0e-2f6b9d1e4a03")
	case errors.Is(err, projectcost.ErrNotFound):
		responses.HandleNewError(c, platformerrors.ErrorTypeNotFound, err.Error(), "a86c4c1e-7d53-4a0b-8c0e-2f6b9d1e4a04")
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

func moment(raw string, fallback time.Time, wholeDay bool) (time.Time, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return fallback, true
	}
	if day, err := time.Parse(time.DateOnly, raw); err == nil {
		if wholeDay {
			day = day.AddDate(0, 0, 1)
		}
		return day, true
	}
	at, err := time.Parse(time.RFC3339, raw)
	return at.UTC(), err == nil
}

func window(c *gin.Context) (start, end time.Time, ok bool) {
	now := time.Now().UTC()
	start, startOK := moment(c.Query("start_date"), now.AddDate(0, 0, -30), false)
	end, endOK := moment(c.Query("end_date"), now, true)
	if !startOK || !endOK {
		responses.HandleNewError(c, platformerrors.ErrorTypeValidation, "start_date and end_date must be YYYY-MM-DD or RFC 3339", "a86c4c1e-7d53-4a0b-8c0e-2f6b9d1e4a05")
		return start, end, false
	}
	return start, end, true
}

func (h *Handler) record(c *gin.Context, action, resource, id string, payload any, err error) {
	if h.audit == nil {
		return
	}
	entry := audit.AdminAuditEntry{Action: action, Resource: resource, ResourceID: id, Payload: payload, StatusCode: c.Writer.Status(),
		IPAddress: c.ClientIP(), UserAgent: c.Request.UserAgent(), Error: err}
	if ar, ok := contract.AuthorizedRequestFromContext(c); ok && ar.Principal.ID > 0 {
		entry.AdminUserID, entry.AdminEmail = strconv.FormatInt(ar.Principal.ID, 10), ar.Principal.Email
		if entry.AdminEmail == "" {
			entry.AdminEmail = "user:" + entry.AdminUserID
		}
	}
	h.audit.Log(c.Request.Context(), entry)
}

func (h *Handler) finish(c *gin.Context, action string, status int, saved *projectcost.Project, err error) {
	id := c.Param("projectId")
	var payload any
	if err != nil {
		refuse(c, err, "Failed to change the project")
	} else {
		id, payload = saved.ID, saved
		c.JSON(status, saved)
	}
	h.record(c, action, "organization_projects", id, payload, err)
}

// List
// @Summary List projects
// @Description Every project of the active organization, archived ones included, without costs.
// @Tags Projects API
// @Security BearerAuth
// @Produce json
// @Success 200 {object} projects.ListResponse "Projects"
// @Router /v1/admin/active-org/projects [get]
func (h *Handler) List(c *gin.Context) {
	orgID, _, ok := principal(c)
	if !ok {
		return
	}
	all, err := h.service.List(c.Request.Context(), orgID)
	if err != nil {
		refuse(c, err, "Failed to list the projects")
		return
	}
	c.JSON(http.StatusOK, ListResponse{Data: all})
}

// Create
// @Summary Create a project
// @Description A project is a name for some request tags and API keys. A tag or key belongs to one project at most.
// @Tags Projects API
// @Security BearerAuth
// @Accept json
// @Produce json
// @Param payload body projects.ProjectRequest true "Project"
// @Success 201 {object} projectcost.Project "Created"
// @Failure 400 {object} responses.ErrorResponse "Invalid name, budget or source"
// @Failure 409 {object} responses.ErrorResponse "The name or a source is taken"
// @Router /v1/admin/active-org/projects [post]
func (h *Handler) Create(c *gin.Context) {
	orgID, _, ok := principal(c)
	var req ProjectRequest
	if !ok || !bind(c, &req) {
		return
	}
	saved, err := h.service.Create(c.Request.Context(), orgID, req.draft())
	h.finish(c, "project.create", http.StatusCreated, saved, err)
}

// Update
// @Summary Change a project
// @Description Replaces the name, the budget and the sources. Costs of earlier requests follow the new sources.
// @Tags Projects API
// @Security BearerAuth
// @Accept json
// @Produce json
// @Param projectId path string true "Project id"
// @Param payload body projects.ProjectRequest true "Project"
// @Success 200 {object} projectcost.Project "The project after the change"
// @Failure 400 {object} responses.ErrorResponse "Invalid name, budget or source"
// @Failure 404 {object} responses.ErrorResponse "No such project"
// @Failure 409 {object} responses.ErrorResponse "The name or a source is taken"
// @Router /v1/admin/active-org/projects/{projectId} [put]
func (h *Handler) Update(c *gin.Context) {
	orgID, _, ok := principal(c)
	var req ProjectRequest
	if !ok || !bind(c, &req) {
		return
	}
	saved, err := h.service.Update(c.Request.Context(), orgID, c.Param("projectId"), req.draft())
	h.finish(c, "project.update", http.StatusOK, saved, err)
}

// Archive
// @Summary Archive a project
// @Description It keeps its sources and its past costs, and is listed only for a window in which it has requests.
// @Tags Projects API
// @Security BearerAuth
// @Produce json
// @Param projectId path string true "Project id"
// @Success 200 {object} projectcost.Project "The project after the change"
// @Failure 404 {object} responses.ErrorResponse "No such project"
// @Router /v1/admin/active-org/projects/{projectId}/archive [post]
func (h *Handler) Archive(c *gin.Context) { h.setArchived(c, "project.archive", true) }

// Unarchive
// @Summary Bring an archived project back
// @Tags Projects API
// @Security BearerAuth
// @Produce json
// @Param projectId path string true "Project id"
// @Success 200 {object} projectcost.Project "The project after the change"
// @Failure 404 {object} responses.ErrorResponse "No such project"
// @Failure 409 {object} responses.ErrorResponse "The name is taken"
// @Router /v1/admin/active-org/projects/{projectId}/unarchive [post]
func (h *Handler) Unarchive(c *gin.Context) { h.setArchived(c, "project.unarchive", false) }

func (h *Handler) setArchived(c *gin.Context, action string, archived bool) {
	orgID, _, ok := principal(c)
	if !ok {
		return
	}
	saved, err := h.service.SetArchived(c.Request.Context(), orgID, c.Param("projectId"), archived)
	h.finish(c, action, http.StatusOK, saved, err)
}

// Costs
// @Summary Cost by project
// @Description The cost and requests of every project in a window of at most 92 days, beside the window of the same length before it. A request counts once in a project. A request that matches two projects counts in both, and once in the total.
// @Tags Projects API
// @Security BearerAuth
// @Produce json
// @Param start_date query string false "Start (YYYY-MM-DD or RFC 3339), default 30 days ago"
// @Param end_date query string false "End (YYYY-MM-DD, inclusive, or RFC 3339), default now"
// @Success 200 {object} projectcost.Costs "Costs"
// @Failure 400 {object} responses.ErrorResponse "Invalid window"
// @Router /v1/admin/active-org/projects/costs [get]
func (h *Handler) Costs(c *gin.Context) {
	orgID, _, ok := principal(c)
	if !ok {
		return
	}
	start, end, ok := window(c)
	if !ok {
		return
	}
	costs, err := h.service.Costs(c.Request.Context(), orgID, start, end)
	if err != nil {
		refuse(c, err, "Failed to read cost by project")
		return
	}
	c.JSON(http.StatusOK, costs)
}

// Breakdown
// @Summary Cost of one project by team and by model
// @Description The team is that of the API key. Requests of a key without a team have an empty team name. There is no split by person.
// @Tags Projects API
// @Security BearerAuth
// @Produce json
// @Param projectId path string true "Project id"
// @Param start_date query string false "Start (YYYY-MM-DD or RFC 3339), default 30 days ago"
// @Param end_date query string false "End (YYYY-MM-DD, inclusive, or RFC 3339), default now"
// @Success 200 {object} projectcost.Breakdown "Costs"
// @Failure 400 {object} responses.ErrorResponse "Invalid window"
// @Failure 404 {object} responses.ErrorResponse "No such project"
// @Router /v1/admin/active-org/projects/{projectId}/costs [get]
func (h *Handler) Breakdown(c *gin.Context) {
	orgID, _, ok := principal(c)
	if !ok {
		return
	}
	start, end, ok := window(c)
	if !ok {
		return
	}
	breakdown, err := h.service.Breakdown(c.Request.Context(), orgID, c.Param("projectId"), start, end)
	if err != nil {
		refuse(c, err, "Failed to read the cost of the project")
		return
	}
	c.JSON(http.StatusOK, breakdown)
}

// Suggestions
// @Summary Repositories without a project
// @Description The dearest `repo:` tags of the last 30 days that no project has. `tokevo launch` sends such a tag from a repository.
// @Tags Projects API
// @Security BearerAuth
// @Produce json
// @Success 200 {object} projects.SuggestionsResponse "Tags"
// @Router /v1/admin/active-org/projects/suggestions [get]
func (h *Handler) Suggestions(c *gin.Context) {
	orgID, _, ok := principal(c)
	if !ok {
		return
	}
	tags, err := h.service.Suggestions(c.Request.Context(), orgID)
	if err != nil {
		refuse(c, err, "Failed to read repository tags")
		return
	}
	c.JSON(http.StatusOK, SuggestionsResponse{Data: tags})
}

// Mine
// @Summary Projects the caller worked on
// @Description Only projects in which the caller has requests in the window, with the caller's own part. The cost of the whole project is included only where the organization shows usage to its members.
// @Tags Projects API
// @Security BearerAuth
// @Produce json
// @Param start_date query string false "Start (YYYY-MM-DD or RFC 3339), default 30 days ago"
// @Param end_date query string false "End (YYYY-MM-DD, inclusive, or RFC 3339), default now"
// @Success 200 {object} projectcost.MemberProjects "Projects"
// @Failure 400 {object} responses.ErrorResponse "Invalid window"
// @Router /v1/usage/active-org/projects [get]
func (h *Handler) Mine(c *gin.Context) {
	orgID, userID, ok := principal(c)
	if !ok {
		return
	}
	totals, err := h.features.FeatureEnabled(c.Request.Context(), orgID, organization.FeatureMemberUsageTransparency)
	if err != nil {
		refuse(c, err, "Failed to resolve the organization")
		return
	}
	start, end, ok := window(c)
	if !ok {
		return
	}
	mine, err := h.service.Mine(c.Request.Context(), orgID, strconv.FormatInt(userID, 10), start, end, totals)
	if err != nil {
		refuse(c, err, "Failed to read your projects")
		return
	}
	c.JSON(http.StatusOK, mine)
}

// Week
// @Summary Summary of the last complete week
// @Description Monday to Monday in UTC: the total and its change, the projects that changed most, the projects near or over their budget and the cost in no project.
// @Tags Projects API
// @Security BearerAuth
// @Produce json
// @Success 200 {object} projects.WeekResponse "Summary"
// @Router /v1/admin/active-org/weekly-summary [get]
func (h *Handler) Week(c *gin.Context) {
	orgID, _, ok := principal(c)
	if !ok {
		return
	}
	week, err := h.service.LastWeek(c.Request.Context(), orgID)
	if err != nil {
		refuse(c, err, "Failed to read the weekly summary")
		return
	}
	on, err := h.weekly.Email(c.Request.Context(), orgID)
	if err != nil {
		refuse(c, err, "Failed to read the weekly summary settings")
		return
	}
	unusual, err := h.spend.Email(c.Request.Context(), orgID)
	if err != nil {
		refuse(c, err, "Failed to read the weekly summary settings")
		return
	}
	c.JSON(http.StatusOK, WeekResponse{Week: *week, EmailAdmins: on, EmailUnusualDays: unusual, EmailConfigured: h.weekly.EmailConfigured()})
}

// SaveWeekSettings
// @Summary Turn the weekly email and the unusual day email on or off
// @Tags Projects API
// @Security BearerAuth
// @Accept json
// @Produce json
// @Param payload body projects.WeekSettings true "Settings"
// @Success 200 {object} projects.WeekSettings "Saved"
// @Router /v1/admin/active-org/weekly-summary/settings [put]
func (h *Handler) SaveWeekSettings(c *gin.Context) {
	orgID, userID, ok := principal(c)
	var req WeekSettings
	if !ok || !bind(c, &req) {
		return
	}
	var by *uint
	if userID > 0 {
		id := uint(userID)
		by = &id
	}
	err := h.weekly.SetEmail(c.Request.Context(), orgID, req.EmailAdmins, by)
	if err == nil && req.EmailUnusualDays != nil {
		err = h.spend.SetEmail(c.Request.Context(), orgID, *req.EmailUnusualDays, by)
	}
	if err != nil {
		refuse(c, err, "Failed to save the setting")
	} else {
		c.JSON(http.StatusOK, req)
	}
	h.record(c, "weekly_summary.settings", "organization_weekly_summary", strconv.FormatUint(uint64(orgID), 10), req, err)
}
