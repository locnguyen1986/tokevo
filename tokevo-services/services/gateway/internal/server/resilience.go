package server

import (
	"context"
	"errors"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/rs/zerolog/log"
)

var errBreakerOpen = errors.New("upstream circuit open")

type breakerState int32

const (
	breakerClosed breakerState = iota
	breakerHalfOpen
	breakerOpen
)

type circuitBreaker struct {
	service string
	ratio   float64
	minReqs int
	openFor time.Duration
	now     func() time.Time

	mu          sync.Mutex
	state       breakerState
	failures    int
	total       int
	windowStart time.Time
	openedAt    time.Time
	probing     bool
	probeSeq    uint64
}

type probePermit uint64

const noProbe probePermit = 0

func newCircuitBreaker(service string, cfg Config) *circuitBreaker {
	b := &circuitBreaker{
		service: service,
		ratio:   cfg.BreakerErrorRatio,
		minReqs: cfg.BreakerMinRequests,
		openFor: cfg.BreakerOpenFor,
		now:     time.Now,
	}
	b.windowStart = b.now()
	metricBreakerState.WithLabelValues(service).Set(float64(breakerClosed))
	return b
}

func (b *circuitBreaker) allow() (bool, probePermit) {
	if b == nil {
		return true, noProbe
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	now := b.now()

	switch b.state {
	case breakerOpen:
		if now.Sub(b.openedAt) < b.openFor {
			return false, noProbe
		}
		b.setStateLocked(breakerHalfOpen, now)
		return true, b.beginProbeLocked()
	case breakerHalfOpen:
		if b.probing {
			return false, noProbe
		}
		return true, b.beginProbeLocked()
	default:
		return true, noProbe
	}
}

func (b *circuitBreaker) beginProbeLocked() probePermit {
	b.probing = true
	b.probeSeq++
	return probePermit(b.probeSeq)
}

func (b *circuitBreaker) isProbeLocked(permit probePermit) bool {
	return permit != noProbe && b.state == breakerHalfOpen &&
		b.probing && uint64(permit) == b.probeSeq
}

func (b *circuitBreaker) abandon(permit probePermit) {
	if b == nil {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.isProbeLocked(permit) {
		b.probing = false
	}
}

func (b *circuitBreaker) record(success bool, permit probePermit) {
	if b == nil {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	now := b.now()

	if b.state == breakerHalfOpen {
		if !b.isProbeLocked(permit) {
			return
		}
		b.probing = false
		if success {
			b.setStateLocked(breakerClosed, now)
		} else {
			b.setStateLocked(breakerOpen, now)
		}
		return
	}
	if permit != noProbe && uint64(permit) != b.probeSeq {
		return
	}

	if now.Sub(b.windowStart) >= b.openFor {
		b.windowStart = now
		b.failures, b.total = 0, 0
	}
	b.total++
	if !success {
		b.failures++
	}
	if b.total >= b.minReqs && float64(b.failures)/float64(b.total) >= b.ratio {
		b.setStateLocked(breakerOpen, now)
	}
}

func (b *circuitBreaker) setStateLocked(s breakerState, now time.Time) {
	if b.state == s {
		return
	}
	b.state = s
	b.failures, b.total = 0, 0
	b.windowStart = now
	if s != breakerHalfOpen {
		b.probing = false
	}
	if s == breakerOpen {
		b.openedAt = now
		log.Warn().Str("service", b.service).Msg("gateway circuit breaker opened")
	}
	if s == breakerClosed {
		log.Info().Str("service", b.service).Msg("gateway circuit breaker closed")
	}
	metricBreakerState.WithLabelValues(b.service).Set(float64(s))
}

type resilientTransport struct {
	base     http.RoundTripper
	service  string
	breaker  *circuitBreaker
	retryMax int
	backoff  time.Duration
}

func newResilientTransport(base http.RoundTripper, service string, cfg Config) *resilientTransport {
	t := &resilientTransport{
		base:     base,
		service:  service,
		retryMax: cfg.RetryMax,
		backoff:  cfg.RetryBackoffBase,
	}
	if !cfg.DisableBreaker {
		t.breaker = newCircuitBreaker(service, cfg)
	}
	return t
}

func (t *resilientTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	allowed, permit := t.breaker.allow()
	if !allowed {
		metricUpstreamErrors.WithLabelValues(t.service, "breaker_open").Inc()
		return nil, errBreakerOpen
	}

	attempts := 1
	if t.retryMax > 0 && isRetryableMethod(req.Method) {
		attempts = t.retryMax + 1
	}

	var lastErr error
	for attempt := 0; attempt < attempts; attempt++ {
		if attempt > 0 {
			if allowed, permit = t.breaker.allow(); !allowed {
				break
			}
			if !t.prepareRetry(req, attempt) {
				t.breaker.abandon(permit)
				break
			}
		}

		start := time.Now()
		resp, err := t.base.RoundTrip(req)
		metricUpstreamDuration.WithLabelValues(t.service).Observe(time.Since(start).Seconds())

		if err == nil {
			t.breaker.record(!isUnhealthyUpstreamStatus(resp.StatusCode), permit)
			if isUnhealthyUpstreamStatus(resp.StatusCode) {
				metricUpstreamErrors.WithLabelValues(t.service, "status_"+strconv.Itoa(resp.StatusCode)).Inc()
			}
			if attempt > 0 {
				metricRetries.WithLabelValues(t.service, "succeeded").Inc()
			}
			return resp, nil
		}

		lastErr = err
		reason := classifyUpstreamError(err)

		if isCallerFault(reason) {
			if reason == "body_too_large" {
				metricBodyRejections.WithLabelValues(string(routeClassFrom(req.Context()))).Inc()
			}
			t.breaker.abandon(permit)
			return nil, err
		}
		metricUpstreamErrors.WithLabelValues(t.service, reason).Inc()

		t.breaker.record(false, permit)
	}
	if attempts > 1 && lastErr != nil {
		metricRetries.WithLabelValues(t.service, "exhausted").Inc()
	}
	return nil, lastErr
}

func isUnhealthyUpstreamStatus(status int) bool {
	switch status {
	case http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout:
		return true
	default:
		return false
	}
}

func (t *resilientTransport) prepareRetry(req *http.Request, attempt int) bool {
	if req.Body != nil && req.Body != http.NoBody && req.ContentLength != 0 {
		if req.GetBody == nil {
			return false
		}
		body, err := req.GetBody()
		if err != nil {
			return false
		}
		req.Body = body
	}
	delay := t.backoff << (attempt - 1)
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-req.Context().Done():
		return false
	case <-timer.C:
		metricRetries.WithLabelValues(t.service, "attempted").Inc()
		return true
	}
}

func isCallerFault(reason string) bool {
	switch reason {
	case "canceled", "body_too_large", "body_deadline":
		return true
	default:
		return false
	}
}

func classifyUpstreamError(err error) string {
	switch {
	case err == nil:
		return "none"
	case errors.Is(err, errBreakerOpen):
		return "breaker_open"
	case errors.Is(err, context.Canceled):
		return "canceled"
	case errors.Is(err, context.DeadlineExceeded):
		return "timeout"
	}
	var maxBytes *http.MaxBytesError
	if errors.As(err, &maxBytes) {
		return "body_too_large"
	}
	var dnsErr *net.DNSError
	if errors.As(err, &dnsErr) {
		return "dns"
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return "timeout"
	}
	msg := err.Error()
	switch {
	case strings.Contains(msg, "connection refused"):
		return "connect_refused"
	case strings.Contains(msg, "timeout awaiting response headers"):
		return "header_timeout"
	case strings.Contains(msg, "connection reset"):
		return "connection_reset"
	default:
		var operation *net.OpError
		if errors.As(err, &operation) && operation.Op == "dial" {
			return "connect_error"
		}
		return "other"
	}
}

func upstreamErrorStatus(reason string) (int, string) {
	switch reason {
	case "body_too_large":
		return http.StatusRequestEntityTooLarge, "request body too large"
	case "body_deadline":
		return http.StatusRequestTimeout, "timed out reading the request body"
	case "breaker_open":
		return http.StatusServiceUnavailable, "upstream temporarily unavailable"
	case "connect_refused", "connect_error", "dns", "connection_reset":
		return http.StatusServiceUnavailable, "upstream unavailable"
	case "timeout", "header_timeout":
		return http.StatusGatewayTimeout, "upstream timed out"
	default:
		return http.StatusBadGateway, "bad gateway"
	}
}
