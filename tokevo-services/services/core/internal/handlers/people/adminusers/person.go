package adminusers

import (
	"context"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"tokevo/core/internal/application/audit"
	"tokevo/core/internal/domain/people/authz"
	"tokevo/core/internal/domain/people/persondirectory"
	middleware "tokevo/core/internal/middleware"
)

type AuthDirectory interface {
	UserAPIKeys(ctx context.Context, userID uint) ([]persondirectory.AuthAPIKey, error)
	UserSessions(ctx context.Context, userID uint) (persondirectory.AuthSessions, error)
	UserOrganizations(ctx context.Context, userID uint) ([]persondirectory.AuthOrg, error)
	DirectorySummaries(ctx context.Context, userIDs []uint) (map[uint]persondirectory.AuthSummary, error)
	AllDisabledUserIDs(ctx context.Context) (map[uint]bool, error)
	RevokeUserSessions(ctx context.Context, userID uint) (int64, error)
	ResetSecondFactor(ctx context.Context, userID, actorID uint) (bool, error)
}

type PersonHandler struct {
	directory *persondirectory.Service
	authDir   AuthDirectory
	audit     *audit.AdminAuditLogger
	access    authz.AccessReader
}

func NewPersonHandler(
	directory *persondirectory.Service,
	authDir AuthDirectory,
	auditLogger *audit.AdminAuditLogger,
	access authz.AccessReader,
) *PersonHandler {
	return &PersonHandler{directory: directory, authDir: authDir, audit: auditLogger, access: access}
}

type activityDTO struct {
	At     *time.Time `json:"at,omitempty"`
	Kind   string     `json:"kind,omitempty"`
	Client string     `json:"client,omitempty"`
}

type usageDTO struct {
	Requests     int64      `json:"requests"`
	Tokens       int64      `json:"tokens"`
	PromptTokens int64      `json:"prompt_tokens"`
	OutputTokens int64      `json:"output_tokens"`
	CostUSD      float64    `json:"cost_usd"`
	ActiveDays   int        `json:"active_days"`
	LastRequest  *time.Time `json:"last_request_at,omitempty"`
}

type errorsDTO struct {
	Total          int64   `json:"total"`
	Failed         int64   `json:"failed"`
	Rate           float64 `json:"rate"`
	DominantClass  string  `json:"dominant_class,omitempty"`
	DominantStatus int     `json:"dominant_status,omitempty"`
	WindowHours    int     `json:"window_hours"`
}

type membershipDTO struct {
	OrganizationID uint       `json:"organization_id"`
	PublicID       string     `json:"public_id,omitempty"`
	Name           string     `json:"name"`
	Slug           string     `json:"slug,omitempty"`
	Role           string     `json:"role,omitempty"`
	IsPersonal     bool       `json:"is_personal"`
	IsOwner        bool       `json:"is_owner"`
	JoinedAt       *time.Time `json:"joined_at,omitempty"`
}

type keysDTO struct {
	Total        int64      `json:"total"`
	Live         int64      `json:"live"`
	LastUsedAt   *time.Time `json:"last_used_at,omitempty"`
	FirstCreated *time.Time `json:"first_created_at,omitempty"`
	Known        bool       `json:"known"`
}

type personDTO struct {
	ID          string  `json:"id"`
	Email       *string `json:"email,omitempty"`
	Username    *string `json:"username,omitempty"`
	Name        *string `json:"name,omitempty"`
	Picture     *string `json:"picture,omitempty"`
	Object      string  `json:"object"`
	IsAdmin     bool    `json:"is_admin"`
	Enabled     bool    `json:"enabled"`
	CreatedAt   string  `json:"created_at"`
	UpdatedAt   string  `json:"updated_at"`
	LastLoginAt *string `json:"last_login_at,omitempty"`

	Provider           string          `json:"provider,omitempty"`
	LastActivity       activityDTO     `json:"last_activity"`
	LoginCount         int64           `json:"login_count"`
	Usage              usageDTO        `json:"usage"`
	Errors             errorsDTO       `json:"errors"`
	Spark              []int64         `json:"spark,omitempty"`
	Memberships        []membershipDTO `json:"memberships"`
	Keys               keysDTO         `json:"keys"`
	LiveSessions       int64           `json:"live_sessions"`
	OrgCount           int64           `json:"org_count"`
	PrimaryOrg         string          `json:"primary_org,omitempty"`
	PrimaryOrgRole     string          `json:"primary_org_role,omitempty"`
	PrimaryOrgPersonal bool            `json:"primary_org_is_personal"`
	PlatformRoles      []string        `json:"platform_roles"`
	OrgTeams           []orgTeamRefDTO `json:"org_teams,omitempty"`
	OrgDisabled        *bool           `json:"org_disabled,omitempty"`
	OrgDisabledAt      *time.Time      `json:"org_disabled_at,omitempty"`
}

// ListUsers serves GET /v1/admin/users.
//
// Replaces the previous handler and keeps its contract: limit, offset, search
// and ids behave exactly as before, and every field the old response carried
// is still present with the same name. `enabled` is now honoured — it was
// accepted and silently ignored, so the console's Enabled / Disabled filter
// did nothing.
//
// @Summary      List people (platform directory)
// @Description  All filters are ANDed in SQL before pagination. org_id accepts the numeric id or the org public id; team_id (+ include_descendants) requires org_id and must belong to it; org_role is a comma list of owner, admin, billing_admin, member (owner = organizations.owner_id); platform_role is a comma list of platform role names and/or none, resolved from auth (502 when auth cannot answer).
// @Tags         Admin People
// @Produce      json
// @Param        limit                query  int     false  "Page size (max 200)"
// @Param        offset               query  int     false  "Offset"
// @Param        search               query  string  false  "Name, email or username"
// @Param        activity             query  string  false  "active_today | idle_14d | never_logged_in | never_requested | errors_24h"
// @Param        sort                 query  string  false  "last_active | created | requests | name"
// @Param        enabled              query  bool    false  "Only enabled (true) or suspended (false) accounts"
// @Param        personal_only        query  bool    false  "Only people in no company organization"
// @Param        org_id               query  string  false  "Organization id or public id"
// @Param        team_id              query  string  false  "Team id or public id (requires org_id)"
// @Param        include_descendants  query  bool    false  "With team_id: include sub-teams"
// @Param        org_role             query  string  false  "Comma list: owner,admin,billing_admin,member"
// @Param        platform_role        query  string  false  "Comma list of platform roles and/or none"
// @Param        include_disabled     query  bool    false  "With org_id: also list members disabled in that organization (rows carry org_disabled / org_disabled_at)"
// @Success      200  {object}  map[string]interface{}
// @Failure      400  {object}  map[string]interface{}
// @Failure      502  {object}  map[string]interface{}
// @Router       /v1/admin/users [get]
func (h *PersonHandler) ListUsers(c *gin.Context) {
	if h == nil || h.directory == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "directory unavailable"})
		return
	}
	ctx := c.Request.Context()

	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "20"))
	offset, _ := strconv.Atoi(c.DefaultQuery("offset", "0"))
	window, ok := requestWindow(c)
	if !ok {
		return
	}

	q := persondirectory.ListQuery{
		Limit:        limit,
		Offset:       offset,
		Search:       strings.TrimSpace(c.Query("search")),
		Activity:     strings.TrimSpace(c.Query("activity")),
		Sort:         strings.TrimSpace(c.Query("sort")),
		PersonalOnly: isTruthy(c.Query("personal_only")),
		Window:       window,
	}
	ids, ok := explicitPersonIDs(c)
	if !ok {
		return
	}
	if len(ids) > 0 {
		h.listUsersByID(c, ids, window)
		return
	}
	emptyFilter, ok := h.applyDirectoryFilters(c, &q)
	if !ok {
		return
	}

	if raw := strings.TrimSpace(c.Query("enabled")); raw != "" {
		if h.authDir == nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "auth service not configured"})
			return
		}
		disabled, derr := h.authDir.AllDisabledUserIDs(ctx)
		if derr != nil {
			c.JSON(http.StatusBadGateway, gin.H{
				"error": "cannot apply the enabled filter: auth did not answer which accounts are suspended",
			})
			return
		}
		suspended := !isTruthy(raw)
		q.Suspended = &suspended
		q.SuspendedIDs = make([]uint, 0, len(disabled))
		for id := range disabled {
			q.SuspendedIDs = append(q.SuspendedIDs, id)
		}
		sort.Slice(q.SuspendedIDs, func(i, j int) bool { return q.SuspendedIDs[i] < q.SuspendedIDs[j] })
	}

	var result persondirectory.ListResult
	if emptyFilter {
		result.People = []persondirectory.Person{}
	} else {
		var err error
		result, err = h.directory.List(ctx, q)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to list users"})
			return
		}
	}
	h.writePeoplePage(c, result, window)
}

func (h *PersonHandler) listUsersByID(c *gin.Context, ids []uint, window persondirectory.Window) {
	var result persondirectory.ListResult
	for _, id := range ids {
		p, err := h.directory.Detail(c.Request.Context(), id, window)
		if err != nil || p == nil {
			continue
		}
		result.People = append(result.People, p.Person)
	}
	result.Total = int64(len(result.People))
	h.writePeoplePage(c, result, window)
}

func (h *PersonHandler) writePeoplePage(c *gin.Context, result persondirectory.ListResult, window persondirectory.Window) {
	people := h.mergeAuthFacts(c.Request.Context(), result.People)
	c.JSON(http.StatusOK, gin.H{
		"data":  people,
		"total": result.Total,
		"window": gin.H{
			"start": window.Start.Format(time.RFC3339),
			"end":   window.End.Format(time.RFC3339),
		},
	})
}

func explicitPersonIDs(c *gin.Context) ([]uint, bool) {
	raw := strings.TrimSpace(c.Query("ids"))
	if raw == "" {
		return nil, true
	}
	var ids []uint
	for _, part := range strings.Split(raw, ",") {
		id, err := strconv.ParseUint(strings.TrimSpace(part), 10, 64)
		if err != nil || id == 0 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "ids must be a comma list of user ids"})
			return nil, false
		}
		ids = append(ids, uint(id))
	}
	return ids, true
}

func (h *PersonHandler) mergeAuthFacts(ctx context.Context, people []persondirectory.Person) []personDTO {
	ids := make([]uint, 0, len(people))
	for i := range people {
		ids = append(ids, people[i].ID)
	}
	var summaries map[uint]persondirectory.AuthSummary
	if h.authDir != nil && len(ids) > 0 {
		if s, err := h.authDir.DirectorySummaries(ctx, ids); err == nil {
			summaries = s
		}
	}

	out := make([]personDTO, 0, len(people))
	for i := range people {
		p := people[i]
		dto := toPersonDTO(p)
		if s, ok := summaries[p.ID]; ok {
			dto.Enabled = !s.Disabled
			dto.IsAdmin = s.PlatformAdmin
			dto.PlatformRoles = s.PlatformRoles
			dto.Keys = keysDTO{
				Total:        s.KeysTotal,
				Live:         s.KeysLive,
				LastUsedAt:   s.LastKeyUsedAt,
				FirstCreated: s.FirstKeyCreatedAt,
				Known:        true,
			}
			dto.LiveSessions = s.LiveSessions
			dto.OrgCount = s.OrgCount
			if dto.PrimaryOrg == "" {
				dto.PrimaryOrg = s.PrimaryOrgName
				dto.PrimaryOrgRole = s.PrimaryOrgRole
				dto.PrimaryOrgPersonal = s.PrimaryOrgPersonal
			}
		}
		out = append(out, dto)
	}
	return out
}

func (h *PersonHandler) GetUser(c *gin.Context) {
	userID, ok := pathUserID(c)
	if !ok {
		return
	}
	ctx := c.Request.Context()
	window, ok := requestWindow(c)
	if !ok {
		return
	}

	detail, err := h.directory.Detail(ctx, userID, window)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to load user"})
		return
	}
	if detail == nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "user not found"})
		return
	}

	dto := h.mergeAuthFacts(ctx, []persondirectory.Person{detail.Person})[0]

	var authOrgs []persondirectory.AuthOrg
	if h.authDir != nil {
		authOrgs, _ = h.authDir.UserOrganizations(ctx, userID)
	}

	body := gin.H{
		"user":               dto,
		"organizations":      dto.Memberships,
		"auth_organizations": authOrgs,
		"daily":              detail.Daily,
		"breakdown":          detail.Breakdown,
		"window": gin.H{
			"start": window.Start.Format(time.RFC3339),
			"end":   window.End.Format(time.RFC3339),
		},
	}
	if detail.LoginHistoryFrom != nil {
		body["login_history_from"] = detail.LoginHistoryFrom.Format(time.RFC3339)
	}
	c.JSON(http.StatusOK, body)
}

func (h *PersonHandler) ListUserAPIKeys(c *gin.Context) {
	userID, ok := pathUserID(c)
	if !ok {
		return
	}
	if h.authDir == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "auth service not configured"})
		return
	}
	keys, err := h.authDir.UserAPIKeys(c.Request.Context(), userID)
	if err != nil {
		c.JSON(http.StatusBadGateway, gin.H{"error": "failed to load api keys from auth"})
		return
	}
	if keys == nil {
		keys = []persondirectory.AuthAPIKey{}
	}
	c.JSON(http.StatusOK, gin.H{"data": keys, "total": len(keys)})
}

func (h *PersonHandler) ListUserSessions(c *gin.Context) {
	userID, ok := pathUserID(c)
	if !ok {
		return
	}
	window, ok := requestWindow(c)
	if !ok {
		return
	}
	if h.authDir == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "auth service not configured"})
		return
	}
	ctx := c.Request.Context()
	sessions, err := h.authDir.UserSessions(ctx, userID)
	if err != nil {
		c.JSON(http.StatusBadGateway, gin.H{"error": "failed to load sessions from auth"})
		return
	}
	if sessions.Sessions == nil {
		sessions.Sessions = []persondirectory.AuthSession{}
	}
	if sessions.CLILogins == nil {
		sessions.CLILogins = []persondirectory.AuthCLILogin{}
	}

	logins, _ := h.directory.ListLoginEvents(ctx, userID, window, 100)
	history := make([]gin.H, 0, len(logins))
	for _, l := range logins {
		history = append(history, gin.H{
			"at":          l.OccurredAt.Format(time.RFC3339),
			"method":      l.Method,
			"provider":    l.Provider,
			"client_name": l.ClientName,
			"ip_hash":     l.IPHash,
			"user_agent":  l.UserAgent,
		})
	}

	c.JSON(http.StatusOK, gin.H{
		"data":          sessions.Sessions,
		"live":          sessions.Live,
		"cli_logins":    sessions.CLILogins,
		"cli_ephemeral": true,
		"second_factor": sessions.SecondFactor,
		"login_history": history,
	})
}

func (h *PersonHandler) RevokeUserSessions(c *gin.Context) {
	userID, ok := pathUserID(c)
	if !ok {
		return
	}
	if h.authDir == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "auth service not configured"})
		return
	}
	if principal, found := middleware.PrincipalFromContext(c); found {
		if selfID, perr := strconv.ParseUint(principal.ID, 10, 64); perr == nil && uint(selfID) == userID {
			c.JSON(http.StatusBadRequest, gin.H{"error": "cannot revoke your own sessions"})
			return
		}
	}

	revoked, err := h.authDir.RevokeUserSessions(c.Request.Context(), userID)
	if err != nil {
		h.logAudit(c, "revoke_user_sessions", "user", fmt.Sprintf("%d", userID),
			gin.H{"revoked": 0}, http.StatusBadGateway, err)
		c.JSON(http.StatusBadGateway, gin.H{"error": "failed to revoke sessions"})
		return
	}
	h.logAudit(c, "revoke_user_sessions", "user", fmt.Sprintf("%d", userID),
		gin.H{"revoked": revoked}, http.StatusOK, nil)
	c.JSON(http.StatusOK, gin.H{"revoked": revoked})
}

func (h *PersonHandler) GetUserUsage(c *gin.Context) {
	userID, ok := pathUserID(c)
	if !ok {
		return
	}
	ctx := c.Request.Context()
	window, ok := requestWindow(c)
	if !ok {
		return
	}

	detail, err := h.directory.Detail(ctx, userID, window)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to load usage"})
		return
	}
	if detail == nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "user not found"})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"usage":     toUsageDTO(detail.Person.Usage),
		"errors":    toErrorsDTO(detail.Person.Errors),
		"daily":     detail.Daily,
		"breakdown": detail.Breakdown,
		"basis":     "metered",
		"window": gin.H{
			"start": window.Start.Format(time.RFC3339),
			"end":   window.End.Format(time.RFC3339),
		},
	})
}

func (h *PersonHandler) GetUserActivity(c *gin.Context) {
	userID, ok := pathUserID(c)
	if !ok {
		return
	}
	window, ok := requestWindow(c)
	if !ok {
		return
	}
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "100"))

	var kinds []string
	if raw := strings.TrimSpace(c.Query("kinds")); raw != "" {
		kinds = strings.Split(raw, ",")
	}

	events, err := h.directory.Timeline(c.Request.Context(), userID, window, kinds, limit)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to load activity"})
		return
	}
	if events == nil {
		events = []persondirectory.ActivityEvent{}
	}
	c.JSON(http.StatusOK, gin.H{
		"data":  events,
		"total": len(events),
		"window": gin.H{
			"start": window.Start.Format(time.RFC3339),
			"end":   window.End.Format(time.RFC3339),
		},
	})
}

func (h *PersonHandler) DirectoryStats(c *gin.Context) {
	stats, err := h.directory.Stats(c.Request.Context())
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to load directory stats"})
		return
	}
	body := gin.H{
		"total":           stats.Total,
		"active_today":    stats.ActiveToday,
		"idle_14d":        stats.Idle14d,
		"never_requested": stats.NeverRequested,
		"never_logged_in": stats.NeverLoggedIn,
		"errors_24h":      stats.WithErrors24h,
	}
	if h.authDir != nil {
		if disabled, err := h.authDir.AllDisabledUserIDs(c.Request.Context()); err == nil {
			body["disabled"] = len(disabled)
			body["enabled"] = stats.Total - int64(len(disabled))
		}
	}
	c.JSON(http.StatusOK, body)
}

func (h *PersonHandler) ListAudit(c *gin.Context) {
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "50"))
	offset, _ := strconv.Atoi(c.DefaultQuery("offset", "0"))
	q := persondirectory.AuditQuery{
		Actor:      strings.TrimSpace(c.Query("actor")),
		Action:     strings.TrimSpace(c.Query("action")),
		Resource:   strings.TrimSpace(c.Query("resource_type")),
		ResourceID: strings.TrimSpace(c.Query("resource_id")),
		Limit:      limit,
		Offset:     offset,
	}
	for name, at := range map[string]*time.Time{"from": &q.From, "to": &q.To} {
		raw := c.Query(name)
		if raw == "" {
			continue
		}
		t, ok := parseTime(raw)
		if !ok {
			c.JSON(http.StatusBadRequest, gin.H{"error": name + " is not a date"})
			return
		}
		*at = t
	}

	entries, total, err := h.directory.ListAudit(c.Request.Context(), q)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to list audit log"})
		return
	}
	if entries == nil {
		entries = []persondirectory.AuditEntry{}
	}
	c.JSON(http.StatusOK, gin.H{"data": entries, "total": total})
}

func (h *PersonHandler) logAudit(c *gin.Context, action, resourceType, resourceID string, payload any, status int, err error) {
	if h == nil || h.audit == nil {
		return
	}
	principal, _ := middleware.PrincipalFromContext(c)
	h.audit.Log(c.Request.Context(), audit.AdminAuditEntry{
		AdminUserID: principal.ID,
		AdminEmail:  principal.Email,
		Action:      action,
		Resource:    resourceType,
		ResourceID:  resourceID,
		Payload:     payload,
		StatusCode:  status,
		IPAddress:   c.ClientIP(),
		UserAgent:   c.Request.UserAgent(),
		Error:       err,
	})
}

func pathUserID(c *gin.Context) (uint, bool) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil || id == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid user ID"})
		return 0, false
	}
	return uint(id), true
}

const maxWindowDays = 92

func requestWindow(c *gin.Context) (persondirectory.Window, bool) {
	refuse := func(message string) (persondirectory.Window, bool) {
		c.JSON(http.StatusBadRequest, gin.H{"error": message})
		return persondirectory.Window{}, false
	}
	if raw := strings.TrimSpace(c.Query("window")); raw != "" {
		if days, err := strconv.Atoi(strings.TrimSuffix(raw, "d")); err != nil || days <= 0 {
			return refuse("window must be a number of days, such as 30d")
		}
	}
	for _, name := range []string{"start_date", "end_date"} {
		if raw := strings.TrimSpace(c.Query(name)); raw != "" {
			if _, ok := parseTime(raw); !ok {
				return refuse(name + " must be an RFC 3339 time or a YYYY-MM-DD date")
			}
		}
	}
	return parseWindow(c), true
}

func parseWindow(c *gin.Context) persondirectory.Window {
	end := time.Now().UTC()
	start := end.AddDate(0, 0, -30)

	if raw := strings.TrimSpace(c.Query("window")); raw != "" {
		if days, err := strconv.Atoi(strings.TrimSuffix(raw, "d")); err == nil && days > 0 {
			days = min(days, maxWindowDays)
			start = end.AddDate(0, 0, -days)
		}
	}
	if t, ok := parseTime(c.Query("start_date")); ok {
		start = t
	}
	if raw := strings.TrimSpace(c.Query("end_date")); raw != "" {
		if t, ok := parseTime(raw); ok {
			end = t
			if len(raw) == len(time.DateOnly) {
				end = t.AddDate(0, 0, 1).Add(-time.Nanosecond)
			}
		}
	}
	if !start.Before(end) {
		start = end.AddDate(0, 0, -30)
	}
	if earliest := end.AddDate(0, 0, -maxWindowDays); start.Before(earliest) {
		start = earliest
	}
	return persondirectory.Window{Start: start, End: end}
}

func parseTime(raw string) (time.Time, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return time.Time{}, false
	}
	for _, layout := range []string{time.RFC3339, "2006-01-02"} {
		if t, err := time.Parse(layout, raw); err == nil {
			return t.UTC(), true
		}
	}
	return time.Time{}, false
}

func isTruthy(raw string) bool {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "1", "true", "yes", "on":
		return true
	}
	return false
}

func toPersonDTO(p persondirectory.Person) personDTO {
	dto := personDTO{
		ID:        fmt.Sprintf("%d", p.ID),
		Object:    "user",
		Enabled:   true,
		CreatedAt: p.CreatedAt.Format("2006-01-02T15:04:05Z"),
		UpdatedAt: p.UpdatedAt.Format("2006-01-02T15:04:05Z"),
		Provider:  p.Provider,
		LastActivity: activityDTO{
			At:     p.LastActivity.At,
			Kind:   p.LastActivity.Kind,
			Client: p.LastActivity.Client,
		},
		LoginCount:  p.LoginCount,
		Usage:       toUsageDTO(p.Usage),
		Errors:      toErrorsDTO(p.Errors),
		Spark:       p.Spark,
		Memberships: toMembershipDTOs(p.Memberships),
	}
	if p.OrgTeams != nil {
		dto.OrgTeams = toOrgTeamRefDTOs(p.OrgTeams)
	}
	if p.OrgState != nil {
		disabled := p.OrgState.Disabled
		dto.OrgDisabled = &disabled
		dto.OrgDisabledAt = p.OrgState.DisabledAt
	}
	if p.Email != "" {
		v := p.Email
		dto.Email = &v
	}
	if p.Username != "" {
		v := p.Username
		dto.Username = &v
	}
	if p.Name != "" {
		v := p.Name
		dto.Name = &v
	}
	if p.Picture != "" {
		v := p.Picture
		dto.Picture = &v
	}
	if p.LastLoginAt != nil {
		v := p.LastLoginAt.Format("2006-01-02T15:04:05Z")
		dto.LastLoginAt = &v
	}
	for _, m := range p.Memberships {
		if !m.IsPersonal {
			dto.PrimaryOrg = m.Name
			dto.PrimaryOrgRole = m.Role
			dto.PrimaryOrgPersonal = false
			break
		}
	}
	if dto.PrimaryOrg == "" && len(p.Memberships) > 0 {
		dto.PrimaryOrg = p.Memberships[0].Name
		dto.PrimaryOrgRole = p.Memberships[0].Role
		dto.PrimaryOrgPersonal = p.Memberships[0].IsPersonal
	}
	dto.OrgCount = int64(len(p.Memberships))
	return dto
}

func toUsageDTO(u persondirectory.UsageStat) usageDTO {
	return usageDTO{
		Requests:     u.Requests,
		Tokens:       u.Tokens,
		PromptTokens: u.PromptTokens,
		OutputTokens: u.OutputTokens,
		CostUSD:      u.CostUSD,
		ActiveDays:   u.ActiveDays,
		LastRequest:  u.LastRequest,
	}
}

func toErrorsDTO(e persondirectory.ErrorStat) errorsDTO {
	return errorsDTO{
		Total:          e.Total,
		Failed:         e.Failed,
		Rate:           e.Rate(),
		DominantClass:  e.DominantClass,
		DominantStatus: e.DominantStatus,
		WindowHours:    24,
	}
}

func toMembershipDTOs(in []persondirectory.Membership) []membershipDTO {
	out := make([]membershipDTO, 0, len(in))
	for _, m := range in {
		out = append(out, membershipDTO{
			OrganizationID: m.OrganizationID,
			PublicID:       m.PublicID,
			Name:           m.Name,
			Slug:           m.Slug,
			Role:           m.Role,
			IsPersonal:     m.IsPersonal,
			IsOwner:        m.IsOwner,
			JoinedAt:       m.JoinedAt,
		})
	}
	return out
}
