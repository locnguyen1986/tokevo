package billingroute

type Producer string

const (
	ProducerChatCompletions       Producer = "chat.completions"
	ProducerMessages              Producer = "messages.create"
	ProducerMessagesCount         Producer = "messages.count_tokens"
	ProducerResponses             Producer = "responses.create"
	ProducerImageGeneration       Producer = "images.generations"
	ProducerImageEdit             Producer = "images.edits"
	ProducerOTLPTaskLogs          Producer = "otlp.task_logs"
	ProducerOTLPUserLogs          Producer = "otlp.user_logs"
	ProducerOTLPDrainStub         Producer = "otlp.drain_stub"
	ProducerPassthrough           Producer = "passthrough.forward"
	ProducerResponsesReadOnly     Producer = "responses.read"
	ProducerSystemOne             Producer = "systemone.evaluate"
	ProducerAudioTranscription    Producer = "audio.transcriptions"
	ProducerRealtimeTurn          Producer = "realtime.turn"
	ProducerRealtimeCallTurn      Producer = "realtime.call_turn"
	ProducerRealtimeTranscription Producer = "realtime.transcription"
	ProducerAudioSpeech           Producer = "audio.speech"
	ProducerWebSearch             Producer = "web.search"
	ProducerWebFetch              Producer = "web.fetch"
)

type Admission string

const (
	AdmissionCreditOrStatus Admission = "credit_authorization_or_status"

	AdmissionNone Admission = "none"
)

type Charging string

const (
	ChargePerSettlementResolution Charging = "per_settlement_resolution"

	ChargeNoneV1 Charging = "none_v1"
)

type UsageKey string

const (
	UsageKeyExecutionID UsageKey = "execution_id"

	UsageKeyOTLPRequestID UsageKey = "otlp_request_id"

	UsageKeyNone UsageKey = "none"
)

type CrashSettlement string

const (
	CrashFencedFinalizer CrashSettlement = "fenced_finalizer_and_billability_matrix"

	CrashNotApplicable CrashSettlement = "n/a"
)

type RouteKind string

const (
	KindHTTPRoute RouteKind = "http_route"

	KindInHandlerForwarder RouteKind = "in_handler_forwarder"
)

type Classification struct {
	Producer Producer
	Kind     RouteKind

	HandlerPackage string

	Method string
	Path   string

	ReachesProvider bool

	Admission       Admission
	Charging        Charging
	UsageKey        UsageKey
	CrashSettlement CrashSettlement

	Rationale string

	FollowUp string
}

func (c Classification) Billable() bool {
	return c.Charging == ChargePerSettlementResolution
}

func (c Classification) RequiresAttempt() bool {
	return c.Admission == AdmissionCreditOrStatus
}
