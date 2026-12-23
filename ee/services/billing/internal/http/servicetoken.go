package httpapi

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/rs/zerolog/log"
)

const minServiceTokenLength = 32

func ServiceTokenAuth(tokens [][32]byte, realm string) gin.HandlerFunc {
	return func(c *gin.Context) {
		presented, ok := bearerToken(c.Request.Header.Get("Authorization"))
		if !ok {
			unauthorized(c, realm)
			return
		}
		digest := sha256.Sum256([]byte(presented))
		matched := 0
		for i := range tokens {
			matched |= subtle.ConstantTimeCompare(digest[:], tokens[i][:])
		}
		if matched != 1 {
			log.Debug().Str("realm", realm).Msg("[billing/service-token] reject")
			unauthorized(c, realm)
			return
		}
		c.Set(servicePrincipalKey, realm+":"+hex.EncodeToString(digest[:4]))
		c.Next()
	}
}

const servicePrincipalKey = "service.principal"

func servicePrincipal(c *gin.Context) string {
	return c.GetString(servicePrincipalKey)
}

func bearerToken(header string) (string, bool) {
	const prefix = "Bearer "
	if len(header) <= len(prefix) || !strings.EqualFold(header[:len(prefix)], prefix) {
		return "", false
	}
	token := strings.TrimSpace(header[len(prefix):])
	return token, token != ""
}

func unauthorized(c *gin.Context, realm string) {
	c.Header("WWW-Authenticate", `Bearer realm="`+realm+`"`)
	c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{
		"error": gin.H{"code": "unauthorized", "message": "a valid billing service token is required"},
	})
}

func ParseServiceTokens(raw string) ([][32]byte, error) {
	var out [][32]byte
	for _, part := range strings.Split(raw, ",") {
		token := strings.TrimSpace(part)
		if token == "" {
			continue
		}
		if len(token) < minServiceTokenLength {
			return nil, errors.New("billing service token is shorter than the " +
				itoa(minServiceTokenLength) + "-character minimum; generate a random secret")
		}
		out = append(out, sha256.Sum256([]byte(token)))
	}
	return out, nil
}

func itoa(v int) string {
	if v == 0 {
		return "0"
	}
	var buf [12]byte
	i := len(buf)
	for v > 0 {
		i--
		buf[i] = byte('0' + v%10)
		v /= 10
	}
	return string(buf[i:])
}
