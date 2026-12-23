package httpapi

import (
	"github.com/gin-gonic/gin"
	"net/http"
	"tokevo/auth/internal/application"
	"tokevo/auth/internal/domain/apikey"
)

type createCLIKeyRequest struct {
	Name           string `json:"name"`
	OrganizationID int64  `json:"organization_id"`
	DefaultTeamID  int64  `json:"default_team_id,omitempty"`
	InstallationID string `json:"installation_id"`
	ClientName     string `json:"client_name"`
	ReplaceKeyID   string `json:"replace_key_id,omitempty"`
}

func handleCreateCLIKey(c *gin.Context, authz *authorizer, svc *application.CLILoginService) {
	if authz == nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "authentication required"})
		return
	}
	identity, ok, err := authz.storeIdentity(c.Request.Context(), c.Request.Header)
	if err != nil && !credentialRejected(err) {
		writeIdentityFailure(c, err, "")
		return
	}
	if err != nil || !ok || (identity.AuthMethod != "jwt" && identity.AuthMethod != "oidc") {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "account login required to create a CLI key"})
		return
	}
	user, ok := currentUser(c, authz)
	if !ok {
		return
	}
	var req createCLIKeyRequest
	if c.ShouldBindJSON(&req) != nil || !apikey.ValidInstallationID(req.InstallationID) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "a valid installation_id is required"})
		return
	}
	result, err := svc.CreateKey(c.Request.Context(), application.CreateAPIKeyInput{User: user, Name: req.Name, OrganizationID: req.OrganizationID, DefaultTeamID: req.DefaultTeamID, InstallationID: req.InstallationID, ClientName: req.ClientName, ReplaceKeyID: req.ReplaceKeyID})
	if err != nil {
		writeAPIKeyError(c, err)
		return
	}
	c.JSON(http.StatusCreated, apiKeyResponseFromKey(result.Key, result.Secret, nil))
}
