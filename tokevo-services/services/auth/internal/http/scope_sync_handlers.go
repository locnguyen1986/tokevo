package httpapi

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"

	"tokevo/auth/internal/application"
	"tokevo/auth/internal/domain/rbac"
	authpostgres "tokevo/auth/internal/repository/postgres"
)

func handleScopeSyncRoutes(c *gin.Context, store *authpostgres.Store, serviceTokenSvc *application.ServiceTokenService) bool {
	path := c.Request.URL.Path
	if path != "/api/auth/internal/scopes/purge" && path != "/auth/internal/scopes/purge" {
		return false
	}
	if c.Request.Method != http.MethodPost {
		return false
	}
	if _, ok := requireServiceToken(c, serviceTokenSvc, "tokevo-auth"); !ok {
		return true
	}
	if store == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "auth store unavailable"})
		return true
	}

	handleScopePurge(c, store)
	return true
}

type scopePurgeRequest struct {
	ScopeKind string `json:"scope_kind"`
	ScopeID   int64  `json:"scope_id"`
}

func handleScopePurge(c *gin.Context, store *authpostgres.Store) {
	var req scopePurgeRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request payload"})
		return
	}
	if err := store.PurgeScopeAssignments(c.Request.Context(), req.ScopeKind, req.ScopeID); err != nil {
		respondMembershipSyncError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func respondMembershipSyncError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, rbac.ErrScopeOwnerFloor):
		c.JSON(http.StatusConflict, gin.H{"error": err.Error(), "code": "owner_floor"})
	case errors.Is(err, authpostgres.ErrMembershipLastTeamOwner):
		c.JSON(http.StatusConflict, gin.H{"error": err.Error(), "code": "last_team_owner"})
	case errors.Is(err, authpostgres.ErrUnknownPrincipal):
		c.JSON(http.StatusUnprocessableEntity, gin.H{"error": err.Error(), "code": "unknown_principal"})
	case errors.Is(err, rbac.ErrInvalidRole),
		errors.Is(err, rbac.ErrInvalidScopeKind),
		errors.Is(err, rbac.ErrInvalidScopeID):
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
	default:
		c.JSON(http.StatusInternalServerError, gin.H{"error": "membership sync failed"})
	}
}
