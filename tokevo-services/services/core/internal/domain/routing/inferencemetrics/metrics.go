package inferencemetrics

import (
	"time"

	"github.com/prometheus/client_golang/prometheus"

	"tokevo/contract/billingcontract"
	domainmodel "tokevo/core/internal/domain/catalog/model"
)

const Other = "other"

const (
	StreamEndComplete      = "complete"
	StreamEndClientGone    = "client_gone"
	StreamEndIdleTimeout   = "idle_timeout"
	StreamEndMaxLifetime   = "max_lifetime"
	StreamEndUpstreamError = "upstream_error"
)

var streamEndReasons = map[string]bool{
	StreamEndComplete:      true,
	StreamEndClientGone:    true,
	StreamEndIdleTimeout:   true,
	StreamEndMaxLifetime:   true,
	StreamEndUpstreamError: true,
}

var liveStreamEndReasons = []string{StreamEndComplete, StreamEndClientGone, StreamEndUpstreamError, StreamEndIdleTimeout, StreamEndMaxLifetime}

const (
	RepeatClientClaude = "claude"
	RepeatClientCodex  = "codex"
	RepeatClientOmp    = "omp"
)

var repeatClients = map[string]bool{RepeatClientClaude: true, RepeatClientCodex: true, RepeatClientOmp: true, Other: true}

type Stage string

const (
	StageGuard    Stage = "guard"
	StageModel    Stage = "model"
	StageCooldown Stage = "cooldown"
	StageCredit   Stage = "credit"
)

const (
	CodeModelNotFound              = "model_not_found"
	CodeModelRoutingFailed         = "model_routing_failed"
	CodeUpstreamCooldown           = "upstream_cooldown"
	CodeConcurrencyLimit           = "concurrency_limit"
	CodeRateLimit                  = "rate_limit"
	CodeTrafficCapacityUnavailable = "traffic_capacity_unavailable"
	CodeTrafficTokenBoundRequired  = "traffic_token_bound_required"
	CodeRequestTooLarge            = "request_too_large"
	CodeAuthenticationRequired     = "authentication_required"
	CodeUsageLimitExceeded         = "usage_limit_exceeded"
)

var rejectCodes = func() map[Stage][]string {
	credit := []string{CodeUsageLimitExceeded}
	seen := map[string]bool{CodeUsageLimitExceeded: true}
	for _, r := range billingcontract.AdmissionRefusals() {
		if !seen[r.Code] {
			seen[r.Code] = true
			credit = append(credit, r.Code)
		}
	}
	return map[Stage][]string{
		StageGuard: {
			CodeConcurrencyLimit, CodeRateLimit, CodeTrafficCapacityUnavailable,
			CodeTrafficTokenBoundRequired, CodeRequestTooLarge, CodeAuthenticationRequired,
		},
		StageModel: {CodeModelNotFound, CodeModelRoutingFailed},
		StageCooldown: {
			CodeUpstreamCooldown, CodeConcurrencyLimit, CodeRateLimit,
			CodeTrafficCapacityUnavailable, CodeTrafficTokenBoundRequired,
		},
		StageCredit: credit,
	}
}()

var rejectAllowed = func() map[Stage]map[string]bool {
	out := make(map[Stage]map[string]bool, len(rejectCodes))
	for stage, codes := range rejectCodes {
		set := make(map[string]bool, len(codes))
		for _, c := range codes {
			set[c] = true
		}
		out[stage] = set
	}
	return out
}()

var providerKinds = map[string]bool{}

func init() {
	for _, k := range []domainmodel.ProviderKind{
		domainmodel.ProviderJan, domainmodel.ProviderOpenAI, domainmodel.ProviderOpenRouter,
		domainmodel.ProviderAnthropic, domainmodel.ProviderGoogle, domainmodel.ProviderMistral,
		domainmodel.ProviderGroq, domainmodel.ProviderCohere, domainmodel.ProviderOllama,
		domainmodel.ProviderReplicate, domainmodel.ProviderAzureOpenAI, domainmodel.ProviderAWSBedrock,
		domainmodel.ProviderPerplexity, domainmodel.ProviderTogetherAI, domainmodel.ProviderHuggingFace,
		domainmodel.ProviderVercelAI, domainmodel.ProviderDeepInfra, domainmodel.ProviderCustom,
		domainmodel.ProviderOCR, domainmodel.ProviderJev,
	} {
		providerKinds[string(k)] = true
	}

	for _, reason := range liveStreamEndReasons {
		streamEndTotal.WithLabelValues(reason)
	}
	for stage, codes := range rejectCodes {
		for _, code := range codes {
			rejectTotal.WithLabelValues(string(stage), code)
		}
	}
	upstreamConnReused.WithLabelValues("true")
	upstreamConnReused.WithLabelValues("false")
	for client := range repeatClients {
		repeatPromptTotal.WithLabelValues(client)
	}
	for e := Endpoint(0); e < endpointCount; e++ {
		for _, path := range unknownModelPaths {
			unknownModelTotal.WithLabelValues(e.String(), path)
		}
	}
}

var (
	streamEndTotal = prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "tokevo_inference_stream_end_total",
		Help: "Streamed inference responses by how they ended: complete, client_gone, idle_timeout, max_lifetime, upstream_error.",
	}, []string{"reason"})

	rejectTotal = prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "tokevo_inference_reject_total",
		Help: "Inference requests refused before an upstream answered, by stage (guard, model, cooldown, credit) and a fixed per-stage code; anything else is 'other'.",
	}, []string{"stage", "code"})

	cooldownParkSeconds = prometheus.NewHistogramVec(prometheus.HistogramOpts{
		Name:    "tokevo_inference_cooldown_park_seconds",
		Help:    "How long one upstream 429 parked a capacity scope, after every clamp, by provider kind.",
		Buckets: []float64{1, 2, 5, 10, 15, 30, 45, 60, 120, 300, 600, 900},
	}, []string{"provider_kind"})

	upstreamConnReused = prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "tokevo_upstream_conn_reused_total",
		Help: "Connections core obtained for an upstream provider request, by whether an idle pooled connection was reused.",
	}, []string{"reused"})

	repeatPromptTotal = prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "tokevo_inference_repeat_prompt_total",
		Help: "Generation requests whose hashed session key and prompt id this replica saw within the last 60 s (client resends), by client (claude, codex, omp, other). Per-replica state, so it undercounts across replicas.",
	}, []string{"client"})

	unknownModelTotal = prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "tokevo_inference_unknown_model_total",
		Help: "Inference requests answered 404 for a model nothing can serve, by endpoint family and by what answered: handler (the dialect handler, full admission path) or replayed (the model gate's cheap repeat answer, before the body is validated or parsed and before the user load). Every one of them is also in tokevo_inference_reject_total{stage=\"model\",code=\"model_not_found\"}.",
	}, []string{"endpoint", "path"})
)

const (
	UnknownModelHandler  = "handler"
	UnknownModelReplayed = "replayed"
)

var unknownModelPaths = []string{UnknownModelHandler, UnknownModelReplayed}

func ObserveUnknownModel(endpoint Endpoint, path string) {
	if path != UnknownModelHandler && path != UnknownModelReplayed {
		path = Other
	}
	unknownModelTotal.WithLabelValues(endpoint.String(), path).Inc()
}

func UnknownModelCount(endpoint Endpoint, path string) float64 {
	return read("tokevo_inference_unknown_model_total", map[string]string{"endpoint": endpoint.String(), "path": path}).counter
}

func PrometheusCollectors() []prometheus.Collector {
	out := append([]prometheus.Collector{streamEndTotal, rejectTotal, cooldownParkSeconds, upstreamConnReused, repeatPromptTotal, unknownModelTotal},
		stageCollectors()...)
	out = append(out, modelRouterCollectors()...)
	return append(out, priceSourceCollectors()...)
}

func StreamEndReason(reason string) string {
	if streamEndReasons[reason] {
		return reason
	}
	return Other
}

func ObserveStreamEnd(reason string) {
	streamEndTotal.WithLabelValues(StreamEndReason(reason)).Inc()
}

func RejectCode(stage Stage, code string) (Stage, string) {
	allowed, ok := rejectAllowed[stage]
	if !ok {
		return Stage(Other), Other
	}
	if allowed[code] {
		return stage, code
	}
	return stage, Other
}

func ObserveReject(stage Stage, code string) {
	s, c := RejectCode(stage, code)
	rejectTotal.WithLabelValues(string(s), c).Inc()
}

func ProviderKindLabel(kind string) string {
	if providerKinds[kind] {
		return kind
	}
	return Other
}

func ObserveCooldownPark(providerKind string, d time.Duration) {
	if d <= 0 {
		return
	}
	cooldownParkSeconds.WithLabelValues(ProviderKindLabel(providerKind)).Observe(d.Seconds())
}

func ObserveUpstreamConn(reused bool) {
	label := "false"
	if reused {
		label = "true"
	}
	upstreamConnReused.WithLabelValues(label).Inc()
}

func RepeatClient(client string) string {
	if repeatClients[client] {
		return client
	}
	return Other
}

func ObserveRepeatPrompt(client string) {
	repeatPromptTotal.WithLabelValues(RepeatClient(client)).Inc()
}

func StreamEndCount(reason string) float64 {
	return read("tokevo_inference_stream_end_total", map[string]string{"reason": StreamEndReason(reason)}).counter
}

func RejectCount(stage Stage, code string) float64 {
	s, c := RejectCode(stage, code)
	return read("tokevo_inference_reject_total", map[string]string{"stage": string(s), "code": c}).counter
}

func UpstreamConnCount(reused bool) float64 {
	label := "false"
	if reused {
		label = "true"
	}
	return read("tokevo_upstream_conn_reused_total", map[string]string{"reused": label}).counter
}

func RepeatPromptCount(client string) float64 {
	return read("tokevo_inference_repeat_prompt_total", map[string]string{"client": RepeatClient(client)}).counter
}

func CooldownPark(providerKind string) (count uint64, sumSeconds float64) {
	v := read("tokevo_inference_cooldown_park_seconds", map[string]string{"provider_kind": ProviderKindLabel(providerKind)})
	return v.samples, v.sum
}

type sample struct {
	counter float64
	samples uint64
	sum     float64
}

func read(name string, labels map[string]string) sample {
	reg := prometheus.NewRegistry()
	for _, c := range PrometheusCollectors() {
		if err := reg.Register(c); err != nil {
			return sample{}
		}
	}
	families, err := reg.Gather()
	if err != nil {
		return sample{}
	}
	for _, fam := range families {
		if fam.GetName() != name {
			continue
		}
		for _, m := range fam.GetMetric() {
			have := make(map[string]string, len(m.GetLabel()))
			for _, l := range m.GetLabel() {
				have[l.GetName()] = l.GetValue()
			}
			match := true
			for name, value := range labels {
				if have[name] != value {
					match = false
				}
			}
			for name := range have {
				if _, ok := labels[name]; !ok {
					match = false
				}
			}
			if match {
				return sample{
					counter: m.GetCounter().GetValue(),
					samples: m.GetHistogram().GetSampleCount(),
					sum:     m.GetHistogram().GetSampleSum(),
				}
			}
		}
	}
	return sample{}
}
