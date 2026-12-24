package captureadmin

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"tokevo/contract"
	"tokevo/core/internal/domain/content/capture"
)

func selfCaller(c *gin.Context) (org, user uint, ok bool) {
	ar, present := contract.AuthorizedRequestFromContext(c)
	if !present || ar.Principal.ID <= 0 || ar.Principal.OrgID <= 0 {
		c.JSON(http.StatusForbidden, gin.H{"error": "no active organization"})
		return 0, 0, false
	}
	p := ar.Principal
	if p.ServiceAccountID != "" {
		c.JSON(http.StatusForbidden, gin.H{"error": "an agent or service cannot export a member's data"})
		return 0, 0, false
	}
	switch p.Type {
	case contract.PrincipalUser, contract.PrincipalAPIKey:
	default:
		c.JSON(http.StatusForbidden, gin.H{"error": "an agent or service cannot export a member's data"})
		return 0, 0, false
	}
	if (p.Type == contract.PrincipalAPIKey || p.APIKeyID != "") && p.KeyClass != contract.KeyClassManagement {
		c.JSON(http.StatusForbidden, gin.H{"error": "a management key or a signed-in session is required"})
		return 0, 0, false
	}
	return uint(p.OrgID), uint(p.ID), true //nolint:gosec // G115: database-issued positive id; the conversion cannot overflow
}

func (h *Handler) SelfSummary(c *gin.Context) {
	org, user, ok := selfCaller(c)
	if !ok {
		return
	}
	from, to, err := parseRange(c)
	if badRange(c, err) {
		return
	}
	out, err := h.svc.SelfSummary(c.Request.Context(), org, user, from, to)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": out})
}

func (h *Handler) SelfPreviewExport(c *gin.Context) {
	org, user, ok := selfCaller(c)
	if !ok {
		return
	}
	req, err := previewRequestFrom(c)
	if badRange(c, err) {
		return
	}
	req.Annotations = c.Query("annotations") == "true"
	p, err := h.svc.PreviewSelfExport(c.Request.Context(), org, user, req)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": p})
}

func (h *Handler) SelfCreateExport(c *gin.Context) {
	org, user, ok := selfCaller(c)
	if !ok {
		return
	}
	var req capture.ExportRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid body: " + err.Error()})
		return
	}
	e, err := h.svc.CreateSelfExport(c.Request.Context(), org, user, req)
	h.log(c, "capture.export.create", org, gin.H{"scope": capture.ExportScopeSelf, "request": req, "export_id": e.ID}, statusOf(err), err)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusAccepted, gin.H{"data": e})
}

func (h *Handler) SelfExports(c *gin.Context) {
	org, user, ok := selfCaller(c)
	if !ok {
		return
	}
	rows, err := h.svc.SelfExports(c.Request.Context(), org, user)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": rows})
}

func (h *Handler) SelfExport(c *gin.Context) {
	org, user, ok := selfCaller(c)
	if !ok {
		return
	}
	id := c.Param("exportId")
	e, err := h.svc.SelfExportWithLinks(c.Request.Context(), org, user, id, h.presignTTL())
	serveLinks(&e, selfExportsLink)
	links := 0
	for _, f := range e.Files {
		if f.URL != "" {
			links++
		}
	}
	h.log(c, "capture.export.read", org, gin.H{"scope": capture.ExportScopeSelf, "export_id": id, "links": links}, statusOf(err), err)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": e})
}
