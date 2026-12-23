package internalapi

import (
	"net/http"
	"slices"

	"github.com/gin-gonic/gin"

	"tokevo/contract"
	"tokevo/core/internal/domain/platform/adminconfig"
)

type Handler struct {
	runtimeConfig *adminconfig.Service
}

func NewHandler(
	runtimeConfig *adminconfig.Service,
) *Handler {
	return &Handler{
		runtimeConfig: runtimeConfig,
	}
}

type errorBody struct {
	Error string `json:"error"`
}

func writeError(c *gin.Context, status int, msg string) {
	c.AbortWithStatusJSON(status, errorBody{Error: msg})
}

func RequireCoreAccessPurpose() gin.HandlerFunc {
	return func(c *gin.Context) {
		ar, ok := contract.AuthorizedRequestFromContext(c)
		if !ok {
			writeError(c, http.StatusUnauthorized, "authorization required")
			return
		}
		if !slices.Contains([]string{contract.PurposeCoreAccess}, ar.Permission) {
			writeError(c, http.StatusForbidden, "purpose=core-access required for /v1/internal/* endpoints")
			return
		}
		c.Next()
	}
}
