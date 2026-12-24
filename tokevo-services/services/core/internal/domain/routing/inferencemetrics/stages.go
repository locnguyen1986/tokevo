package inferencemetrics

import (
	"strings"
	"time"

	"github.com/prometheus/client_golang/prometheus"
)

type AdmissionStage uint8

const (
	AdmissionIdentity AdmissionStage = iota
	AdmissionUserLoad
	AdmissionModelGate
	AdmissionModelResolution
	AdmissionTrafficAcquire
	AdmissionBYOKRoute
	AdmissionPoolCredential
	AdmissionGuardrailInput
	AdmissionProviderCapacity
	AdmissionUsageLimitReserve
	AdmissionCreditAuthorize
	AdmissionBillingDispatch
	AdmissionTotal

	admissionStageCount
)

var admissionStageNames = [admissionStageCount]string{ //nolint:gosec // G101: metric stage labels, not credentials
	AdmissionIdentity:          "identity",
	AdmissionUserLoad:          "user_load",
	AdmissionModelGate:         "model_gate",
	AdmissionModelResolution:   "model_resolution",
	AdmissionTrafficAcquire:    "traffic_acquire",
	AdmissionBYOKRoute:         "byok_route",
	AdmissionPoolCredential:    "pool_credential",
	AdmissionGuardrailInput:    "guardrail_input",
	AdmissionProviderCapacity:  "provider_capacity",
	AdmissionUsageLimitReserve: "usage_limit_reserve",
	AdmissionCreditAuthorize:   "credit_authorize",
	AdmissionBillingDispatch:   "billing_dispatch",
	AdmissionTotal:             "total",
}

func (s AdmissionStage) String() string {
	if s < admissionStageCount {
		return admissionStageNames[s]
	}
	return Other
}

type RouteKind uint8

const (
	RouteDirect RouteKind = iota
	RouteAuto

	routeKindCount
)

var routeKindNames = [routeKindCount]string{RouteDirect: "direct", RouteAuto: "auto"}

func (k RouteKind) String() string {
	if k < routeKindCount {
		return routeKindNames[k]
	}
	return routeKindNames[RouteDirect]
}

func (s AdmissionStage) SplitsByRoute() bool {
	return s == AdmissionModelResolution || s == AdmissionTotal
}

func routeLabel(stage AdmissionStage, kind RouteKind) string {
	if !stage.SplitsByRoute() {
		return ""
	}
	return kind.String()
}

func routeIndex(kind RouteKind) RouteKind {
	if kind < routeKindCount {
		return kind
	}
	return RouteDirect
}

type Outcome uint8

const (
	OutcomeOK Outcome = iota
	OutcomeRejected
	OutcomeError

	outcomeCount
)

var outcomeNames = [outcomeCount]string{OutcomeOK: "ok", OutcomeRejected: "rejected", OutcomeError: "error"}

func (o Outcome) String() string {
	if o < outcomeCount {
		return outcomeNames[o]
	}
	return Other
}

type Endpoint uint8

const (
	EndpointOther Endpoint = iota
	EndpointChat
	EndpointMessages
	EndpointResponses
	EndpointImages
	EndpointSystemOne

	endpointCount
)

var endpointNames = [endpointCount]string{
	EndpointOther:     Other,
	EndpointChat:      "chat",
	EndpointMessages:  "messages",
	EndpointResponses: "responses",
	EndpointImages:    "images",
	EndpointSystemOne: "systemone",
}

func (e Endpoint) String() string {
	if e < endpointCount {
		return endpointNames[e]
	}
	return Other
}

func EndpointFamily(path string) Endpoint {
	p := strings.TrimPrefix(path, "/v1")
	switch {
	case p == "/chat/completions":
		return EndpointChat
	case p == "/messages" || strings.HasPrefix(p, "/messages/"):
		return EndpointMessages
	case p == "/responses" || strings.HasPrefix(p, "/responses/"):
		return EndpointResponses
	case strings.HasPrefix(p, "/images/"):
		return EndpointImages
	case p == "/systemone":
		return EndpointSystemOne
	}
	return EndpointOther
}

var (
	admissionBuckets     = []float64{0.0005, 0.001, 0.0025, 0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5}
	upstreamWaitBuckets  = []float64{0.05, 0.1, 0.25, 0.5, 1, 2, 5, 10, 20, 30, 60, 120}
	upstreamFirstBuckets = []float64{0.001, 0.005, 0.01, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10}
)

var (
	admissionStageSeconds = prometheus.NewHistogramVec(prometheus.HistogramOpts{
		Name:    "tokevo_inference_admission_stage_seconds",
		Help:    "Time an inference request spent in each admission stage between core's handler entry and the upstream dispatch, by stage and outcome (ok, rejected, error). stage=total is handler entry to dispatch, for dispatched requests only. route_kind (auto, direct) is set on model_resolution and total only: auto is a request that named tokevo/auto, whose model_resolution includes the classifier.",
		Buckets: admissionBuckets,
	}, []string{"stage", "outcome", "route_kind"})

	upstreamHeadersSeconds = prometheus.NewHistogramVec(prometheus.HistogramOpts{
		Name:    "tokevo_inference_upstream_headers_seconds",
		Help:    "Upstream dispatch to the response headers of the attempt whose answer was relayed (capacity re-acquires and credential rotations included), by endpoint family and stream.",
		Buckets: upstreamWaitBuckets,
	}, []string{"endpoint", "stream"})

	upstreamFirstByteSeconds = prometheus.NewHistogramVec(prometheus.HistogramOpts{
		Name:    "tokevo_inference_upstream_first_byte_seconds",
		Help:    "Upstream response headers to the first response byte relayed to the client, by endpoint family and stream.",
		Buckets: upstreamFirstBuckets,
	}, []string{"endpoint", "stream"})

	upstreamFirstContentSeconds = prometheus.NewHistogramVec(prometheus.HistogramOpts{
		Name:    "tokevo_inference_upstream_first_content_seconds",
		Help:    "Upstream dispatch to the first server-sent event carrying generated content (a text, reasoning or tool-call delta), for successful event-stream answers, by endpoint family and stream.",
		Buckets: upstreamWaitBuckets,
	}, []string{"endpoint", "stream"})
)

var (
	admissionOK      [admissionStageCount][routeKindCount]prometheus.Observer
	upstreamHeaders  [endpointCount][2]prometheus.Observer
	upstreamFirst    [endpointCount][2]prometheus.Observer
	upstreamContent  [endpointCount][2]prometheus.Observer
	streamLabelValue = [2]string{"false", "true"}
)

func init() {
	for s := AdmissionStage(0); s < admissionStageCount; s++ {
		for k := RouteKind(0); k < routeKindCount; k++ {
			admissionOK[s][k] = admissionStageSeconds.WithLabelValues(s.String(), OutcomeOK.String(), routeLabel(s, k))
		}
	}
	for e := Endpoint(0); e < endpointCount; e++ {
		for i, stream := range streamLabelValue {
			upstreamHeaders[e][i] = upstreamHeadersSeconds.WithLabelValues(e.String(), stream)
			upstreamFirst[e][i] = upstreamFirstByteSeconds.WithLabelValues(e.String(), stream)
			upstreamContent[e][i] = upstreamFirstContentSeconds.WithLabelValues(e.String(), stream)
		}
	}
}

func stageCollectors() []prometheus.Collector {
	return []prometheus.Collector{admissionStageSeconds, upstreamHeadersSeconds, upstreamFirstByteSeconds, upstreamFirstContentSeconds}
}

func ObserveAdmissionStage(stage AdmissionStage, outcome Outcome, d time.Duration) {
	ObserveAdmissionStageRoute(stage, RouteDirect, outcome, d)
}

func ObserveAdmissionStageRoute(stage AdmissionStage, kind RouteKind, outcome Outcome, d time.Duration) {
	if d < 0 {
		d = 0
	}
	kind = routeIndex(kind)
	if stage < admissionStageCount && outcome == OutcomeOK {
		admissionOK[stage][kind].Observe(d.Seconds())
		return
	}
	admissionStageSeconds.WithLabelValues(stage.String(), outcome.String(), routeLabel(stage, kind)).Observe(d.Seconds())
}

func ObserveAdmissionSince(stage AdmissionStage, outcome Outcome, start time.Time) {
	ObserveAdmissionStage(stage, outcome, time.Since(start))
}

func ObserveAdmissionRouteSince(stage AdmissionStage, kind RouteKind, outcome Outcome, start time.Time) {
	ObserveAdmissionStageRoute(stage, kind, outcome, time.Since(start))
}

func streamIndex(stream bool) int {
	if stream {
		return 1
	}
	return 0
}

func endpointIndex(e Endpoint) Endpoint {
	if e < endpointCount {
		return e
	}
	return EndpointOther
}

func ObserveUpstreamHeaders(e Endpoint, stream bool, d time.Duration) {
	if d < 0 {
		return
	}
	upstreamHeaders[endpointIndex(e)][streamIndex(stream)].Observe(d.Seconds())
}

func ObserveUpstreamFirstByte(e Endpoint, stream bool, d time.Duration) {
	if d < 0 {
		return
	}
	upstreamFirst[endpointIndex(e)][streamIndex(stream)].Observe(d.Seconds())
}

func ObserveUpstreamFirstContent(e Endpoint, stream bool, d time.Duration) {
	if d < 0 {
		return
	}
	upstreamContent[endpointIndex(e)][streamIndex(stream)].Observe(d.Seconds())
}

func AdmissionStageSamples(stage AdmissionStage, outcome Outcome) uint64 {
	if !stage.SplitsByRoute() {
		return AdmissionStageRouteSamples(stage, RouteDirect, outcome)
	}
	var n uint64
	for k := RouteKind(0); k < routeKindCount; k++ {
		n += AdmissionStageRouteSamples(stage, k, outcome)
	}
	return n
}

func AdmissionStageRouteSamples(stage AdmissionStage, kind RouteKind, outcome Outcome) uint64 {
	return read("tokevo_inference_admission_stage_seconds", map[string]string{
		"stage": stage.String(), "outcome": outcome.String(), "route_kind": routeLabel(stage, routeIndex(kind)),
	}).samples
}

func UpstreamSamples(e Endpoint, stream bool) (headers, firstByte, firstContent uint64) {
	labels := map[string]string{"endpoint": endpointIndex(e).String(), "stream": streamLabelValue[streamIndex(stream)]}
	return read("tokevo_inference_upstream_headers_seconds", labels).samples,
		read("tokevo_inference_upstream_first_byte_seconds", labels).samples,
		read("tokevo_inference_upstream_first_content_seconds", labels).samples
}
