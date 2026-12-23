package server

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

const notFoundDimension = "key_not_found"

type notFoundBudget struct {
	limiter *rateLimiter
	key     string
	rule    rateRule
}

func checkNotFoundBudget(c *gin.Context, cfg Config, limiter *rateLimiter, identity identityResponse, resolved bool, class routeClass) (*notFoundBudget, bool) {
	if !resolved || limiter == nil || cfg.NotFoundLimitMode == rateLimitOff || cfg.NotFoundLimitMode == "" ||
		cfg.RLKeyNotFoundRPM <= 0 || class != classInference || c.Request.Method != http.MethodPost {
		return nil, true
	}
	keyID := identity.apiKeyID()
	if keyID == "" {
		return nil, true
	}
	b := &notFoundBudget{
		limiter: limiter,
		key:     "notfound:" + keyID,
		rule:    rateRule{Dimension: notFoundDimension, RPM: cfg.RLKeyNotFoundRPM},
	}
	if v := limiter.peekExisting(b.key, b.rule); !v.Allowed {
		if refuse(c, &trafficSettings{Mode: cfg.NotFoundLimitMode, DisableRateLimitHeaders: cfg.DisableRateLimitHeaders}, v) {
			return nil, false
		}
	}
	return b, true
}

func (b *notFoundBudget) settle(status int) {
	if b == nil || status != http.StatusNotFound {
		return
	}
	b.limiter.consume(b.key, b.rule)
}
