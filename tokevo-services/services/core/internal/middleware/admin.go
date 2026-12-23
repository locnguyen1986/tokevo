package middlewares

import (
	"net/http"
	"os"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/rs/zerolog/log"

	"tokevo/contract"
	"tokevo/core/internal/config"
	"tokevo/core/internal/domain"
)

func RequireAdmin() gin.HandlerFunc {
	return func(c *gin.Context) {
		if adminBypassEnabled() {
			log.Warn().
				Str("path", c.Request.URL.Path).
				Msg("Admin auth bypassed - this should only happen in development")
			c.Next()
			return
		}

		principal, ok := PrincipalFromContext(c)
		if !ok || principal.ID == "" {
			c.JSON(http.StatusUnauthorized, gin.H{
				"error":   "Unauthorized",
				"message": "Authentication required",
			})
			c.Abort()
			return
		}

		if IsAdminPrincipal(principal) {
			c.Next()
			return
		}

		if ar, ok := contract.AuthorizedRequestFromContext(c); ok && strings.HasPrefix(ar.Permission, "admin.") {
			c.Next()
			return
		}

		if snap, ok := SnapshotFromContext(c); ok && IsCentralPlatformAdmin(snap) {
			c.Next()
			return
		}

		log.Warn().
			Str("user_id", principal.ID).
			Str("username", principal.Username).
			Str("email", principal.Email).
			Str("path", c.Request.URL.Path).
			Strs("roles", principal.Roles).
			Msg("Non-admin user attempted to access admin endpoint")

		c.JSON(http.StatusForbidden, gin.H{
			"error":   "Forbidden",
			"message": "Admin access required",
		})
		c.Abort()
	}
}

func adminBypassEnabled() bool {
	if !config.IsDev() {
		return false
	}

	if val := os.Getenv("ADMIN_BYPASS"); strings.EqualFold(val, "true") || val == "1" {
		return true
	}
	if val := os.Getenv("DISABLE_ADMIN_AUTH"); strings.EqualFold(val, "true") || val == "1" {
		return true
	}
	return false
}

func IsAdminPrincipal(p domain.Principal) bool {
	for _, role := range p.Roles {
		if strings.EqualFold(role, "admin") {
			return true
		}
	}

	if p.Attributes != nil {
		if flag, ok := p.Attributes["is_admin"].(bool); ok && flag {
			return true
		}
	}

	return false
}
