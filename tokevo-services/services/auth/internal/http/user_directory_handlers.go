package httpapi

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"tokevo/auth/internal/application"
	"tokevo/auth/internal/domain/apikey"
	authpostgres "tokevo/auth/internal/repository/postgres"
)

type directoryKeyResponse struct {
	ID             string     `json:"id"`
	Name           string     `json:"name"`
	Prefix         string     `json:"prefix"`
	Suffix         string     `json:"suffix"`
	Source         string     `json:"source"`
	Kind           string     `json:"kind"`
	IsSystem       bool       `json:"is_system"`
	Status         string     `json:"status"`
	OrganizationID int64      `json:"organization_id,omitempty"`
	DefaultTeamID  int64      `json:"default_team_id,omitempty"`
	ClientName     string     `json:"client_name,omitempty"`
	AgentType      string     `json:"agent_type,omitempty"`
	AgentLabel     string     `json:"agent_label,omitempty"`
	AgentID        string     `json:"agent_id,omitempty"`
	CreatedAt      time.Time  `json:"created_at"`
	ExpiresAt      time.Time  `json:"expires_at"`
	LastUsedAt     *time.Time `json:"last_used_at,omitempty"`
	RevokedAt      *time.Time `json:"revoked_at,omitempty"`
	DisabledAt     *time.Time `json:"disabled_at,omitempty"`
}

type directorySessionResponse struct {
	ID        string     `json:"id"`
	CreatedAt time.Time  `json:"created_at"`
	ExpiresAt time.Time  `json:"expires_at"`
	RevokedAt *time.Time `json:"revoked_at,omitempty"`
	Live      bool       `json:"live"`
}

type directoryCLILoginResponse struct {
	ID         string     `json:"id"`
	ClientName string     `json:"client_name,omitempty"`
	Status     string     `json:"status"`
	ApprovedAt *time.Time `json:"approved_at,omitempty"`
	ClaimedAt  *time.Time `json:"claimed_at,omitempty"`
	ExpiresAt  time.Time  `json:"expires_at"`
	CreatedAt  time.Time  `json:"created_at"`
}

type directoryOrgResponse struct {
	ID         int64  `json:"id"`
	PublicID   string `json:"public_id"`
	Name       string `json:"name"`
	Slug       string `json:"slug"`
	Role       string `json:"role"`
	Active     bool   `json:"active"`
	IsPersonal bool   `json:"is_personal"`
}

type directorySummaryResponse struct {
	UserID             string     `json:"user_id"`
	KeysTotal          int64      `json:"keys_total"`
	KeysLive           int64      `json:"keys_live"`
	LastKeyUsedAt      *time.Time `json:"last_key_used_at,omitempty"`
	FirstKeyCreatedAt  *time.Time `json:"first_key_created_at,omitempty"`
	Disabled           bool       `json:"disabled"`
	OrgCount           int64      `json:"org_count"`
	PrimaryOrgName     string     `json:"primary_org_name,omitempty"`
	PrimaryOrgRole     string     `json:"primary_org_role,omitempty"`
	PrimaryOrgPersonal bool       `json:"primary_org_is_personal"`
	LiveSessions       int64      `json:"live_sessions"`
	PlatformAdmin      bool       `json:"platform_admin"`
	PlatformRoles      []string   `json:"platform_roles"`
}

func handleUserDirectoryRoutes(c *gin.Context, store *authpostgres.Store, serviceTokens *application.ServiceTokenService) bool {
	path := c.Request.URL.Path
	if c.Request.Method == http.MethodGet &&
		(path == "/api/auth/internal/users/service-principal-names" || path == "/auth/internal/users/service-principal-names") {
		handleServicePrincipalNames(c, store, serviceTokens)
		return true
	}

	if c.Request.Method == http.MethodGet &&
		(path == "/api/auth/internal/users/directory" || path == "/auth/internal/users/directory") {
		if _, ok := requireServiceToken(c, serviceTokens, internalUserAdminAudience); !ok {
			return true
		}
		if store == nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "auth store unavailable"})
			return true
		}
		handleDirectorySummaries(c, store)
		return true
	}

	if c.Request.Method == http.MethodGet &&
		(path == "/api/auth/internal/users/directory/platform-roles" || path == "/auth/internal/users/directory/platform-roles") {
		if _, ok := requireServiceToken(c, serviceTokens, internalUserAdminAudience); !ok {
			return true
		}
		if store == nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "auth store unavailable"})
			return true
		}
		handlePlatformRoleHolders(c, store)
		return true
	}

	if c.Request.Method == http.MethodGet &&
		(path == "/api/auth/internal/users/directory/platform-role-names" || path == "/auth/internal/users/directory/platform-role-names") {
		if _, ok := requireServiceToken(c, serviceTokens, internalUserAdminAudience); !ok {
			return true
		}
		if store == nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "auth store unavailable"})
			return true
		}
		names, err := store.PlatformRoleNames(c.Request.Context())
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to list platform roles"})
			return true
		}
		c.JSON(http.StatusOK, gin.H{"data": names, "total": len(names)})
		return true
	}

	userID, segments, ok := internalUserPathSegments(path)
	if !ok || len(segments) == 0 {
		return false
	}

	switch {
	case c.Request.Method == http.MethodGet && len(segments) == 1 && segments[0] == "api-keys":
		if _, ok := requireServiceToken(c, serviceTokens, internalUserAdminAudience); !ok {
			return true
		}
		if store == nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "auth store unavailable"})
			return true
		}
		handleDirectoryAPIKeys(c, store, userID)
		return true

	case c.Request.Method == http.MethodGet && len(segments) == 1 && segments[0] == "sessions":
		if _, ok := requireServiceToken(c, serviceTokens, internalUserAdminAudience); !ok {
			return true
		}
		if store == nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "auth store unavailable"})
			return true
		}
		handleDirectorySessions(c, store, userID)
		return true

	case c.Request.Method == http.MethodPost && len(segments) == 2 &&
		segments[0] == "sessions" && segments[1] == "revoke":
		if _, ok := requireServiceToken(c, serviceTokens, internalUserAdminAudience); !ok {
			return true
		}
		if store == nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "auth store unavailable"})
			return true
		}
		handleDirectoryRevokeSessions(c, store, userID)
		return true

	case c.Request.Method == http.MethodDelete && len(segments) == 1 && segments[0] == "second-factor":
		if _, ok := requireServiceToken(c, serviceTokens, internalUserAdminAudience); !ok {
			return true
		}
		if store == nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "auth store unavailable"})
			return true
		}
		handleDirectoryResetSecondFactor(c, store, userID)
		return true

	case c.Request.Method == http.MethodGet && len(segments) == 1 && segments[0] == "organizations":
		if _, ok := requireServiceToken(c, serviceTokens, internalUserAdminAudience); !ok {
			return true
		}
		if store == nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "auth store unavailable"})
			return true
		}
		handleDirectoryOrganizations(c, store, userID)
		return true
	}

	return false
}

func handleDirectoryAPIKeys(c *gin.Context, store *authpostgres.Store, userID int64) {
	keys, err := store.ListAPIKeys(c.Request.Context(), userID, true)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to list api keys"})
		return
	}
	now := time.Now()
	data := make([]directoryKeyResponse, 0, len(keys))
	for _, k := range keys {
		kind := k.Kind
		if kind == "" {
			kind = apikey.KindInference
		}
		data = append(data, directoryKeyResponse{
			ID:             k.ID,
			Name:           k.Name,
			Prefix:         k.Prefix,
			Suffix:         k.Suffix,
			Source:         k.Source,
			Kind:           string(kind),
			IsSystem:       k.IsSystem,
			Status:         apikey.Status(k, now),
			OrganizationID: k.OrganizationID,
			DefaultTeamID:  k.DefaultTeamID,
			ClientName:     k.ClientName,
			AgentType:      k.AgentType,
			AgentLabel:     k.AgentLabel,
			AgentID:        k.AgentID,
			CreatedAt:      k.CreatedAt,
			ExpiresAt:      k.ExpiresAt,
			LastUsedAt:     k.LastUsedAt,
			RevokedAt:      k.RevokedAt,
			DisabledAt:     k.DisabledAt,
		})
	}
	c.JSON(http.StatusOK, gin.H{"data": data, "total": len(data)})
}

func handleDirectorySessions(c *gin.Context, store *authpostgres.Store, userID int64) {
	ctx := c.Request.Context()
	sessions, err := store.AdminListSessions(ctx, userID, parseLimit(c.Query("limit"), 50, 200))
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to list sessions"})
		return
	}
	now := time.Now()
	data := make([]directorySessionResponse, 0, len(sessions))
	live := 0
	for _, s := range sessions {
		ok := s.Live(now)
		if ok {
			live++
		}
		data = append(data, directorySessionResponse{
			ID:        s.ID,
			CreatedAt: s.CreatedAt,
			ExpiresAt: s.ExpiresAt,
			RevokedAt: s.RevokedAt,
			Live:      ok,
		})
	}

	cli, err := store.ListCLILogins(ctx, userID, 20)
	if err != nil {
		cli = nil
	}
	cliData := make([]directoryCLILoginResponse, 0, len(cli))
	for _, r := range cli {
		cliData = append(cliData, directoryCLILoginResponse{
			ID:         r.ID,
			ClientName: r.ClientName,
			Status:     r.Status,
			ApprovedAt: r.ApprovedAt,
			ClaimedAt:  r.ClaimedAt,
			ExpiresAt:  r.ExpiresAt,
			CreatedAt:  r.CreatedAt,
		})
	}

	secondFactor, err := store.SecondFactorEnabled(ctx, userID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to read the authenticator"})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"second_factor": secondFactor,
		"data":          data,
		"live":          live,
		"total":         len(data),
		"cli_logins":    cliData,
		"cli_ephemeral": true,
	})
}

func handleDirectoryRevokeSessions(c *gin.Context, store *authpostgres.Store, userID int64) {
	revoked, err := store.AdminRevokeSessions(c.Request.Context(), userID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to revoke sessions"})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"user_id": strconv.FormatInt(userID, 10),
		"revoked": revoked,
	})
}

func handleDirectoryResetSecondFactor(c *gin.Context, store *authpostgres.Store, userID int64) {
	actorID, err := strconv.ParseInt(c.Query("actor_id"), 10, 64)
	if err != nil || actorID <= 0 || actorID == userID {
		c.JSON(http.StatusBadRequest, gin.H{"error": "actor_id must name another administrator"})
		return
	}
	reset, err := store.RemoveSecondFactor(c.Request.Context(), userID, actorID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to reset the authenticator"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"user_id": strconv.FormatInt(userID, 10), "reset": reset})
}

func handleDirectoryOrganizations(c *gin.Context, store *authpostgres.Store, userID int64) {
	orgs, err := store.ListUserOrganizations(c.Request.Context(), userID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to list organizations"})
		return
	}
	data := make([]directoryOrgResponse, 0, len(orgs))
	for _, o := range orgs {
		data = append(data, directoryOrgResponse{
			ID:         o.ID,
			PublicID:   o.PublicID,
			Name:       o.Name,
			Slug:       o.Slug,
			Role:       o.Role,
			Active:     o.Active,
			IsPersonal: o.IsPersonal,
		})
	}
	c.JSON(http.StatusOK, gin.H{"data": data, "total": len(data)})
}

func handleDirectorySummaries(c *gin.Context, store *authpostgres.Store) {
	ids := parseUserIDCSV(c.Query("ids"))
	if len(ids) == 0 {
		c.JSON(http.StatusOK, gin.H{"data": []directorySummaryResponse{}})
		return
	}
	if len(ids) > 200 {
		ids = ids[:200]
	}
	summaries, err := store.DirectorySummaries(c.Request.Context(), ids)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to summarize users"})
		return
	}
	data := make([]directorySummaryResponse, 0, len(summaries))
	for _, id := range ids {
		s, ok := summaries[id]
		if !ok {
			continue
		}
		data = append(data, directorySummaryResponse{
			UserID:             strconv.FormatInt(s.UserID, 10),
			KeysTotal:          s.KeysTotal,
			KeysLive:           s.KeysLive,
			LastKeyUsedAt:      s.LastKeyUsedAt,
			FirstKeyCreatedAt:  s.FirstKeyCreated,
			Disabled:           s.Disabled,
			OrgCount:           s.OrgCount,
			PrimaryOrgName:     s.PrimaryOrgName,
			PrimaryOrgRole:     s.PrimaryOrgRole,
			PrimaryOrgPersonal: s.PrimaryOrgIsPer,
			LiveSessions:       s.LiveSessions,
			PlatformAdmin:      s.PlatformAdmin,
			PlatformRoles:      nonNilStrings(s.PlatformRoles),
		})
	}
	c.JSON(http.StatusOK, gin.H{"data": data, "total": len(data)})
}

type platformRoleHolderResponse struct {
	UserID string   `json:"user_id"`
	Roles  []string `json:"roles"`
}

func handlePlatformRoleHolders(c *gin.Context, store *authpostgres.Store) {
	var roles []string
	raw := strings.TrimSpace(c.Query("roles"))
	if raw != "" && raw != "*" {
		for _, part := range strings.Split(raw, ",") {
			name := strings.TrimSpace(part)
			if name == "" {
				continue
			}
			if !validRoleName(name) {
				c.JSON(http.StatusBadRequest, gin.H{"error": "invalid role name"})
				return
			}
			roles = append(roles, name)
		}
	}
	holders, err := store.PlatformRoleHolders(c.Request.Context(), roles)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to list platform role holders"})
		return
	}
	data := make([]platformRoleHolderResponse, 0, len(holders))
	for id, r := range holders {
		data = append(data, platformRoleHolderResponse{UserID: strconv.FormatInt(id, 10), Roles: nonNilStrings(r)})
	}
	c.JSON(http.StatusOK, gin.H{"data": data, "total": len(data), "complete": true})
}

func validRoleName(name string) bool {
	if name == "" || len(name) > 64 {
		return false
	}
	for _, r := range name {
		if (r < 'a' || r > 'z') && (r < '0' || r > '9') && r != '_' && r != '-' {
			return false
		}
	}
	return true
}

func nonNilStrings(in []string) []string {
	if in == nil {
		return []string{}
	}
	return in
}

func internalUserPathSegments(path string) (int64, []string, bool) {
	for _, prefix := range []string{"/api/auth/internal/users/", "/auth/internal/users/"} {
		if !strings.HasPrefix(path, prefix) {
			continue
		}
		remainder := strings.Trim(strings.TrimPrefix(path, prefix), "/")
		if remainder == "" {
			return 0, nil, false
		}
		parts := strings.Split(remainder, "/")
		userID, err := strconv.ParseInt(parts[0], 10, 64)
		if err != nil || userID <= 0 {
			return 0, nil, false
		}
		return userID, parts[1:], true
	}
	return 0, nil, false
}

func parseLimit(raw string, fallback, max int) int {
	n, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil || n <= 0 {
		return fallback
	}
	if n > max {
		return max
	}
	return n
}
