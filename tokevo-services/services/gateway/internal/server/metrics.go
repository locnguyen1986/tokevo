package server

import (
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/prometheus/client_golang/prometheus"

	"tokevo/contract/serviceruntime"
)

var (
	metricRequests = prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "tokevo_gateway_requests_total",
		Help: "Requests handled by the gateway, by method, route class, matched policy and status.",
	}, []string{"method", "class", "route", "status"})

	metricRequestDuration = prometheus.NewHistogramVec(prometheus.HistogramOpts{
		Name:    "tokevo_gateway_request_duration_seconds",
		Help:    "End-to-end gateway request duration.",
		Buckets: []float64{.005, .01, .025, .05, .1, .25, .5, 1, 2.5, 5, 10, 30, 60, 120, 300},
	}, []string{"class"})

	metricRequestOutcomeDuration = prometheus.NewHistogramVec(prometheus.HistogramOpts{
		Name:    "tokevo_gateway_request_outcome_duration_seconds",
		Help:    "End-to-end gateway request duration by route class and outcome: success (1xx-3xx), not_found (404), client_error (other 4xx), client_closed (499), server_error (5xx).",
		Buckets: []float64{.005, .01, .025, .05, .1, .25, .5, 1, 2.5, 5, 10, 30, 60, 120, 300},
	}, []string{"class", "outcome"})

	metricUpstreamDuration = prometheus.NewHistogramVec(prometheus.HistogramOpts{
		Name:    "tokevo_gateway_upstream_duration_seconds",
		Help:    "Time spent awaiting an upstream service, separable from gateway overhead.",
		Buckets: []float64{.005, .01, .025, .05, .1, .25, .5, 1, 2.5, 5, 10, 30, 60, 120, 300},
	}, []string{"service"})

	metricUpstreamErrors = prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "tokevo_gateway_upstream_errors_total",
		Help: "Upstream failures by service and classified reason.",
	}, []string{"service", "reason"})

	metricInflight = prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Name: "tokevo_gateway_inflight_requests",
		Help: "Requests currently in flight, by route class.",
	}, []string{"class"})

	metricIdentityDuration = prometheus.NewHistogram(prometheus.HistogramOpts{
		Name:    "tokevo_gateway_identity_duration_seconds",
		Help:    "Duration of the auth identity resolution hop.",
		Buckets: []float64{.001, .0025, .005, .01, .025, .05, .1, .25, .5, 1, 3},
	})

	metricIdentityResults = prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "tokevo_gateway_identity_results_total",
		Help: "Identity resolution outcomes: ok, rejected, unavailable, mirrored.",
	}, []string{"result"})

	metricAuthzDecisions = prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "tokevo_gateway_authz_decisions_total",
		Help: "Authorization outcomes by decision, permission and scope kind.",
	}, []string{"decision", "permission", "scope_kind"})

	metricKeyClassRefusals = prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "tokevo_gateway_key_class_refusals_total",
		Help: "API key refusals by the route class gate, by machine-readable code.",
	}, []string{"code"})

	metricDelegationMints = prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "tokevo_gateway_delegation_mints_total",
		Help: "Delegation JWT mints by audience and result.",
	}, []string{"audience", "result"})

	metricRateLimitEvents = prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "tokevo_gateway_ratelimit_events_total",
		Help: "Rate limit outcomes by dimension. 'would_block' is observe mode.",
	}, []string{"dimension", "outcome"})

	metricRateLimitSaturated = prometheus.NewCounter(prometheus.CounterOpts{
		Name: "tokevo_gateway_ratelimit_saturated_total",
		Help: "Requests admitted without accounting because the bucket map was full.",
	})

	metricBreakerState = prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Name: "tokevo_gateway_breaker_state",
		Help: "Circuit breaker state per upstream: 0 closed, 1 half-open, 2 open.",
	}, []string{"service"})

	metricRetries = prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "tokevo_gateway_upstream_retries_total",
		Help: "Upstream retry attempts by service and outcome.",
	}, []string{"service", "outcome"})

	metricBodyRejections = prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "tokevo_gateway_body_rejections_total",
		Help: "Requests refused for exceeding the class body limit.",
	}, []string{"class"})

	metricShed = prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "tokevo_gateway_shed_total",
		Help: "Requests shed by the concurrency ceiling.",
	}, []string{"class"})

	metricUnmatchedRoutes = prometheus.NewCounter(prometheus.CounterOpts{
		Name: "tokevo_gateway_unmatched_routes_total",
		Help: "Requests whose path matched no entry in the gateway policy table.",
	})

	metricEphemeralKey = prometheus.NewGauge(prometheus.GaugeOpts{
		Name: "tokevo_gateway_ephemeral_signing_key",
		Help: "1 when the delegation signing key was generated at boot rather than supplied.",
	})

	metricStreamAbort = prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "tokevo_gateway_stream_abort_total",
		Help: "Proxied responses cut mid-body, by cause: client_gone (the caller hung up) or upstream_reset (the upstream truncated a response the caller was still reading).",
	}, []string{"cause"})
)

const (
	streamAbortClientGone    = "client_gone"
	streamAbortUpstreamReset = "upstream_reset"
)

func init() {
	metricStreamAbort.WithLabelValues(streamAbortClientGone)
	metricStreamAbort.WithLabelValues(streamAbortUpstreamReset)
}

func clientWentAway(r *http.Request) bool {
	if r == nil {
		return false
	}
	ctx := r.Context()
	if ctx == nil {
		return false
	}
	return ctx.Err() != nil
}

const statusClientClosedRequest = 499

func markClientClosed(w http.ResponseWriter) {
	if w == nil {
		return
	}
	w.WriteHeader(statusClientClosedRequest)
}

func registerMetrics() {
	serviceruntime.RegisterMetrics(
		metricRequests, metricRequestDuration, metricRequestOutcomeDuration, metricUpstreamDuration,
		metricUpstreamErrors, metricInflight, metricIdentityDuration,
		metricIdentityResults, metricAuthzDecisions, metricKeyClassRefusals,
		metricDelegationMints, metricRateLimitEvents, metricRateLimitSaturated,
		metricBreakerState, metricRetries, metricBodyRejections, metricShed,
		metricUnmatchedRoutes, metricEphemeralKey, metricStreamAbort,
	)
}

func observeRequests() gin.HandlerFunc {
	return func(c *gin.Context) {
		class := string(classForContext(c))
		route := routeLabelForContext(c)

		metricInflight.WithLabelValues(class).Inc()
		start := time.Now()

		defer func() {
			status := c.Writer.Status()
			if r := recover(); r != nil {
				status = http.StatusInternalServerError
				if err, isErr := r.(error); isErr && errors.Is(err, http.ErrAbortHandler) {
					if clientWentAway(c.Request) {
						status = statusClientClosedRequest
						metricStreamAbort.WithLabelValues(streamAbortClientGone).Inc()
					} else {
						status = http.StatusBadGateway
						metricStreamAbort.WithLabelValues(streamAbortUpstreamReset).Inc()
					}
				}
				metricInflight.WithLabelValues(class).Dec()
				metricRequests.WithLabelValues(
					normalizeMethod(c.Request.Method), class, route, strconv.Itoa(status),
				).Inc()
				elapsed := time.Since(start).Seconds()
				metricRequestDuration.WithLabelValues(class).Observe(elapsed)
				metricRequestOutcomeDuration.WithLabelValues(class, requestOutcome(status)).Observe(elapsed)
				panic(r)
			}
			metricInflight.WithLabelValues(class).Dec()
			metricRequests.WithLabelValues(
				normalizeMethod(c.Request.Method), class, route, strconv.Itoa(status),
			).Inc()
			elapsed := time.Since(start).Seconds()
			metricRequestDuration.WithLabelValues(class).Observe(elapsed)
			metricRequestOutcomeDuration.WithLabelValues(class, requestOutcome(status)).Observe(elapsed)
		}()

		c.Next()
	}
}

func requestOutcome(status int) string {
	switch {
	case status == http.StatusNotFound:
		return "not_found"
	case status == statusClientClosedRequest:
		return "client_closed"
	case status >= 500:
		return "server_error"
	case status >= 400:
		return "client_error"
	default:
		return "success"
	}
}

func routeLabelForContext(c *gin.Context) string {
	if v, ok := c.Get(routeLabelKey); ok {
		if label, ok := v.(string); ok {
			return label
		}
	}
	label := matchedRouteLabel(c.Request.Method, c.Request.URL.Path)
	c.Set(routeLabelKey, label)
	return label
}

func matchedRouteLabel(method, path string) string {
	policy, ok := matchRoutePolicy(method, coreAuthorizationPathFor(path))
	if !ok {
		return "unmatched"
	}
	if policy.ExactPath != "" {
		return policy.ExactPath
	}
	return policy.PathPrefix
}
