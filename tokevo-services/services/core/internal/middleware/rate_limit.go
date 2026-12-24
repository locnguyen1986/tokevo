package middlewares

import (
	"math"
	"net"
	"strconv"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
)

const rateSweepInterval = 5 * time.Minute

type rateBucket struct {
	tokens     float64
	lastRefill time.Time
}

type rateLimiter struct {
	mu      sync.Mutex
	buckets map[string]*rateBucket
	limit   float64
	rate    float64
}

func newRateLimiter(limitPerMinute float64) *rateLimiter {
	return &rateLimiter{
		buckets: make(map[string]*rateBucket),
		limit:   limitPerMinute,
		rate:    limitPerMinute / 60.0,
	}
}

func (rl *rateLimiter) take(key string, now time.Time) time.Duration {
	rl.mu.Lock()
	defer rl.mu.Unlock()

	bucket, ok := rl.buckets[key]
	if !ok {
		bucket = &rateBucket{tokens: rl.limit, lastRefill: now}
		rl.buckets[key] = bucket
	}

	elapsed := now.Sub(bucket.lastRefill).Seconds()
	bucket.tokens = min(rl.limit, bucket.tokens+elapsed*rl.rate)
	bucket.lastRefill = now

	if bucket.tokens < 1 {
		return time.Duration((1 - bucket.tokens) / rl.rate * float64(time.Second))
	}
	bucket.tokens -= 1
	return 0
}

func (rl *rateLimiter) sweep(now time.Time, idle time.Duration) {
	rl.mu.Lock()
	defer rl.mu.Unlock()

	for key, bucket := range rl.buckets {
		age := now.Sub(bucket.lastRefill)
		if age < idle {
			continue
		}
		if min(rl.limit, bucket.tokens+age.Seconds()*rl.rate) >= rl.limit {
			delete(rl.buckets, key)
		}
	}
}

func (rl *rateLimiter) startSweeper(interval time.Duration) {
	ticker := time.NewTicker(interval)
	go func() {
		for range ticker.C {
			rl.sweep(time.Now(), interval)
		}
	}()
}

func RateLimitMiddleware(limitPerMinute float64) gin.HandlerFunc {
	rl := newRateLimiter(limitPerMinute)
	rl.startSweeper(rateSweepInterval)

	return func(c *gin.Context) {
		if wait := rl.take(rateKey(c), time.Now()); wait > 0 {
			c.Header("Retry-After", strconv.Itoa(int(math.Ceil(wait.Seconds()))))
			c.AbortWithStatusJSON(429, gin.H{
				"error":   "rate_limited",
				"message": "Too many requests",
			})
			return
		}
		c.Next()
	}
}

func min(a, b float64) float64 {
	if a < b {
		return a
	}
	return b
}

func rateKey(c *gin.Context) string {
	if principal, ok := PrincipalFromContext(c); ok && principal.ID != "" {
		return "pid:" + principal.ID
	}
	ip := clientIP(c.ClientIP())
	if ip != "" {
		return "ip:" + ip
	}
	return "anonymous"
}

func clientIP(raw string) string {
	if raw == "" {
		return ""
	}
	if ip := net.ParseIP(raw); ip != nil {
		return ip.String()
	}
	return raw
}
