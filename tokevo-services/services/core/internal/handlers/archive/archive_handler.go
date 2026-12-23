package archive

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
	"github.com/rs/zerolog"

	"tokevo/contract/utils/platformerrors"
	"tokevo/core/internal/application/audit"
	"tokevo/core/internal/domain/archive"
	middleware "tokevo/core/internal/middleware"
	"tokevo/core/internal/responses"
)

type auditWriter interface {
	Log(ctx context.Context, entry audit.AdminAuditEntry)
}

// ArchiveHandler handles admin archive endpoints. They let a platform
// administrator read any organization's archived requests, so every read names
// a reason and leaves an audit row with it.
type ArchiveHandler struct {
	service *archive.Service
	audit   auditWriter
	log     zerolog.Logger
}

// NewArchiveHandler creates a new ArchiveHandler.
func NewArchiveHandler(service *archive.Service, auditLogger *audit.AdminAuditLogger, log zerolog.Logger) *ArchiveHandler {
	return &ArchiveHandler{
		service: service,
		audit:   auditLogger,
		log:     log.With().Str("handler", "archive").Logger(),
	}
}

// maxReason bounds the reason an operator writes.
const maxReason = 500

// readReason returns why the operator reads the archive. Without one the
// request is refused before anything is read.
func readReason(c *gin.Context) (string, bool) {
	reason := strings.TrimSpace(c.Query("reason"))
	if reason == "" || utf8.RuneCountInString(reason) > maxReason {
		responses.HandleNewError(c, platformerrors.ErrorTypeValidation, "reason is required, at most 500 characters: the audit log records why an operator read an organization's requests", "0d8f6f0b-5c0e-4a55-9a53-2f6f4f0c7f1e")
		return "", false
	}
	return reason, true
}

// List handles GET /v1/admin/archives
func (h *ArchiveHandler) List(c *gin.Context) {
	reason, ok := readReason(c)
	if !ok {
		return
	}
	filter := archive.ArchiveFilter{
		Limit:  parseIntDefault(c, "limit", 50),
		Offset: parseIntDefault(c, "offset", 0),
	}

	if v := c.Query("user_id"); v != "" {
		filter.UserID = &v
	}
	if v := c.Query("model"); v != "" {
		filter.Model = &v
	}
	if v := c.Query("start_date"); v != "" {
		t, err := time.Parse(time.RFC3339, v)
		if err != nil {
			responses.HandleNewError(c, platformerrors.ErrorTypeValidation, "start_date must be an RFC 3339 time", "2432ed36-c840-489d-a087-720aa24b2cdc")
			return
		}
		filter.StartDate = &t
	}
	if v := c.Query("end_date"); v != "" {
		t, err := time.Parse(time.RFC3339, v)
		if err != nil {
			responses.HandleNewError(c, platformerrors.ErrorTypeValidation, "end_date must be an RFC 3339 time", "7df2e01d-97fb-46a7-ab2a-446d993a118d")
			return
		}
		filter.EndDate = &t
	}

	records, total, err := h.service.List(c.Request.Context(), filter)
	if err != nil {
		h.log.Error().Err(err).Msg("Failed to list archives")
		responses.HandleError(c, err, "failed to list archives")
		return
	}

	h.logRead(c, "list_archives", "", reason, filter)
	c.JSON(200, gin.H{
		"archives": records,
		"total":    total,
		"limit":    filter.Limit,
		"offset":   filter.Offset,
	})
}

// Get handles GET /v1/admin/archives/:request_id
func (h *ArchiveHandler) Get(c *gin.Context) {
	reason, ok := readReason(c)
	if !ok {
		return
	}
	requestID := c.Param("request_id")
	if requestID == "" {
		responses.HandleNewError(c, platformerrors.ErrorTypeValidation, "request_id is required", "c3a0f8e4-21c7-4f5b-9a2e-6d8f9e1a0001")
		return
	}

	record, err := h.service.GetByRequestID(c.Request.Context(), requestID)
	if err != nil {
		h.log.Error().Err(err).Str("request_id", requestID).Msg("Failed to get archive")
		responses.HandleError(c, err, "archive not found")
		return
	}

	h.logRead(c, "read_archive", requestID, reason, gin.H{"user_id": record.UserID})
	c.JSON(200, record)
}

// GetPayloadURL handles GET /v1/admin/archives/:request_id/payload
func (h *ArchiveHandler) GetPayloadURL(c *gin.Context) {
	reason, ok := readReason(c)
	if !ok {
		return
	}
	requestID := c.Param("request_id")
	if requestID == "" {
		responses.HandleNewError(c, platformerrors.ErrorTypeValidation, "request_id is required", "c3a0f8e4-21c7-4f5b-9a2e-6d8f9e1a0002")
		return
	}

	record, err := h.service.GetByRequestID(c.Request.Context(), requestID)
	if err != nil {
		h.log.Error().Err(err).Str("request_id", requestID).Msg("Failed to get archive for payload URL")
		responses.HandleError(c, err, "archive not found")
		return
	}

	presignedURL, err := h.service.GeneratePresignedURL(c.Request.Context(), record.S3Key)
	if err != nil {
		h.log.Error().Err(err).Str("request_id", requestID).Msg("Failed to generate presigned URL")
		responses.HandleError(c, err, "failed to generate download URL")
		return
	}

	h.logRead(c, "read_archive_payload", requestID, reason, gin.H{"user_id": record.UserID})
	c.JSON(200, gin.H{
		"request_id":   requestID,
		"url":          presignedURL,
		"s3_key":       record.S3Key,
		"content_type": "application/json",
	})
}

func (h *ArchiveHandler) logRead(c *gin.Context, action, requestID, reason string, read any) {
	principal, _ := middleware.PrincipalFromContext(c)
	h.audit.Log(c.Request.Context(), audit.AdminAuditEntry{
		AdminUserID: principal.ID,
		AdminEmail:  principal.Email,
		Action:      action,
		Resource:    "request_archive",
		ResourceID:  requestID,
		Payload:     gin.H{"reason": reason, "read": read},
		StatusCode:  http.StatusOK,
		IPAddress:   c.ClientIP(),
		UserAgent:   c.Request.UserAgent(),
	})
}

func parseIntDefault(c *gin.Context, name string, defaultVal int) int {
	s := c.Query(name)
	if s == "" {
		return defaultVal
	}
	v, err := strconv.Atoi(s)
	if err != nil {
		return defaultVal
	}
	return v
}
