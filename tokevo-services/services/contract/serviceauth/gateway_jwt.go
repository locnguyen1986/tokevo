package serviceauth

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/rs/zerolog/log"

	pkgdelegation "tokevo/contract/authz/delegation"
)

type PermissiveRevocation struct{}

func (PermissiveRevocation) IsRevoked(string) (bool, error) { return false, nil }

type AcceptGatewayJWTConfig struct {
	AcceptedAudience string
	AllowedPurposes  []string
	PublicKeys       pkgdelegation.KeyResolver
	Revocation       pkgdelegation.RevocationChecker

	SkipPath func(path string) bool

	LogPrefix string
}

func AcceptGatewayJWT(cfg AcceptGatewayJWTConfig) gin.HandlerFunc {
	if cfg.AcceptedAudience == "" {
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
