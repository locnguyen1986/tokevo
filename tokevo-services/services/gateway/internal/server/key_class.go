package server

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/rs/zerolog/log"

	"tokevo/contract"
	pkgdelegation "tokevo/contract/authz/delegation"
)

const (
	keyClassRefusedCode = "management_key_on_inference_route"

	keyClassUnverifiedCode = "api_key_class_unverified"

	keyClassInferenceOnManagementCode = "inference_key_on_management_route"
)

func enforceKeyClass(c *gin.Context, identity identityResponse, resolved bool) bool {
	if !resolved {
		return true
	}
	policy, matched := matchRoutePolicy(c.Request.Method, coreAuthorizationPath(c.Request))
	if !matched || policy.KeyClass == contract.KeyClassUnset {
		return true
	}
	if principalType(identity.AuthMethod) != pkgdelegation.PrincipalAPIKey {
		return true
	}
	class := identity.keyClass()
	if class == policy.KeyClass {
		return true
	}
	code := keyClassRefusedCode
	message := "management api keys cannot invoke inference routes"
	switch {
	case class == contract.KeyClassUnset:
		code = keyClassUnverifiedCode
		message = "api key class could not be verified"
	case policy.KeyClass == contract.KeyClassManagement:
		code = keyClassInferenceOnManagementCode
		message = "inference api keys cannot invoke billing management routes; use a management-class key or a session"
	}
	metricKeyClassRefusals.WithLabelValues(code).Inc()
	log.Warn().
		Str("path", c.Request.URL.Path).
		Str("method", c.Request.Method).
		Str("key_class", string(class)).
		Str("route_key_class", string(policy.KeyClass)).
		Str("code", code).
		Msg("gateway refused api key: class not permitted on route")
	c.AbortWithStatusJSON(http.StatusForbidden, gin.H{
		"error": message,
		"code":  code,
	})
	return false
}
