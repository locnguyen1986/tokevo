# tokevo-services/services/core/internal/handlers/inference/realtime: tests

## call_pin_test.go

### `pinnedPM`

pinnedPM is a realtime offering with an id and a provider id, the kind a call records.

### `TestCalls_RecordTheOfferingAndProviderTheyWereCreatedOn`

TestCalls_RecordTheOfferingAndProviderTheyWereCreatedOn: the call record names the serving offering and provider.

### `TestHangup_UsesTheRecordedProviderWithoutALookup`

TestHangup_UsesTheRecordedProviderWithoutALookup: a call recorded on its offering is hung up through that offering's provider, read by id, even when a selection by model key (which reads prices under PRICE_SOURCE=offerings) fails.

### `TestSweep_HangsUpAPinnedCallWhoseOfferingStoppedServing`

TestSweep_HangsUpAPinnedCallWhoseOfferingStoppedServing: the offering the call was created on was paused; the sweep hangs the call up through its recorded provider, whatever a selection would answer.

### `TestHangup_AnOldRecordFindsItsProviderWithoutASelection`

TestHangup_AnOldRecordFindsItsProviderWithoutASelection: a call recorded before the offering ids were kept is hung up through CallProviderForModelKey, a lookup that reads no price, even when a selection by model key (which reads prices under shadow and offerings) fails.

### `TestReattach_UsesTheRecordedOfferingAtItsLegacyPriceInEveryMode`

TestReattach_UsesTheRecordedOfferingAtItsLegacyPriceInEveryMode: re-attaching a call resolves the offering it was created on, not what routing would select now (here another offering), and in every PRICE_SOURCE mode prices it at its own provider_models.pricing with no offering price read (D-6a2): an unreadable price store changes nothing. A re-attached offering that no longer serves (here paused) is still a hangup.

## exact_events_test.go

### `TestEventType_ReadsKeysAsTheProviderDoes`

The event core acts on is the one the provider reads: exact keys, the last occurrence of a duplicate, escapes decoded, nested keys ignored.

### `TestSession_ADisguisedResponseCreateIsMetered`

A response.create cannot hide behind a differently cased key: it is admitted, capped and settled like any other.

### `TestSession_AResponseCoreDidNotAdmitIsCancelled`

A response with no ticket could never be charged, so it is cancelled.

### `TestSession_ABillingOutageIsNotInsufficientQuota`

A billing outage is a server error, never a lack of credit.

### `TestHangup_AStoreErrorIsNotUnknownCall`

A store that cannot be read does not say the call is gone.

### `TestResolveModel_UsesTheSharedUpstreamModelID`

A row with no provider model id sends the bare id the provider knows.

### `TestSpeech_ABillingOutageIsNotAProviderFailure`

A billing outage during speech is a 503 before audio and a fixed SSE message after it; the internal error is never sent.

- `up.h.refuse = failAfter(1)`: the affordability probe passes
- `up.h.refuse = failAfter(2)`: and the first sentence

### `TestSpeech_InstructionsAreScreened`

Speech instructions reach the model, so the organization's policy screens them with the input.

## guardrail_test.go

### `TestGuardrailRefusal_HonoursAllowUnscreenedVoice`

A guardrail policy refuses Realtime unless its admin allowed unscreened voice; an organization without a policy is never refused.

## legacy_pricing_test.go

Decision D-6a2: realtime sessions and calls, their re-attachment and input transcription, and speech (which runs on a realtime session) stay on legacy pricing in every PRICE_SOURCE mode until realtime's own cutover. Under offerings the catalog admin mirror keeps provider_models.pricing at each offering's current sell price, and that column is what realtime admits, charges and records as its cost.

### `countingPrices`

countingPrices is an offering price store that would answer with prices unlike the rows' own, counting every read: realtime must read none.

### `TestSession_RealtimeIsPricedFromTheLegacyPathInEveryMode`

TestSession_RealtimeIsPricedFromTheLegacyPathInEveryMode: under PRICE_SOURCE=offerings and shadow, every admission of a realtime session (the probe, each turn, a transcribed item) is asked at the row's provider_models.pricing with no offering prices, settles on a row that carries none, and no offering price is ever read, even when another replica publishes a sell version mid-session. Under shadow each admission is counted realtime_legacy, never a match.

- `prices.mu.Lock()`: Another replica publishes a new sell price: realtime does not read it.

### `TestRealtimeCostToServeIsTheLegacyPrice`

TestRealtimeCostToServeIsTheLegacyPrice: a realtime turn's usage row records its estimate and its cost to serve at provider_models.pricing under PRICE_SOURCE=offerings, as under legacy (D-6a2).

## session_test.go

### `fakeOpenAI`

fakeOpenAI is the slice of the OpenAI Realtime GA protocol the relay acts on, with the behaviour verified live on 2026-11-02: session.created first, session.updated per update, response.created + response.done (with usage) per response.create, and input_audio_buffer.committed + a duration-billed transcription per commit.

### `fakeOpenAI.callSession`

callSession is the session OpenAI was sent when a call was created.

### `fakeOpenAI.callScript`

callScript, when set, replaces what a call's control channel sends after attaching.

### `fakeOpenAI.hungUp`

hungUp are the call ids hung up.

### `fakeOpenAI.attaches`

attaches counts control-channel attaches. dropFirst closes the first one after its script; goneAfterDrop answers 404 to any later one, as OpenAI does for a call that has ended (verified live 2026-11-03).

### `fakeOpenAI.dropEvery`

dropEvery makes each of the first dropEvery+1 attaches drop after its script, as dropFirst does for the first.

### `fakeOpenAI.spoken`

spoken are the texts speech turns asked to read; speak, when set, answers what the model said for (model, text), else the text itself.

### `fakeOpenAI.attachStatus`

attachStatus answers an attach (by number) with this HTTP status.

### `fakeOpenAI.h`

h is the Handler under test.

### `fakeOpenAI.ServeHTTP`

- `f.mu.Lock()`: A call's control channel: no session.created on attach, and the browser starts the next turn on its own a little later.
- `if a, ok := s["audio"].(map[string]any); ok {`: An input rate OpenAI does not decode is refused, and the session keeps decoding at 24 kHz.
- `text := ""`: An out-of-band speech turn: read the \<read> text aloud.

### `callDone`

callDone is a browser turn's response.done on a call's control channel.

### `fakeResolver.fail`

fail answers every lookup with a database error.

### `fakeResolver.inactive`

inactive are found only when inactive models are asked for.

### `fakeResolver.byID`

byID are the offerings ProviderModelByID reads, whatever fail says: a read by id is no selection and no price lookup.

### `fakeResolver.CallProviderForModelKey`

CallProviderForModelKey finds inactive models too. Like the production lookup it reads no price: neither fail (a failed selection) nor the installed price source affects it.

### `fakeResolver.SelectProviderModelAtLegacyPrices`

SelectProviderModelAtLegacyPrices returns the row as stored: like the production selection it reads no offering price in any mode.

### `settled.upstreamRequestID`

upstreamRequestID is the HTTP request id the client saw.

### `harness`

harness is a realtime Handler in front of fakeOpenAI, behind a gin route that authenticates the way core's chain does.

### `harnessWith`

- `c.Set("X-Request-Id", "req_http_1")`: what middleware.RequestID stamps

### `TestSession_AppliesControlsAndSettlesEachTurn`

- `require.Equal(t, "Bearer sk-provider", up.header.Get("Authorization"))`: The provider key reached upstream; the session opened on the provider's model id.
- `created := readEvent(t, conn)`: The client's first event is session.created, showing automatic responses as the client's own default, while upstream was told none.
- `write(t, conn, map[string]any{"type": "session.update", "session": map[string]any{"type": "realtime", "mode...`: A client update keeps the session's model, the cap, and core's VAD control.
- `write(t, conn, map[string]any{"type": "response.create", "response": map[string]any{"max_output_tokens": 50...`: A client response.create is capped and settled from its response.done.
- `write(t, conn, map[string]any{"type": "input_audio_buffer.append", "audio": strings.Repeat("A", 64000)})`: A committed item: its transcription settles on the transcription model, and the automatic response the client asked for is started by core.
- `require.Len(t, ids, 3)`: One upgrade request, three rows: each needs its own request id, or an unpartitioned token_usage keeps only the first.

### `TestCalls_CreatesTheCallWithControlsAndSettlesFromTheControlChannel`

- `eventually(t, func() bool { return len(settlements()) == 1 })`: The browser's own turn, seen only on the control channel, is admitted late and settled once.

### `TestCalls_MetersInputTranscriptionOnTheCallsTranscriptionModel`

A call created with input transcription meters each transcribed item on the transcription model, bounded by the time the audio could have taken to arrive (WebRTC media core never sees).

### `TestCalls_TracksTheBrowsersTranscriptionModel`

A transcription model the browser turns on over its data channel is metered when it is a priced catalog model and turned off when it is not.

### `TestCalls_HandingOverDoesNotCancelTheAnswerInFlight`

A replica draining hands a call over: the answer the user is hearing is not cancelled, and it is settled from its own response.done.

### `TestSession_ClaimsLetOneReplicaMeterEachEvent`

While a call is handed over both replicas' control channels see the same events; the claim lets exactly one admit each response and commit.

### `TestTicket_SettlementWaitsForADispatchInFlight`

A settlement that arrives while Dispatch is still doing its bookkeeping waits for it instead of abandoning a turn the provider served.

### `TestSweep_HangsUpACallWhoseModelIsNoLongerServed`

An unowned call whose model is no longer served is hung up, not forgotten while it runs on unmetered at the provider.

### `TestSession_AClientRateCannotShrinkTheTranscriptionBound`

A client naming an input rate cannot shrink the seconds its audio is admitted for: the bound uses the rate upstream decodes at.

- `write(t, conn, map[string]any{"type": "session.update", "session": map[string]any{"type": "realtime",`: Upstream refuses this rate: no session.updated reports it.
- `write(t, conn, map[string]any{"type": "input_audio_buffer.append", "audio": strings.Repeat("A", 320000)})`: Five seconds of 24 kHz 16-bit PCM, base64: 240000 bytes.

### `TestCalls_ARefusedTurnHangsUpTheCall`

A call whose next turn billing refuses is hung up, or the browser would go on being served with nothing metered.

- `if admissions++; admissions > 1 {`: the connect-time probe passes

### `TestCalls_ADroppedControlChannelIsAttachedAgain`

A control channel that drops is attached again: the call outlives its sideband, and the second channel goes on metering it.

### `TestCalls_AnEndedCallIsForgottenWhenItsChannelDrops`

A dropped channel whose call has ended is answered 404 on re-attach: the call is hung up (a no-op at the provider) and forgotten.

### `TestSweep_ATransientLookupErrorDoesNotHangUp`

A lookup that fails is not an answer: the sweeper leaves the call for a later sweep instead of hanging up a call that may well be servable.

### `TestHangup_EndsACallWhoseModelIsNoLongerServed`

The caller can end a call whose model was deactivated mid-call.

### `TestLease_AnEndedAttachCannotReleaseItsSuccessorsLease`

Each attach holds the lease under its own token, so a control channel that ended cannot release the lease of the attach that followed it on the same replica (seen live: the sweeper adopted a dropped call during the re-attach pause, the dropped channel's deferred release freed that lease, and the next sweep attached a second channel).

### `TestCalls_ReattachingAndSweepingNeverDoubleAttach`

While a dropped channel re-attaches, sweeps racing it never put a second control channel on the call.

### `TestCalls_ATurnInFlightAcrossADropSettlesFromTheNewChannel`

A turn in flight when the control channel drops keeps its ticket: the re-attached channel delivers its response.done, which settles it with its real usage, once.

- `return`: the channel drops here

### `TestCalls_ATransientAttachFailureIsRetriedNotHungUp`

An attach that fails for any reason but "no such call" is retried, and the call is never hung up for it.

### `TestCalls_ReattachFailuresAreCountedInARow`

maxReattach bounds failures in a row: a call whose channel has dropped and come back more times than that still survives its next failed attach.

- `up.dropEvery = drops`: the first drops+1 attaches each drop

### `TestCalls_ATurnStartedInTheReattachGapIsStillMetered`

A browser turn that starts while the control channel is being re-attached has its response.created reach no channel; its response.done on the new channel admits and settles it, once.

- `send(callDone("resp_gap"))`: a duplicate is not settled twice

### `TestCalls_ACarriedTurnTheNewChannelNeverReportsIsReleased`

A turn carried over a re-attach whose response.done went to no channel is released after carriedWait, not held until the call ends.

### `TestCalls_ACarriedTurnReportingAfterItsReleaseIsStillBilled`

A carried turn released unreported that does report later — a long turn — is settled from its usage rather than lost.

### `TestSession_AReleasedTurnIsBilledByTheReplicaThatSeesItReport`

A turn one replica settled unreported (its channel was lost, or it gave up re-attaching) that reports on another replica's channel is billed there, once.

- `a.drain(ctx, false, false)`: a gives the call up before the turn reports

### `TestSession_AReportDuringItsOwnReleaseIsBilledOnce`

A report that arrives while its turn is being released on this replica (between the ticket leaving the maps and the release mark being written) is billed here, and the mark is then not written, so no replica bills it again.

- `s.mu.Lock()`: Take the ticket out as drain does, then let the report land before settleReleased runs.

### `TestCalls_ABrowserTurnIsAdmittedAtItsOwnOutputLimit`

A browser's response.create goes straight to the provider, so a turn it starts with a larger max_output_tokens (or "inf") than core's cap is admitted at that figure, up to the model's limit — not at core's cap.

- `require.EqualValues(t, 3000+outputSlack, admitted[1])`: admitted[0] is the connect-time probe at core's cap (1000, + slack).

### `TestCap_CallersWithoutAnOrganizationDoNotShareOneBucket`

Callers without an organization each have their own cap rather than all sharing one.

### `TestCallSlots_ConcurrentOffersCannotExceedTheCap`

Offers racing on any number of replicas cannot all pass the cap: each takes a slot with one SetNX.

### `TestCallSlots_AStoreErrorPlacesNoCall`

A store that cannot say whether a slot is free places no call: it could not be recorded, so it could not be metered.

### `TestSession_AudioLeftAfterAVADCommitCountsForTheNextItem`

A VAD commit can leave audio after its end in the buffer: the next item is bounded from the VAD's audio_end_ms, not from the moment of the commit.

- `s.audioTotal = 10`: one long append holding several utterances
- `require.Equal(t, []int64{11, 8}, admitted)`: Each bound runs from the previous commit point to the end of the audio appended: 0-10 s, then 3-10 s.

### `TestEphemeral_ASecretWithoutTheGatewayMarkIsRefused`

A client secret that reaches core without the gateway's tkrt_ mark (from inside the network) is used up and refused, so it never opens a session without its single-use, model-bound record; an ordinary credential passes.

### `TestClaim_AStoreErrorClaimsOnlyOnTheChannelNotHandingOver`

With the store unreachable, a channel handing its call over claims nothing (the other channel sees the same events), and a lone channel still meters.

## speech_test.go

### `TestSpeech_ReadsEachSentenceAndAnswersAWAV`

Each sentence is one metered out-of-band turn, wrapped in \<read> tags, and a WAV holds every sentence's audio in order.

- `require.Len(t, ids, 2, "every turn's row has its own request id")`: token_usage keeps request_id unique until it is partitioned: turns sharing the HTTP request's id would leave one row for the request.

### `TestSpeech_RetriesASentenceThatWasNotReadBack`

A sentence answered instead of read is billed, retried, and only the verified read-back is heard.

### `TestSpeech_FallsBackThenGivesUp`

A sentence no attempt reads back verbatim fails the request (502), after 1 + retries attempts on the default model and one on the fallback.

- `return text`: the fallback reads it
- `require.Len(t, strings.Split(resp.Header.Get("X-Tokevo-Execution-Id"), ","), 3)`: The refused request still names its billed attempts: two on the default model, one on the fallback.

### `TestSpeech_StreamsServerSentEvents`

stream_format=sse answers OpenAI's speech events, ending with the usage.

- `require.Len(t, strings.Split(resp.Header.Get("X-Tokevo-Execution-Id"), ","), 1)`: The header left with the first sentence; the closing event names all.

### `TestSpeech_AnUnaffordableRequestIsRefusedUpFront`

An organization that cannot afford the whole request is refused 402 before any audio, rather than part-way through it.

### `TestSettings_ReadLiveAndClamped`

The settings are read from the runtime snapshot per request, inside the console's bounds, so a change applies without a restart.

## speech_text_test.go

### `TestSplitSentences`

- `require.Equal(t, []string{"今日は晴れです。", "明日は雨ですか？", "はい。"}, splitSentences("今日は晴れです。明日は雨ですか？はい。"))`: Full-width stops end a sentence with no space after them.
- `unbroken := "a" + strings.Repeat("東京都", 200)`: A long run with no space is cut on a character boundary, never inside one: every piece stays valid UTF-8 and nothing is lost.

### `TestReadBack`

The transcripts below are what the Realtime models said in a live check: spoken forms of numbers, contacts and abbreviations are read-backs; answers and replies are not.

- `{"東京の天気は明日晴れるでしょう。", "東京の天気は明日晴れるでしょう。", true},`: Unspaced scripts compare letters: a reading passes, an answer or a reading with an answer appended does not.
- `{"What is the capital of France?",`: Read back, then answered.

## usage_test.go

### `TestUsageSources_MatchThePreviewsVoiceRows`

The rows whose token columns sum every class are the ones the price preview leaves out as voice rows; a transcribed item is billed by the second and stays in.

### `TestParseTurnUsage_SplitsTheDisjointClasses`

- `require.Equal(t, turnUsage{TextInput: 70, TextCached: 50, AudioInput: 45, AudioCached: 15, ImageInput: 15, ...`: Cached is a subset of each modality's input; reasoning is part of text output.
