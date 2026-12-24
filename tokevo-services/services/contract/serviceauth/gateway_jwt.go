package serviceauth

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/rs/zerolog/log"

	pkgdelegation "tokevo/contract/authz/delegation"
)

// PermissiveRevocation always reports "not revoked": a leaked token stays
// valid until it expires (60 seconds by default, pkgdelegation.MaxTTLSeconds
// at most). It is for development and CI; production configuration refuses the
// setting that selects it.
type PermissiveRevocation struct{}

func (PermissiveRevocation) IsRevoked(string) (bool, error) { return false, nil }

// AcceptGatewayJWTConfig pins the verifier at boot. AllowedPurposes is
// the closed set of envelope purposes this service accepts.
type AcceptGatewayJWTConfig struct {
	AcceptedAudience string
	AllowedPurposes  []string
	PublicKeys       pkgdelegation.KeyResolver
	Revocation       pkgdelegation.RevocationChecker

	// SkipPath returns true for routes that must bypass the verifier —
	// healthz/readyz and HMAC-protected webhook endpoints, typically.
	// Returning true is equivalent to "this route handles its own auth".
	SkipPath func(path string) bool

	// LogPrefix is prepended to debug logs (e.g. "[ads/gateway-jwt]").
	// Optional; defaults to "[serviceauth]".
	LogPrefix string
}

// AcceptGatewayJWT returns a gin middleware that verifies inbound
// gateway-minted delegation JWTs. Mirrors the core-side middleware
// (services/core/internal/handlers/platform/middleware/accept_gateway_jwt.go)
// so peer services accept the same envelope.
//
// Behaviour:
//
//   - SkipPath(path) → next() (healthz, webhooks, etc.)
//   - missing/blank Bearer → 401 (no other auth method supported)
//   - pkgdelegation.Verify failure → 401 (issuer/aud/purpose/exp/sig)
//   - success → next() (claims left on the request; consumers parse if needed)
func AcceptGatewayJWT(cfg AcceptGatewayJWTConfig) gin.HandlerFunc {
	if cfg.AcceptedAudience == "" {
		// Without an audience this verifier would accept tokens minted
		// for any service. Refuse to boot a misconfigured gateway-JWT
		// middleware — pkgdelegation.Verify enforces the same invariant.
		panic("serviceauth.AcceptGatewayJWT: AcceptedAudience required")
	}
	if cfg.Revocation == nil {
		cfg.Revocation = PermissiveRevocation{}
	}
	if cfg.LogPrefix == "" {
		cfg.LogPrefix = "[serviceauth]"
	}
	return func(c *gin.Context) {
		path := c.Request.URL.Path
		if cfg.SkipPath != nil && cfg.SkipPath(path) {
			c.Next()
			return
		}
		auth := c.GetHeader("Authorization")
		if !strings.HasPrefix(auth, "Bearer ") {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "missing gateway token"})
			return
		}
		token := strings.TrimSpace(strings.TrimPrefix(auth, "Bearer "))
		if token == "" {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "missing gateway token"})
			return
		}
		claims, err := pkgdelegation.Verify(token, pkgdelegation.VerifyOptions{
			AcceptedAudience: cfg.AcceptedAudience,
			AllowedPurposes:  cfg.AllowedPurposes,
			PublicKeys:       cfg.PublicKeys,
			Revocation:       cfg.Revocation,
		})
		if err != nil {
			log.Debug().Err(err).Str("path", path).Msgf("%s reject", cfg.LogPrefix)
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "invalid gateway token"})
			return
		}
		c.Set("delegation.claims", claims)
		c.Next()
	}
}
