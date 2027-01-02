package captureadmin

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"

	"tokevo/core/internal/domain/content/capture"
)

type syncRequest struct {
	BaseURL   string        `json:"base_url"`
	PublicKey string        `json:"public_key"`
	ProjectID string        `json:"project_id"`
	SecretKey string        `json:"secret_key"`
	Content   string        `json:"content"`
	People    string        `json:"people"`
	Scope     capture.Scope `json:"scope"`
	PastDays  int           `json:"past_days"`
}

func (h *Handler) syncCall(c *gin.Context) (uint, bool) {
	org, ok := h.requireOrg(c)
	if ok && h.sync == nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "not found"})
		return 0, false
	}
	return org, ok
}

func syncStatusOf(err error) int {
	var refused *capture.SyncError
	if errors.As(err, &refused) {
		return http.StatusUnprocessableEntity
	}
	return statusOf(err)
}

func failSync(c *gin.Context, err error) {
	var refused *capture.SyncError
	if errors.As(err, &refused) {
		c.JSON(http.StatusUnprocessableEntity, gin.H{"error": refused.Error(), "code": refused.Code})
		return
	}
	fail(c, err)
}

func (h *Handler) LangfuseSync(c *gin.Context) {
	org, ok := h.syncCall(c)
	if !ok {
		return
	}
	st, err := h.svc.SyncStatus(c.Request.Context(), org)
	if errors.Is(err, capture.ErrNotFound) {
		c.JSON(http.StatusOK, gin.H{"data": nil})
		return
	}
	if err != nil {
		failSync(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": st})
}

func (h *Handler) ConnectLangfuseSync(c *gin.Context) {
	org, ok := h.syncCall(c)
	if !ok {
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxImportBody)
	var req syncRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid body"})
		return
	}
	tags, rejected := normalizeTags(req.Scope.Tags)
	if rejected > 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "scope.tags: every tag must match ^[a-z0-9][a-z0-9._:/@-]{0,63}$ (at most 16)"})
		return
	}
	req.Scope.Tags = tags
	by, _, _ := actor(c)
	st, err := h.sync.Connect(c.Request.Context(), org, by, capture.SyncRequest{Access: capture.LangfuseAccess{BaseURL: req.BaseURL,
		PublicKey: req.PublicKey, ProjectID: req.ProjectID, SecretKey: req.SecretKey}, Content: req.Content, People: req.People, Scope: req.Scope, PastDays: req.PastDays})
	h.log(c, "capture.langfuse_sync.connect", org, gin.H{"base_url": auditedAddress(req.BaseURL), "content": st.Content, "people": st.People,
		"scope": req.Scope, "past_days": req.PastDays, "secret_changed": req.SecretKey != ""}, syncStatusOf(err), err)
	if err != nil {
		failSync(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": st})
}

func (h *Handler) SetLangfuseSyncState(c *gin.Context) {
	org, ok := h.syncCall(c)
	if !ok {
		return
	}
	var req struct {
		State string `json:"state"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid body"})
		return
	}
	st, err := h.svc.SetSyncState(c.Request.Context(), org, req.State)
	h.log(c, "capture.langfuse_sync.state", org, gin.H{"state": req.State}, syncStatusOf(err), err)
	if err != nil {
		failSync(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": st})
}

func (h *Handler) RetryLangfuseSync(c *gin.Context) {
	org, ok := h.syncCall(c)
	if !ok {
		return
	}
	n, err := h.svc.RetrySync(c.Request.Context(), org)
	h.log(c, "capture.langfuse_sync.retry", org, gin.H{"calls": n}, syncStatusOf(err), err)
	if err != nil {
		failSync(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": gin.H{"requeued": n}})
}

func (h *Handler) DisconnectLangfuseSync(c *gin.Context) {
	org, ok := h.syncCall(c)
	if !ok {
		return
	}
	err := h.svc.Disconnect(c.Request.Context(), org)
	h.log(c, "capture.langfuse_sync.disconnect", org, nil, syncStatusOf(err), err)
	if err != nil {
		failSync(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}
