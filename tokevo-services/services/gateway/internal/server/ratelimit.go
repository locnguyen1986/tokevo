package server

import (
	"fmt"
	"math"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/rs/zerolog/log"

	"tokevo/contract"
	pkgdelegation "tokevo/contract/authz/delegation"
)

type rateLimitMode string

const (
	rateLimitOff     rateLimitMode = "off"
	rateLimitObserve rateLimitMode = "observe"
	rateLimitEnforce rateLimitMode = "enforce"
)

func parseRateLimitMode(raw string) rateLimitMode {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "observe", "shadow", "dry-run":
		return rateLimitObserve
	case "enforce", "on", "true", "1":
		return rateLimitEnforce
	default:
		return rateLimitOff
	}
}

type rateRule struct {
	Dimension string
	RPM       int
	Burst     int
}

func (r rateRule) burst() float64 {
	if r.Burst > 0 {
		return float64(r.Burst)
	}
	return float64(r.RPM)
}

func (r rateRule) enabled() bool { return r.RPM > 0 }

type rateVerdict struct {
	Allowed    bool
	Rule       rateRule
	Remaining  int
	ResetAfter time.Duration
}

type rateBucket struct {
	tokens       float64
	lastRefill   time.Time
	capacity     float64
	refillPerSec float64
}

func (b *rateBucket) refilled(now time.Time) bool {
	if b.refillPerSec <= 0 {
		return true
	}
	elapsed := now.Sub(b.lastRefill).Seconds()
	return math.Min(b.capacity, b.tokens+elapsed*b.refillPerSec) >= b.capacity
}

type rateLimiter struct {
	mu       sync.Mutex
	buckets  map[string]*rateBucket
	maxKeys  int
	now      func() time.Time
	failOpen atomic.Bool

	stopOnce sync.Once
	stop     chan struct{}
}

const rateSweepInterval = 5 * time.Minute

func newRateLimiter(maxKeys int, failOpen bool) *rateLimiter {
	if maxKeys <= 0 {
		maxKeys = 200000
	}
	l := &rateLimiter{
		buckets: make(map[string]*rateBucket),
		maxKeys: maxKeys,
		now:     time.Now,
		stop:    make(chan struct{}),
	}
	l.failOpen.Store(failOpen)
	go l.sweepLoop(rateSweepInterval)
	return l
}

func (l *rateLimiter) setFailOpen(v bool) {
	if l == nil {
		return
	}
	l.failOpen.Store(v)
}

func (l *rateLimiter) close() {
	l.stopOnce.Do(func() { close(l.stop) })
}

func (l *rateLimiter) sweepLoop(interval time.Duration) {
	tick := time.NewTicker(interval)
	defer tick.Stop()
	for {
		select {
		case <-l.stop:
			return
		case <-tick.C:
			l.sweep(interval)
		}
	}
}

func (l *rateLimiter) sweep(idle time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	for key, b := range l.buckets {
		if now.Sub(b.lastRefill) < idle {
			continue
		}
		if !b.refilled(now) {
			continue
		}
		delete(l.buckets, key)
	}
}

func (l *rateLimiter) peek(key string, rule rateRule) rateVerdict {
	return l.evaluate(key, rule, false)
}

func (l *rateLimiter) peekExisting(key string, rule rateRule) rateVerdict {
	l.mu.Lock()
	_, ok := l.buckets[key]
	l.mu.Unlock()
	if !ok {
		return rateVerdict{Allowed: true, Rule: rule}
	}
	return l.evaluate(key, rule, false)
}

func (l *rateLimiter) consume(key string, rule rateRule) rateVerdict {
	return l.evaluate(key, rule, true)
}

func (l *rateLimiter) refund(key string, rule rateRule) {
	if !rule.enabled() {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	b, ok := l.buckets[key]
	if !ok {
		return
	}
	b.tokens = math.Min(b.capacity, b.tokens+1)
}

func (l *rateLimiter) evaluate(key string, rule rateRule, take bool) rateVerdict {
	if !rule.enabled() {
		return rateVerdict{Allowed: true, Rule: rule}
	}
	capacity := rule.burst()
	refillPerSec := float64(rule.RPM) / 60.0

	l.mu.Lock()
	defer l.mu.Unlock()

	now := l.now()
	b, ok := l.buckets[key]
	if !ok {
		if len(l.buckets) >= l.maxKeys && !l.evictOneLocked(now) {
			metricRateLimitSaturated.Inc()
			if l.failOpen.Load() {
				return rateVerdict{Allowed: true, Rule: rule}
			}
			return rateVerdict{Allowed: false, Rule: rule, ResetAfter: time.Second}
		}
		b = &rateBucket{tokens: capacity, lastRefill: now, capacity: capacity, refillPerSec: refillPerSec}
		l.buckets[key] = b
	}
	b.capacity, b.refillPerSec = capacity, refillPerSec

	elapsed := now.Sub(b.lastRefill).Seconds()
	if elapsed > 0 {
		b.tokens = math.Min(capacity, b.tokens+elapsed*refillPerSec)
		b.lastRefill = now
	}

	if b.tokens < 1 {
		deficit := 1 - b.tokens
		reset := time.Duration(deficit/refillPerSec*float64(time.Second)) + time.Second
		return rateVerdict{Allowed: false, Rule: rule, Remaining: 0, ResetAfter: reset}
	}
	if take {
		b.tokens--
	}
	return rateVerdict{
		Allowed:    true,
		Rule:       rule,
		Remaining:  int(b.tokens),
		ResetAfter: time.Duration((capacity - b.tokens) / refillPerSec * float64(time.Second)),
	}
}

func (l *rateLimiter) evictOneLocked(now time.Time) bool {
	scanned := 0
	for key, b := range l.buckets {
		if now.Sub(b.lastRefill) > rateSweepInterval && b.refilled(now) {
			delete(l.buckets, key)
			return true
		}
		if scanned++; scanned >= 64 {
			break
		}
	}
	return false
}

const authFailBurstFloor = 64

func authFailBurst(rpm int) int {
	if rpm > authFailBurstFloor {
		return rpm
	}
	return authFailBurstFloor
}

func edgeRateLimit(src trafficSource, limiter *rateLimiter) gin.HandlerFunc {
	return func(c *gin.Context) {
		t := src.traffic()
		authFail := rateRule{Dimension: "authfail_ip", RPM: t.AuthFailIPRPM, Burst: authFailBurst(t.AuthFailIPRPM)}
		anon := rateRule{Dimension: "anon_ip", RPM: t.AnonIPRPM}
		if !t.Mode.active() || isHealthProbe(c.Request.Method, c.Request.URL.Path) {
			c.Next()
			return
		}
		ip := callerIP(c)
		if ip == "" {
			c.Next()
			return
		}

		hold := &credentialHold{limiter: limiter, key: "authfail:" + ip, rule: authFail}
		c.Set(credentialHoldKey, hold)
		defer settleCredentialHold(c, limiter, hold, authFail)
		switch {
		case hasCallerCredential(c.Request) && !isOTLPIngestPath(c.Request.Method, c.Request.URL.Path):
			v := limiter.consume(hold.key, authFail)
			if !v.Allowed {
				if refuse(c, t, v) {
					return
				}
			} else {
				hold.held = true
			}
		default:
			if v := limiter.peek(hold.key, authFail); !v.Allowed {
				if refuse(c, t, v) {
					return
				}
			}
		}

		if !hasCallerCredential(c.Request) || !principalPassCharges(c.Request.Method, c.Request.URL.Path) {
			if v := limiter.consume("anon:"+ip, anon); !v.Allowed {
				if refuse(c, t, v) {
					return
				}
			}
		}

		c.Next()
	}
}

func settleCredentialHold(c *gin.Context, limiter *rateLimiter, hold *credentialHold, rule rateRule) {
	if credentialWasRejected(c) || authProxyRejectedCredential(c) {
		if !hold.held {
			limiter.consume(hold.key, rule)
		}
		hold.held = false
		return
	}
	hold.release()
}

type credentialHold struct {
	limiter *rateLimiter
	key     string
	rule    rateRule
	held    bool
}

func (h *credentialHold) release() {
	if h == nil || !h.held {
		return
	}
	h.held = false
	h.limiter.refund(h.key, h.rule)
}

const credentialHoldKey = "tokevo.credential_hold" //nolint:gosec // G101: a context key name, not a credential

func markCredentialAccepted(c *gin.Context) {
	v, ok := c.Get(credentialHoldKey)
	if !ok {
		return
	}
	if hold, ok := v.(*credentialHold); ok {
		hold.release()
	}
}

const credentialRejectedKey = "tokevo.credential_rejected" //nolint:gosec // G101: a context key name, not a credential

func markCredentialRejected(c *gin.Context) { c.Set(credentialRejectedKey, true) }

func credentialWasRejected(c *gin.Context) bool {
	v, ok := c.Get(credentialRejectedKey)
	if !ok {
		return false
	}
	b, ok := v.(bool)
	return ok && b
}

func authProxyRejectedCredential(c *gin.Context) bool {
	return c.Writer.Status() == http.StatusUnauthorized &&
		isDirectProxyPath(c.Request.URL.Path)
}

func isDirectProxyPath(path string) bool {
	for _, prefix := range directProxyPrefixes {
		if path == prefix || strings.HasPrefix(path, prefix+"/") {
			return true
		}
	}
	return false
}

func principalPassCharges(method, path string) bool {
	if isDirectProxyPath(path) {
		return false
	}
	if isPublicCorePath(method, path) {
		return !isServiceProxyPath(path)
	}
	return true
}

var serviceProxyPrefixes = []string{"/v1/billing"}

func isServiceProxyPath(path string) bool {
	for _, prefix := range serviceProxyPrefixes {
		if path == prefix || strings.HasPrefix(path, prefix+"/") {
			return true
		}
	}
	return false
}

var directProxyPrefixes = []string{
	"/api/auth",
	"/auth",
	"/v1/me/identity",
	"/v1/me/organizations",
	"/v1/me/active-organization",
}

func principalRateLimit(c *gin.Context, src trafficSource, limiter *rateLimiter, identity identityResponse, resolved bool) bool {
	t := src.traffic()
	if !t.Mode.active() || limiter == nil || !resolved {
		return true
	}
	class := classForContext(c)

	for _, candidate := range principalRules(t, identity, class, c.Request.Method) {
		if !candidate.rule.enabled() {
			continue
		}
		if v := limiter.consume(candidate.key, candidate.rule); !v.Allowed {
			if refuse(c, t, v) {
				return false
			}
			continue
		}
	}
	return true
}

func strictestKeyRPM(t *trafficSettings) int {
	if t.KeyManagementRPM > 0 && (t.KeyInferenceRPM <= 0 || t.KeyManagementRPM < t.KeyInferenceRPM) {
		return t.KeyManagementRPM
	}
	return t.KeyInferenceRPM
}

type rateCandidate struct {
	key  string
	rule rateRule
}

func principalRules(t *trafficSettings, identity identityResponse, class routeClass, method string) []rateCandidate {
	out := make([]rateCandidate, 0, 4)

	if principalType(identity.AuthMethod) == pkgdelegation.PrincipalAPIKey {
		keyID := identity.apiKeyID()
		class := identity.keyClass()

		rule := rateRule{Dimension: "key_inference", RPM: t.KeyInferenceRPM, Burst: t.KeyInferenceBurst}
		switch {
		case class == contract.KeyClassManagement:
			rule = rateRule{Dimension: "key_management", RPM: t.KeyManagementRPM}
		case keyID == "" || class == contract.KeyClassUnset:
			rule = rateRule{Dimension: "key_unidentified", RPM: strictestKeyRPM(t)}
		}

		bucket := "key:" + keyID
		if keyID == "" {
			bucket = "key-unidentified:" + identity.ID
		}
		out = append(out, rateCandidate{key: bucket, rule: rule})
	} else if subject := identity.ID; subject != "" {
		out = append(out, rateCandidate{
			key:  "session:" + subject,
			rule: rateRule{Dimension: "session", RPM: t.SessionRPM},
		})
	}

	if class == classBilling && !isReadMethod(method) {
		subject := identity.billingSubjectID()
		if subject == "" {
			subject = strconv.FormatInt(identity.organizationID(), 10)
		}
		out = append(out, rateCandidate{
			key:  "billing:" + subject,
			rule: rateRule{Dimension: "billing_mutation", RPM: t.BillingMutateRPM},
		})
	}

	if orgID := identity.organizationID(); orgID != 0 {
		out = append(out, rateCandidate{
			key:  "org:" + strconv.FormatInt(orgID, 10),
			rule: rateRule{Dimension: "org", RPM: t.OrgRPM},
		})
	}
	return out
}

func ingestRateLimit(c *gin.Context, src trafficSource, limiter *rateLimiter) bool {
	t := src.traffic()
	if !t.Mode.active() || limiter == nil {
		return true
	}
	if ip := callerIP(c); ip != "" {
		ipRule := rateRule{Dimension: "ingest_ip", RPM: t.IngestKeyRPM}
		if v := limiter.consume("ingest-ip:"+ip, ipRule); !v.Allowed {
			if refuse(c, t, v) {
				return false
			}
		}
	}
	key := strings.TrimSpace(c.Request.Header.Get("X-API-Key"))
	if key == "" {
		return true
	}
	rule := rateRule{Dimension: "ingest_key", RPM: t.IngestKeyRPM}
	if v := limiter.consume("ingest:"+hashCredential(key), rule); !v.Allowed {
		if refuse(c, t, v) {
			return false
		}
	}
	return true
}

func refuse(c *gin.Context, t *trafficSettings, v rateVerdict) bool {
	if t.Mode != rateLimitEnforce {
		metricRateLimitEvents.WithLabelValues(v.Rule.Dimension, "would_block").Inc()
		return false
	}
	metricRateLimitEvents.WithLabelValues(v.Rule.Dimension, "block").Inc()

	if !t.DisableRateLimitHeaders {
		writeRateLimitHeaders(c, v)
	}
	retry := int(math.Ceil(v.ResetAfter.Seconds()))
	if retry < 1 {
		retry = 1
	}
	c.Header("Retry-After", strconv.Itoa(retry))
	c.AbortWithStatusJSON(http.StatusTooManyRequests, gin.H{
		"error":     "rate limit exceeded",
		"code":      "rate_limited",
		"dimension": v.Rule.Dimension,
	})
	log.Warn().
		Str("path", c.Request.URL.Path).
		Str("dimension", v.Rule.Dimension).
		Int("limit_rpm", v.Rule.RPM).
		Msg("gateway refused request: rate limit exceeded")
	return true
}

func writeRateLimitHeaders(c *gin.Context, v rateVerdict) {
	c.Header("RateLimit-Limit", strconv.Itoa(v.Rule.RPM))
	c.Header("RateLimit-Remaining", strconv.Itoa(v.Remaining))
	c.Header("RateLimit-Reset", strconv.FormatInt(int64(math.Ceil(v.ResetAfter.Seconds())), 10))
	c.Header("RateLimit-Policy", fmt.Sprintf("%d;w=60", v.Rule.RPM))
}
