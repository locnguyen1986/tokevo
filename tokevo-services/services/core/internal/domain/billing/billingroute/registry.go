package billingroute

import (
	"fmt"
)

const ProviderReachingImport = "tokevo/core/internal/infra/inference"

const WebSearchProviderImport = "tokevo/core/internal/domain/content/websearch"

var ProviderReachingImports = []string{ProviderReachingImport, WebSearchProviderImport}

type PackageDeclaration struct {
	HandlerPackage string

	ReachesProvider bool

	Producers []Classification

	MutatingRoutesAreProducers bool

	Rationale string

	FollowUp string
}

func Declarations() []PackageDeclaration {
	return []PackageDeclaration{
		{
			HandlerPackage:             "handlers/inference/chat",
			ReachesProvider:            true,
			MutatingRoutesAreProducers: true,
			Rationale: "The OpenAI-dialect generation surface. FROZEN public API, so the " +
				"classification travels with the route rather than the path.",
			Producers: []Classification{{
				Producer:        ProducerChatCompletions,
				Kind:            KindHTTPRoute,
				HandlerPackage:  "handlers/inference/chat",
				Method:          "POST",
				Path:            "/v1/chat/completions",
				ReachesProvider: true,
				Admission:       AdmissionCreditOrStatus,
				Charging:        ChargePerSettlementResolution,
				UsageKey:        UsageKeyExecutionID,
				CrashSettlement: CrashFencedFinalizer,
				Rationale: "Reaches the provider, records usage, and its " +
					"passthrough branch returns before the usage-limit guard today — which is " +
					"one of the two gaps AT-41 exists to close.",
			}},
		},
		{
			HandlerPackage:             "handlers/inference/messages",
			ReachesProvider:            true,
			MutatingRoutesAreProducers: true,
			Rationale: "The Anthropic-dialect surface, forwarded byte-for-byte: a generation " +
				"route and the provider's own token counter.",
			Producers: []Classification{
				{
					Producer:        ProducerMessages,
					Kind:            KindHTTPRoute,
					HandlerPackage:  "handlers/inference/messages",
					Method:          "POST",
					Path:            "/v1/messages",
					ReachesProvider: true,
					Admission:       AdmissionCreditOrStatus,
					Charging:        ChargePerSettlementResolution,
					UsageKey:        UsageKeyExecutionID,
					CrashSettlement: CrashFencedFinalizer,
					Rationale:       "A customer inference call.",
				},
				{
					Producer:        ProducerMessagesCount,
					Kind:            KindHTTPRoute,
					HandlerPackage:  "handlers/inference/messages",
					Method:          "POST",
					Path:            "/v1/messages/count_tokens",
					ReachesProvider: true,
					Admission:       AdmissionNone,
					Charging:        ChargeNoneV1,
					UsageKey:        UsageKeyNone,
					CrashSettlement: CrashNotApplicable,
					Rationale: "Forwarded to the provider's own count_tokens endpoint so the " +
						"answer is the provider's. A count is not a generation: no provider " +
						"prices it, so there is no cost to admit, meter or settle.",
					FollowUp: "Forwarded unmetered on purpose: Anthropic does not price a token " +
						"count, so there is no unit to admit or settle. Revisit if a provider ever " +
						"starts billing count_tokens.",
				},
			},
		},
		{
			HandlerPackage:             "handlers/inference/responses",
			ReachesProvider:            true,
			MutatingRoutesAreProducers: true,
			Rationale: "The Responses-dialect surface, forwarded byte-for-byte: one " +
				"generating route plus the id-addressed retrieve/delete/cancel/input_items " +
				"routes, each forwarded to the provider that minted the id.",
			Producers: []Classification{
				{
					Producer:        ProducerResponses,
					Kind:            KindHTTPRoute,
					HandlerPackage:  "handlers/inference/responses",
					Method:          "POST",
					Path:            "/v1/responses",
					ReachesProvider: true,
					Admission:       AdmissionCreditOrStatus,
					Charging:        ChargePerSettlementResolution,
					UsageKey:        UsageKeyExecutionID,
					CrashSettlement: CrashFencedFinalizer,
					Rationale: "One forward, streaming or not; the " +
						"settlement runs in the passthrough producer once the upstream answered.",
				},
				{
					Producer:        ProducerResponsesReadOnly,
					Kind:            KindHTTPRoute,
					HandlerPackage:  "handlers/inference/responses",
					Method:          "POST",
					Path:            "/v1/responses/:response_id/cancel",
					ReachesProvider: true,
					Admission:       AdmissionNone,
					Charging:        ChargeNoneV1,
					UsageKey:        UsageKeyNone,
					CrashSettlement: CrashNotApplicable,
					Rationale: "Forwarded to the provider that minted the id. The generation it " +
						"interrupts belongs to the attempt that opened it, and that attempt " +
						"settles through its own resolution — a cancel must not settle " +
						"anything itself (AT-35).",
					FollowUp: "Forwarded unmetered on purpose: retrieve/delete/cancel/input_items " +
						"are control calls over an already-priced generation and no provider " +
						"prices them.",
				},
			},
		},
		{
			HandlerPackage:             "handlers/inference/systemone",
			ReachesProvider:            true,
			MutatingRoutesAreProducers: true,
			Rationale: "TypeSafe's Jev System One dialect, forwarded byte-for-byte to a " +
				"provider of kind jev: one evaluation route, no streaming, no sibling " +
				"control calls. Not a frozen surface, so the classification is keyed on " +
				"the path like every other row.",
			Producers: []Classification{{
				Producer:        ProducerSystemOne,
				Kind:            KindHTTPRoute,
				HandlerPackage:  "handlers/inference/systemone",
				Method:          "POST",
				Path:            "/v1/systemone",
				ReachesProvider: true,
				Admission:       AdmissionCreditOrStatus,
				Charging:        ChargePerSettlementResolution,
				UsageKey:        UsageKeyExecutionID,
				CrashSettlement: CrashFencedFinalizer,
				Rationale: "Reaches the provider, records usage from " +
					"the answer's usage.input_tokens / output_tokens, and settles through " +
					"the passthrough producer once the upstream answered. Jev prices input " +
					"tokens only; the output class is a priced zero line, not a missing one.",
			}},
		},
		{
			HandlerPackage:             "handlers/inference/image",
			ReachesProvider:            true,
			MutatingRoutesAreProducers: true,
			Rationale: "The Images API, forwarded byte-for-byte to the catalog provider of " +
				"the requested model (passthrough) and priced per image.",
			Producers: []Classification{
				{
					Producer:        ProducerImageGeneration,
					Kind:            KindHTTPRoute,
					HandlerPackage:  "handlers/inference/image",
					Method:          "POST",
					Path:            "/v1/images/generations",
					ReachesProvider: true,
					Admission:       AdmissionCreditOrStatus,
					Charging:        ChargePerSettlementResolution,
					UsageKey:        UsageKeyExecutionID,
					CrashSettlement: CrashFencedFinalizer,
					Rationale: "An image is billed like the text dialects. " +
						"ADR-0001 AZ-27 applies with force here: the cost is bounded by the " +
						"image count, and the body goes out unchanged, so a count over the cap " +
						"is refused 422 rather than clamped.",
				},
				{
					Producer:        ProducerImageEdit,
					Kind:            KindHTTPRoute,
					HandlerPackage:  "handlers/inference/image",
					Method:          "POST",
					Path:            "/v1/images/edits",
					ReachesProvider: true,
					Admission:       AdmissionCreditOrStatus,
					Charging:        ChargePerSettlementResolution,
					UsageKey:        UsageKeyExecutionID,
					CrashSettlement: CrashFencedFinalizer,
					Rationale:       "Same provider surface and same unit-cap reasoning as generations.",
				},
			},
		},
		{
			HandlerPackage:             "handlers/inference/websearch",
			ReachesProvider:            true,
			MutatingRoutesAreProducers: true,
			Rationale: "POST /v1/web_search and POST /v1/web_fetch: one call to a web search " +
				"provider (Serper, Exa, DeepSeek) configured in the console, priced per call " +
				"from the provider's own settings.",
			Producers: []Classification{
				{
					Producer:        ProducerWebSearch,
					Kind:            KindHTTPRoute,
					HandlerPackage:  "handlers/inference/websearch",
					Method:          "POST",
					Path:            "/v1/web_search",
					ReachesProvider: true,
					Admission:       AdmissionCreditOrStatus,
					Charging:        ChargePerSettlementResolution,
					UsageKey:        UsageKeyExecutionID,
					CrashSettlement: CrashFencedFinalizer,
					Rationale: "One search at the provider's per_web_search price. A call that " +
						"returns no results, fails or times out is released uncharged.",
				},
				{
					Producer:        ProducerWebFetch,
					Kind:            KindHTTPRoute,
					HandlerPackage:  "handlers/inference/websearch",
					Method:          "POST",
					Path:            "/v1/web_fetch",
					ReachesProvider: true,
					Admission:       AdmissionCreditOrStatus,
					Charging:        ChargePerSettlementResolution,
					UsageKey:        UsageKeyExecutionID,
					CrashSettlement: CrashFencedFinalizer,
					Rationale: "One page fetch at the provider's per_request price. A page that " +
						"cannot be fetched is released uncharged.",
				},
			},
		},
		{
			HandlerPackage:             "handlers/inference/audio",
			ReachesProvider:            true,
			MutatingRoutesAreProducers: true,
			Rationale: "The OpenAI Audio transcription API, forwarded to the catalog provider " +
				"of the requested model (passthrough) and priced per second of audio.",
			Producers: []Classification{{
				Producer:        ProducerAudioTranscription,
				Kind:            KindHTTPRoute,
				HandlerPackage:  "handlers/inference/audio",
				Method:          "POST",
				Path:            "/v1/audio/transcriptions",
				ReachesProvider: true,
				Admission:       AdmissionCreditOrStatus,
				Charging:        ChargePerSettlementResolution,
				UsageKey:        UsageKeyExecutionID,
				CrashSettlement: CrashFencedFinalizer,
				Rationale: "Duration-billed: the ceiling is per_1k_audio_input_seconds for an " +
					"upper bound on the upload's duration, and the settlement rates the seconds " +
					"upstream reports in its usage block.",
			}},
		},
		{
			HandlerPackage:             "handlers/inference/realtime",
			ReachesProvider:            true,
			MutatingRoutesAreProducers: false,
			Rationale: "The OpenAI Realtime API over WebSocket and WebRTC. Core terminates the " +
				"session (or holds the call's control channel) and admits and settles every turn " +
				"as its own attempt.",
			Producers: []Classification{
				{
					Producer:        ProducerRealtimeTurn,
					Kind:            KindHTTPRoute,
					HandlerPackage:  "handlers/inference/realtime",
					Method:          "GET",
					Path:            "/v1/realtime",
					ReachesProvider: true,
					Admission:       AdmissionCreditOrStatus,
					Charging:        ChargePerSettlementResolution,
					UsageKey:        UsageKeyExecutionID,
					CrashSettlement: CrashFencedFinalizer,
					Rationale: "One attempt per turn: admitted before core sends response.create " +
						"upstream (core turns automatic responses off and creates them itself), " +
						"bounded by the model's context length and the session's output cap, " +
						"settled from that turn's response.done usage.",
				},
				{
					Producer:        ProducerRealtimeCallTurn,
					Kind:            KindHTTPRoute,
					HandlerPackage:  "handlers/inference/realtime",
					Method:          "POST",
					Path:            "/v1/realtime/calls",
					ReachesProvider: true,
					Admission:       AdmissionCreditOrStatus,
					Charging:        ChargePerSettlementResolution,
					UsageKey:        UsageKeyExecutionID,
					CrashSettlement: CrashFencedFinalizer,
					Rationale: "A WebRTC call's turns, settled from the control channel core holds. " +
						"The browser starts turns directly, so each is admitted when it is seen " +
						"(response.created) and an exhausted balance cancels and hangs up the call.",
				},
				{
					Producer:        ProducerAudioSpeech,
					Kind:            KindHTTPRoute,
					HandlerPackage:  "handlers/inference/realtime",
					Method:          "POST",
					Path:            "/v1/audio/speech",
					ReachesProvider: true,
					Admission:       AdmissionCreditOrStatus,
					Charging:        ChargePerSettlementResolution,
					UsageKey:        UsageKeyExecutionID,
					CrashSettlement: CrashFencedFinalizer,
					Rationale: "Text read aloud by a Realtime model, one attempt per sentence (and per " +
						"retry of a sentence whose read-back did not match): admitted before core sends " +
						"its out-of-band response.create, bounded by the sentence's length, settled from " +
						"that turn's response.done usage.",
				},
				{
					Producer:        ProducerRealtimeTranscription,
					Kind:            KindInHandlerForwarder,
					HandlerPackage:  "handlers/inference/realtime",
					ReachesProvider: true,
					Admission:       AdmissionCreditOrStatus,
					Charging:        ChargePerSettlementResolution,
					UsageKey:        UsageKeyExecutionID,
					CrashSettlement: CrashFencedFinalizer,
					Rationale: "A session's input transcription, billed on the transcription model per " +
						"second of the committed item's audio, which bounds it.",
				},
			},
		},
		{
			HandlerPackage:             "handlers/inference/passthrough",
			ReachesProvider:            true,
			MutatingRoutesAreProducers: true,
			Rationale: "Byte-for-byte provider forwarding. It mounts NO route: it is a " +
				"branch inside the chat, messages and responses handlers, taken when the " +
				"selected provider is flagged passthrough. It is still a producer, so it " +
				"is classified as one even though there is no path to attach the row to.",
			Producers: []Classification{{
				Producer:        ProducerPassthrough,
				Kind:            KindInHandlerForwarder,
				HandlerPackage:  "handlers/inference/passthrough",
				ReachesProvider: true,
				Admission:       AdmissionCreditOrStatus,
				Charging:        ChargePerSettlementResolution,
				UsageKey:        UsageKeyExecutionID,
				CrashSettlement: CrashFencedFinalizer,
				Rationale: "The forward inherits the host route's attempt — it is the same " +
					"generation, so it must not mint a second execution_id (A0 EX-1: one per " +
					"attempt). Classified separately because the branch currently returns " +
					"before the usage-limit guard runs, which is the concrete gap AT-41 names.",
			}},
		},
		{
			HandlerPackage:  "handlers/insights/otlpingest",
			ReachesProvider: false,
			Rationale: "Telemetry ingest. It records usage that ALREADY happened elsewhere " +
				"and contacts no provider, which is why it needs no admission and produces no " +
				"attempt row at all (AT-22).",
			Producers: []Classification{
				{
					Producer:        ProducerOTLPTaskLogs,
					Kind:            KindHTTPRoute,
					HandlerPackage:  "handlers/insights/otlpingest",
					Method:          "POST",
					Path:            "/v1/metrics/:taskId/v1/logs",
					ReachesProvider: false,
					Admission:       AdmissionNone,
					Charging:        ChargeNoneV1,
					UsageKey:        UsageKeyOTLPRequestID,
					CrashSettlement: CrashNotApplicable,
					Rationale: "Usage-only. It keys on the exporter's " +
						"deduplication value in its own namespace (A0 EX-4) precisely because " +
						"Tokevo does not mint that value and cannot guarantee it against " +
						"proxy traffic. Codex rows report zero cost explicitly and are kept " +
						"that way — recomputing them would invent charges.",
					FollowUp: "Charging OTLP usage requires an admission decision the exporter " +
						"cannot participate in (the work is already done when the record " +
						"arrives), so it stays usage-only until a design exists. This is a decision, not " +
						"an oversight.",
				},
				{
					Producer:        ProducerOTLPUserLogs,
					Kind:            KindHTTPRoute,
					HandlerPackage:  "handlers/insights/otlpingest",
					Method:          "POST",
					Path:            "/v1/telemetry/users/:userId/v1/logs",
					ReachesProvider: false,
					Admission:       AdmissionNone,
					Charging:        ChargeNoneV1,
					UsageKey:        UsageKeyOTLPRequestID,
					CrashSettlement: CrashNotApplicable,
					Rationale:       "As the task-scoped logs endpoint; same funnel, different subject path.",
					FollowUp:        "As the task-scoped logs endpoint.",
				},
				{
					Producer:        ProducerOTLPDrainStub,
					Kind:            KindHTTPRoute,
					HandlerPackage:  "handlers/insights/otlpingest",
					Method:          "POST",
					Path:            "/v1/metrics/:taskId/v1/metrics",
					ReachesProvider: false,
					Admission:       AdmissionNone,
					Charging:        ChargeNoneV1,
					UsageKey:        UsageKeyNone,
					CrashSettlement: CrashNotApplicable,
					Rationale: "Drain-and-200 stub. It exists so an exporter does not re-queue " +
						"forever; it parses nothing and records nothing.",
					FollowUp: "None needed: no provider is reached and no usage is recorded, so " +
						"there is no absorbed cost to account for.",
				},
			},
		},
		{
			HandlerPackage:  "handlers/catalog/models",
			ReachesProvider: true,
			Rationale: "Reaches a provider only to probe its model catalog " +
				"(PreviewProviderModels, SyncProviderModels). Those are platform-admin " +
				"operations against a provider's /models surface, not generations on a " +
				"customer's behalf: no tokens are produced, no usage row is written, and the " +
				"caller is an admin rather than a paying principal.",
			FollowUp: "Catalog probes are a platform operating cost, not a customer cost. If " +
				"a provider ever starts charging for catalog reads, this becomes a platform " +
				"expense to budget rather than a customer charge to admit.",
		},
	}
}

func Lookup(method, path string) (Classification, bool) {
	for _, d := range Declarations() {
		for _, c := range d.Producers {
			if c.Kind == KindHTTPRoute && c.Method == method && c.Path == path {
				return c, true
			}
		}
	}
	return Classification{}, false
}

func MustLookup(method, path string) Classification {
	c, ok := Lookup(method, path)
	if !ok {
		panic(fmt.Sprintf(
			"billingroute: %s %s has no billing classification. Add it to "+
				"billingroute.Declarations() before mounting it (ADR-0002 AT-41): a route "+
				"that reaches a provider with no classification is unmetered spend.",
			method, path))
	}
	return c
}

func LookupProducer(p Producer) (Classification, bool) {
	for _, d := range Declarations() {
		for _, c := range d.Producers {
			if c.Producer == p {
				return c, true
			}
		}
	}
	return Classification{}, false
}

func MustLookupProducer(p Producer) Classification {
	c, ok := LookupProducer(p)
	if !ok {
		panic(fmt.Sprintf(
			"billingroute: producer %q has no billing classification. Add it to "+
				"billingroute.Declarations() before gating it (ADR-0002 AT-41).", p))
	}
	return c
}

func DeclarationFor(handlerPackage string) (PackageDeclaration, bool) {
	for _, d := range Declarations() {
		if d.HandlerPackage == handlerPackage {
			return d, true
		}
	}
	return PackageDeclaration{}, false
}

func Validate() []error {
	var problems []error
	add := func(format string, args ...any) {
		problems = append(problems, fmt.Errorf(format, args...))
	}

	seenPackage := map[string]bool{}
	seenRoute := map[string]string{}

	for _, d := range Declarations() {
		if d.HandlerPackage == "" {
			add("a package declaration has no HandlerPackage")
			continue
		}
		if seenPackage[d.HandlerPackage] {
			add("%s: declared twice", d.HandlerPackage)
		}
		seenPackage[d.HandlerPackage] = true

		if d.Rationale == "" {
			add("%s: Rationale is mandatory — an unexplained classification is a value "+
				"someone can change without argument", d.HandlerPackage)
		}

		var anyBillable bool
		for _, c := range d.Producers {
			if c.HandlerPackage != d.HandlerPackage {
				add("%s: producer %q claims package %q", d.HandlerPackage, c.Producer, c.HandlerPackage)
			}
			if c.Rationale == "" {
				add("%s/%s: Rationale is mandatory", d.HandlerPackage, c.Producer)
			}
			if c.Billable() {
				anyBillable = true
			}

			switch c.Kind {
			case KindHTTPRoute:
				if c.Method == "" || c.Path == "" {
					add("%s/%s: an http_route needs a method and a path", d.HandlerPackage, c.Producer)
					break
				}
				key := c.Method + " " + c.Path
				if prior, dup := seenRoute[key]; dup {
					add("%s: declared twice (also under %s)", key, prior)
				}
				seenRoute[key] = d.HandlerPackage
			case KindInHandlerForwarder:
				if c.Method != "" || c.Path != "" {
					add("%s/%s: an in-handler forwarder has no route of its own, so it must "+
						"carry no method or path", d.HandlerPackage, c.Producer)
				}
			default:
				add("%s/%s: unknown RouteKind %q", d.HandlerPackage, c.Producer, c.Kind)
			}

			if c.Billable() {
				if !c.ReachesProvider {
					add("%s/%s: charges per settlement resolution but does not reach a "+
						"provider — there is nothing to charge for", d.HandlerPackage, c.Producer)
				}
				if c.Admission != AdmissionCreditOrStatus {
					add("%s/%s: charges per settlement resolution but declares admission %q; "+
						"a debit with no admission is a charge nobody authorized",
						d.HandlerPackage, c.Producer, c.Admission)
				}
				if c.UsageKey != UsageKeyExecutionID {
					add("%s/%s: charges per settlement resolution but keys usage on %q; A0 EX-3 "+
						"makes execution_id the join between the metering half and the money half",
						d.HandlerPackage, c.Producer, c.UsageKey)
				}
				if c.CrashSettlement != CrashFencedFinalizer {
					add("%s/%s: charges per settlement resolution but declares crash "+
						"settlement %q; an interrupted charge with no finalizer is a permanent hold",
						d.HandlerPackage, c.Producer, c.CrashSettlement)
				}
			}

			if c.Admission == AdmissionNone && c.CrashSettlement == CrashFencedFinalizer {
				add("%s/%s: declares no admission but a fenced finalizer; the finalizer "+
					"resolves authorizations, and there is none", d.HandlerPackage, c.Producer)
			}

			if c.ReachesProvider && !c.Billable() && c.FollowUp == "" {
				add("%s/%s: reaches a provider and charges nothing, so the platform absorbs a "+
					"real cost. FollowUp is mandatory for that combination — it is how "+
					"'wholly unmetered' stops surviving a review",
					d.HandlerPackage, c.Producer)
			}
		}

		if d.ReachesProvider && !anyBillable && d.FollowUp == "" {
			add("%s: reaches a provider and declares no billable producer, so FollowUp is "+
				"mandatory", d.HandlerPackage)
		}
	}

	required := []Producer{
		ProducerChatCompletions, ProducerMessages, ProducerResponses,
		ProducerPassthrough, ProducerImageGeneration, ProducerOTLPTaskLogs,
	}
	declared := map[Producer]bool{}
	for _, d := range Declarations() {
		for _, c := range d.Producers {
			declared[c.Producer] = true
		}
	}
	for _, p := range required {
		if !declared[p] {
			add("producer %q is not classified", p)
		}
	}

	return problems
}
