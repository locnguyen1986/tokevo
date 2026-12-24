# tokevo-services/services/core/internal/infra/inference: tests

## capacity_test.go

### `capacityRepository.parked`

parked is the duration each scope was cooled for, as the store saw it.

### `TestGatewayCooldownAndLeaseReleaseReachActualForward`

- `provider.PublicID = "alias"`: A different provider row and gateway API key still share the gateway pool. This forward named no model, so the cooldown fell back to the endpoint — see TestAModelScopedCooldownSparesSiblingModels for the normal path.

### `TestRetryDelayHonoursConfiguredCeiling`

A configured ceiling must bound every branch of retryDelay, so one upstream 429 cannot park a provider for longer than the environment allows.

### `forwardRefusing429`

forwardRefusing429 runs one forward against an upstream that always answers 429, returning the provider and the capacity repository so a test can inspect exactly which scopes were parked.

### `TestAModelScopedCooldownSparesSiblingModels`

TestAModelScopedCooldownSparesSiblingModels is the behaviour this change exists for. One model's 429 used to park the whole endpoint, taking out every other model on it — on this deployment, three times in an hour.

- `if _, lease, err := ip.ReservePassthrough(context.Background(), provider, cred, 0, "openai/gpt-5"); err == ...`: The refused model is parked...
- `for _, sibling := range []string{"openai/gpt-5-mini", "anthropic/claude-opus-5", ""} {`: ...and nothing else is.
- `if !repo.cool["model:lab-shared|openai/gpt-5"] {`: Stated as scope keys, because that is what the operator sees in inference_capacity_cooldowns.

### `TestAPoolStillCoolsTheAccount`

TestAPoolStillCoolsTheAccount guards the exception. A pool's mechanism is rotating away from an exhausted token, which needs the ACCOUNT parked; parking the model instead would block it across every token in the pool.

- `other := credentialsource.ProviderKey("second-fixture-token")`: Another token of the same pool is unaffected.

### `TestAnUnknownModelFallsBackToTheEndpoint`

TestAnUnknownModelFallsBackToTheEndpoint keeps a real refusal from being dropped on the floor when nothing identified the model.

### `TestModelScopeKeyIsNotForgeable`

- `key := "model:" + modelScopeKey("lab-shared", "provider:lab-shared")`: A model name is caller-supplied and may contain a colon. trafficlimit splits an override key on its FIRST colon, so the group has to come first — otherwise "provider:lab-shared" as a model name would address a different scope entirely.

## cooldown_cap_test.go

### `TestAnInjected429ParksTheModelForAtMostSixtySeconds`

The gate: an injected upstream 429 with Retry-After: 900 parks the refused model for no more than 60 s, and the other models on the same provider stay admissible.

The ceiling is exercised twice: through the runtime fallback (defaultCooldownMax, a provider with no ceiling resolver) and through the value the environment defaults produce (config.Load with nothing set), so both are held to 60 s. The global runtime snapshot is deliberately not published: it cannot be unpublished, and every later test in the package would inherit it.

- `ip.cooldownMax = tc.ceiling`: nil is a provider with no ceiling resolver: cooldownMaxNow falls back to defaultCooldownMax, the runtime fallback.
- `if rec.Header().Get("Retry-After") != "900" {`: The client still sees the upstream's own answer; the cap is on how long Tokevo parks the model, not on what it relays.
- `if _, lease, err := ip.ReservePassthrough(context.Background(), provider, cred, 0, "claude-opus-x"); err ==...`: The refused model is refused; its siblings are not.

### `TestAnOperatorCeilingAboveTheDefaultIsHonoured`

An operator can still choose a longer ceiling, up to the 15-minute clamp the store enforces; the 60 s is a default, not a new hard limit.

## credential_auth_test.go

### `TestApplyProviderAuth_Schemes`

The Claude Pool's only contract with this layer: a bearer credential is sent as Authorization: Bearer (plus Anthropic-Version for Anthropic), and the provider-key path is byte-for-byte what it was.

- `h = http.Header{"Anthropic-Version": {"2024-01-01"}}`: A caller-supplied Anthropic-Version survives (passthrough forwards it).
- `h = http.Header{}`: nil / empty / "none" set nothing.
- `azure := &domainmodel.Provider{Kind: domainmodel.ProviderAzureOpenAI}`: Non-Anthropic kinds keep their native header for the provider key.

## passthrough_abandon_test.go

### `TestForwardPassthrough_AbandonsAnOrgKeyRejectionUnwritten`

TestForwardPassthrough_AbandonsAnOrgKeyRejectionUnwritten is bring your own key's fallback seam: an organization key the upstream refuses is handed back to the caller with NOTHING written to the client, so the request can still be served on Tokevo capacity with a response of its own.

### `TestForwardPassthrough_ReportsTheOrgKeyThatServed`

A success is relayed as usual, and the served credential is reported so the row can be attributed to the org key.

## passthrough_cache_ttl_usage_test.go

### `TestUsageScanner_CacheWriteTTLSplit`

TestUsageScanner_CacheWriteTTLSplit is the parse step: Anthropic reports cache writes per TTL under usage.cache_creation, and the 1h part is carried as a subset of the cache-write total. A report with only the flat cache_creation_input_tokens is all 5m.

- `name:        "json: a breakdown that sums below the flat figure keeps the flat total",`: The flat figure is the total; the part the breakdown does not place at 1h is 5m, as with a flat-only report.
- `name:        "sse: the split on message_start survives message_delta",`: The capture shape (runs e/e2): message_start carries the split, message_delta restates the counters without it.
- `if !got.Inconsistent && got.TotalTokens() != got.PromptTokens+got.CompletionTokens+got.CacheReadTokens+got....`: The split is a subset: it never changes the volume the limit sees.

## passthrough_cache_usage_test.go

### `TestUsageScanner_CacheClassesReachTheSettlement`

TestUsageScanner_CacheClassesReachTheSettlement is A2's regression.

`wireUsage` decoded only input/output and prompt/completion, so `cache_read_input_tokens` and `cache_creation_input_tokens` had NOWHERE to land: no field to decode into, no field on PassthroughUsage to hold them, and nothing for the fold to merge. Under Anthropic's schema those classes are DISJOINT from `input_tokens`, so a cached Claude Code forward reporting 120k cache-read, 8k cache-creation and 4 input was billed for four prompt tokens — about $0.000012 against a real ~$0.066 — and recorded as a fully-evidenced capture with loss_kind NONE, so nothing alerted and no reconciler disagreed.

The table asserts the value the settlement is handed, in both dialects and in both transports.

- `prompt, completion, cacheRead, cacheWrite int`: The four disjoint classes as the settlement receives them.
- `name:        "anthropic json: a cached Claude Code forward",`: The live shape this bug was found in.
- `name:        "anthropic json: cache-read alone does not shrink the prompt",`: DISJOINT, NOT A BREAKDOWN: the prompt figure is left exactly as reported and the cache classes add to it. Subtracting them here — the OpenAI treatment — would under-report the prompt and could go negative.
- `name:        "anthropic sse: the cache classes arrive on message_start",`: Anthropic splits its counters across two events: the input side plus both cache classes on message_start, the running output count on message_delta. A fold that knew only two classes dropped the cache pair even when the wire carried it.
- `name:        "openai json: cached_tokens is carved OUT of the prompt",`: OpenAI's cached_tokens is a SUBSET of prompt_tokens, the opposite relation to Anthropic's. Passing the raw pair through would charge every cached token twice — once at the full prompt rate and again at the cache-read rate — so the prompt figure the settlement receives is the difference.
- `name:        "openai json: more cached than prompt is a contradiction",`: REFUSED, NOT REPAIRED. Clamping the negative difference to zero prices the entire prompt at the cheaper cache-read rate, which manufactures a charge from a breakdown the provider never reported. The report is still FOUND — it exists — but it cannot be rated.
- `name:        "a cache-only usage object is still evidence",`: A cache-only report still evidences the generation: presence is a property of the report existing, not of any particular counter.

### `TestOpenAIEstimateReplacementDiscardsTheCachedBasisToo`

TestOpenAIEstimateReplacementDiscardsTheCachedBasisToo.

An interim `"estimated": true` frame counts the prompt the upstream router rewrote, not the caller's, and the first measured frame replaces it wholesale precisely so the two bases are never blended. The cached count is part of that basis, so it has to be discarded with the rest — otherwise a 2045-token estimate's cached figure survives onto a 9-token measured prompt and the disjoint split goes negative.

## passthrough_client_headers_test.go

### `TestCopyForwardableHeadersDropsTokevoClientLabels`

Tokevo client labels (launch id, tags, capture choice) are core's inputs and never reach the provider; ordinary custom headers still do.

### `TestCopyForwardableHeadersDropsNetworkHeaders`

What a gateway or proxy adds about the caller's network stays here; what a coding tool sends to its provider does not change.

## passthrough_commit_test.go

### `testSlowAnswer`

testSlowAnswer is well past testCommitAfter, so the stream is started before the upstream answers.

### `commitProvider`

commitProvider fixes the early-commit window, keep-alive interval and idle timeout for the test instead of reading them from the runtime snapshot.

### `slowUpstream`

slowUpstream reads the request, waits delay, then answers with status, headers and the body chunks, flushing each.

### `TestEarlyCommit_StartsTheStreamForASlowUpstream`

An upstream that sends nothing until its first token gets its stream started by core: a 200 with Tokevo's headers and a keep-alive at once, more keep-alives while waiting, then the upstream's events unchanged.

- `sent := rec.Result().Header`: as written with the status line

### `TestEarlyCommit_AFastAnswerIsUnchanged`

An upstream that answers inside the window is relayed exactly as before: its real status, headers and body. That is every fast 429, 401 and 400.

### `TestEarlyCommit_OnlyForStreamsOnTheThreeDialects`

Only streaming requests on the three dialects are started early.

### `TestEarlyCommit_ASlowFailureBecomesAnErrorEvent`

A slow upstream that fails ends the started stream with one error event in the request's own dialect, carrying the provider's own error; the usage row still gets the upstream's real status.

- `out := strings.ReplaceAll(rec.Body.String(), sseKeepAliveComment, "")`: Everything after the keep-alives is exactly the one error event (a synthesized Response's id and creation time normalized).

### `TestEarlyCommit_AnUnshapedErrorBody`

An error body in no known shape still yields a well-formed event, with a message that names the status and nothing else.

### `TestEarlyCommit_AnUpstreamThatNeverAnswers`

An upstream that never answers is cut by the idle timeout; the started stream ends with an error event that names no internal address, and the caller gets a CommittedStreamError so it records a failed forward and writes nothing more.

### `TestEarlyCommit_DecodesACompressedAnswer`

The client was promised a plain stream, so an encoded answer is decoded on the way through.

### `TestEarlyCommit_ANonStreamingAnswerIsReStreamed`

A provider that ignores `stream: true` on a stream core already started is re-streamed: the client receives the whole answer as the dialect's own events, and it is charged as the success it is.

### `TestEarlyCommit_AnUndeliverableAnswerIsNotCharged`

A success core cannot re-stream (not the dialect's answer shape) ends with an error event, and keeps no usage evidence: the client never received it, so it is not charged.

### `TestEarlyCommit_AnUndecodableEncodingEndsTheStreamAtOnce`

An encoding core cannot decode ends a started stream at once: the upstream is stopped rather than drained into an answer nobody receives, and nothing is charged.

### `TestEarlyCommit_AnUndecodableEncodingKeepsThePoolCredential`

The early return for an undecodable encoding keeps the pool credential that served it, like every other exit, so the row names the right account.

### `TestEarlyCommit_AnUndecodableErrorKeepsItsStatus`

An error status keeps its meaning even when its body cannot be decoded: a 429 in an unknown encoding is still a rate limit to the client.

### `TestEarlyCommit_AnOrgKeyRejectionAfterTheCommitIsNotAbandoned`

An organization's key (bring your own key) asks for its rejections back so the request can fall back to Tokevo — but only while nothing is written. Once core started a slow stream, the client holds a 200: the rejection is relayed as the error event, never handed back to be served a second time.

## passthrough_encoding_test.go

### `TestCopyMeteredResponse_BoundsIntermediateDecoding`

- `inner := bytes.Repeat(encodedFixture(t, "gzip", ""), 10000)`: Many empty gzip members have a tiny final body but a large intermediate encoding. The outer decoder must stop before consuming every member.

### `TestCopyMeteredResponse_ChainedEncodingsShareOneBudget`

- `for _, limit := range []int64{1001, int64(len(inner) + len(body))} {`: Both individual layers fit; only their combined decoded size exceeds the first budget. The exact combined size must still be accepted.

### `TestCopyMeteredResponse_CorruptOrUnknownEncodingStillDeliversAllBytes`

- `corrupt[len(corrupt)-8] ^= 0xff`: JSON is valid, but checksum must invalidate observation.

## passthrough_fallback_order_test.go

### `TestForwardPassthrough_RotatesCredentialsBeforeAbandoning`

ADR-0005 VM-5: a 429 first moves to the credential source's next account of the same provider; the attempt is handed back for a virtual model's fallback only when the source declines to rotate.

- `return nil, false`: the pool is exhausted

### `TestForwardPassthrough_AbandonsAServerErrorWithoutRotating`

A 503 is not a credential rejection: it is handed back at once.

## passthrough_forward_test.go

### `newPassthroughProvider`

newPassthroughProvider builds a custom-kind provider pointed at ts with the passthrough flag set.

### `TestForwardPassthrough_BodyIsByteIdentical`

TestForwardPassthrough_BodyIsByteIdentical is the core guarantee. The upstream asserts on the exact bytes, including a field Tokevo's request struct does not model and one it would normally rewrite or strip — a struct-level implementation would silently lose both.

- `header.Set("X-API-Key", "caller-tokevo-key")`: caller credential: must be dropped
- `header.Set("Connection", "keep-alive")`: hop-by-hop: must be dropped
- `header.Set("Content-Length", "999999")`: bogus: must be recomputed

### `TestForwardPassthrough_MirrorsUpstreamStatusAndBody`

TestForwardPassthrough_MirrorsUpstreamStatusAndBody proves an upstream error is relayed as-is rather than being reshaped into a Tokevo error envelope. A proxy that rewrites 4xx bodies breaks client error handling.

### `TestForwardPassthrough_StreamsSSEAndCapturesUsage`

TestForwardPassthrough_StreamsSSEAndCapturesUsage checks the streaming path end to end: the client gets the raw event stream and usage is still recovered.

### `TestForwardPassthrough_NoEndpointsIsAnError`

TestForwardPassthrough_NoEndpointsIsAnError keeps the failure mode identical to the transformed path (createRestyClientWithKey returns the same message), so a misconfigured provider fails the same way whichever mode it is in.

### `TestForwardPassthrough_NilProvider`

TestForwardPassthrough_NilProvider guards the programmer-error path.

### `TestForwardPassthrough_DropsCallerIdentityHeaders`

TestForwardPassthrough_DropsCallerIdentityHeaders: the identity headers core's auth middleware writes onto the request are for core, not for the provider. A third-party model API must not learn who the caller is; ordinary headers still go through.

### `TestForwardPassthrough_DropsTokevoClientHeadersKeepsUpstreamOnes`

B5: a mock upstream sees none of Tokevo's own client headers, and still sees what the upstream relay and the Messages API read.

- `hdr["x-tokevo-launch-id"] = []string{"launch-1"}`: Lower-case, as clients send them: the match is on the canonical form.

## passthrough_keepalive_test.go

### `keepAliveProvider`

keepAliveProvider is a provider whose keep-alive interval and idle timeout are fixed for the test instead of read from the runtime snapshot.

### `stallingUpstream`

stallingUpstream answers with the given content type and writes each chunk, flushed, after its pause.

### `TestKeepAlive_FillsSilenceBetweenEvents`

A silence between two events is filled with keep-alive comments, written between the events, and the events and their usage arrive unchanged.

### `TestKeepAlive_NeverInsideAnEvent`

An upstream that stalls halfway through an event gets no comment: one written there would become a line of that event.

### `TestKeepAlive_DoesNotSetFirstByteTime`

The first-byte time is the first byte the upstream sent, not a keep-alive written while waiting for it.

### `TestKeepAlive_NotForCompressedStreams`

A compressed stream is relayed encoded; a plain-text comment in it would corrupt the client's decoder.

- `require.Equal(t, "no", rec.Header().Get("X-Accel-Buffering"))`: Still a stream to the edge: only the comment is skipped, not the buffering opt-out.

### `recordingWriter`

recordingWriter counts writes and can start failing, like a client that hung up.

### `TestKeepAlive_NothingWritesAfterReturn`

Once the forward returns, the keep-alive goroutine is gone: nothing writes to a ResponseWriter whose handler has finished.

### `TestKeepAlive_StopsWhenTheClientIsGone`

A client that hangs up during a silence stops the keep-alives, and the terminal usage is still captured.

- `require.LessOrEqual(t, w.count(), 2)`: The first event's write fails; after that neither the stream nor the keep-alive loop keeps writing to the dead connection.

### `TestIdleTimeout_CutsAStalledUpstream`

An upstream that stops sending is cut after the idle timeout, well before the exchange ceiling, and the row says the upstream failed.

### `TestIdleTimeout_CutsAnUpstreamThatNeverAnswers`

An upstream that takes the request and never answers is cut after the idle timeout too, instead of holding the forward and its lease until the ceiling.

### `TestKeepAlive_OverridesUpstreamBuffering`

Tokevo's own edge decides buffering: an upstream's X-Accel-Buffering was meant for the upstream's proxy.

### `slowWriter`

slowWriter takes its time over each write, like a client on a slow link.

### `TestIdleTimeout_IgnoresASlowClient`

Time spent blocked writing to a slow client is not upstream silence: an upstream that answered at once is not cut while core waits on the client.

### `TestIdleTimeout_SparesAWorkingStream`

A stream that keeps sending outlives the idle timeout many times over.

### `TestKeepAlive_ReachesTheClientDuringTheSilence`

Over a real connection, the keep-alives arrive while the upstream is still silent, not batched with the next event: that is what keeps a proxy's idle timer from firing.

## passthrough_metrics_test.go

The series that the passthrough forward produces.

### `TestStreamEndCountsAClientThatWentAway`

The caller hung up. Core keeps reading for usage evidence (DetachedContext), and the stream is still counted as one the client left, not a complete one.

### `TestStreamEndCountsUpstreamErrors`

An in-stream error event and a connection the upstream dropped mid-body are both upstream errors.

### `TestStreamEndIgnoresNonStreamedAnswers`

A whole JSON answer is not a stream and is not counted as one.

### `TestUpstreamConnectionReuseIsCounted`

Two forwards to one upstream: the first dials, the second reuses the idle pooled connection.

### `TestCooldownParkRecordsTheStoredDuration`

The park histogram records what the cooldown store keeps — the configured ceiling, not the upstream's Retry-After — labelled by provider kind.

## passthrough_output_test.go

### `upperFilter`

upperFilter is a stand-in for the guardrail output plan: it rewrites the answer the client sees and records what it was handed.

### `upperFilter.refuse`

refuse is the organization failing closed: an answer the filter cannot screen is replaced by a 503.

### `TestOutputFilterNonStreaming`

A non-streaming answer is held whole, filtered, sent with a matching Content-Length, and still metered from the provider's own bytes — even when the filter turns it into a refusal.

### `TestOutputFilterStreaming`

An event stream goes through the filter; usage is observed on the provider's bytes and the filter is closed at the end.

### `TestOutputFilterSkipsErrors`

An error answer is relayed untouched: guardrails screen answers, not errors.

### `TestOutputFilterDecodesAnEncodedAnswer`

A provider that ignores Accept-Encoding: identity is decoded, so the filter still sees (and the client still gets) the plain answer.

### `TestOutputFilterUnfilterableFollowsFailMode`

An answer the filter cannot screen (an encoding core cannot decode) is relayed as is for an organization that fails open, and refused with the filter's 503 for one that fails closed.

### `TestOutputFilterCommittedStreamWholeBody`

A stream core already started, answered with a whole JSON body, is screened before it is re-sent as the dialect's stream; a refusal ends it as an error event, and neither path leaks the unscreened text.

### `TestOutputFilterCommittedUndecodableIsNotRelayed`

A stream core already started that the provider answers in an encoding core cannot decode is ended, never relayed unscreened, even with output guardrails on and the organization failing open.

## passthrough_pool_test.go

### `TestCopyResponseHeaders_StripsPooledAccountHeaders`

A pooled credential is a shared subscription account: its rate-limit utilization, reset times and organization/workspace ids describe the account, not the caller, and must not reach members. The provider-key path keeps forwarding them exactly as before.

- `"Connection":                                 {"keep-alive"},`: hop-by-hop, always dropped

### `TestUsageScanner_CapturesErrorBodyHeadOnly`

The scanner keeps the head of a failure body so the credential source can tell Anthropic's identity-shape 429 (body message "Error", no retry-after) from a real rate limit. Success bodies are never captured.

## passthrough_progress_test.go

### `TestUsageProgressReportsTheAnthropicInputSideOnce`

Anthropic states the input side first, so one report is made at the start, and the event that ends the message makes none: its usage is about to be settled.

### `TestUsageProgressIsThrottled`

A provider that restates its total on every chunk is reported at most once per interval, always with the running total.

### `TestUsageProgressLeavesOutWhatCannotBeCharged`

Nothing that could not be charged is reported as progress.

## passthrough_responses_usage_test.go

### `TestResponsesUsageJSONAndStreamParity`

- `for _, b := range []byte(tc.body) {`: Exercise arbitrary transport chunk boundaries.

## passthrough_rotation_test.go

### `TestForwardPassthrough_RotatesCredentialOnRejection`

TestForwardPassthrough_RotatesCredentialOnRejection is the Claude Pool's promise inside a byte-for-byte forward: a pooled token the upstream rejects before producing anything is swapped for the next credential, the SAME bytes are re-sent, and the client only ever sees the answer that succeeded.

### `TestForwardPassthrough_RelaysTheRejectionWhenNothingIsLeft`

TestForwardPassthrough_RelaysTheRejectionWhenNothingIsLeft pins the other half: when the hook declines, the rejected answer — status, headers and the body head that was read to decide — reaches the client intact.

### `TestForwardPassthrough_NoHookMeansNoRotation`

TestForwardPassthrough_NoHookMeansNoRotation: without a hook a 429 is simply the provider's answer, as for any other status.

### `TestForwardPassthrough_RotatesToTheProviderKey`

TestForwardPassthrough_RotatesToTheProviderKey: a hook may hand back nil, meaning "the provider's own key"; the forwarder must resolve it and switch the auth scheme, and the usage must then report no pooled credential.

- `return nil, true`: fall back to the provider's own key

### `TestForwardPassthrough_RotationIsBounded`

TestForwardPassthrough_RotationIsBounded: a hook that never declines cannot spin the forwarder forever.

## passthrough_session_test.go

### `TestForwardPassthrough_SessionKeyPinsTheReplica`

A self-hosted provider with three replicas: a forward carrying a session key reaches the same replica every turn, round-robin without one, and the key never travels upstream.

## passthrough_timing_test.go

### `TestFirstContentDetectorByDialect`

The detector fires on the first event that carries generated content in each dialect, and not on the framing events that precede it.

### `TestFirstContentDetectorSplitWrites`

An event split anywhere across reads is still classified, and the first content event, not a later one, sets the time.

### `TestFirstContentDetectorLongLines`

A line longer than the scanned head is classified on its head; memory stays fixed and the next line is read normally.

### `TestForwardPassthroughObservesUpstreamTiming`

A forward observes the three upstream timings once each, under its endpoint family and stream value; a non-stream JSON answer has no content event.

### `TestForwardPassthroughAttemptSpans`

One span per upstream attempt, numbered, with only enum attributes: a rotated credential is a second span, and nothing secret is attached.

### `BenchmarkUsageObserver`

Overhead of the content detector on the observation path: the usage scanner alone against the scanner plus the detector, over a 200-delta stream. The detector stops after its first hit, so its cost is a fixed head.

### `BenchmarkAttemptSpanNoop`

Cost of one attempt span with the default (no-op) tracer provider, which is what runs when OTEL_ENABLED is off.

### `BenchmarkFirstContentDetector`

The detector alone over the same stream, isolated from the scanner's cost: it classifies the head until the first content event and is one branch per write after that.

## passthrough_usage_test.go

### `TestUsageScanner_JSONBothWireShapes`

TestUsageScanner_JSONBothWireShapes proves usage is read from either dialect. A passthrough provider may serve OpenAI or Anthropic shapes and core never inspects the request to find out — that is the point of the flag.

### `TestUsageScanner_AnthropicSSESplitsAcrossEvents`

TestUsageScanner_AnthropicSSESplitsAcrossEvents is the important streaming case: Anthropic sends input_tokens in message_start and the final output_tokens in message_delta, so a scanner that only reads one event under-reports. The merge must end up with both halves.

### `TestUsageScanner_OpenAISSEFinalChunk`

TestUsageScanner_OpenAISSEFinalChunk covers the OpenAI streaming shape, where usage arrives on the last data chunk before [DONE].

### `TestUsageScanner_WritesNeverFail`

TestUsageScanner_WritesNeverFail matters because the scanner sits inside an io.TeeReader on the response path: if it ever returned an error or a short write, io.Copy would abort and truncate the client's response. Observing usage must never be able to break the proxy.

- `for i := 0; i < 600; i++ {`: ~2.4 MiB, well past the 1 MiB cap

### `TestUsageScanner_SSEKeepsTailNotHead`

TestUsageScanner_SSEKeepsTailNotHead proves the sliding window: with a huge generation the usage event is at the END, so a head-capped buffer would lose exactly the bytes that matter.

- `for i := 0; i < 2000; i++ {`: ~1.8 MiB of filler, past the cap

### `TestUsageScanner_NoUsageReported`

TestUsageScanner_NoUsageReported keeps the best-effort contract explicit: a provider that reports nothing yields Found=false rather than zeros that would look like a real measurement.

### `TestUsageScanner_MalformedBodyIsSafe`

TestUsageScanner_MalformedBodyIsSafe — a passthrough upstream can return anything, including HTML error pages.

### `TestUsageScanner_OpenAIInterimEstimateDoesNotInflatePrompt`

TestUsageScanner_OpenAIInterimEstimateDoesNotInflatePrompt is the regression for the billing defect this fold was rewritten to fix.

Captured from the live tokevo-1-preview router (http://llm.example.com/v1): every completion emits an interim frame flagged `"estimated": true` counting the prompt the ROUTER sent to its backend, then the real terminal frame (`choices: []`) counting the prompt the CALLER sent. Folding the two by max reported 2045 prompt tokens for a 9-token prompt — a 227x over-bill — and paired that estimated prompt with the measured completion count, so the row was not even internally consistent.

### `TestUsageScanner_OpenAISplicedCompletionsAreSummed`

TestUsageScanner_OpenAISplicedCompletionsAreSummed covers the same router retrying internally: one client stream carried four completion ids, three of which reported their own terminal usage. Any single-frame rule drops whole completions the provider will still charge for, so the fold sums the authoritative frame of each id.

### `TestUsageScanner_OpenAIEstimateOnlyStillReports`

TestUsageScanner_OpenAIEstimateOnlyStillReports — a provider that never sends a terminal frame leaves only estimates. Reporting the estimate beats reporting nothing, since Found=false means the request bills as free.

### `TestAnExplicitZeroUsageObjectIsFound`

TestAnExplicitZeroUsageObjectIsFound pins the distinction the settler depends on, in the layer that decides it.

`Found` used to be set only when a reported count STRICTLY EXCEEDED the running total, which starts at zero — so a provider that explicitly reported an all-zero usage object never set it. The settler then read that evidenced-zero interaction as unevidenced and applied AT-39's default rule: no charge, the entire ceiling booked as platform exposure, the route flagged. For a generation the provider had told us was free.

A reported zero and no report are opposite facts that owe opposite settlements, and they are indistinguishable once presence is derived from magnitude.

- `var none PassthroughUsage`: And the absence still reads as absence.

### `TestUsageScanner_AnthropicMessageStartSurvivesALongStream`

TestUsageScanner_AnthropicMessageStartSurvivesALongStream is the regression for the sliding-tail defect.

The scanner kept only the last 1 MiB of raw SSE bytes on the theory that usage is in the last event. Anthropic splits it: input_tokens and BOTH cache classes arrive on message_start at the very beginning, only output_tokens arrives on message_delta at the end. A cached Claude Code forward with a ~3 MiB generation therefore parsed as Prompt=0 CacheRead=0 CacheWrite=0 — while Found stayed true from message_delta's completion count, so it settled as a fully-evidenced near-zero-cost capture with nothing to alert on.

The stream is written in odd-sized chunks so that events, including the two usage-bearing ones, straddle Write calls the way a TeeReader delivers them.

- `for stream.Len() < 3<<20 {`: ~3 MiB, past the old 2 MiB compaction point

### `TestUsageScanner_SSEEventSplitByteByByteAcrossWrites`

TestUsageScanner_SSEEventSplitByteByByteAcrossWrites is the sharp edge of incremental decoding: a usage event delivered one byte per Write must still assemble into a decodable line, and a line without a trailing newline at the very end of the stream must still be read.

### `TestUsageScanner_SSEOversizedLineIsDroppedNotBuffered`

TestUsageScanner_SSEOversizedLineIsDroppedNotBuffered keeps the memory bound honest now that SSE is assembled line by line: a single data line past the cap is content, and it is discarded without disturbing the usage lines around it.

### `TestUsageScanner_OversizedJSONBodyKeepsTrailingUsage`

TestUsageScanner_OversizedJSONBodyKeepsTrailingUsage is the regression for the head-capped non-streaming path.

A JSON body past maxUsageScanBytes was marked truncated and Usage() returned an empty result outright. `usage` is conventionally the LAST top-level key, so every oversized non-streaming completion — a large tool-call argument, base64 content — silently lost its usage and under-billed as an unevidenced interaction. The usage object now has to be found in the retained tail, in both dialects, and a `\"usage\"` the MODEL wrote inside its content must not be mistaken for it.

- `` decoy := `Here is the shape: \"usage\": {\"input_tokens\": 999999, \"output_tokens\": 999999}.` ``: Escaped, as any quote inside a JSON string is: what a model discussing this very schema would emit, sitting in the tail right before the real object.
- `body := tc.body`: Written in network-sized chunks so the head/tail hand-off happens mid-write, as it does on the wire.

### `TestUsageScanner_UsageStraddlingTheHeadCapIsFound`

TestUsageScanner_UsageStraddlingTheHeadCapIsFound covers the seam between the two buffers: a body that passes the cap by only a few bytes puts the usage object half in the head and half in the tail, and the search window has to reach back across the boundary to see it whole.

- `` fillerLen := maxUsageScanBytes - 20 - len(prefix) - len(`"}]`) ``: Place the usage object so that it begins 20 bytes before the cap.

### `TestUsageScanner_OversizedJSONBodyWithoutUsageStaysUnfound`

TestUsageScanner_OversizedJSONBodyWithoutUsageStaysUnfound keeps the best-effort contract on the tail path too: an oversized body whose provider reported nothing yields Found=false, not zeros dressed as a measurement.

### `TestUsageScanner_SSETopLevelErrorIsAFailure`

An OpenAI-style stream reports a failure as an `error` member, with no event type. A null, empty or nested one is not a failure of the stream.

- `for _, b := range []byte(stream) {`: split at every byte

## redirect_security_test.go

### `TestRestyProviderClientPreservesResponsesWithoutFollowing`

Keep the original response available to Resty callers, rather than turning a redirect into a transport error or replaying credentials at its destination.

### `TestProviderModelListingDoesNotFollowRedirects`

- `provider.EncryptedAPIKey = "not-used-by-preview"`: A different stored key proves the preview uses its supplied key.

## upstream_headers_test.go

### `TestApplyProviderAuth_SendsTheCredentialsUpstreamHeaders`

A credential's configured headers go out with it and replace a caller's value of the same name; a configured Anthropic-Version replaces the default.

- `h := http.Header{"Anthropic-Workspace-Id": {"wrkspc_caller"}}`: The caller asks for a workspace of the platform's key: the row decides.

### `TestApplyProviderAuth_ProviderHeadersNeverRideAnotherCredential`

The provider row's headers belong to its key: a pooled account or an organization's key never carries them, whatever the provider says.

## usage_projection_test.go

### `TestImagesAreCountedFromTheDataArray`

An Images API answer evidences its work with the images: the projection counts the top-level data[] members without retaining them, and a response with images is Found even when the upstream sent no usage block.

## usage_scan_equivalence_test.go

The chunk-wise usage scanner must agree with the byte-at-a-time original (usage_scan_oracle_test.go) on every input and every chunk split: same usage figures, presence flags, model, ids, finish reason and error class.

### `splitPlan`

splitPlan returns chunk lengths covering n bytes, derived from seed. Seed 0 is "one write"; small seeds pin fixed sizes; the rest are random cuts.

### `feedPlan`

- `chunk := append([]byte(nil), body[:n]...)`: A fresh copy per write so neither implementation can lean on retaining (or mutating) the caller's buffer.

### `checkScannerEquivalence`

checkScannerEquivalence feeds body to both implementations with the same chunk boundaries and reports any difference in what they extract.

- `if !bytes.Equal(got.projection.out.Bytes(), want.projection.out.Bytes()) ||`: The JSON path's projection is compared structurally as well.

### `edgeCases`

edgeCases are hand-written inputs aimed at each state the scanner tracks.

### `TestUsageScannerMatchesOracle`

- `if len(body) > 16<<10 && seed >= 1 && seed <= 4 {`: Byte-at-a-time feeds of the large fixtures add time, not coverage: the every-cut test already splits at each offset.
- `other := "application/json"`: Every SSE case is also replayed as JSON and vice versa: the projection must agree on bytes it was not designed for.

### `TestUsageScannerMatchesOracleAtEveryCut`

Every single-byte split point of a small mixed stream, so a UTF-8 sequence, an escape, a key, "data:" and "\r\n" are each cut at every offset.

### `checkProjectionKey`

checkProjectionKey pins decodeProjectionKey to json.Unmarshal exactly: the same string (U+FFFD replacement included) and the same failures.

### `TestUsageScannerOracleIsTheOriginal`

TestUsageScannerOracleIsTheOriginal guards the oracle itself: on the existing behavioural fixtures it produces the figures those tests pin.

## usage_scan_fixtures_test.go

Realistic upstream response fixtures for the usage scanner benchmarks and equivalence tests. The frame shapes mirror tests/cmd/usagestub (Chat Completions chunks, Anthropic Messages events, Responses events), with generated text that mixes ASCII, JSON escapes and multi-byte UTF-8 so the projection meets every string-scanning path.

### `fixtureText`

fixtureText is cycled to build deltas. It contains quotes, backslashes, control escapes, HTML-significant characters, 2/3/4-byte UTF-8 and U+2028.

### `fixtureOptions.usage`

usage: "full", "zero" (explicit all-zero usage) or "none" (missing usage).

### `chatSSE`

chatSSE builds a Chat Completions stream of roughly size bytes.

### `messagesSSE`

messagesSSE builds an Anthropic Messages stream of roughly size bytes.

### `responsesSSE`

responsesSSE builds a Responses stream of roughly size bytes. Like the real API, the terminal response.completed event repeats the whole output text, so the stream ends with one very long data line.

### `chatJSON`

chatJSON is a non-streaming Chat Completions body of roughly size bytes.

### `equivalenceFixtures`

equivalenceFixtures is every fixture variant the oracle comparison runs.

## usage_scan_oracle_test.go

THIS FILE IS THE EQUIVALENCE ORACLE for the usage scanner. It is a verbatim copy of the byte-at-a-time SSE scanner and JSON projection as they stood before the chunk-wise rewrite (identifiers prefixed with legacy), kept only so the equivalence tests and fuzz target can compare the two implementations on the same bytes. Do not "fix" it: its quirks are the contract.

### `legacyUsageProjection.images`

images counts the direct members of the envelope's top-level `data` array (the Images API's result list). The members themselves are not kept: a base64 image is megabytes the projection must not retain.

### `legacyProjectionRole`

- `switch key {`: Anthropic's per-TTL split of cache_creation_input_tokens.

### `legacyUsageProjection.imagesArrayNext`

imagesArrayNext reports whether the value about to open is the envelope's top-level `data` array: the Images API's result list, which the projection does not keep but whose members it counts.

### `legacyUsageProjection.countImage`

countImage counts a value that starts as a direct member of the top-level `data` array. Called at every value start; it is a no-op elsewhere.

### `legacyUsageProjection.continuable`

continuable distinguishes truncated JSON from a malformed completed prefix. SSE data lines may split an object, but cannot split a JSON string literal across their inserted newline. The projection and pending token are bounded.

### `legacyUsageScanner.flushSSELine`

- `if !u.projection.continuable() {`: Keep only incomplete JSON for multi-line SSE data. A complete but invalid payload (including [DONE]) must not poison the next event.

### `legacyUsageScanner.Usage`

- `u.flushSSELine()`: A stream that ended without a trailing newline still owes its last line.
- `if u.projection.images > 0 {`: The Images API evidences its work with the images themselves: a response that carries some is a measured outcome whether or not the upstream also reported a usage block.
