package server

import (
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"tokevo/contract"
)

type routeClass string

const (
	classControl   routeClass = "control"
	classInference routeClass = "inference"
	classBilling   routeClass = "billing"
	classPublic    routeClass = "public"
	classIngest    routeClass = "ingest"
	classUpload    routeClass = "upload"
	classRealtime  routeClass = "realtime"
)

const (
	routeClassKey = "tokevo.route_class"
	routeLabelKey = "tokevo.route_label"
)

func classForContext(c *gin.Context) routeClass {
	if v, ok := c.Get(routeClassKey); ok {
		if class, ok := v.(routeClass); ok {
			return class
		}
	}
	class := classForRequest(c.Request.Method, c.Request.URL.Path)
	c.Set(routeClassKey, class)
	return class
}

func classForRequest(method, path string) routeClass {
	if isOTLPIngestPath(method, path) {
		return classIngest
	}
	policy, matched := matchRoutePolicy(method, coreAuthorizationPathFor(path))
	if !matched {
		return classControl
	}
	return policy.class()
}

func (p gatewayRoutePolicy) class() routeClass {
	if p.Class != "" {
		return p.Class
	}
	switch {
	case p.Public:
		return classPublic
	case p.Service == contract.ServiceBilling:
		return classBilling
	default:
		return classControl
	}
}

func (c Config) maxBodyBytes(class routeClass) int64 {
	switch class {
	case classInference:
		return c.MaxBodyInference
	case classUpload:
		return c.MaxBodyUpload
	case classIngest:
		return c.MaxBodyIngest
	default:
		return c.MaxBodyDefault
	}
}

func (c Config) bodyReadDeadline(class routeClass) time.Duration {
	switch class {
	case classUpload:
		return c.TimeoutInference * 2
	case classInference, classIngest:
		return c.TimeoutInference
	default:
		return c.TimeoutControl
	}
}

type unmatchedMode string

const (
	unmatchedAuthenticated unmatchedMode = "authenticated"
	unmatchedWarn          unmatchedMode = "warn"
	unmatchedDeny          unmatchedMode = "deny"
)

func parseUnmatchedMode(raw string) unmatchedMode {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "deny":
		return unmatchedDeny
	case "warn":
		return unmatchedWarn
	default:
		return unmatchedAuthenticated
	}
}

func coreAuthorizationPathFor(path string) string {
	if strings.HasPrefix(path, "/api/core") {
		path = "/v1" + strings.TrimPrefix(path, "/api/core")
		if path == "/v1" {
			return "/v1/"
		}
	}
	return path
}

func isRetryableMethod(method string) bool {
	switch strings.ToUpper(strings.TrimSpace(method)) {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return true
	default:
		return false
	}
}
