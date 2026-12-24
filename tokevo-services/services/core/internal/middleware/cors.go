package middlewares

import (
	"github.com/gin-gonic/gin"
	"tokevo/core/internal/cors"
)

func CORSMiddlewareWithConfig(extraOrigins string) gin.HandlerFunc {
	cfg := cors.DefaultConfig()
	if extra := cors.ParseOrigins(extraOrigins); len(extra) > 0 {
		cfg = cfg.MergeOrigins(extra)
	}
	return cors.GinMiddleware(cfg)
}
