package server

import (
	"net/http"
	"strings"
)

const (
	pathHealthz     = "/healthz"
	pathReadyz      = "/readyz"
	pathHealthcheck = "/healthcheck"
	pathJWKS        = "/.well-known/tokevo-authz-jwks.json"
)

func isHealthProbe(method, path string) bool {
	if method != http.MethodGet && method != http.MethodHead {
		return false
	}
	switch strings.TrimSuffix(path, "/") {
	case pathHealthz, pathReadyz, pathHealthcheck:
		return true
	default:
		return false
	}
}

func isSelfServedInfra(method, path string) bool {
	if isHealthProbe(method, path) {
		return true
	}
	return (method == http.MethodGet || method == http.MethodHead) &&
		strings.TrimSuffix(path, "/") == pathJWKS
}

func isConcurrencyExempt(method, path string) bool {
	return isSelfServedInfra(method, path)
}

func normalizeMethod(method string) string {
	switch method {
	case http.MethodGet, http.MethodHead, http.MethodPost, http.MethodPut,
		http.MethodPatch, http.MethodDelete, http.MethodOptions,
		http.MethodConnect, http.MethodTrace:
		return method
	default:
		return "other"
	}
}
