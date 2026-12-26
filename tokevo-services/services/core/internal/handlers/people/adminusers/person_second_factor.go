package adminusers

import (
	"fmt"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"

	middleware "tokevo/core/internal/middleware"
)

func (h *PersonHandler) ResetSecondFactor(c *gin.Context) {
	userID, ok := pathUserID(c)
	if !ok {
		return
	}
	if h.authDir == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "auth service not configured"})
		return
	}
	principal, _ := middleware.PrincipalFromContext(c)
	actorID, err := strconv.ParseUint(principal.ID, 10, 64)
	if err != nil || actorID == 0 {
		c.JSON(http.StatusForbidden, gin.H{"error": "sign in to reset an authenticator"})
		return
	}
	if uint(actorID) == userID {
		c.JSON(http.StatusBadRequest, gin.H{"error": "turn off your own authenticator in your account settings"})
		return
	}

	reset, err := h.authDir.ResetSecondFactor(c.Request.Context(), userID, uint(actorID))
	if err != nil {
		h.logAudit(c, "reset_second_factor", "user", fmt.Sprintf("%d", userID),
			gin.H{"reset": false}, http.StatusBadGateway, err)
		c.JSON(http.StatusBadGateway, gin.H{"error": "failed to reset the authenticator"})
		return
	}
	h.logAudit(c, "reset_second_factor", "user", fmt.Sprintf("%d", userID),
		gin.H{"reset": reset}, http.StatusOK, nil)
	c.JSON(http.StatusOK, gin.H{"reset": reset})
}
