package captureadmin

import (
	"errors"
	"math"
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"

	"tokevo/core/internal/domain/content/capture"
)

const maxImportBody = 16 << 10

type importRequest struct {
	BaseURL   string    `json:"base_url"`
	PublicKey string    `json:"public_key"`
	ProjectID string    `json:"project_id"`
	SecretKey string    `json:"secret_key"`
	From      time.Time `json:"from"`
	To        time.Time `json:"to"`
}

func (h *Handler) importCall(c *gin.Context) (uint, bool) {
	org, ok := h.requireOrg(c)
	if ok && h.imports == nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "not found"})
		return 0, false
	}
	return org, ok
}

func importRequestFrom(c *gin.Context) (capture.ImportRequest, bool) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxImportBody)
	var req importRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid body"})
		return capture.ImportRequest{}, false
	}
	return capture.ImportRequest{From: req.From, To: req.To, Access: capture.LangfuseAccess{BaseURL: req.BaseURL,
		PublicKey: req.PublicKey, ProjectID: req.ProjectID, SecretKey: req.SecretKey}}, true
}

func importStatus(err error) int {
	var source *capture.LangfuseError
	switch {
	case errors.As(err, &source):
		return http.StatusUnprocessableEntity
	case errors.Is(err, capture.ErrImportInProgress):
		return http.StatusConflict
	case errors.Is(err, capture.ErrImportsBusy):
		return http.StatusServiceUnavailable
	}
	return statusOf(err)
}

func failImport(c *gin.Context, err error) {
	var source *capture.LangfuseError
	switch {
	case errors.As(err, &source):
		body := gin.H{"error": source.Error(), "code": source.Code}
		if source.RetryAfter > 0 {
			seconds := int(math.Ceil(source.RetryAfter.Seconds()))
			c.Header("Retry-After", strconv.Itoa(seconds))
			body["retry_after_seconds"] = seconds
		}
		c.JSON(http.StatusUnprocessableEntity, body)
	case errors.Is(err, capture.ErrImportInProgress):
		c.JSON(http.StatusConflict, gin.H{"error": "an import is already running for this organization", "code": "import_in_progress"})
	case errors.Is(err, capture.ErrImportsBusy):
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "too many imports are running on this server; try again later", "code": "imports_busy"})
	default:
		fail(c, err)
	}
}

func auditedAddress(raw string) string {
	base, err := capture.NormalizeLangfuseURL(raw, true)
	if err != nil {
		return ""
	}
	return base
}

func (h *Handler) PreviewImport(c *gin.Context) {
	org, ok := h.importCall(c)
	if !ok {
		return
	}
	req, ok := importRequestFrom(c)
	if !ok {
		return
	}
	p, err := h.imports.Preview(c.Request.Context(), org, req)
	h.log(c, "capture.import.preview", org, gin.H{"source": capture.SourceLangfuse, "base_url": auditedAddress(req.Access.BaseURL),
		"from": req.From, "to": req.To, "count": p.Count}, importStatus(err), err)
	if err != nil {
		failImport(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": p})
}

func (h *Handler) CreateImport(c *gin.Context) {
	org, ok := h.importCall(c)
	if !ok {
		return
	}
	req, ok := importRequestFrom(c)
	if !ok {
		return
	}
	by, _, _ := actor(c)
	i, err := h.imports.Create(c.Request.Context(), org, by, req)
	h.log(c, "capture.import.create", org, gin.H{"source": capture.SourceLangfuse, "base_url": auditedAddress(req.Access.BaseURL),
		"from": req.From, "to": req.To, "import_id": i.ID}, importStatus(err), err)
	if err != nil {
		failImport(c, err)
		return
	}
	c.JSON(http.StatusAccepted, gin.H{"data": i})
}

func (h *Handler) Imports(c *gin.Context) {
	org, ok := h.importCall(c)
	if !ok {
		return
	}
	rows, err := h.imports.List(c.Request.Context(), org)
	if err != nil {
		failImport(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": rows})
}

func (h *Handler) Import(c *gin.Context) {
	org, ok := h.importCall(c)
	if !ok {
		return
	}
	i, err := h.imports.Get(c.Request.Context(), org, c.Param("importId"))
	if err != nil {
		failImport(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": i})
}

func (h *Handler) CancelImport(c *gin.Context) {
	org, ok := h.importCall(c)
	if !ok {
		return
	}
	id := c.Param("importId")
	i, err := h.imports.Cancel(c.Request.Context(), org, id)
	h.log(c, "capture.import.cancel", org, gin.H{"import_id": id, "state": i.State}, importStatus(err), err)
	if err != nil {
		failImport(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": i})
}
