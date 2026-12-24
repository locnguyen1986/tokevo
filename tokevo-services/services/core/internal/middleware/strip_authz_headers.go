package middlewares

import (
	"github.com/gin-gonic/gin"

	"tokevo/contract"
)

func StripAuthzHeaders() gin.HandlerFunc {
	authz := contract.AllAuthzHeaders()
	forwarded := contract.ForwardedIdentityHeaders()
	legacy := contract.LegacyIdentityHeaders()

	all := make([]string, 0, len(authz)+len(forwarded)+len(legacy))
	all = append(all, authz...)
	all = append(all, forwarded...)
	all = append(all, legacy...)

	return func(c *gin.Context) {
		for _, name := range all {
			c.Request.Header.Del(name)
		}
		c.Next()
	}
}
