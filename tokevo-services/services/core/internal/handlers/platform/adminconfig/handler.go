package adminconfig

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/rs/zerolog"

	"tokevo/contract/configenv"
	"tokevo/contract/utils/platformerrors"
	"tokevo/core/internal/application/audit"
	"tokevo/core/internal/config"
	"tokevo/core/internal/domain/people/signinsettings"
	"tokevo/core/internal/domain/platform/adminconfig"
	"tokevo/core/internal/middleware"
	"tokevo/core/internal/responses"
)

type Handler struct {
	service *adminconfig.Service
	cfg     *config.Config
	audit   *audit.AdminAuditLogger
	logger  zerolog.Logger

	configStore signInConfigStore
	signIn      signinsettings.Client
}

func NewHandler(service *adminconfig.Service, cfg *config.Config, auditLogger *audit.AdminAuditLogger, logger zerolog.Logger, signIn signinsettings.Client) *Handler {
	h := &Handler{service: service, cfg: cfg, audit: auditLogger, logger: logger}
	if service != nil {
		h.configStore = service
	}
	h.signIn = signIn
	return h
}

func (h *Handler) ListConfigs(c *gin.Context) {
	entries, err := h.service.List(c.Request.Context())
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to list config entries"})
		return
	}
	if report := configenv.CurrentReport(); report != nil {
		ctx, cancel := context.WithTimeout(c.Request.Context(), time.Second)
		view, reportErr := h.service.Environment(ctx, report.Environment)
		cancel()
		if reportErr == nil {
			adminconfig.ApplyPeerReports(entries, view.Reports)
		}
	}
	c.JSON(http.StatusOK, gin.H{"data": entries})
}

type updateConfigRequest struct {
	Value string `json:"value" binding:"required"`
}

func (h *Handler) UpdateConfig(c *gin.Context) {
	key := c.Param("settingKey")
	if key == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "config key is required"})
		return
	}

	var req updateConfigRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request body: value is required"})
		return
	}

	entry, err := h.service.UpdateEntry(c.Request.Context(), key, req.Value, h.updatedBy(c))
	h.logAudit(c, "update_platform_setting", key, entry, err, errorStatus(err))
	if err != nil {
		h.respondError(c, err, "failed to update platform setting")
		return
	}

	c.JSON(http.StatusOK, entry)
}

func errorStatus(err error) int {
	if err == nil {
		return http.StatusOK
	}
	var pe *platformerrors.PlatformError
	if errors.As(err, &pe) {
		return platformerrors.ErrorTypeToHTTPStatus(pe.GetErrorType())
	}
	return http.StatusBadRequest
}

func (h *Handler) respondError(c *gin.Context, err error, message string) {
	var pe *platformerrors.PlatformError
	if errors.As(err, &pe) {
		responses.HandleError(c, err, message)
		return
	}
	c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
}

func (h *Handler) ResetConfig(c *gin.Context) {
	key := c.Param("settingKey")
	if key == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "config key is required"})
		return
	}

	entry, err := h.service.ResetEntry(c.Request.Context(), key)
	h.logAudit(c, "reset_platform_setting", key, entry, err, errorStatus(err))
	if err != nil {
		h.respondError(c, err, "failed to reset platform setting")
		return
	}
	c.JSON(http.StatusOK, entry)
}

func (h *Handler) ReloadFromEnv(c *gin.Context) {
	err := h.service.ReloadFromEnv(c.Request.Context())
	status := http.StatusOK
	if err != nil {
		status = http.StatusInternalServerError
	}
	h.logAudit(c, "reload_platform_settings", "all", nil, err, status)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to reload config from env"})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"message": "overrides cleared; hot settings applied online, restart-class settings apply at the next core restart",
	})
}

func (h *Handler) updatedBy(c *gin.Context) string {
	if principal, ok := middlewares.PrincipalFromContext(c); ok {
		return principal.Email
	}
	return ""
}

func (h *Handler) logAudit(c *gin.Context, action, key string, entry *adminconfig.AdminConfigEntry, err error, status int) {
	if h.audit == nil {
		return
	}
	var payload any
	if entry != nil {
		payload = map[string]string{"reload_class": string(entry.Reload)}
	}
	principal, _ := middlewares.PrincipalFromContext(c)
	h.audit.Log(c.Request.Context(), audit.AdminAuditEntry{
		AdminUserID: principal.ID,
		AdminEmail:  principal.Email,
		Action:      action,
		Resource:    "platform_setting",
		ResourceID:  key,
		Payload:     payload,
		StatusCode:  status,
		IPAddress:   c.ClientIP(),
		UserAgent:   c.Request.UserAgent(),
		Error:       err,
	})
}
