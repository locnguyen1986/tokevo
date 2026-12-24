package adminusers

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"

	"tokevo/core/internal/application/audit"
	"tokevo/core/internal/domain/people/authz"
	"tokevo/core/internal/domain/people/rbac"
	"tokevo/core/internal/domain/people/user"
	middleware "tokevo/core/internal/middleware"
	"tokevo/core/internal/responses"
)

type RBACAdmin interface {
	ListRoles(ctx context.Context, scopeKind rbac.ScopeKind, organizationID *uint) ([]rbac.Role, error)
	Assign(ctx context.Context, principalKind rbac.PrincipalKind, principalID, roleID uint, scope rbac.Scope, grantedBy uint, expiresAt *time.Time, reason string) (*rbac.Assignment, error)
	ListAssignmentsByPrincipal(ctx context.Context, principalKind rbac.PrincipalKind, principalID uint) ([]rbac.Assignment, error)
	Revoke(ctx context.Context, id uint, principalKind rbac.PrincipalKind, principalID uint) error
	SetUserDisabled(ctx context.Context, userID uint, disabled bool) error
	DisabledUserIDs(ctx context.Context, userIDs []uint) (map[uint]bool, error)
}

type AdminUserHandler struct {
	audit       *audit.AdminAuditLogger
	userService *user.Service
	rbacAdmin   RBACAdmin
	access      authz.AccessReader
}

func NewAdminUserHandler(auditLogger *audit.AdminAuditLogger, userService *user.Service, rbacAdmin RBACAdmin, access authz.AccessReader) *AdminUserHandler {
	return &AdminUserHandler{
		audit:       auditLogger,
		userService: userService,
		rbacAdmin:   rbacAdmin,
		access:      access,
	}
}

func (h *AdminUserHandler) platformSystemRole(ctx context.Context, name rbac.RoleName) (*rbac.Role, error) {
	roles, err := h.rbacAdmin.ListRoles(ctx, rbac.ScopePlatform, nil)
	if err != nil {
		return nil, err
	}
	for i := range roles {
		if roles[i].IsSystem && roles[i].Name == name {
			return &roles[i], nil
		}
	}
	return nil, nil
}

func writeAuthError(c *gin.Context, err error, message string) {
	if errors.Is(err, rbac.ErrOwnerFloorViolation) {
		c.AbortWithStatusJSON(http.StatusConflict, responses.ErrorResponse{
			Code:    "owner_floor",
			Error:   message,
			Message: "this change would leave the platform without an owner",
		})
		return
	}
	responses.HandleError(c, err, message)
}

func (h *AdminUserHandler) ActivateUser(c *gin.Context) {
	h.setUserDisabled(c, false)
}

func (h *AdminUserHandler) DeactivateUser(c *gin.Context) {
	h.setUserDisabled(c, true)
}

func (h *AdminUserHandler) setUserDisabled(c *gin.Context, disabled bool) {
	userID, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil || userID == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid user ID"})
		return
	}
	if h.rbacAdmin == nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "auth service not configured"})
		return
	}

	action := "activate_user"
	if disabled {
		action = "deactivate_user"
		if principal, ok := middleware.PrincipalFromContext(c); ok {
			if selfID, perr := strconv.ParseUint(principal.ID, 10, 64); perr == nil && selfID == userID {
				c.JSON(http.StatusBadRequest, gin.H{"error": "cannot deactivate your own account"})
				return
			}
		}
	}

	if err := h.rbacAdmin.SetUserDisabled(c.Request.Context(), uint(userID), disabled); err != nil {
		writeAuthError(c, err, "failed to update user status")
		h.logAudit(c, action, "user", fmt.Sprintf("%d", userID), gin.H{"disabled": disabled}, c.Writer.Status(), err)
		return
	}

	h.logAudit(c, action, "user", fmt.Sprintf("%d", userID), gin.H{"disabled": disabled}, http.StatusOK, nil)
	message := "user activated"
	if disabled {
		message = "user deactivated"
	}
	c.JSON(http.StatusOK, gin.H{"message": message, "enabled": !disabled})
}

func (h *AdminUserHandler) AssignRole(c *gin.Context) {
	role := c.Param("role")
	if role != "admin" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "only 'admin' role is supported"})
		return
	}

	userID, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil || userID == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid user ID"})
		return
	}

	if h.rbacAdmin == nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "rbac service not configured"})
		return
	}
	ctx := c.Request.Context()
	systemRole, err := h.platformSystemRole(ctx, rbac.RoleAdmin)
	if err != nil || systemRole == nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to resolve platform admin role"})
		return
	}
	grantedBy := uint(0)
	if principal, ok := middleware.PrincipalFromContext(c); ok {
		if id, perr := strconv.ParseUint(principal.ID, 10, 64); perr == nil {
			grantedBy = uint(id)
		}
	}
	if _, err := h.rbacAdmin.Assign(ctx, rbac.PrincipalUser, uint(userID), systemRole.ID,
		rbac.Scope{Kind: rbac.ScopePlatform},
		grantedBy, nil, "admin handler: assign_role admin"); err != nil {
		writeAuthError(c, err, "failed to assign role")
		h.logAudit(c, "assign_role", "user", fmt.Sprintf("%d", userID), gin.H{"role": role}, c.Writer.Status(), err)
		return
	}

	h.logAudit(c, "assign_role", "user", fmt.Sprintf("%d", userID), gin.H{"role": role}, http.StatusOK, nil)
	c.JSON(http.StatusOK, gin.H{"message": "admin role assigned"})
}

func (h *AdminUserHandler) RemoveRole(c *gin.Context) {
	role := c.Param("role")
	if role != "admin" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "only 'admin' role is supported"})
		return
	}

	userID, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil || userID == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid user ID"})
		return
	}
	if h.rbacAdmin == nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "rbac service not configured"})
		return
	}

	ctx := c.Request.Context()
	assigns, err := h.rbacAdmin.ListAssignmentsByPrincipal(ctx, rbac.PrincipalUser, uint(userID))
	if err != nil {
		writeAuthError(c, err, "failed to list assignments")
		return
	}
	var assignmentID uint
	for _, a := range assigns {
		if a.ScopeKind == rbac.ScopePlatform && a.RoleName == rbac.RoleAdmin {
			assignmentID = a.ID
			break
		}
	}
	if assignmentID == 0 {
		c.JSON(http.StatusNotFound, gin.H{"error": "user is not a platform admin"})
		return
	}
	if err := h.rbacAdmin.Revoke(ctx, assignmentID, rbac.PrincipalUser, uint(userID)); err != nil {
		writeAuthError(c, err, "failed to remove role")
		h.logAudit(c, "remove_role", "user", fmt.Sprintf("%d", userID), gin.H{"role": role}, c.Writer.Status(), err)
		return
	}

	h.logAudit(c, "remove_role", "user", fmt.Sprintf("%d", userID), gin.H{"role": role}, http.StatusOK, nil)
	c.JSON(http.StatusOK, gin.H{"message": "admin role removed"})
}

func (h *AdminUserHandler) logAudit(c *gin.Context, action, resourceType, resourceID string, payload any, status int, err error) {
	if h.audit == nil {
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
