# tokevo-services/services/core/internal/domain/insights/clienttelemetry: tests

## adapter_test.go

The helpers below build a Jan Agent export the way janhq/jan's hand-rolled encoder writes it (src-tauri/src/core/agent/otel/encode.rs and mod.rs):

- resource: service.name=jan-agent, the launcher's OTEL_RESOURCE_ATTRIBUTES (tokevo.launch.id), then service.version, os.type and host.arch;
- scope: jan-agent/\<version>;
- LogRecord: time and observed time, severity 9/INFO or 17/ERROR, the full event name as event_name AND as the string body, and the attributes event.name (the full name again), session.id, prompt.id, agent.run_id + subagent.name for a subagent, then the event's own fields;
- Metric: name, description, unit and a monotonic Sum whose points carry start/time, asInt or asDouble and string attributes.

### `TestRegistryClassifiesEveryClientOntoOneVocabulary`

- `{"jan-agent", "jan_agent.prompt.count", "jan_agent.prompt.count", KindUnknown},`: Jan's other counters restate its log events: sampled, never folded.
- `{"unknown", "jan_agent.tool_result", "jan_agent.tool_result", KindToolResult},`: An undeclared exporter reads Jan's names through the union too.
- `{"codex-cli", "codex.something_new", "codex.something_new", KindUnknown},`: Known namespace, unmapped name: kept verbatim so the sampler shows it.
- `{"unknown", "claude_code.commit.count", "claude_code.commit.count", KindCommit},`: An undeclared client still reads the union.

### `janExport`

janExport is one prompt of a Jan Agent session: the prompt, a main-run and a subagent inference call, one tool decided by config and run, the subagent's result, a failed run and a compaction, plus the delta metrics of the export interval, every point carrying session.id.

### `TestJanAgentProtobufExportParsesOntoTheVocabulary`

- `for _, export := range []ExportContext{{}, {Client: "jan-agent", LaunchID: launch}} {`: Hand-run Jan declares nothing but its service.name; the launcher adds the X-Client-Name and launch id headers. Both read as jan-agent.
- `if e.SessionID != session || e.LaunchID != launch || e.PromptID != "5d0c1f7e-0a54-4c1b-9e8e-2f0f2b1a9c33" {`: The subagent's records keep the parent's session: agent.run_id is not a session key.
- `if k != "tool_name" && k != "decision" && k != "app_version" {`: app_version is the resource service.version (allowlisted).
- `js, _ := protojson.Marshal(logReq)`: Jan's OTLP/JSON encoding describes the same messages.

### `TestSessionIdentityChainAndLaunchFallback`

- `events, _, err := Parse("logs", logExport("codex", logRecord(now, "codex.api_request", attr("conversation.i...`: Codex: conversation.id on the record.
- `res, err := ParseExport("logs", logExport("omp", logRecord(now, "pi.omp.agent.run.completed")), true, Expor...`: OMP: no session identity; the launch id header names the session.
- `req := &logs.ExportLogsServiceRequest{ResourceLogs: []*logpb.ResourceLogs{{`: The resource attribute is the other carrier of the launch id.
- `res, err = ParseExport("logs", logExport("mystery-tool", logRecord(now, "mystery.thing")), true, ExportCont...`: A record nobody knows is kept as "other" / unknown (never a body or an attribute of it) and sampled under that name.

### `TestTokenTypesAreCanonicalAcrossClients`

- `{Resource: &resource.Resource{Attributes: []*common.KeyValue{attr("service.name", "codex_cli_rs")}}, ScopeM...`: Codex's real shape: a delta histogram whose points carry token_type and metadata tags but no conversation.id (codex-rs core/src/state/turn_token_usage.rs).
- `if want := []Kind{KindTokenUsage, KindTokenTotals}[i]; e.Kind != want {`: Codex's histogram is kept, never folded: its tokens fold per conversation from response.completed instead.

## capture_test.go

### `TestParseCarriesPromptTextOutsideAttrsAndBoundsIt`

- `long := strings.Repeat("é", MaxPromptLength)`: 2 bytes per rune: must cut on a rune edge
- `other := promptRecord(now, "should not survive")`: A non-prompt record never carries text even if a client attaches one.

### `TestIngestBlanksPromptTextUnlessTheOrganizationOptedIn`

- `if events[0].PromptText != "the ask" {`: The caller's slice is never mutated: a retry after a failed store must still see the text it was handed.

## codex_vocabulary_test.go

### `codexLogs`

codexLogs wraps records the way Codex 0.155-0.160 exports them: service.name is the originator, every record carries event.name and conversation.id.

### `TestCodexResponseCompletedCarriesPerConversationTokens`

- `completed := logRecord(now, "codex.sse_event",`: input/output are Display-formatted (strings), the rest are i64 fields (codex-rs otel/src/events/session_telemetry.rs sse_event_completed).
- `for k := range got.Attrs {`: Counts never become stored attributes.

### `TestCurrentCodexNamesAreMappedAndRetiredOnesAreNot`

- `for _, name := range []string{"codex.turn.count", "codex.turn.e2e_latency", "codex.api_request.count", "cod...`: Names no Codex release emits stay unmapped (sampled, never folded).

### `TestDecisionAndDesktopVersionAreRetained`

- `got = allowlisted([]*common.KeyValue{attr("app.version", "2.1.287")}, []*common.KeyValue{attr("service.vers...`: A record's app.version wins over the resource's service.version.

## otlp_test.go

### `spanExport`

spanExport is one resource of spans with the given service.name ("" for none), each span named by its GenAI operation.

### `TestSpanOperationsCountUnlessTheAdapterIgnoresThem`

TestSpanOperationsCountUnlessTheAdapterIgnoresThem: OpenCode exports traces only, so its chat and execute_tool spans ARE its inference calls and tool runs, under its own adapter and under the generic one. Jan Agent reports the same work as log events, so under its adapter the same spans stay KindSpan (never folded) while keeping their operation for the per-signal Tools count.

## session_test.go

### `TestSessionIdentityAndAllowlistedAttributesSurvive`

- `if e.Name != "claude_code.user_prompt" {`: A bare short event name is promoted into the Claude Code namespace, so the projection can count prompts.

### `TestMetricPointCarriesSessionValueAndTemporality`

- `if strings.Contains(string(tokens.Data), "sess-1") || strings.Contains(string(tokens.Data), "attributes") {`: The persisted metric payload still carries no attributes.
