# tokevo-services/services/core/internal/handlers/inference/passthrough: tests

## body_exact_keys_test.go

### `requestRecorder`

requestRecorder keeps the request a forward sent.

### `providerView`

providerView reads a forwarded body as a provider's own parser does: exact keys, the last occurrence of a duplicate.

### `TestForward_StreamsAreAlwaysMetered`

Whatever a caller does with key case, duplicates, escapes or nesting, a body the provider streams always asks for usage, and a body it does not stream is forwarded with only its model changed.

- `` {`{"model":"m","stream":false,"stream_options":"odd"}`, `{"model":"up","stream":false,"stream_options":"odd... ``: Not a stream to the provider: nothing is added.

### `TestForward_RefusesAStreamThatIsNotABoolean`

A lenient provider reads these as true and would stream with no usage.

### `TestForward_RefusesLookAlikeKeys`

A provider that folds key case would read these instead of the real key.

### `repeatedKeys`

repeatedKeys is a body of about size bytes made of n repeated members.

### `TestRewriteBody_ManyRepeatedKeysStayLinear`

The rewrite is linear: a body of many repeated keys costs what its size costs. The bound is far above a linear pass and far below a quadratic one (minutes at this size).

## body_rewrite_test.go

### `TestRewriteBody_EmptyObjectGainsStreamOptionsWithoutLeadingComma`

- `` out, err := RewriteBody([]byte(`{}`), "", true) ``: Degenerate but must stay valid JSON: no keys means no comma.

### `TestRewriteBody_FoldedIncludeUsageCannotShadowTheInjectedOne`

TestRewriteBody_FoldedIncludeUsageCannotShadowTheInjectedOne: a Go-style decoder folds keys case-insensitively (including Unicode look-alikes such as the long s), so any member that folds to include_usage is removed rather than left to be read after the injected one.

### `TestRewriteBody_StreamOptionsMembersKeepTheirBytesAndOrder`

TestRewriteBody_StreamOptionsMembersKeepTheirBytesAndOrder: the merge splices the original member bytes back in order instead of round-tripping a map.

### `TestRewriteBody_NonStringModelIsRefused`

TestRewriteBody_NonStringModelIsRefused: a malformed model is the caller's request; substituting a valid string would forward something they never sent.

### `TestRewriteBody_ForcesEveryTopLevelStreamOptions`

TestRewriteBody_ForcesEveryTopLevelStreamOptions: duplicate top-level keys are valid JSON and a provider may keep the first or the last, so every stream_options occurrence is forced — the same defence `model` gets.

- `` out, err = RewriteBody([]byte(`{"stream":true,"stream":false}`), "", true) ``: Duplicate `stream` keys: any true means the body may stream, so it is metered even when the last occurrence says false.

### `TestRewriteBody_InterleavedModelAndStreamOptionsEditsStayOrdered`

TestRewriteBody_InterleavedModelAndStreamOptionsEditsStayOrdered: edits are collected in two passes (model edits as seen, stream_options edits deferred until `stream` is known) and must still be applied strictly from the end of the body, whatever order they were collected in.

## byok_metering_test.go

### `TestApplyBYOKMetersAtTheInternalPrice`

A row an organization's own key served is metered at the internal price, carries the list value beside it, costs Tokevo nothing to serve and is never mistaken for a charge.

- `f := usagetracking.UsageEvent{}`: The failure-only row costs nothing but keeps its attribution.
- `p := usagetracking.UsageEvent{CostBasis: "catalog_estimate"}`: Nil metering leaves a platform row alone.

### `TestApplyBYOKMetersCachedInputWithoutALineAtTheInputRate`

A price without cache lines meters cached input at its input rate, instead of leaving the whole request without a figure.

## capture_test.go

### `captureRepo`

captureRepo is the slice of capture.Repository the request path and the writer touch; it records what the writer staged.

### `TestForward_CapturesWhenTheOrganizationRecords`

A capturing organization's forward keeps a response head, and every forward becomes one staged record with the caller's tags.

### `TestForward_CapturesNothingWhenOff`

An organization without the feature costs nothing: no buffer, no record.

### `TestForward_MetadataOnlyAndOptOut`

Metadata-only keeps no response bytes, and a member's opt-out is honoured.

### `TestForward_CapturesAFailedForward`

A transport failure is a record too (status 0, transport_error).

## estimate_bench_test.go

### `BenchmarkEstimateBodyTokens`

BenchmarkEstimateBodyTokens measures the per-request prompt estimate the chat, messages and responses handlers compute from the captured raw body.

## parse_once_test.go

Parse the body once.

### `TestShapeWalkReadsTheSameSessionAsClientSessionFromBody`

The session read in the shape walk is exactly ClientSessionFromBody's.

### `TestReservationPlanPricesTheRealRewrite`

A plan traffic-guard made on the captured body prices the rewrite Forward sends exactly as a fresh estimate of that rewrite would.

- `continue`: Forward refuses such a body before reserving

### `TestShapeIsParsedOncePerRequest`

The gate's ModelOf, the handler's ModelOf and Forward's shape are one parse, and its session is handed to usagemeta.

- `` if s := usagemeta.BodySession(c, []byte(`{}`)); s != "conv-1" { ``: A body with no session: the answer can only come from the shape walk.
- `other := append([]byte(nil), raw...)`: A different buffer (even with equal bytes) is parsed on its own.

### `TestReservationForWithoutAGuardPlan`

Without a traffic-guard plan the forward estimates the body it sends, as before (the reuse itself is pinned in trafficguard's tests).

## passthrough_cache_settlement_test.go

### `capturingTokenRepo`

capturingTokenRepo keeps the rows RecordUsage writes. The embedded nil interface satisfies the rest of the (large) repository method set at compile time and panics loudly if this test ever reaches one.

### `capturingTokenRepo.CreateBatchWithRollups`

CreateBatchWithRollups is the path RecordUsage actually reaches: the service funnels a single record through RecordUsageBatch.

### `TestRecordUsage_CacheClassesReachTheRowAndTheLimit`

TestRecordUsage_CacheClassesReachTheRowAndTheLimit is the handler half of A2.

The scanner can now decode both Anthropic cache classes, but the producer has to carry them the rest of the way or the fix stops at the struct. Before this change `token_usage.cache_read_tokens` was 0 on EVERY passthrough row — so no dashboard could show the gap — and both the row total and the usage-limit finalize were `prompt + completion`, which let a heavily cached caller consume 128k tokens against a limit that recorded 12.

- `tracking := usagetracking.NewService(`: The finalize rides on the token_usage write when it succeeds, so the finalizer is wired into the tracking service rather than left to RecordUsage's failure fallback.
- `settled := RecordUsage(c, tracking, limits, 42, "claude-sonnet-4-5", "anthropic",`: The live shape the defect was found in: 120k served from cache, 8k written to it, four uncached prompt tokens.

### `TestRecordUsage_NoCacheTokensIsUnchanged`

TestRecordUsage_NoCacheTokensIsUnchanged pins that the uncached forward — the overwhelming majority — writes exactly the row it always did.

## passthrough_guardrail_test.go

### `TestGuardrailMaskReachesTheForwarder`

A mask rewrites only the matched value; the forwarder (and so the provider, data capture) receives the protected bytes.

### `TestGuardrailBlockNeverForwards`

A block is answered before admission: the forwarder is never called and no usage is recorded. The refusal is in the route's own dialect.

### `TestGuardrailScreensCountTokens`

count_tokens sends the prompt to a provider too, so it is screened.

### `TestGuardrailOutputPlanAndEncoding`

An output rule hands the forward a response filter and asks the provider for an unencoded answer; without one the caller's headers go through untouched.

### `TestGuardrailKeyBinding`

The key's explicit binding wins over the organization default.

### `TestGuardrailUnscreenableBodyFollowsFailMode`

A body the forward accepts but the screen cannot read (nested too deeply) follows the organization's fail mode: refused before the provider sees it, or forwarded unchanged. Under flag_only nothing is ever refused.

## passthrough_latency_meta_test.go

### `TestRecordUsage_SuccessRowCarriesLatencyMetaAndUpstreamStatus`

TestRecordUsage_SuccessRowCarriesLatencyMetaAndUpstreamStatus pins the half of the table that was empty.

The failure-only row always carried the relay's latency and the request envelope (user agent, request id, api key). The row every SUCCESSFUL forward writes carried neither: every passthrough 200 had NULL duration_ms, user_agent, request_id and api_key_id while every 502 had all four. Latency monitoring, per-key attribution and request-id lookups were therefore keyed off the failures. It also pins upstream_status on a relayed response, which used to stay NULL by design and made every passthrough row indistinguishable from "the upstream never answered".

### `TestRecordUsage_SynthesizedFailureLeavesUpstreamStatusNull`

TestRecordUsage_SynthesizedFailureLeavesUpstreamStatusNull pins the marker. When the forward obtained no status line, core synthesizes a 502 and records an empty PassthroughUsage; upstream_status must stay NULL there, because that NULL is now the one signal that separates "the upstream said 502" from "we never reached the upstream".

### `waitForRows`

waitForRows polls the capturing repo: the failure-only path submits its row through the tracking service's asynchronous Submit, so the write is not observable synchronously.

## passthrough_provider_cost_test.go

### `TestRecordUsage_SuccessRowCarriesProviderCost`

TestRecordUsage_SuccessRowCarriesProviderCost pins the cost-to-serve column end to end through the recorder: the admitted provider model's price lines reach the row as provider_cost_usd, computed from the counts the upstream reported, while estimated_cost_usd stays the price charged.

- `t.Logf("estimated_cost_usd is zero in this harness (no catalog price registered); the column is untouched b...`: The price charged is still computed by the tracking service from its own pricing; it must not have been replaced by the provider cost.

### `TestRecordUsage_UnpricedModelLeavesProviderCostNull`

TestRecordUsage_UnpricedModelLeavesProviderCostNull pins the other half: no price line means NULL, never 0, so an unpriced request cannot be read as a free one.

## passthrough_test.go

The reservation's last owner

### `TestHandle_ForwardsRawBodyAndRecordsUsage`

TestHandle_ForwardsRawBodyAndRecordsUsage is the happy path: the exact captured bytes go to the forwarder and usage is reported once.

- `if ids.ExecutionID != nil {`: No gate is wired in, so nothing was minted and nothing was reserved. The pre-billing behaviour is a supported configuration, and the two nils are what say so.

### `TestHandle_NoRawBodyFailsClosed`

TestHandle_NoRawBodyFailsClosed is the important safety property: without a captured body, forwarding would send an EMPTY request upstream. It must fall back to the transforming path instead.

- `` c, _ := newCtx(`{"model":"m"}`, false) ``: CaptureRawBody deliberately not called

### `TestHandle_NilProviderAndForwarder`

TestHandle_NilProviderAndForwarder covers the defensive paths.

### `TestHandle_ForwardErrorIsHandledNotFallenThrough`

TestHandle_ForwardErrorIsHandledNotFallenThrough — once we commit to passthrough, an error must be reported, not silently retried down the transforming path (which would double-send the request upstream).

### `TestHandle_NoUsageStillReachesTheRecorderButWritesNoRow`

TestHandle_NoUsageStillReachesTheRecorderButWritesNoRow.

The invariant is unchanged: a provider that reports nothing must not produce a zero-token usage row that looks measured. What changed is WHERE it is enforced.

Forward used to skip the recorder entirely on this path, and that was a hold left standing: the forward consumed the customer's authorization, so an attempt with no settlement keeps their credit reserved until the finalizer sweeps it (ADR-0002 AT-16/AT-39). The recorder is now always reached — it is the only place that can settle — and RecordUsage is what declines to write the analytics row, and declines ownership of the reservation when there is no gate to settle with.

TestRecordUsage_NoUsageMeansNoDischarge is the other half: it asserts the recorder writes nothing and discharges nothing on this path.

- `owned = false`: The real recorder answers false here: there is nothing to record and, with no gate, nothing to settle — so Forward's deferred discharge stays in charge of the reservation.

### `TestForward_ReturnsForwardErrorSentinel`

TestForward_ReturnsForwardErrorSentinel is what the callers' error handling depends on. Forward's failure path deliberately writes nothing (no status line is committed yet), so each caller must write its own envelope — and the chat route additionally has to tell a passthrough failure apart from an ordinary model-communication error, which it answers with a synthetic 200 fallback. Without a detectable sentinel, a passthrough upstream outage would reach the caller as a fake success.

- `if rec.Body.Len() != 0 {`: Nothing may have been written: the caller owns the envelope.

### `TestForwardError_NilSafety`

TestForwardError_NilSafety covers the zero value and a nil cause, since these are compared and formatted on error paths.

### `failingTokenRepo`

failingTokenRepo drops every token_usage insert. The embedded nil interface satisfies the rest of the (large) repository method set at compile time and panics loudly if this test ever reaches one, which is the behaviour a fake should have.

### `failingTokenRepo.CreateBatchWithRollups`

CreateBatchWithRollups is the path RecordUsage actually reaches: the service funnels a single record through RecordUsageBatch. Without it the embedded nil interface panics, which looks like a crash in the code under test rather than the insert failure this fake exists to simulate.

### `recordingLimitRepo`

recordingLimitRepo captures the finalize the fallback is supposed to perform.

### `recordingLimitRepo.CancelReservationGroup`

CancelReservationGroup records the cancel arm of Forward's deferred lattice, so a test can tell "handed back" from "left alone".

### `TestRecordUsage_ReleasesTheReservationWhenTheRowCannotBeWritten`

TestRecordUsage_ReleasesTheReservationWhenTheRowCannotBeWritten.

This is a quota leak, and the sequence that produces it has three steps that each look correct alone. Forward hands ownership of the reservation to the recorder the moment it calls one — it has to, because writing the row FINALIZES the reservation and finalizing twice would double-count. usagetracking.Record finalizes only after the token_usage insert succeeds (its own TestServiceRecordSkipsFinalizeWhenTokenWriteFails pins that). So when the insert fails after retries, the row is lost, Forward's deferred discharge was already suppressed, and nothing releases the hold — every passthrough customer stays charged for the rest of the limit window on a token_usage outage.

The recorder's goroutine is the last place that can be caught, so this asserts it is caught there.

- `deadline := time.Now().Add(10 * time.Second)`: Record retries on its own schedule (200ms + 1s) before giving up, so the fallback cannot be observed synchronously.
- `if amounts[0].TotalTokens != 18 || amounts[0].Requests != 1 {`: FINALIZED with the ACTUAL total, not the estimate: the upstream was reached and 18 tokens were genuinely consumed. Cancelling would hand back capacity for work that happened.

### `TestRecordUsage_ReleasesTheReservationWithNoUsageTrackingWiredIn`

TestRecordUsage_ReleasesTheReservationWithNoUsageTrackingWiredIn.

The second hole in the same handover. Forward suppresses its deferred discharge as soon as it calls a recorder, and the recorder used to return silently when no usage-tracking service was wired in — so the row was never written, the finalize that rides on writing it never happened, and the hold was outstanding for the whole limit window. Returning early is not the same as having nothing to do.

- `groups, amounts := limitRepo.snapshot()`: Synchronous on this path: there is no row to write, so there is no goroutine.

### `TestRecordUsage_AnInconsistentReportFinalizesTheLimitOnTheHeadlineFigures`

TestRecordUsage_AnInconsistentReportFinalizesTheLimitOnTheHeadlineFigures.

The gated path refuses to RATE a report that contradicts itself; the no-gate path had no such rule and summed the four raw figures into the quota finalize and the row's total. A negative class released more quota than the request consumed, and an OpenAI cached count larger than its prompt charged the same tokens twice against the limit. The unrated rule applies here too: headline pair plus the disjoint cache-write class, each clamped at zero.

- `repo := &capturingTokenRepo{}`: And the ROW's total says the same, so the figure an operator sums agrees with the quota that was finalized — while the four classes keep the provider's own figures as evidence of the contradiction.

### `TestRecordUsage_NoUsageMeansNoDischarge`

Unknown usage retains a request fact but leaves reservation release with Forward.

### `TestRecordUsage_NilLimitServiceIsSafe`

TestRecordUsage_NilLimitServiceIsSafe. The pre-billing configuration wires no limit service and mints no group, and the fallback must be a no-op rather than a panic on a background goroutine — which would take the process down.

- `time.Sleep(1500 * time.Millisecond)`: The goroutine outlives the call; give it long enough to reach the fallback and crash the process if it is going to.

### `TestParseBodyShape`

TestParseBodyShape reads the two fields in a forwarded body that change what it can COST.

The `n` case is the one that mattered: passthrough forwards the caller's bytes unchanged, so a body asking for four completions gets four — and a ceiling that did not read `n` authorized one completion's worth for a request that could be rated for four. The over-cap refusal downstream is only reachable if the number is read here first.

- `` {"the largest spelling wins", `{"max_tokens":100,"max_output_tokens":900}`, ``: The provider honours one spelling and this layer cannot know which, so the bound has to cover the dearest possibility.
- `` {"a string limit alongside a valid n keeps the n", `{"max_tokens":"512","n":40}`, ``: EACH FIELD IS DECODED INDEPENDENTLY. A struct decode made every cost-bearing field hostage to every other one: `"max_tokens": "512"` (a string, which some clients send) failed the whole Unmarshal, and the empty shape it returned was then priced as one completion with no declared limit — while forty were forwarded.
- `` {"a later smaller n does not lower the bound", `{"n":40,"n":1}`, bodyShape{Choices: 40}}, ``: DUPLICATE KEYS. JSON does not forbid them, and a map or struct decode keeps only the LAST — while an upstream parser that keeps the first would produce the other value. This layer cannot know which the provider does, so the maximum over all occurrences is the only bound that holds for both.
- `` {"an upper-cased limit is still read", `{"MAX_TOKENS":900}`, ``: CASE. encoding/json matches struct fields case-insensitively, so these bound a struct field and would have vanished from an exact-match map — taking the declared limit with them.
- `` {"a truncated object is unboundable", `{"n":2,"max_tokens":`, ``: A body that stops mid-object cannot be claimed to have been fully read.
- `` {"a nested n is not this request's n", `{"metadata":{"n":40},"n":2}`, ``: NESTED objects and arrays are skipped whole. A key of the same name inside one is not this request's limit, and picking it up would bound the request on an unrelated number.
- `` {"an integral float is read", `{"max_tokens":100.0}`, bodyShape{MaxOutputTokens: i(100)}}, ``: NUMBER SHAPES. Several serializers emit an integer as 100.0, and refusing that would 422 ordinary traffic; a genuine fraction rounds UP so the value stays a bound for a provider that truncates AND one that rounds.
- `` {"a fractional limit is unreadable", `{"max_tokens":100.5}`, ``: A GENUINE fraction is refused, not rounded. No provider takes a fractional token count, so nobody can say what one means — and rounding up looked conservative while leaving `1e-400` to ceil to 1, authorizing a single token for a body whose limit a provider would ignore entirely.
- `` {"a value past int64 is unreadable", `{"max_tokens":1e30}`, ``: Past int64 there is no bound to be had, and substituting MaxInt64 would produce a ceiling nobody could pay.
- `` {"a missing close brace is unboundable", `{"n":2`, ``: STRUCTURAL COMPLETENESS. Decoder.More() returning false is not proof the object closed — it also returns false at EOF and at either delimiter — so these walked out of the loop looking complete. A body only partly read cannot be claimed to have had every cost field seen.
- `{"a long-s key still names max_tokens", "{\"max_tokenſ\":900}",`: UNICODE FOLD. encoding/json matches struct fields by Unicode case folding, not by lowercasing, so `max_tokenſ` (U+017F LONG S) binds a field tagged `max_tokens` in the provider's own decoder while surviving ToLower unchanged. A limit this layer could not see is a limit it did not bound.
- `` {"a fraction under float resolution is still a fraction", `{"max_tokens":100.00000000000000001}`, ``: EXACT ARITHMETIC. float64 loses exactly the digits that decide these, and every loss is in the under-bounding direction.

  A fraction float64 cannot even see: it becomes exactly 100.0, so a float-based reader would have called it an integer and accepted it.
- `` {"an integer past 2^53 is exact", `{"max_tokens":9007199254740993}`, ``: An integer past 2^53 that float64 cannot hold: 9007199254740993 becomes ...992, one token short of what the provider will honour.
- `` {"2^63 overflows and is unreadable, not absent", `{"max_tokens":9223372036854775808}`, ``: 2^63 and MaxInt64 are the SAME float64, so the range check passed and the conversion overflowed to a negative int64 - which then read as "no limit declared" and left the request completely unbounded.
- `` {"an integral float past MaxInt64 is unreadable", `{"max_tokens":1e19}`, ``: An integral float past int64 is out of range, not merely imprecise.
- `` {"an exponent past big.Rat's own limit is unreadable", `{"max_tokens":1e999999999}`, ``: AN EXPONENT IS BOUNDED BY ITS SCALE, not by its length, and believing otherwise left a hole: `1e1000000` is NINE characters and inside big.Rat's own limit, so SetString would build some three million bits for a body that fits in a tweet. That is CPU and memory amplification on the request path, before admission, and it lands on the uncharged rows too — a billing inspection nobody pays for becoming an outage.
- `{"an exponent at the bound is evaluated, then rejected for range",`: Just past the bound, and just inside it. 1e100 is far past int64, so nothing inside the bound can be a usable limit the guard wrongly refuses.
- `{"a literal past the length cap is unreadable",`: The LENGTH cap, exercised with a literal that is actually over it (44 digits) rather than by an exponent that trips a different guard.
- `` {"a negative fraction is unreadable", `{"max_tokens":-5.5}`, ``: Negative values are ignored as limits, and must not become huge ones. A negative FRACTION is unreadable like any other; a negative integer is simply not a limit.

### `TestLargerLimit`

TestLargerLimit is the merge rule between what a caller already resolved and what the raw body says.

Preferring the caller's value was an under-bound. Each of the three dialect handlers reads its OWN spelling — chat reads max_tokens, responses reads max_output_tokens — and passes that in, while the forward sends every spelling the body carries. A caller-supplied 100 next to a body's 900 was bounded at 100 and a provider honouring the larger field could produce 900.

### `TestForward_MergesTheBodyShapeIntoTheAdmission`

TestForward_MergesTheBodyShapeIntoTheAdmission asserts what Forward actually hands the gate, not what the parser can do on its own.

It reaches into admit() with a real Admission so the merge, the choice count and the unreadable-field report are observed as the gate would see them — the earlier version of this test used a nil gate and watched the outbound bytes, which proves the body was forwarded unchanged and nothing about the ceiling.

- `` body:        `{"max_tokens":100,"max_output_tokens":900,"n":2}`, ``: chat read max_tokens and passed 100; the body also declares 900 under the Responses spelling, and every byte of it is forwarded.
- `var got Admission`: THE ADMISSION FORWARD ACTUALLY BUILDS, captured at the seam. Calling parseBodyShape and largerLimit here instead would pass just as happily if Forward stopped assigning their result, which is the whole thing under test.
- `if fwd.gotBody != tc.body {`: And the body still goes out unchanged: reading it is permitted, rewriting it is the one thing passthrough promises not to do.

### `captureAdmission`

captureAdmission swaps the admission seam for one that records what Forward built and then delegates, so the forward still happens.

### `TestForward_CarriesTheUnreadableFieldIntoTheGateRequest`

TestForward_CarriesTheUnreadableFieldIntoTheGateRequest closes the last link in the chain end to end: a body with an unreadable cost field goes through Forward, and the creditgate.Request that reaches the gate carries the reason that makes the request unboundable.

It captures the gate REQUEST rather than a refusal because building a live gate here would need a coordinator and a billing peer; the refusal that reason produces is covered in the creditgate truth-table suite (TestPassthroughUnboundableReasonRefusesACreditAuthorizedAdmission).

- `var clean creditgate.Request`: And a clean body carries no reason at all — a non-empty one would 422 healthy traffic.

### `captureGateRequest`

captureGateRequest swaps the admission seam for one that records the creditgate.Request Forward's admit() would have made.

### `TestUnreadableFieldReason`

TestUnreadableFieldReason keeps the empty name meaning "nothing wrong": a non-empty reason makes the request unboundable, so producing one for a body with no problem would 422 healthy traffic.

### `TestSafeToEvaluate`

TestSafeToEvaluate is the guard that stands between a nine-character body and three million bits of arithmetic.

`1e1000000` is inside big.Rat's own limit, so SetString would build 10^1000000 before IsInt64 could reject it — CPU and memory amplification on the request path, before admission, hitting DISABLED, SHADOW and unenrolled requests too. Length cannot catch it: nine characters. The EXPONENT is what has to be bounded, and 10^100 is already so far past int64 that nothing inside the bound could have been a usable limit this refuses.

- `{"1e100", true},`: at the bound: evaluated, then rejected for range
- `{"1e101", false},`: past it: refused without evaluating
- `{"1e1000000", false},`: nine characters, three million bits
- `{"11111111111111111111111111111111111111111111", false},`: The length cap still applies to the mantissa.

### `TestAnAbsurdExponentCostsNothing`

TestAnAbsurdExponentCostsNothing is the allocation half of the same property.

The guard is only worth having if it runs BEFORE the arithmetic, so this measures: a thousand passes over `1e1000000` must stay far below what a single 10^1000000 costs (roughly 400KB for the value alone, before the division).

- `const budget = 4 << 20`: 4MB over a thousand passes; one 10^1000000 is ~400KB

### `TestForward_ReservationExitFollowsTheTicket`

TestForward_ReservationExitFollowsTheTicket, pinned on the lattice itself rather than on the predicate alone.

The defect: on every "upstream reached, no usage recorded" exit — an upstream timeout, a broken upstream, a write failure with the client still connected — this defer finalized the usage-limit reservation at the ADMISSION ESTIMATE. For an admitted attempt those are exactly the paths AT-8 leaves to the fenced finalizer, and FinalizeReservationGroup touches only rows still `reserved`, so the finalizer's real figure was ignored forever. The reservation of an admitted attempt belongs to whichever settlement commits it; the producer finalizes the estimate only for a BYPASSED ticket, which no settlement will ever visit; and an upstream that was never reached is still a cancel in both modes.

A 502 from the fake with no usage report is the reach-without-usage exit; a forwarder error is the never-reached one. The recorder is nil, so nothing else can discharge the reservation and whatever the repo records is the defer's.

### `TestTheCapacityLimiterAssertionStillMatches`

TestTheCapacityLimiterAssertionStillMatches guards a trap the compiler cannot.

Forward reaches capacity reservation through an ANONYMOUS INTERFACE ASSERTION on fwd. If InferenceProvider's ReservePassthrough signature and that assertion drift apart, nothing fails to build: the assertion simply returns false, the branch is skipped, and every passthrough forward silently stops taking a capacity lease — no limits, no cooldown checks, no error.

This test fails the moment the two disagree.

### `TestUpstreamModelOfPrefersWhatTheProviderSaw`

- `if got := upstreamModelOf(Admission{ModelKey: "gpt-5", UpstreamModel: "openai/gpt-5-2026"}); got != "openai...`: A cooldown scoped by the CALLER's name after a rewrite would park a model the provider never refused, and leave the refused one running.
- `if got := upstreamModelOf(Admission{ModelKey: "gpt-5"}); got != "gpt-5" {`: No rewrite: the caller's string is what went out.

### `reservingForwarder`

reservingForwarder satisfies the capacity-limiter assertion in Forward and records the token reservation it was handed.

### `TestForward_SystemOneCapacityReservationIsBounded`

TestForward_SystemOneCapacityReservationIsBounded pins the second reservation site. The traffic guard learned to bound a System One body from its questions; the passthrough capacity reservation computed its own figure with the generic estimator, which returned -1 for the same body — so under a provider TPM policy every /v1/systemone was refused 422 one layer below the fix. Both layers now share one dispatch on the dialect path.

- `fwd = &reservingForwarder{fakeForwarder: fakeForwarder{status: http.StatusOK}, tokens: -99}`: The generic dialects keep the generic estimator: no max_tokens, unbounded.

### `TestForward_CommittedStreamFailureIsRecordedNotRendered`

A forward that failed after core had started the stream for a slow upstream has already answered the client (a 200 and an error event), so Forward records the failure like any other and returns no error for the caller to render: an envelope written now would land inside the stream.

### `TestForward_PassesTheStreamFlag`

The request's stream flag reaches the forwarder, which is what lets it start the stream early for a slow upstream.

### `TestUpstreamRequestID_FollowsWhatTheClientSaw`

The usage row keeps the request id the client saw. A stream core started early went out with the gateway's id, not the upstream's, so that is the one Claude Code logs and Insights joins on.

## providercost_cache_ttl_test.go

### `TestProviderCostUSD_OneHourCacheWrites`

TestProviderCostUSD_OneHourCacheWrites: the cost to serve prices 1h writes on the provider model's 1h line when it has one, and at the cache-creation rate when it does not.

- `if got.String() != "0.00375" {`: No 1h line: all 1000 writes at 3750 -> 0.00375.

## providercost_offerings_test.go

### `TestProviderCostIsTheServingOfferingsCostVersion`

TestProviderCostIsTheServingOfferingsCostVersion: with PRICE_SOURCE=offerings provider_cost_usd is rated at the serving offering's cost version, never at its sell price (which its Pricing holds by then) nor at provider_models.pricing.

### `TestShadowCostIsComparedNeverWritten`

TestShadowCostIsComparedNeverWritten: under PRICE_SOURCE=shadow the legacy price is what provider_cost_usd is rated at; the cost version is rated beside it and only counted.

## providercost_producers_test.go

### `offeringsRow`

offeringsRow is a row PRICE_SOURCE=offerings selected: its Pricing holds the sell price, its cost version differs, and its legacy price differs from both, so each figure below can only have come from one of them.

### `forwardAndRecord`

forwardAndRecord runs one forward through the producer (Forward) and the recorder (RecordUsage) on what the forward reported, and returns the gate request it admitted with and the usage row it wrote.

### `TestImagesForwardAdmitsAtTheSellPriceAndRecordsTheCostVersion`

TestImagesForwardAdmitsAtTheSellPriceAndRecordsTheCostVersion covers the Images API: the gate is handed the serving offering's sell price, and the row's provider_cost_usd is the reported image count at the cost version's per-image line, the token figures the upstream also reported being no price dimension of an image.

### `TestTextForwardWithProviderDataStaysOnTokens`

TestTextForwardWithProviderDataStaysOnTokens: a text request (chat, responses, messages) is admitted at the serving offering's sell price and its cost to serve is its tokens at the cost version, even when the provider's response carries a top-level `data` array the usage scanner counts as images.

- `` require.Equal(t, "0.014", row.ProviderCostUSD.String(), "tokens at the cost version, not the `data` entries") ``: 1000\*2000/1e9 + 1000\*12000/1e9 = 0.014; three `data` entries at the per-image line would have been 0.075.

### `TestShadowForwardComparesTheRecordedCost`

TestShadowForwardComparesTheRecordedCost: under PRICE_SOURCE=shadow the recorder writes the legacy cost to serve and counts it against the cost version; two unpriced sides, and a row whose usage was not reported, count unavailable, never a match.

### `TestTranscriptionForwardSellsAndCostsItsSecondsSeparately`

TestTranscriptionForwardSellsAndCostsItsSecondsSeparately covers a transcription: the unbilled row's estimate is the reported seconds at the SELL price, and provider_cost_usd the same seconds at the cost version, never one figure for both.

### `TestLegacyForwardKeepsOneFigureForSellAndCost`

TestLegacyForwardKeepsOneFigureForSellAndCost: under legacy (no Offering) the row's own price is both, as before offerings existed.

### `TestShadowForwardOfARemappedProducerCostsUnavailable`

TestShadowForwardOfARemappedProducerCostsUnavailable: the served offering was remapped and repriced after this replica cached it (ProducerChanged): the legacy cost is written as before, and the cost comparison is unavailable, never rated at the replacement's cost version.

## providercost_test.go

### `TestProviderCostUSD_ExactFromMicroPerThousand`

TestProviderCostUSD_ExactFromMicroPerThousand pins the arithmetic the cost-to-serve column is written with: integer micro-USD per thousand tokens times tokens, scaled once, never a float.

- `p := lines(`: $2 per million prompt = 2000 micro per thousand; $12 per million completion.
- `got, ok := RateUsage(billingceiling.DialectPassthrough, p, &inference.PassthroughUsage{PromptTokens: 87, Co...`: 87 prompt, 28 completion, 1000 cache-read tokens.

### `TestProviderCostUSD_UnpricedIsNotZero`

- `img := lines(domainmodel.PriceLine{Unit: domainmodel.PerImage, Amount: 40000})`: A model priced only per image is unpriced for a text passthrough.
- `got, ok := RateUsage(billingceiling.DialectPassthrough, lines(domainmodel.PriceLine{Unit: domainmodel.Per1K...`: Zero tokens against a real price list IS priced, at zero: the model has a price, this request just used nothing billable.

### `TestProviderCostUSD_ZeroLinesArePricedAtZero`

A zero-amount line, whatever its unit, prices the row at $0: "priced" means a line exists, so the coverage figure does not depend on which unit an operator chose to express a free model in.

### `TestProviderCostUSD_PartialUsagePricingIsUnknown`

Partial supplier prices must not inflate measured cost coverage.

## record_abandoned_test.go

### `abandoningForwarder`

abandoningForwarder answers like an upstream 529 that its caller asked to have handed back: nothing written, an AbandonedError.

### `TestForward_RecordsAnAbandonedAttemptOnlyWhenAsked`

ADR-0005 VM-6: a virtual model's abandoned attempt is recorded as the failed request it was, so its settlement releases the hold; BYOK's (RecordAbandoned unset) records nothing, as before.

## reject_metrics_test.go

### `refusingForwarder`

refusingForwarder is a capacity limiter that refuses every reservation.

### `TestForward_CapacityRefusalIsCountedAtTheCooldownStage`

A refusal from the provider capacity step is counted at stage=cooldown with the refusal's own code, which is what says whether the upstream's cooldown or the provider's concurrency limit refused. It is rendered with the same body as traffic-guard's, so it must not be counted there as well.

### `TestForward_AbandonedCapacityRefusalIsNotCounted`

A refusal handed back to an organization-key caller is served another way, so it is not a request that died.

## shadow_remap_pg_test.go

### `TestShadowForwardOfASameOfferingRemapCostsUnavailablePostgres`

TestShadowForwardOfASameOfferingRemapCostsUnavailablePostgres: the cost half, end to end from the repository read to the observation: a warm shadow replica has cached offering 1 (upstream x-one, cost v1). Another replica then remaps that same offering to x-one-v2 AND publishes a new sell and cost version in ONE committed transaction. The warm replica's next forward still goes to x-one at the legacy price, which is the cost written; the cost comparison is counted unavailable, never rated at the replacement's cost version.

- `cached, err := domainmodel.NewProviderModelService(models, catalogs).FindActiveByModelKey(ctx, catalog.Publ...`: The warm replica: its resolution cache, read before the remap.
- `var cost2 domainmodel.CostVersion`: Another replica: remap and reprice in ONE committed transaction.

## stage_metrics_test.go

### `forwardTimed`

forwardTimed runs Forward behind the admission clock, the way the /v1 engine does, and returns the stage sample deltas it produced.

### `TestForwardObservesAdmissionStages`

A forward that reaches the upstream closes guardrail_input and total once; with no gate wired there is no billing_dispatch step to time. A capacity refusal is timed as rejected and never reaches total.

## unknown_model_exempt_test.go

### `TestForward_RefusesARequestExemptedAsAnUnknownModel`

A request the model gate let skip traffic-guard must never reach an upstream. If the gate and a handler ever disagree about the model, the forward fails closed with the guard's 503 instead of serving it.
