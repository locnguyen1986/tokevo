# tokevo-services/services/core/internal/domain/insights/clienttelemetry

## adapter.go

### `rule`

rule is one vocabulary entry: what a name means and, for a metric whose meaning depends on a type attribute (token class, lines added/removed), which attribute carries it.

### `rule.TypeAttr`

TypeAttr names the record attribute whose value selects the class; "" for kinds without one. The value is folded onto the canonical Type\* constants through Adapter.TokenTypes and stored as Attrs["type"].

### `rule.TokenAttrs`

TokenAttrs, on a log rule, names the attributes carrying one response's token counts and the canonical class each one adds to the session. Only a record whose TokenWhen[0] attribute equals TokenWhen[1] carries them. The counts reach the session fold only (Event.Tokens); they are never stored as attributes.

### `rule.ErrorAttr`

ErrorAttr, on a log rule, names an attribute present only when the operation failed; such a record is an api_error rather than its rule's kind (Codex logs a failed call as codex.api_request with error.message).

### `rule.Scale`

Scale multiplies a metric point before it folds (Codex reports cost in micro-USD). Zero means 1.

### `Adapter`

Adapter is one client's vocabulary: which namespaces it writes, what its names mean, how it spells its session identity and its token classes, and where it puts prompt text when content capture is on.

Every adapter is a TABLE. The parser is the only code that reads one, and it reads every adapter the same way, so supporting a new client is one more table in adapters.go plus a launcher, never a new code path.

### `Adapter.Client`

Client is the clientidentity label this adapter serves.

### `Adapter.Prefixes`

Prefixes are the namespaces this client writes. A name inside one is stored verbatim even when no rule maps it (Kind unknown, so the vocabulary sampler can show it); a name outside every registered namespace is stored as "other".

### `Adapter.Names`

Names maps a full record name to its rule.

### `Adapter.Short`

Short maps a bare event name to its full name. Claude Code (and Cowork) write `user_prompt` into event.name and the namespaced form into the body; the short form is what most records carry.

### `Adapter.SessionKeys`

SessionKeys is the identity chain, tried on the record's attributes and then on the resource, in order. Nil means DefaultSessionKeys.

### `Adapter.TokenTypes`

TokenTypes maps the client's type spellings onto the canonical ones. Unlisted spellings are kept as they are (bounded, label-shaped).

### `Adapter.PromptAttrs`

PromptAttrs are the attribute keys carrying prompt text on a user_prompt record. Nil means DefaultPromptAttrs.

### `Adapter.InputIncludesCacheRead`

InputIncludesCacheRead: the client's input count already contains its cache reads (OpenAI-style), so cache reads are subtracted from it to keep the folded classes disjoint, as Anthropic-style clients report them.

### `Adapter.IgnoreSpanOps`

IgnoreSpanOps classifies every span of this client as KindSpan, whatever its gen_ai.operation.name says. It is for a client whose log events already report its prompts, requests and tool runs: its chat and execute_tool spans would count each of them a second time when someone runs it by hand with traces on. The zero value keeps classification by operation, which a traces-only client (OpenCode) depends on. Only the kind changes: the span's operation is still stored.

### `DefaultSessionKeys`

DefaultSessionKeys is the identity chain a client without an override gets: the OTel session convention, then the conversation conventions.

### `DefaultPromptAttrs`

DefaultPromptAttrs: the bare `prompt` attribute (Claude Code, Cowork, Codex) and the GenAI content-capture message list (Copilot).

### `LaunchSessionPrefix`

LaunchSessionPrefix names the fallback session of a client that reported no session identity at all: everything one `tokevo launch` process exported folds into `launch:<launch id>`, and the reconciler builds the request side's launch session under the same id, so the two meet.

### `launchAttrs`

launchAttrs are the attribute keys the launcher's OTEL_RESOURCE_ATTRIBUTES (and a client that copies it onto records) carry the launch id under.

### `requestRefAttrs`

requestRefAttrs are the keys a client records the request id it saw on the response under; promptIDAttrs the keys naming the prompt a record belongs to.

### `genericTokenTypes`

genericTokenTypes folds every spelling seen across clients and the GenAI conventions onto the canonical classes.

### `generic`

generic is the union of every registered table with the default chain: what an unknown or undeclared client is read with.

### `Register`

Register adds an adapter and folds its vocabulary into the generic one.

### `AdapterFor`

AdapterFor returns the adapter of a clientidentity label, or the generic one for a label no table serves.

### `Registered`

Registered lists the adapters, alphabetically by client, for docs and tests.

### `Adapter.lookup`

lookup finds a rule for a full name in this adapter, then in the generic union (a Cowork export carrying claude_code.\* metrics, a Copilot build using GenAI names).

### `Adapter.known`

known reports whether a name sits inside any registered namespace.

### `Adapter.Classify`

Classify resolves the stored name and canonical kind of one record from its name candidates, in order. A short name is expanded through this adapter's Short table first (a Cowork `user_prompt` is cowork.user_prompt, a Claude Code one claude_code.user_prompt), then the generic one. A name nobody knows is "other" / unknown.

### `SpanKind`

SpanKind classifies a span by its GenAI operation: an inference call, a tool run, an agent turn, or a span the vocabulary does not place.

### `Adapter.Rule`

Rule is the vocabulary entry for a stored name, if any.

### `Adapter.Tokens`

Tokens reads the per-response token breakdown a log record carries under its rule's TokenAttrs, keyed by canonical class. Nil when the rule has none, the record does not match TokenWhen, or no count parses.

### `Adapter.TypeOf`

TypeOf reads the class attribute a rule names and folds it onto the canonical spelling; "" when the record carries none.

### `Adapter.SessionID`

SessionID walks the identity chain: the client's own session or conversation id on the record, then on the resource; else the launch session; else the SDK's per-process instance id. Bounded and label-shaped like every stored identity, and never authorization.

### `Adapter.PromptText`

PromptText reads the prompt a user_prompt record carries when the client's content switch is on: the bare attribute, or the last user message of a GenAI input list. Trimmed and bounded to MaxPromptLength on a rune boundary; free text, never label-shaped, and never stored as an attribute.

- `if raw == "" || redactionPlaceholder(raw) {`: With capture off, Codex and Claude Code still send the attribute holding a placeholder ([REDACTED] / \<REDACTED>); it is no prompt.

### `lastUserMessage`

lastUserMessage extracts the text of the last user turn from a GenAI semantic-conventions message list ([{role, parts:[{type:"text", content}]}]) or the older [{role, content}] shape. "" when neither.

### `launchIDOf`

launchIDOf is the launch id of an export: the X-Tokevo-Launch-Id header the exporter sent, else the resource / record attribute the launcher put in OTEL_RESOURCE_ATTRIBUTES.

### `namespaced`

namespaced builds a Names table by prefixing a short-name → rule table, and the matching Short table.

### `CanonicalType`

CanonicalType folds any client spelling of a token / line class onto the canonical one; an unknown spelling is returned unchanged so it can still be seen, and "" stays "".

### `KindOf`

KindOf classifies a stored name for a client, for readers that hold rows written before Kind existed.

## adapters.go

The vocabulary tables, one per launched client. What each client actually sends is recorded in docs/reference/insights-data-model.md; the telemetry_vocabulary_samples table shows what arrived that no table maps yet.

### `claudeShortEvents`

claudeShortEvents are the event names Claude Code writes into the event.name attribute WITHOUT its namespace (the namespaced form is the log body); Cowork emits the same names under its own service.name.

### `claudeMetrics`

claudeMetrics are Claude Code's counters. The client exports them with delta temporality and a `type` attribute for the token and line classes.

### `codexEvents`

codexEvents is the Codex CLI / Codex App vocabulary (codex-rs otel, names checked against rust-v0.155.0-alpha.9.2 and rust-v0.160.0 otel/src/events/session_telemetry.rs and otel/src/metrics/names.rs). Every log record carries conversation.id; most metrics do not.

- Per-conversation tokens come from the response.completed stream event, whose input count includes cache reads. The codex.turn.token_usage histogram has no conversation.id, so folding it would book a turn's tokens to a launch-wide pseudo-session; it is kept as token_totals.
- A failed inference call is a codex.api_request carrying error.message, logged at INFO, so severity alone never marks it.
- codex.turn.cost_microusd carries conversation.id and is reported in micro-USD: the client's own estimate, never a charge.

### `genAI`

genAI is the OpenTelemetry GenAI semantic-conventions vocabulary shared by Copilot CLI, OMP, Pi and OpenCode: the token-usage histogram with gen_ai.token.type, the operation duration, and the content events.

### `copilotEvents`

copilotEvents: GitHub Copilot CLI's own names beside the GenAI ones.

### `ompEvents`

ompEvents: Oh My Pi reports one event per agent run and per tool call and no session identity, so its records fold into the launch session. A completed run is one ask handled, which is what Insights counts as a prompt.

### `janAgentNames`

janAgentNames is Jan Agent's vocabulary (janhq/jan src-tauri/src/core/agent/otel). Every event carries its full name as the OTLP event_name, the event.name attribute and the body, plus session.id and prompt.id; a subagent's events add agent.run_id and keep the parent's session.id. Every metric is a monotonic sum carrying session.id, model and provider (and type for tokens). The other \*.count metrics (prompt, api_request, tool, compaction, telemetry.dropped) restate the log events and stay unmapped, so they are sampled and never folded twice.

### `janAgentTokenTypes`

janAgentTokenTypes: Jan splits the prompt into disjoint input, cache_read and cache_write classes (Anthropic-style), so the four fold additively.

### `init`

- `Register(&Adapter{`: Jan Agent reports prompts, requests and tools as log events; its llm_request (chat) and tool (execute_tool) spans describe the same work, so they are kept as spans and never counted.

## kind.go

### `Kind`

Kind is the canonical meaning of a telemetry record, independent of which client sent it and what that client called it. The adapter registry maps every client's own vocabulary onto this one; the session fold, the timeline and the insight queries read Kind and never a client's names.

Adding a client is adding a table in adapters.go, not a new column or a new query.

### `KindUserPrompt`

Log/event kinds — one record per occurrence, counted by the fold.

- `KindUserPrompt        Kind = "user_prompt"`: the person asked something

### `KindAPIRequest`

- `KindAPIRequest        Kind = "api_request"`: one inference call the client made

### `KindAPIError`

- `KindAPIError          Kind = "api_error"`: an inference call failed (client's view)

### `KindToolResult`

- `KindToolResult        Kind = "tool_result"`: a tool ran and returned

### `KindToolDecision`

- `KindToolDecision      Kind = "tool_decision"`: the person accepted / rejected a tool use

### `KindSessionStart`

- `KindSessionStart      Kind = "session_start"`: the client started a session / conversation

### `KindTurn`

- `KindTurn              Kind = "turn"`: one agent loop iteration (not counted as a prompt)

### `KindStreamEvent`

- `KindStreamEvent       Kind = "stream_event"`: one SSE / websocket frame the client logged

### `KindSpan`

- `KindSpan              Kind = "span"`: a trace span the operation attribute did not classify

### `KindTokenUsage`

Metric kinds — numeric points; only delta-temporality values fold.

- `KindTokenUsage Kind = "token_usage"`: Attrs["type"]: input | output | cache_read | cache_creation | reasoning | total

### `KindTokenTotals`

KindTokenTotals: a token metric that carries no session identity while another record of the same client reports the same counts per session (Codex's codex.turn.token_usage vs its response.completed event). Stored for inspection, never folded, so nothing is counted twice.

### `KindCost`

- `KindCost        Kind = "cost"`: the client's own USD estimate

### `KindLinesOfCode`

- `KindLinesOfCode Kind = "lines_of_code"`: Attrs["type"]: added | removed

### `KindActiveTime`

- `KindActiveTime  Kind = "active_time"`: seconds the person was active

### `KindLatency`

- `KindLatency     Kind = "latency"`: a duration distribution; not folded

### `KindUnknown`

KindUnknown: the name sits in a known client namespace but no table maps it (kept, so the vocabulary sampler and a later mapping can use it).

### `TypeInput`

Canonical Attrs["type"] values. Client spellings (cacheRead, cached_input, gen_ai.token.type=input …) are folded onto these by the adapters.

### `MaxLaunchIDLength`

PromptID / RequestRef / LaunchID bounds (the schema CHECK).

## model.go

Package clienttelemetry stores reported client activity separately from routed inference. It has no usage recorder, pricing, reservation or billing dependency.

### `Event.Name`

Name is the record's own (namespaced) name; Kind is what the adapter registry says it means. Reads fold and count by Kind, never by Name.

### `Event.Data`

Data holds only allowlisted metric values/temporality, never raw bodies.

### `Event.SessionID`

SessionID is the client-declared session identity (OTel `session.id`), bounded to 64 label-shaped characters. It groups events into a client_sessions row and never grants scope: the scope is the authenticated principal's.

### `Event.LaunchID`

LaunchID is the id `tokevo launch` minted for the exporting process (X-Tokevo-Launch-Id / tokevo.launch.id); the same id rides on the inference requests, which is how the reconciler joins the two sides. PromptID names the prompt a record belongs to and RequestRef the request id the client saw on its inference response, when the client records them. All three are bounded labels.

### `Event.Attrs`

Attrs is the ALLOWLISTED attribute subset (AllowedAttributes), never the raw attribute set. Nil means none survived.

### `Event.Numeric`

Numeric is the value of a numeric metric point (sum or gauge), used only to fold the session projection. Delta reports delta temporality; a cumulative sum is never added into a counter (it would double count).

### `Event.PromptText`

PromptText is the body of a `user_prompt` event when the client exported it (OTEL_LOG_USER_PROMPTS). It is NEVER written to client_telemetry_events: the ingest service blanks it unless the organization has FeatureInsightsPromptSummaries on, and the repository then stores it in the short-lived client_prompt_captures table only. Excluded from every JSON shape so no diagnostic or log can carry it.

### `Event.Tokens`

Tokens is one response's client-reported token breakdown by canonical class, read off a log record whose rule has TokenAttrs (Codex's response.completed). It feeds the session fold only and, like PromptText, never reaches the event row or any JSON shape.

### `MaxPromptLength`

MaxPromptLength bounds a captured prompt (the schema CHECK). Longer prompts are truncated, not dropped: the summariser wants the ask, not the paste.

### `Sample`

Sample is one record NAME a client exported (never a value), with the kind the registry gave it: the operator's view of what a client sends and what is still unmapped. Bounded per client and signal by the repository.

### `SampleRecorder`

SampleRecorder is the optional persistence side of the vocabulary sampler; a repository that does not implement it records nothing.

### `ExportContext`

ExportContext is what the transport knew about an export beyond its body: the declared client (X-Client-Name) and the launch id header.

### `ParseResult`

ParseResult is one export after sanitisation.

### `ParseResult.Rejected`

Rejected counts records outside the retention window or over the metadata limits (reported back as OTLP partial success).

### `ParseResult.Samples`

Samples are the distinct record names of this export with the kind each was given (bounded), for the vocabulary sampler.

### `CapturePolicy`

CapturePolicy decides whether an organization's prompt text may be kept long enough to be summarised. It is the organization's own switch (organization.FeatureInsightsPromptSummaries); nil means never.

### `NewServiceWithCapture`

NewServiceWithCapture is NewService plus the prompt-capture switch.

### `Service.Ingest`

Ingest stores one export's events under the authenticated scope.

### `Service.IngestExport`

IngestExport is Ingest plus the vocabulary samples the parse produced, recorded best-effort after the events are stored: a sampler failure never fails an export.

- `keepPrompts := s.capture != nil && s.capture.PromptCaptureEnabled(ctx, *scope.OrganizationID)`: Prompt text leaves this function only when the organization asked for summaries; otherwise the attribute is gone before persistence, exactly as every other unlisted attribute is.
- `identity, _ := json.Marshal(struct {`: The same export from two credentials/tenants must never collide.

## otlp.go

### `intAttribute`

intAttribute reads a count an SDK may encode as an int, a double or a decimal string (Codex's tracing bridge writes `%value` fields as strings).

### `fingerprint`

- `for _, a := range resource {`: Separate machines/SDK resource instances, without retaining their attributes.

### `eventName`

eventName is the registry-wide namespace test: a name inside any registered client namespace is kept verbatim, anything else is "other".

### `AllowedAttributes`

AllowedAttributes maps the OTel attribute keys retained on an event to the column-style names they are stored under, with a per-key length bound. Every value still has to pass the label shape; anything else (bodies, prompts, tool arguments, paths, emails, account ids) is dropped before persistence.

Several keys share a stored name (`type` is spelled type, token_type and gen_ai.token.type across clients); the first one present wins, and the adapter then rewrites it onto the canonical class.

- `"service.version":     {"app_version", 64},`: Cowork sends no app.version; its resource service.version is the Claude Desktop build. Record keys come first, so app.version wins.
- `"decision": {"decision", 32},`: Codex decisions include approved_for_session (20 characters).
- `"tokevo.tags": {"tags", 16 * 65},`: The launcher's --tag labels (tokevo.tags=a;b). Kept so a client whose inference headers never reach Tokevo (Copilot, some provider files) still carries its tags on telemetry; normalised by tagsLabel.

### `MaxSessionIDLength`

MaxSessionIDLength bounds the retained session identity (the schema CHECK).

### `tagsLabel`

tagsLabel keeps the well-formed tags of a `a;b` (or `a,b`) list, joined by commas, lower-cased and bounded like X-Tokevo-Tag.

### `allowlisted`

allowlisted keeps only AllowedAttributes from the record/datapoint set, then from the resource set for keys the record did not carry.

### `modelOf`

modelOf prefers the GenAI convention key and falls back to the bare model attribute Claude Code puts on its cost/token metrics.

### `histogramSum`

histogramSum is the folded value of a histogram point: its sum, which for a delta token-usage histogram (GenAI conventions) is the tokens of the interval. Nil when the SDK did not record one.

### `Parse`

Parse is ParseExport for a caller that only knows the declared client.

### `sampler`

sampler collects the distinct names of one export per client and signal, bounded, so an unmapped vocabulary shows up without storing every record.

### `ParseExport`

ParseExport uses official OTLP wire messages, classifies every record through the adapter registry, and strips content before persistence. Unknown protobuf/JSON fields are ignored for forward-compatible SDK additions.

- `decorate := func(e *Event, a *Adapter, name string, kind Kind, attrs, resource []*common.KeyValue) {`: decorate fills the fields every signal shares from the adapter.
- `name, kind := a.Classify(record.GetEventName(), attribute(record.Attributes, "event.name"), record.GetBody(...`: Candidates are the OTLP event name, the event.name attribute and the body, in that order; a body is content and is consulted only as a name, never stored.
- `e := Event{ID: fingerprint(attrs, record), Signal: signal, Client: c, Operation: operation(record.Attribute...`: No body, arbitrary attributes or logged token/cost claims survive.
- `if kind == KindUserPrompt {`: The prompt body rides on user_prompt records only when the launcher switched content capture on; it is carried separately from Attrs so it can never reach the event row.
- `kind = KindSpan`: The client's log events already count what its spans describe (Adapter.IgnoreSpanOps).
- `e.ID = hex.EncodeToString(span.TraceId) + hex.EncodeToString(span.SpanId)`: Trace/span identity remains stable when an exporter enriches a replay.

### `countRecords`

Bound the work before hashing/sanitizing records. Decoding is separately bounded by the handler's compressed and decompressed byte limits.
