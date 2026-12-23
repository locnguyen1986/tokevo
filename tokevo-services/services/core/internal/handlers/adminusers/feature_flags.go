package adminusers

import (
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/gin-gonic/gin"
	"github.com/go-playground/validator/v10"

	"tokevo/contract/utils/platformerrors"
	"tokevo/core/internal/application/audit"
	"tokevo/core/internal/infra/database/transaction"
	middleware "tokevo/core/internal/middleware"
	"tokevo/core/internal/responses"
)

type FeatureFlagHandler struct {
	db       *transaction.Database
	validate *validator.Validate
	audit    *audit.AdminAuditLogger
}

func NewFeatureFlagHandler(db *transaction.Database, auditLogger *audit.AdminAuditLogger) *FeatureFlagHandler {
	return &FeatureFlagHandler{
		db:       db,
		validate: validator.New(validator.WithRequiredStructEnabled()),
		audit:    auditLogger,
	}
}

type featureFlag struct {
	ID          string     `json:"id"`
	Key         string     `json:"key"`
	Name        string     `json:"name"`
	Description string     `json:"description,omitempty"`
	Category    string     `json:"category,omitempty"`
	CreatedAt   *time.Time `json:"created_at,omitempty"`
	UpdatedAt   *time.Time `json:"updated_at,omitempty"`
}

type createFeatureFlagRequest struct {
	Key         string `json:"key" validate:"required,alphanumunicode"`
	Name        string `json:"name" validate:"required"`
	Description string `json:"description,omitempty"`
	Category    string `json:"category,omitempty"`
}

type updateFeatureFlagRequest struct {
	Key  string `json:"key" validate:"omitempty,alphanumunicode"`
	Name string `json:"name" validate:"omitempty"`
	// Description is kept when the request omits it; an empty string clears it.
	Description *string `json:"description,omitempty"`
	Category    string  `json:"category,omitempty"`
}

// flagStoreFailed answers a failed query without the database's own text.
func flagStoreFailed(c *gin.Context, err error, message, id string) {
	responses.HandleError(c, platformerrors.AsErrorWithUUID(c.Request.Context(), platformerrors.LayerHandler, err, message, id), message)
}

func (h *FeatureFlagHandler) ListFeatureFlags(c *gin.Context) {
	var flags []featureFlag
	if err := h.db.GetTx(c.Request.Context()).
		Raw(`SELECT id::text, key, name, description, category, created_at, updated_at FROM feature_flags ORDER BY key`).
		Scan(&flags).Error; err != nil {
		flagStoreFailed(c, err, "failed to list feature flags", "20c7da32-5e61-4296-80dc-ddbc71265779")
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": flags})
}

func (h *FeatureFlagHandler) CreateFeatureFlag(c *gin.Context) {
	var req createFeatureFlagRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid_request", "message": err.Error()})
		return
	}
	normalizeFeatureFlag(&req)
	if err := h.validate.Struct(req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "validation_failed", "message": err.Error()})
		return
	}
	if err := h.db.GetTx(c.Request.Context()).Exec(
		`INSERT INTO feature_flags (key, name, description, category) VALUES (?, ?, ?, ?)`,
		req.Key, req.Name, req.Description, req.Category,
	).Error; err != nil {
		flagStoreFailed(c, err, "failed to create feature flag", "53db1f3e-99d9-45ee-80ba-c92d8e32e470")
		return
	}
	h.logAudit(c, "create_feature_flag", "feature_flag", req.Key, req, http.StatusCreated, nil)
	c.Status(http.StatusCreated)
}

func (h *FeatureFlagHandler) UpdateFeatureFlag(c *gin.Context) {
	id := c.Param("id")
	var req updateFeatureFlagRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid_request", "message": err.Error()})
		return
	}
	if err := h.validate.Struct(req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "validation_failed", "message": err.Error()})
		return
	}
	res := h.db.GetTx(c.Request.Context()).Exec(
		`UPDATE feature_flags SET key = COALESCE(NULLIF(?, ''), key), name = COALESCE(NULLIF(?, ''), name), description = COALESCE(?, description), category = COALESCE(NULLIF(?, ''), category), updated_at = NOW() WHERE id::text = ?`,
		req.Key, req.Name, req.Description, req.Category, id,
	)
	if err := res.Error; err != nil {
		flagStoreFailed(c, err, "failed to update feature flag", "665f53d7-ab7e-4aa2-9c4d-49c5eabf766c")
		return
	}
	if res.RowsAffected == 0 {
		responses.HandleNewError(c, platformerrors.ErrorTypeNotFound, "feature flag not found", "464cc091-e524-4ffc-a885-cd67ee73ee1d")
		return
	}
	h.logAudit(c, "update_feature_flag", "feature_flag", id, req, http.StatusOK, nil)
	c.Status(http.StatusOK)
}

func normalizeFeatureFlag(req *createFeatureFlagRequest) {
	ts := strconv.FormatInt(time.Now().UnixMilli(), 10)
	key := strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' {
			return r
		}
		return -1
	}, req.Key)
	if key == "" || strings.Contains(key, "{{") {
		key = "flag" + ts
	}
	req.Key = key
	if strings.TrimSpace(req.Name) == "" || strings.Contains(req.Name, "{{") {
		req.Name = "Flag " + ts
	}
}

func (h *FeatureFlagHandler) DeleteFeatureFlag(c *gin.Context) {
	id := c.Param("id")
	res := h.db.GetTx(c.Request.Context()).Exec(
		`DELETE FROM feature_flags WHERE id::text = ?`, id,
	)
	if err := res.Error; err != nil {
		flagStoreFailed(c, err, "failed to delete feature flag", "a029fce0-d8d0-43aa-8984-d4784196b073")
		return
	}
	if res.RowsAffected == 0 {
		responses.HandleNewError(c, platformerrors.ErrorTypeNotFound, "feature flag not found", "c508dafd-410c-46ff-9261-2761985f6e21")
		return
	}
	h.logAudit(c, "delete_feature_flag", "feature_flag", id, nil, http.StatusNoContent, nil)
	c.Status(http.StatusNoContent)
}

func (h *FeatureFlagHandler) logAudit(c *gin.Context, action, resourceType, resourceID string, payload any, status int, err error) {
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
