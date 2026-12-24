package httpapi

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"tokevo/auth/internal/application"
	"tokevo/auth/internal/domain/apikey"
)

func rememberCallerIP() gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Request = c.Request.WithContext(apikey.WithCallerIP(c.Request.Context(), c.ClientIP()))
		c.Next()
	}
}

type allowedIPsRequest struct {
	AllowedIPs *[]string `json:"allowed_ips"`
}

func bindAllowedIPs(c *gin.Context) ([]string, bool) {
	var req allowedIPsRequest
	if err := c.ShouldBindJSON(&req); err != nil || req.AllowedIPs == nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "allowed_ips is required; send an empty list to accept any address", "code": "invalid_allowed_ips"})
		return nil, false
	}
	return *req.AllowedIPs, true
}

func byInferenceKey(caller identityResponse) bool {
	return mintedByAPIKey(caller) && caller.KeyClass != string(apikey.KindManagement)
}

func refuseInferenceKeyIPChange(c *gin.Context, byInference bool) bool {
	if byInference {
		c.JSON(http.StatusForbidden, gin.H{
			"error": "an inference API key cannot change the addresses a key accepts; use a signed-in session or a management key",
			"code":  "inference_key_cannot_change_allowed_ips",
		})
	}
	return byInference
}

func handleUpdateAPIKey(c *gin.Context, authz *authorizer, svc *application.APIKeyService, keyID string) {
	user, caller, ok := currentUserIdentity(c, authz)
	if !ok {
		return
	}
	if !validAPIKeyID(c, keyID) {
		return
	}
	if refuseInferenceKeyIPChange(c, byInferenceKey(caller)) {
		return
	}
	allowed, ok := bindAllowedIPs(c)
	if !ok {
		return
	}
	key, err := svc.SetAllowedIPs(c.Request.Context(), user, keyID, allowed)
	if err != nil {
		writeAPIKeyError(c, err)
		return
	}
	c.JSON(http.StatusOK, apiKeyResponseFromKey(key, "", svc.BindingDeadline()))
}
