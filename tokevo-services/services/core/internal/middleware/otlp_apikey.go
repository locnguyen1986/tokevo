package middlewares

import (
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/rs/zerolog"

	"tokevo/contract"
	"tokevo/contract/authz/headers"
	"tokevo/core/internal/domain/insights/clientidentity"
	"tokevo/core/internal/domain/people/apikey"
)

const otlpPrincipalIDKey = "otlp_principal_id"

const otlpAPIKeyIDKey = "otlp_api_key_id" //nolint:gosec // G101: header or context key name, not a credential

func OTLPAPIKey(keys apikey.Validator, logger zerolog.Logger) gin.HandlerFunc {
	scoped := logger.With().Str("component", "otlp-apikey-mw").Logger()
	return func(c *gin.Context) {
		key := extractOTLPAPIKey(c)
		if key == "" {
			scoped.Warn().Str("path", c.FullPath()).Str("client", OTLPClientLabel(c)).Msg("missing API key")
			c.JSON(401, gin.H{"message": "Invalid or missing API key"})
			c.Abort()
			return
		}
		if keys == nil {
			scoped.Warn().Msg("API key validator not configured")
			c.JSON(503, gin.H{"message": "Authentication unavailable"})
			c.Abort()
			return
		}

		info, ok, err := keys.ValidateAPIKey(c.Request.Context(), key, c.ClientIP())
		if err != nil {
			scoped.Error().Err(err).Str("path", c.FullPath()).Str("client", OTLPClientLabel(c)).Msg("API key could not be checked")
			c.JSON(503, gin.H{"message": "Authentication unavailable"})
			c.Abort()
			return
		}
		if !ok || info == nil {
			scoped.Warn().Str("path", c.FullPath()).Str("client", OTLPClientLabel(c)).Msg("API key rejected")
			c.JSON(401, gin.H{"message": "Invalid or missing API key"})
			c.Abort()
			return
		}
		uid, err := strconv.ParseUint(info.UserID, 10, 64)
		if err != nil || uid == 0 {
			scoped.Warn().Err(err).Str("path", c.FullPath()).Str("client", OTLPClientLabel(c)).Msg("invalid user id from API key")
			c.JSON(401, gin.H{"message": "Invalid or missing API key"})
			c.Abort()
			return
		}

		c.Request.Header.Del(headers.APIKey)
		c.Request.Header.Del(headers.Authorization)

		c.Set(otlpPrincipalIDKey, uint(uid))
		if info.KeyID != "" {
			c.Set(otlpAPIKeyIDKey, info.KeyID)
		}
		contract.SetAuthorizedRequest(c, contract.AuthorizedRequest{
			Principal: contract.Principal{
				ID:       int64(uid), //nolint:gosec // G115: API key id issued by the database; positive
				Type:     contract.PrincipalAPIKey,
				Email:    info.Email,
				APIKeyID: info.KeyID,
				OrgID:    info.OrganizationID,
				TeamID:   info.TeamID,
			},
			RequestID: RequestIDFromContext(c),
		})
		c.Next()
	}
}

func OTLPClientLabel(c *gin.Context) string {
	if label := clientidentity.Normalize(c.GetHeader("X-Client-Name")); label != "unknown" {
		return label
	}
	return clientidentity.FromUserAgent(c.GetHeader("User-Agent"))
}

func OTLPAPIKeyIDFromContext(c *gin.Context) *string {
	v, ok := c.Get(otlpAPIKeyIDKey)
	if !ok {
		return nil
	}
	id, ok := v.(string)
	if !ok || id == "" {
		return nil
	}
	return &id
}

func OTLPPrincipalIDFromContext(c *gin.Context) (uint, bool) {
	v, ok := c.Get(otlpPrincipalIDKey)
	if !ok {
		return 0, false
	}
	id, ok := v.(uint)
	return id, ok
}

func extractOTLPAPIKey(c *gin.Context) string {
	if k := strings.TrimSpace(c.GetHeader(headers.APIKey)); k != "" {
		return k
	}
	if auth := c.GetHeader(headers.Authorization); strings.HasPrefix(auth, "Bearer ") {
		return strings.TrimPrefix(auth, "Bearer ")
	}
	return ""
}
