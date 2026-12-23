package cors

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
)

var DefaultAllowedOrigins = []string{
	"http://localhost",
	"http://localhost:3000",
	"http://localhost:3001",
	"http://localhost:8080",
	"http://127.0.0.1",
	"http://127.0.0.1:3000",
	"http://127.0.0.1:3001",
	"http://127.0.0.1:8080",
	"https://dev.example.com",
	"https://api-dev.example.com",
	"http://tauri.localhost",
	"tauri://localhost",
}

var DefaultAllowedHeaders = []string{
	"Authorization",
	"Content-Type",
	"X-API-Key",
	"Idempotency-Key",
	"X-Request-Id",
	"X-Requested-With",
	"Mcp-Session-Id",
	"mcp-protocol-version",
	"X-Tool-Call-ID",
}

var DefaultAllowedMethods = []string{
	"GET", "POST", "PUT", "PATCH", "DELETE", "OPTIONS",
}

var DefaultExposedHeaders = []string{
	"X-Request-Id",
	"Content-Length",
	"Mcp-Session-Id",
	"Mcp-Protocol-Version",
}

type Config struct {
	AllowedOrigins []string

	AllowedHeaders []string

	AllowedMethods []string

	ExposedHeaders []string

	AllowCredentials bool

	MaxAge string
}

func DefaultConfig() Config {
	return Config{
		AllowedOrigins:   DefaultAllowedOrigins,
		AllowedHeaders:   DefaultAllowedHeaders,
		AllowedMethods:   DefaultAllowedMethods,
		ExposedHeaders:   DefaultExposedHeaders,
		AllowCredentials: true,
		MaxAge:           "3600",
	}
}

func (c Config) MergeOrigins(extra []string) Config {
	seen := make(map[string]bool, len(c.AllowedOrigins))
	for _, o := range c.AllowedOrigins {
		seen[o] = true
	}

	merged := make([]string, len(c.AllowedOrigins))
	copy(merged, c.AllowedOrigins)

	for _, o := range extra {
		if o != "" && !seen[o] {
			merged = append(merged, o)
			seen[o] = true
		}
	}

	return Config{
		AllowedOrigins:   merged,
		AllowedHeaders:   c.AllowedHeaders,
		AllowedMethods:   c.AllowedMethods,
		ExposedHeaders:   c.ExposedHeaders,
		AllowCredentials: c.AllowCredentials,
		MaxAge:           c.MaxAge,
	}
}

func ParseOrigins(raw string) []string {
	if raw == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	origins := make([]string, 0, len(parts))
	for _, p := range parts {
		trimmed := strings.TrimSpace(p)
		if trimmed != "" {
			origins = append(origins, trimmed)
		}
	}
	return origins
}

func GinMiddleware(cfg Config) gin.HandlerFunc {
	if len(cfg.AllowedOrigins) == 0 {
		cfg.AllowedOrigins = DefaultAllowedOrigins
	}
	if len(cfg.AllowedHeaders) == 0 {
		cfg.AllowedHeaders = DefaultAllowedHeaders
	}
	if len(cfg.AllowedMethods) == 0 {
		cfg.AllowedMethods = DefaultAllowedMethods
	}
	if len(cfg.ExposedHeaders) == 0 {
		cfg.ExposedHeaders = DefaultExposedHeaders
	}
	if cfg.MaxAge == "" {
		cfg.MaxAge = "3600"
	}

	allowedOriginSet := make(map[string]bool, len(cfg.AllowedOrigins))
	for _, o := range cfg.AllowedOrigins {
		allowedOriginSet[o] = true
	}

	methods := strings.Join(cfg.AllowedMethods, ", ")
	headers := strings.Join(cfg.AllowedHeaders, ", ")
	exposed := strings.Join(cfg.ExposedHeaders, ", ")

	return func(c *gin.Context) {
		origin := c.Request.Header.Get("Origin")

		if allowedOriginSet[origin] {
			c.Writer.Header().Set("Access-Control-Allow-Origin", origin)
			if cfg.AllowCredentials {
				c.Writer.Header().Set("Access-Control-Allow-Credentials", "true")
			}
		}

		c.Writer.Header().Set("Access-Control-Allow-Methods", methods)
		c.Writer.Header().Set("Access-Control-Allow-Headers", headers)
		c.Writer.Header().Set("Access-Control-Expose-Headers", exposed)
		c.Writer.Header().Set("Access-Control-Max-Age", cfg.MaxAge)

		if c.Request.Method == http.MethodOptions {
			c.AbortWithStatus(http.StatusNoContent)
			return
		}

		c.Next()
	}
}
