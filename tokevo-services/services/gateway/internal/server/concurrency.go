package server

import (
	"net/http"
	"sync/atomic"

	"github.com/gin-gonic/gin"
)

type concurrencyLimiter struct {
	global    atomic.Int64
	inference atomic.Int64

	inFlightGlobal    atomic.Int64
	inFlightInference atomic.Int64
}

func newConcurrencyLimiter(cfg Config) *concurrencyLimiter {
	l := &concurrencyLimiter{}
	l.setLimits(cfg.MaxInflight, cfg.MaxInflightInference)
	return l
}

func (l *concurrencyLimiter) setLimits(global, inference int) {
	if l == nil {
		return
	}
	l.global.Store(int64(global))
	l.inference.Store(int64(inference))
}

func (l *concurrencyLimiter) acquire(class routeClass) (func(), bool) {
	if l == nil {
		return func() {}, true
	}
	global := l.global.Load()
	inference := l.inference.Load()

	if global > 0 {
		if l.inFlightGlobal.Add(1) > global {
			l.inFlightGlobal.Add(-1)
			return func() {}, false
		}
	}
	releaseGlobal := func() {}
	if global > 0 {
		releaseGlobal = func() { l.inFlightGlobal.Add(-1) }
	}

	if class == classInference && inference > 0 {
		if l.inFlightInference.Add(1) > inference {
			l.inFlightInference.Add(-1)
			releaseGlobal()
			return func() {}, false
		}
		return func() {
			l.inFlightInference.Add(-1)
			releaseGlobal()
		}, true
	}
	return releaseGlobal, true
}

func limitConcurrency(limiter *concurrencyLimiter) gin.HandlerFunc {
	return func(c *gin.Context) {
		if isConcurrencyExempt(c.Request.Method, c.Request.URL.Path) {
			c.Next()
			return
		}
		class := classForContext(c)
		release, ok := limiter.acquire(class)
		if !ok {
			metricShed.WithLabelValues(string(class)).Inc()
			c.Header("Retry-After", "1")
			c.AbortWithStatusJSON(http.StatusServiceUnavailable, gin.H{
				"error": "server is at capacity, retry shortly",
				"code":  "capacity_exceeded",
			})
			return
		}
		defer release()
		c.Next()
	}
}
