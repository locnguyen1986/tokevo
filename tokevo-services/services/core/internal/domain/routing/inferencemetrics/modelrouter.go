package inferencemetrics

import "github.com/prometheus/client_golang/prometheus"

const (
	ClassificationCacheHit  = "cache_hit"
	ClassificationCoalesced = "coalesced"
	ClassificationCalled    = "called"
	ClassificationTimeout   = "timeout"
	ClassificationFailed    = "failed"
	ClassificationBackoff   = "backoff"
	ClassificationSkipped   = "skipped"
)

const (
	RouterDecisionClassified          = "classified"
	RouterDecisionLowConfidence       = "low_confidence_escalated"
	RouterDecisionClassifierFailed    = "classifier_failed"
	RouterDecisionNoRequestText       = "no_request_text"
	RouterDecisionClassifierSkipped   = "classifier_skipped"
	RouterDecisionContinuation        = "continuation"
	RouterDecisionCorrectionEscalated = "correction_escalated"
	RouterDecisionRule                = "rule"
	RouterDecisionToolFailures        = "tool_failures_escalated"
	RouterDecisionUnroutable          = "unroutable"
)

var (
	classificationResults = []string{
		ClassificationCacheHit, ClassificationCoalesced, ClassificationCalled, ClassificationTimeout,
		ClassificationFailed, ClassificationBackoff, ClassificationSkipped,
	}
	routerDecisionReasons = []string{
		RouterDecisionClassified, RouterDecisionLowConfidence, RouterDecisionClassifierFailed,
		RouterDecisionNoRequestText, RouterDecisionClassifierSkipped, RouterDecisionContinuation,
		RouterDecisionCorrectionEscalated, RouterDecisionRule, RouterDecisionToolFailures, RouterDecisionUnroutable,
	}
	classificationAllowed  = allowSet(classificationResults)
	routerDecisionsAllowed = allowSet(routerDecisionReasons)
)

var (
	modelRouterClassifications = prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "tokevo_model_router_classifications_total",
		Help: "How live tokevo/auto requests that needed a classification got it: cache_hit, coalesced (waited for an identical concurrent call), called, or not — timeout, failed, backoff, skipped (count_tokens). Every result but cache_hit, coalesced and called routes to the policy's fallback tier.",
	}, []string{"result"})

	modelRouterDecisions = prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "tokevo_model_router_decisions_total",
		Help: "Live tokevo/auto routing decisions by reason. classifier_failed, classifier_skipped and no_request_text are the fallback tier; unroutable is a request no candidate could serve.",
	}, []string{"reason"})
)

func init() {
	for _, r := range classificationResults {
		modelRouterClassifications.WithLabelValues(r)
	}
	for _, r := range routerDecisionReasons {
		modelRouterDecisions.WithLabelValues(r)
	}
}

func allowSet(values []string) map[string]bool {
	out := make(map[string]bool, len(values))
	for _, v := range values {
		out[v] = true
	}
	return out
}

func modelRouterCollectors() []prometheus.Collector {
	return []prometheus.Collector{modelRouterClassifications, modelRouterDecisions}
}

func ObserveModelRouterClassification(result string) {
	if !classificationAllowed[result] {
		result = Other
	}
	modelRouterClassifications.WithLabelValues(result).Inc()
}

func ObserveModelRouterDecision(reason string) {
	if !routerDecisionsAllowed[reason] {
		reason = Other
	}
	modelRouterDecisions.WithLabelValues(reason).Inc()
}

func ModelRouterClassifications(result string) float64 {
	return read("tokevo_model_router_classifications_total", map[string]string{"result": result}).counter
}

func ModelRouterDecisions(reason string) float64 {
	return read("tokevo_model_router_decisions_total", map[string]string{"reason": reason}).counter
}
