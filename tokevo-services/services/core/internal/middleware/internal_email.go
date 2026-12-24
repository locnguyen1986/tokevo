package middlewares

import (
	"context"
	"net/http"
	"os"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/rs/zerolog/log"

	"tokevo/contract"
	"tokevo/contract/insightsaccess"
	"tokevo/core/internal/config"
	"tokevo/core/internal/domain/people/invite"
)

func RequireInternalEmail() gin.HandlerFunc {
	return func(c *gin.Context) {
		principal, ok := PrincipalFromContext(c)
		if !ok || principal.ID == "" {
			c.JSON(http.StatusUnauthorized, gin.H{
				"error":   "Unauthorized",
				"message": "Authentication required",
			})
			c.Abort()
			return
		}

		email := verifiedEmail(c)
		if isInternalEmail(email) {
			c.Next()
			return
		}

		log.Warn().
			Str("user_id", principal.ID).
			Str("email_domain", extractEmailDomain(principal.Email)).
			Bool("email_verified", email != "").
			Str("path", c.Request.URL.Path).
			Msg("non-internal user attempted to access internal-only endpoint")

		c.JSON(http.StatusForbidden, gin.H{
			"error":   "Forbidden",
			"message": "Access restricted to internal users only",
		})
		c.Abort()
	}
}

func isInternalEmail(email string) bool {
	if email == "" {
		return false
	}

	email = strings.ToLower(strings.TrimSpace(email))

	if email == "preview@tokevo.local" {
		if os.Getenv("ENABLE_PREVIEW_BYPASS") == "true" {
			return true
		}
	}

	allowedDomains := getInternalEmailDomains()

	for _, domain := range allowedDomains {
		domain = strings.ToLower(strings.TrimSpace(domain))
		if domain == "" {
			continue
		}
		suffix := "@" + domain
		if strings.HasSuffix(email, suffix) {
			return true
		}
	}

	return false
}

func getInternalEmailDomains() []string {
	cfg := config.GetGlobal()
	if cfg == nil || cfg.InternalEmailDomains == "" {
		return invite.InternalEmailDomains
	}

	domains := strings.Split(cfg.InternalEmailDomains, ",")
	var result []string
	for _, d := range domains {
		d = strings.TrimSpace(d)
		if d != "" {
			result = append(result, d)
		}
	}

	if len(result) == 0 {
		return invite.InternalEmailDomains
	}

	return result
}

type InviteChecker interface {
	HasApprovedInvite(ctx context.Context, email string) bool
}

func RequireInternalOrInvited(checker InviteChecker) gin.HandlerFunc {
	return func(c *gin.Context) {
		if skipsInternalOrInvitedGate(c.Request.Method, c.Request.URL.Path) {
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

		if ar, ok := contract.AuthorizedRequestFromContext(c); ok &&
			ar.Principal.Type == contract.PrincipalUser &&
			ar.Principal.EmailVerified && ar.Principal.OnboardingEligible {
			c.Next()
			return
		}

		email := verifiedEmail(c)
		if isInternalEmail(email) {
			c.Next()
			return
		}

		if checker != nil && email != "" && checker.HasApprovedInvite(c.Request.Context(), email) {
			c.Next()
			return
		}

		if isAgentKeyPrincipal(c) {
			c.Next()
			return
		}

		if isMCPServicePrincipal(c) {
			c.Next()
			return
		}

		if isGatewayServicePrincipal(c) {
			c.Next()
			return
		}

		log.Warn().
			Str("user_id", principal.ID).
			Str("email_domain", extractEmailDomain(principal.Email)).
			Bool("email_verified", email != "").
			Str("path", c.Request.URL.Path).
			Msg("non-internal/non-invited user attempted to access restricted endpoint")

		c.JSON(http.StatusForbidden, gin.H{
			"error":   "Forbidden",
			"message": "Access restricted to internal and invited users only",
		})
		c.Abort()
	}
}

func skipsInternalOrInvitedGate(method, path string) bool {
	return strings.EqualFold(method, http.MethodPost) && path == "/v1/me/bootstrap"
}

func verifiedEmail(c *gin.Context) string {
	ar, ok := contract.AuthorizedRequestFromContext(c)
	if !ok || !ar.Principal.EmailVerified {
		return ""
	}
	return strings.TrimSpace(ar.Principal.Email)
}

func extractEmailDomain(email string) string {
	if email == "" {
		return ""
	}
	parts := strings.Split(email, "@")
	if len(parts) != 2 {
		return ""
	}
	return parts[1]
}

func isAgentKeyPrincipal(c *gin.Context) bool {
	ar, ok := contract.AuthorizedRequestFromContext(c)
	return ok && ar.Principal.Type == contract.PrincipalAPIKey && ar.Principal.ServiceAccountID != ""
}

func isMCPServicePrincipal(c *gin.Context) bool {
	if c.Request.URL.Path != insightsaccess.Endpoint {
		return false
	}
	ar, ok := contract.AuthorizedRequestFromContext(c)
	if !ok || ar.Principal.Type != contract.PrincipalUser || ar.Principal.ServiceAccountID != "" {
		return false
	}
	grant := ar.Principal.MCPGrant
	return grant.Service() && grant.OrganizationID > 0 && grant.OrganizationID == ar.Principal.OrgID
}

func isGatewayServicePrincipal(c *gin.Context) bool {
	if !strings.HasPrefix(c.Request.URL.Path, "/v1/internal/") {
		return false
	}
	ar, ok := contract.AuthorizedRequestFromContext(c)
	return ok && ar.Principal.Type == contract.PrincipalService && ar.Principal.Subject == "0" &&
		ar.Principal.Email == "gateway@tokevo.internal" && ar.Permission == contract.PurposeCoreAccess
}
