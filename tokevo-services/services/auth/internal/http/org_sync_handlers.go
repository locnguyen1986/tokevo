package httpapi

import (
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"tokevo/auth/internal/application"
	authpostgres "tokevo/auth/internal/repository/postgres"
)

func handleOrgSyncRoutes(c *gin.Context, store *authpostgres.Store, serviceTokenSvc *application.ServiceTokenService) bool {
	path := c.Request.URL.Path
	var rest string
	switch {
	case strings.HasPrefix(path, "/api/auth/internal/organizations"):
		rest = strings.TrimPrefix(path, "/api/auth/internal/organizations")
	case strings.HasPrefix(path, "/auth/internal/organizations"):
		rest = strings.TrimPrefix(path, "/auth/internal/organizations")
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
	case c.Request.Method == http.MethodPost && (rest == "" || rest == "/"):
		handleSyncOrganization(c, store)
		return true
	case c.Request.Method == http.MethodPost && strings.HasSuffix(rest, "/members"):
		idStr := strings.TrimSuffix(strings.TrimPrefix(rest, "/"), "/members")
		handleSyncMembership(c, store, idStr)
		return true
	case c.Request.Method == http.MethodDelete:
		orgStr, userStr, ok := splitMemberRemovalPath(rest)
		if !ok {
			return false
		}
		handleSyncOrgMemberRemoval(c, store, orgStr, userStr)
		return true
	default:
		return false
	}
}

func splitMemberRemovalPath(rest string) (scopeID, userID string, ok bool) {
	parts := strings.Split(strings.Trim(rest, "/"), "/")
	if len(parts) != 3 || parts[1] != "members" {
		return "", "", false
	}
	return parts[0], parts[2], true
}

func handleSyncOrgMemberRemoval(c *gin.Context, store *authpostgres.Store, orgStr, userStr string) {
	orgID, err := strconv.ParseInt(strings.TrimSpace(orgStr), 10, 64)
	if err != nil || orgID <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid organization id"})
		return
	}
	userID, err := strconv.ParseInt(strings.TrimSpace(userStr), 10, 64)
	if err != nil || userID <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid user id"})
		return
	}
	if err := store.SyncOrgMemberRemoval(c.Request.Context(), orgID, userID); err != nil {
		respondMembershipSyncError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

type syncOrganizationRequest struct {
	ID         int64      `json:"id"`
	PublicID   string     `json:"public_id"`
	Slug       string     `json:"slug"`
	Name       string     `json:"name"`
	ArchivedAt *time.Time `json:"archived_at"`
	IsPersonal *bool      `json:"is_personal"`
}

var personalOrgSlugShape = regexp.MustCompile(`^personal-[0-9a-f]{32}$`)

func isPersonalOrg(req syncOrganizationRequest) bool {
	if req.IsPersonal != nil {
		return *req.IsPersonal
	}
	return personalOrgSlugShape.MatchString(strings.TrimSpace(req.Slug))
}

func handleSyncOrganization(c *gin.Context, store *authpostgres.Store) {
	var req syncOrganizationRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request payload"})
		return
	}
	if req.ID <= 0 || strings.TrimSpace(req.PublicID) == "" || strings.TrimSpace(req.Name) == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "id, public_id and name are required"})
		return
	}
	if err := store.SyncOrganizationMirror(c.Request.Context(), authpostgres.OrgMirror{
		ID:         req.ID,
		PublicID:   req.PublicID,
		Slug:       req.Slug,
		Name:       req.Name,
		ArchivedAt: req.ArchivedAt,
		IsPersonal: isPersonalOrg(req),
	}); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to sync organization"})
		return
	}
	c.Status(http.StatusNoContent)
}

type syncMembershipRequest struct {
	UserID   int64   `json:"user_id"`
	Role     string  `json:"role"`
	Disabled *bool   `json:"disabled"`
	TeamIDs  []int64 `json:"team_ids"`
}

func handleSyncMembership(c *gin.Context, store *authpostgres.Store, idStr string) {
	orgID, err := strconv.ParseInt(strings.TrimSpace(idStr), 10, 64)
	if err != nil || orgID <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid organization id"})
		return
	}
	var req syncMembershipRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request payload"})
		return
	}
	if req.UserID <= 0 || (req.Disabled == nil && strings.TrimSpace(req.Role) == "") {
		c.JSON(http.StatusBadRequest, gin.H{"error": "user_id and role are required"})
		return
	}
	if err := store.SyncMembershipMirrorState(c.Request.Context(), orgID, req.UserID, strings.TrimSpace(req.Role), req.Disabled, req.TeamIDs...); err != nil {
		respondMembershipSyncError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}
