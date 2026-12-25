package httpapi

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
)

func managementPath(path string) bool {
	path = strings.TrimPrefix(path, "/api")
	if path == "/auth/service-tokens/validate" || path == "/auth/rbac/snapshot" {
		return false
	}
	for _, prefix := range []string{"/auth/admin", "/auth/rbac", "/auth/service-tokens", "/auth/service-accounts"} {
		if path == prefix || strings.HasPrefix(path, prefix+"/") {
			return true
		}
	}
	return false
}

func refuseInferenceKeyManagement(c *gin.Context, authz *authorizer) bool {
	if authz == nil || !managementPath(c.Request.URL.Path) {
		return false
	}
	caller, ok, err := authz.storeIdentity(c.Request.Context(), c.Request.Header)
	if err != nil || !ok || !byInferenceKey(caller) {
		return false
	}
	c.JSON(http.StatusForbidden, gin.H{
		"error": "an inference API key cannot manage Tokevo; sign in or use a management key",
		"code":  "inference_key_on_management_route",
	})
	return true
}
