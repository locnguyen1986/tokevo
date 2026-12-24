package server

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
)

func credentialRouteCacheHeaders() gin.HandlerFunc {
	return func(c *gin.Context) {
		if !isCredentialRoute(c.Request.URL.Path) {
			c.Next()
			return
		}
		protectCredentialCacheHeaders(c.Writer)
		c.Writer = &credentialCacheWriter{ResponseWriter: c.Writer}
		c.Next()
	}
}

func isCredentialRoute(path string) bool {
	path = strings.TrimPrefix(path, "/api")
	switch path {
	case "/v1/auth/oidc/token", "/auth/preview-login", "/auth/refresh-token", "/auth/logout":
		return true
	default:
		return strings.HasPrefix(path, "/auth/password/") || strings.HasPrefix(path, "/auth/email-code/") ||
			strings.HasPrefix(path, "/auth/google/") ||
			strings.HasPrefix(path, "/auth/mcp/")
	}
}

type credentialCacheWriter struct{ gin.ResponseWriter }

func (w *credentialCacheWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func (w *credentialCacheWriter) protect() { protectCredentialCacheHeaders(w.ResponseWriter) }

func (w *credentialCacheWriter) WriteHeader(status int) {
	w.protect()
	w.ResponseWriter.WriteHeader(status)
}

func (w *credentialCacheWriter) WriteHeaderNow() {
	w.protect()
	w.ResponseWriter.WriteHeaderNow()
}

func (w *credentialCacheWriter) Write(body []byte) (int, error) {
	w.protect()
	return w.ResponseWriter.Write(body)
}

func (w *credentialCacheWriter) WriteString(body string) (int, error) {
	w.protect()
	return w.ResponseWriter.WriteString(body)
}

func (w *credentialCacheWriter) Flush() {
	w.protect()
	w.ResponseWriter.Flush()
}

func protectCredentialCacheHeaders(w http.ResponseWriter) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Pragma", "no-cache")
}
