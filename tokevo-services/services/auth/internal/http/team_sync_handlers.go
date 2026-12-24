package httpapi

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"tokevo/auth/internal/application"
	authpostgres "tokevo/auth/internal/repository/postgres"
)

func handleTeamSyncRoutes(c *gin.Context, store *authpostgres.Store, serviceTokenSvc *application.ServiceTokenService) bool {
	path := c.Request.URL.Path
	var rest string
	switch {
	case strings.HasPrefix(path, "/api/auth/internal/teams"):
		rest = strings.TrimPrefix(path, "/api/auth/internal/teams")
	case strings.HasPrefix(path, "/auth/internal/teams"):
		rest = strings.TrimPrefix(path, "/auth/internal/teams")
	default:
		return false
	}
	if c.Request.Method != http.MethodPost && c.Request.Method != http.MethodDelete {
		return false
	}
	if _, ok := requireServiceToken(c, serviceTokenSvc, "tokevo-auth"); !ok {
		return true
	}
	if store == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "auth store unavailable"})
		return true
	}

	switch {
	case c.Request.Method == http.MethodPost && strings.HasSuffix(rest, "/owner"):
		idStr := strings.TrimSuffix(strings.TrimPrefix(rest, "/"), "/owner")
		handleSyncTeamOwner(c, store, idStr)
		return true
	case c.Request.Method == http.MethodPost && strings.HasSuffix(rest, "/members"):
		idStr := strings.TrimSuffix(strings.TrimPrefix(rest, "/"), "/members")
		handleSyncTeamMember(c, store, idStr)
		return true
	case c.Request.Method == http.MethodDelete:
		teamStr, userStr, ok := splitMemberRemovalPath(rest)
		if !ok {
			return false
		}
		handleSyncTeamMemberRemoval(c, store, teamStr, userStr)
		return true
	default:
		return false
	}
}

type syncTeamOwnerRequest struct {
	UserID         int64 `json:"user_id"`
	OrganizationID int64 `json:"organization_id"`
}

func handleSyncTeamOwner(c *gin.Context, store *authpostgres.Store, idStr string) {
	teamID, ok := parsePositiveID(c, idStr, "team")
	if !ok {
		return
	}
	var req syncTeamOwnerRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request payload"})
		return
	}
	if req.UserID <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "user_id is required"})
		return
	}
	if err := store.SyncTeamOwner(c.Request.Context(), teamID, req.UserID, req.OrganizationID); err != nil {
		respondMembershipSyncError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

type syncTeamMemberRequest struct {
	UserID         int64  `json:"user_id"`
	Role           string `json:"role"`
	OrganizationID int64  `json:"organization_id"`
}

func handleSyncTeamMember(c *gin.Context, store *authpostgres.Store, idStr string) {
	teamID, ok := parsePositiveID(c, idStr, "team")
	if !ok {
		return
	}
	var req syncTeamMemberRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request payload"})
		return
	}
	if req.UserID <= 0 || strings.TrimSpace(req.Role) == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "user_id and role are required"})
		return
	}
	if err := store.SyncTeamMember(c.Request.Context(), teamID, req.UserID, req.OrganizationID, strings.TrimSpace(req.Role)); err != nil {
		respondMembershipSyncError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func handleSyncTeamMemberRemoval(c *gin.Context, store *authpostgres.Store, teamStr, userStr string) {
	teamID, ok := parsePositiveID(c, teamStr, "team")
	if !ok {
		return
	}
	userID, ok := parsePositiveID(c, userStr, "user")
	if !ok {
		return
	}
	if err := store.SyncTeamMemberRemoval(c.Request.Context(), teamID, userID); err != nil {
		respondMembershipSyncError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func parsePositiveID(c *gin.Context, raw, label string) (int64, bool) {
	id, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 64)
	if err != nil || id <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid " + label + " id"})
		return 0, false
	}
	return id, true
}
