package adminusers

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/rs/zerolog"

	"tokevo/contract"
	"tokevo/contract/utils/platformerrors"
	"tokevo/core/internal/application/audit"
	"tokevo/core/internal/config"
	"tokevo/core/internal/domain"
	"tokevo/core/internal/domain/people/organization"
	"tokevo/core/internal/domain/people/user"
	middleware "tokevo/core/internal/middleware"
)

type ImpersonateHandler struct {
	cfg         *config.Config
	tokenIssuer contract.ImpersonationTokenIssuer
	userService *user.Service
	orgService  *organization.Service
	audit       *audit.AdminAuditLogger
	logger      zerolog.Logger
}

func NewImpersonateHandler(
	cfg *config.Config,
	tokenIssuer contract.ImpersonationTokenIssuer,
	userService *user.Service,
	orgService *organization.Service,
	auditLogger *audit.AdminAuditLogger,
	logger zerolog.Logger,
) *ImpersonateHandler {
	return &ImpersonateHandler{
		cfg:         cfg,
		tokenIssuer: tokenIssuer,
		userService: userService,
		orgService:  orgService,
		audit:       auditLogger,
		logger:      logger.With().Str("handler", "impersonate").Logger(),
	}
}

type impersonateRequest struct {
	Email string `json:"email" binding:"required,email"`
}

type impersonateResponse struct {
	AccessToken    string           `json:"access_token"`
	ExpiresIn      int              `json:"expires_in"`
	TokenType      string           `json:"token_type"`
	User           impersonatedUser `json:"user"`
	OrganizationID *uint            `json:"organization_id,omitempty"`
}

type impersonatedUser struct {
	ID       string  `json:"id"`
	Email    *string `json:"email,omitempty"`
	Name     *string `json:"name,omitempty"`
	Username *string `json:"username,omitempty"`
	Picture  *string `json:"picture,omitempty"`
}

func (h *ImpersonateHandler) Impersonate(c *gin.Context) {
	if !h.impersonationEnabled(c) {
		return
	}

	var req impersonateRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		h.logger.Warn().
			Err(err).
			Str("client_ip", c.ClientIP()).
			Msg("Impersonation request has invalid body")
		c.JSON(http.StatusBadRequest, gin.H{
			"error":   "bad_request",
			"message": "A valid email address is required in the request body",
		})
		return
	}

	principal, ok := h.requirePrincipal(c)
	if !ok {
		return
	}

	targetEmail := strings.ToLower(strings.TrimSpace(req.Email))

	h.logger.Info().
		Str("admin_id", principal.ID).
		Str("admin_email", principal.Email).
		Str("target_email", targetEmail).
		Msg("Admin impersonation requested")

	targetUser, err := h.userService.FindByEmail(c.Request.Context(), targetEmail)
	if err != nil && !platformerrors.IsErrorType(err, platformerrors.ErrorTypeNotFound) {
		h.lookupFailed(c, err, "Failed to look up target user by email")
		return
	}
	if targetUser == nil {
		h.logger.Warn().
			Str("admin_id", principal.ID).
			Str("target_email", targetEmail).
			Msg("Target user not found for impersonation")
		c.JSON(http.StatusNotFound, gin.H{
			"error":   "not_found",
			"message": fmt.Sprintf("User with email %q not found", targetEmail),
		})
		return
	}

	targetID := fmt.Sprintf("%d", targetUser.ID)
	if targetID == principal.ID {
		h.logger.Warn().
			Str("admin_id", principal.ID).
			Str("target_email", targetEmail).
			Msg("Admin attempted to impersonate themselves")
		c.JSON(http.StatusBadRequest, gin.H{
			"error":   "bad_request",
			"message": "Cannot impersonate yourself",
		})
		return
	}

	h.issueImpersonation(c, principal, targetUser, gin.H{
		"target_email": targetEmail,
		"target_id":    targetID,
	}, nil)
}

func (h *ImpersonateHandler) ImpersonateOrganizationOwner(c *gin.Context) {
	if !h.impersonationEnabled(c) {
		return
	}
	orgID, ok := parseOrgID(c)
	if !ok {
		return
	}
	principal, ok := h.requirePrincipal(c)
	if !ok {
		return
	}
	if h.orgService == nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"error":   "internal_error",
			"message": "organization service unavailable",
		})
		return
	}

	org, err := h.orgService.GetOrganizationByID(c.Request.Context(), orgID)
	if err != nil && !platformerrors.IsErrorType(err, platformerrors.ErrorTypeNotFound) {
		h.lookupFailed(c, err, "Owner impersonation failed: organization lookup failed")
		return
	}
	if err != nil || org == nil {
		h.logger.Warn().Err(err).Uint("org_id", orgID).Str("admin_id", principal.ID).
			Msg("Owner impersonation failed: organization not found")
		c.JSON(http.StatusNotFound, gin.H{
			"error":   "not_found",
			"message": "Organization not found",
		})
		return
	}
	if org.OwnerID == nil || *org.OwnerID == 0 {
		h.logger.Warn().Uint("org_id", orgID).Str("admin_id", principal.ID).
			Msg("Owner impersonation failed: organization has no owner")
		c.JSON(http.StatusBadRequest, gin.H{
			"error":   "no_owner",
			"message": "organization has no owner to impersonate; assign an owner first",
		})
		return
	}

	targetUser, err := h.userService.GetByID(c.Request.Context(), *org.OwnerID)
	if err != nil && !platformerrors.IsErrorType(err, platformerrors.ErrorTypeNotFound) {
		h.lookupFailed(c, err, "Owner impersonation failed: owner lookup failed")
		return
	}
	if err != nil || targetUser == nil {
		h.logger.Error().Err(err).Uint("org_id", orgID).Uint("owner_id", *org.OwnerID).
			Msg("Owner impersonation failed: owner account not found")
		c.JSON(http.StatusNotFound, gin.H{
			"error":   "not_found",
			"message": "The organization's owner account no longer exists; assign a new owner first",
		})
		return
	}

	if principalID, ok := parsePrincipalUserID(principal.ID); ok && principalID == targetUser.ID {
		c.JSON(http.StatusBadRequest, gin.H{
			"error":   "bad_request",
			"message": "Cannot impersonate yourself",
		})
		return
	}

	enteredOrg := orgID
	h.issueImpersonation(c, principal, targetUser, gin.H{
		"target_id":  fmt.Sprintf("%d", targetUser.ID),
		"target_org": orgID,
		"via":        "organization_owner",
	}, &enteredOrg)
}

func (h *ImpersonateHandler) lookupFailed(c *gin.Context, err error, what string) {
	h.logger.Error().Err(err).Msg(what)
	c.JSON(http.StatusInternalServerError, gin.H{
		"error":   "internal_error",
		"message": "The lookup failed; try again",
	})
}

func (h *ImpersonateHandler) impersonationEnabled(c *gin.Context) bool {
	if h.cfg.AdminImpersonationEnabled {
		return true
	}
	h.logger.Warn().
		Str("client_ip", c.ClientIP()).
		Str("user_agent", c.Request.UserAgent()).
		Msg("Impersonation attempt rejected: ADMIN_IMPERSONATION_ENABLED is false")
	c.JSON(http.StatusForbidden, gin.H{
		"error":   "forbidden",
		"message": "Admin impersonation is disabled. Set ADMIN_IMPERSONATION_ENABLED=true to enable.",
	})
	return false
}

func (h *ImpersonateHandler) requirePrincipal(c *gin.Context) (domain.Principal, bool) {
	principal, ok := middleware.PrincipalFromContext(c)
	if !ok {
		h.logger.Error().Str("client_ip", c.ClientIP()).Msg("Impersonation failed: no principal in context")
		c.JSON(http.StatusUnauthorized, gin.H{
			"error":   "unauthorized",
			"message": "Authentication required",
		})
		return principal, false
	}
	return principal, true
}

func parsePrincipalUserID(id string) (uint, bool) {
	parsed, err := strconv.ParseUint(strings.TrimSpace(id), 10, 64)
	if err != nil || parsed == 0 {
		return 0, false
	}
	return uint(parsed), true
}

func (h *ImpersonateHandler) issueImpersonation(c *gin.Context, principal domain.Principal, targetUser *user.User, auditPayload gin.H, enteredOrgID *uint) {
	targetID := fmt.Sprintf("%d", targetUser.ID)

	var roles []string
	if middleware.HasCentralPlatformAdminUserID(c.Request.Context(), targetUser.ID) {
		roles = append(roles, "admin")
	}

	targetAppUser := toContractAppUser(targetUser)

	accessToken, err := h.tokenIssuer.IssueImpersonationAccessToken(
		targetAppUser, roles, principal.ID, principal.Email,
	)
	if err != nil {
		h.logger.Error().Err(err).
			Str("admin_id", principal.ID).
			Str("target_id", targetID).
			Msg("Failed to issue impersonation access token")
		c.JSON(http.StatusInternalServerError, gin.H{
			"error":   "internal_error",
			"message": "Failed to issue impersonation token",
		})
		return
	}

	h.logAudit(c, "impersonate_user", "user", targetID, auditPayload, http.StatusOK, nil)

	h.logger.Info().
		Str("admin_id", principal.ID).
		Str("admin_email", principal.Email).
		Str("target_id", targetID).
		Msg("Admin impersonation successful")

	c.JSON(http.StatusOK, impersonateResponse{
		AccessToken: accessToken,
		ExpiresIn:   int(h.tokenIssuer.AccessTTL().Seconds()),
		TokenType:   "Bearer",
		User: impersonatedUser{
			ID:       targetID,
			Email:    targetUser.Email,
			Name:     targetUser.Name,
			Username: targetUser.Username,
			Picture:  targetUser.Picture,
		},
		OrganizationID: enteredOrgID,
	})
}

func (h *ImpersonateHandler) logAudit(c *gin.Context, action, resourceType, resourceID string, payload any, status int, err error) {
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

func toContractAppUser(u *user.User) *contract.AppUser {
	if u == nil {
		return nil
	}
	return &contract.AppUser{
		ID:           u.ID,
		AuthProvider: u.AuthProvider,
		Issuer:       u.Issuer,
		Subject:      u.Subject,
		Username:     u.Username,
		Email:        u.Email,
		Name:         u.Name,
		Picture:      u.Picture,
		LastLoginAt:  u.LastLoginAt,
		CreatedAt:    u.CreatedAt,
		UpdatedAt:    u.UpdatedAt,
	}
}
