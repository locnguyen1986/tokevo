package captureadmin

import (
	"fmt"
	"net/http"

	"github.com/gin-gonic/gin"

	"tokevo/core/internal/domain/content/capture"
)

func ruleTags(c *gin.Context, rules *capture.Rules) bool {
	for n := range rules.Items {
		tags, rejected := normalizeTags(rules.Items[n].Tags)
		if rejected > 0 {
			c.JSON(http.StatusBadRequest, gin.H{"error": fmt.Sprintf("rule %d: every tag must match ^[a-z0-9][a-z0-9._:/@-]{0,63}$ (at most 16)", n+1)})
			return false
		}
		rules.Items[n].Tags = tags
	}
	return true
}

func (h *Handler) PreviewRules(c *gin.Context) {
	org, ok := h.requireOrg(c)
	if !ok {
		return
	}
	var req struct {
		Rules capture.Rules `json:"rules"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid body"})
		return
	}
	if !ruleTags(c, &req.Rules) {
		return
	}
	p, err := h.svc.PreviewRules(c.Request.Context(), org, req.Rules)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": p})
}
