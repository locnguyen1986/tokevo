package httpapi

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/rs/zerolog/log"

	"tokevo/auth/internal/application"
	authpostgres "tokevo/auth/internal/repository/postgres"
)

const signInSettingsAudience = "tokevo-auth"

func handleSignInSettingsRoutes(c *gin.Context, policy *application.SignInPolicy, store *authpostgres.Store, serviceTokenSvc *application.ServiceTokenService, googleDirect bool) bool {
	path := c.Request.URL.Path
	if (path == "/auth/signin-methods" || path == "/api/auth/signin-methods") && c.Request.Method == http.MethodGet {
		eff := policy.Effective(c.Request.Context())
		c.Header("Cache-Control", "no-store")
		body := gin.H{"password": eff.Password, "email_code": eff.EmailCode, "self_signup": eff.SelfSignup}
		if googleDirect {
			body["google_direct"] = true
		}
		c.JSON(http.StatusOK, body)
		return true
	}
	if _, ok := trimInternalPrefix(path, "/internal/signin-settings"); !ok {
		return false
	}
	if _, ok := requireServiceToken(c, serviceTokenSvc, signInSettingsAudience); !ok {
		return true
	}
	if store == nil || policy == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "auth store unavailable"})
		return true
	}
	switch c.Request.Method {
	case http.MethodGet:
		c.JSON(http.StatusOK, policy.State(c.Request.Context()))
	case http.MethodPut:
		putSignInSettings(c, policy, store)
	case http.MethodDelete:
		deleteSignInSettings(c, policy, store)
	default:
		c.Header("Allow", "GET, PUT, DELETE")
		c.JSON(http.StatusMethodNotAllowed, gin.H{"error": "method not allowed"})
	}
	return true
}

type signInSettingsPutRequest struct {
	Settings  map[string]bool `json:"settings"`
	UpdatedBy string          `json:"updated_by"`
}

func putSignInSettings(c *gin.Context, policy *application.SignInPolicy, store *authpostgres.Store) {
	var req signInSettingsPutRequest
	if !bindPasswordRequest(c, &req) {
		return
	}
	if len(req.Settings) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "settings is required", "code": "invalid_request"})
		return
	}
	capable := policy.Capable()
	for key, enabled := range req.Settings {
		switch key {
		case "password", "email_code", "self_signup", authpostgres.AdminSecondFactorKey:
		default:
			c.JSON(http.StatusBadRequest, gin.H{"error": "unknown sign-in setting", "code": "unknown_setting", "setting": key})
			return
		}
		if enabled && !capable.Get(key) {
			c.JSON(http.StatusConflict, gin.H{
				"error":   "this sign-in method is not configured on this deployment",
				"code":    "not_configured",
				"setting": key,
				"reason":  policy.State(c.Request.Context()).NotConfigured[key],
			})
			return
		}
	}
	if err := store.SetSignInOverrides(c.Request.Context(), req.Settings, strings.TrimSpace(req.UpdatedBy)); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "could not save sign-in settings", "code": "internal_error"})
		return
	}
	policy.Invalidate()
	c.JSON(http.StatusOK, policy.State(c.Request.Context()))
}

func deleteSignInSettings(c *gin.Context, policy *application.SignInPolicy, store *authpostgres.Store) {
	keys := c.QueryArray("key")
	for _, key := range keys {
		if !authpostgres.ValidSignInKey(key) {
			c.JSON(http.StatusBadRequest, gin.H{"error": "unknown sign-in setting", "code": "unknown_setting", "setting": key})
			return
		}
	}
	if err := store.ClearSignInOverrides(c.Request.Context(), keys...); err != nil {
		log.Error().Err(err).Msg("reset sign-in settings")
		c.JSON(http.StatusInternalServerError, gin.H{"error": "could not reset sign-in settings"})
		return
	}
	policy.Invalidate()
	c.JSON(http.StatusOK, policy.State(c.Request.Context()))
}
