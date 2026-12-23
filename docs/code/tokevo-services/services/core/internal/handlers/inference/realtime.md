# tokevo-services/services/core/internal/handlers/inference/realtime

## calls.go

WebRTC: the browser's media goes to OpenAI directly; core creates the call with the provider's key and holds its control channel (wss://…/realtime?call_id=), where every turn's response.done arrives whoever started the turn (verified live, 2026-11-02).

One replica settles a call at a time. Two control channels on one call both receive every response.done (verified live), so settling from both would charge each turn twice; the owner holds a lease in the shared store and renews it while its channel is open. The call survives a lost control channel and a new one can attach (verified live), so when an owner dies its lease lapses and another replica's sweeper re-attaches. A call nobody can re-attach is hung up, so no call runs unmetered.

### `releasedClaim`

releasedClaim marks a claimed generation settled unreported.

### `callRecord`

callRecord is what any replica needs to settle a call it did not create.

### `callRecord.Meta`

Meta is the usage attribution collected from the creating request.

### `callRecord.Transcription`

Transcription is the catalog key of the input transcription model the call was created with, if any.

### `callRecord.Slot`

Slot is the cap slot the call holds (reserveCallSlot), freed when the call is forgotten.

### `callRecord.ProviderModelID`

ProviderModelID and ProviderID are the offering and provider the call was created on. Hangup and re-attachment use them, never a fresh selection: the call lives on that provider whatever routing would pick now, and ending it never depends on a price lookup. Zero on a record written before they existed, which keeps the old resolution by model key.

### `Handler.Calls`

- `_ = h.hangup(context.WithoutCancel(c.Request.Context()), model, callID)`: A call core cannot record is a call core cannot meter.

### `Handler.Hangup`

- `log.Error().Err(err).Str("call", callID).Msg("[realtime] could not read the call to hang it up")`: The call may still be live: "no such call" would end the caller's attempts to hang it up.
- `provider, err := h.callProvider(c.Request.Context(), rec)`: The call's own provider, even when its model is no longer served: the caller can always end their call.

### `readOffer`

readOffer reads the SDP offer, and the session config when the offer came as OpenAI's multipart form.

### `Handler.createCall`

createCall posts the offer upstream with the provider's key. The session sent upstream carries core's controls (output cap, no automatic responses). It answers the catalog key of the call's input transcription model too, "" for none.

### `Handler.hangupUnservable`

hangupUnservable hangs up a call whose model no longer resolves for serving (disabled, unpriced, provider gone), through the provider it was created on if that still exists.

### `Handler.callProvider`

callProvider is the provider a call was created on: the one its record names, read by id with no selection and no price lookup, so ending a call never depends on what routing or the price source would pick now. A record from before the ids were kept resolves its model key's provider by the legacy selection, again with no price read, in every PRICE_SOURCE mode (CallProviderForModelKey).

- `return nil, fmt.Errorf("realtime: call %s's offering %d is on provider %d, not %d", rec.CallID, rec.Provide...`: The offering moved to another provider (it cannot: provider_id is fixed); refuse rather than hang up on the wrong one.

### `Handler.resolveCallModel`

resolveCallModel is the model a call re-attaches with: the offering it was created on, read by id at its own provider_models.pricing (realtime is legacy-priced in every PRICE_SOURCE mode, D-6a2; no price source is read), or, for a record from before the ids were kept, the model key resolved as it always was (resolveModel). status and problem are resolveModel's: a status below 500 means the offering no longer serves (the caller hangs the call up), 500 a failed read to retry.

### `Handler.loadCall`

loadCall is the call's record; found is false when there is none, and err is set when the store could not say.

### `Handler.reserveCallSlot`

reserveCallSlot takes one of the cap's slots for a new call — one SetNX per slot key, so offers racing on any number of replicas cannot all pass. It answers the slot's key ("" with no cap), whether one was free, and an error when the store cannot say: then no call is placed, since one core cannot record is one it cannot meter.

### `capKey`

capKey is whose cap a caller counts against: its organization's, or, for a caller with none, its own — callers without an organization do not share one bucket.

### `replayHeader`

replayHeader keeps the request headers the usage row is attributed from, for a replica that settles the call without the original request.

### `requestFor`

requestFor rebuilds the request context a call's billing reads (the verified principal and the attribution headers) from its record.

### `Handler.runCall`

runCall holds a call's control channel while this replica owns its lease. holder is this attach's lease token: unique per attach, so a channel that has ended cannot release (or renew) the lease of the one that followed it, on this replica or another.

runCall holds the call's control channel while it holds the lease. A channel that drops is attached again here, with the same session, so the turns in flight keep their tickets and settle from the response.done the new channel delivers; the call itself outlives its sideband.

- `s.start = rec.Started`: Audio buffered before this replica attached is bounded by the call's age, not by the attach time.
- `won, err := h.store.Swap(ctx, claimKey(kind, id), releasedClaim, h.owner, claimTTL)`: One atomic swap from the release mark: a live claim is never touched, and two replicas seeing the same late report cannot both take it.
- `for attempt := 0; ; attempt++ {`: attempt counts the attaches since the last one that succeeded, so maxReattach bounds failures in a row, not the drops of a long call.
- `time.Sleep(reattachPause)`: a channel that keeps dropping must not spin
- `s.drain(ctx, false, false)`: The provider has no such call: it ended. Nothing more will report; forget it.
- `log.Warn().Err(err).Str("call", rec.CallID).Int("attempt", attempt).Msg("[realtime] control channel could n...`: A blip, a 5xx, a timeout: not an answer. Retry here a few times, then leave the call to a sweep; it is never hung up for a failure of ours.
- `continue`: attempt becomes 1: pause, then attach again
- `_ = h.store.Release(ctx, key, holder)`: Replica drain or lost lease: let another replica attach now, and let the answer the user is hearing finish — the responses in flight are this replica's to settle, not to cancel.

### `maxReattach`

maxReattach is how many times a dropped control channel is attached again in a row before the call is left to a sweep.

### `Handler.attached`

attached relays one control channel until the call ends, the channel drops, or the call is handed over.

- `if ev.Type == "session.updated" {`: The browser's session.update can turn automatic responses back on or lift the output cap; core puts its controls back whenever upstream shows they are gone.
- `outcome = callEnded`: Billing will not admit another turn: the call ends, or the browser would go on being served unmetered.
- `s.closing.Store(true)`: Handed over: the reader keeps settling while the session drains, and ends when runCall closes the channel.

### `Handler.claimFor`

claimFor is a call session's claim: SetNX on the generation's key. When the store cannot say who holds it, two channels see the same events only while one of them is handing the call over; that one (closing) leaves it to the other, so a turn is not billed twice, and a lone channel still meters it rather than leave it unmetered.

### `Handler.endCall`

endCall hangs a call up and forgets it. The record goes only once the hangup succeeded (the provider answering 404 for a call already gone counts); otherwise it stays for a sweep to retry, and expires with the call.

### `restoreControls`

restoreControls answers the session.update that puts core's controls back on a session a browser changed (automatic responses on, or an output cap above core's), keeping the browser's own VAD settings; nil when the session already carries them.

### `Handler.Sweep`

Sweep re-attaches calls whose owner's lease lapsed. It runs on every replica until ctx ends.

### `Handler.adopt`

adopt takes a call no replica holds and runs its control channel here.

- `if status < http.StatusInternalServerError {`: A failed lookup is not an answer: a later sweep retries.
- `if h.hangupUnservable(ctx, rec) {`: The model is no longer served, and the call is still live at the provider with no replica able to meter it: hang it up. Its record stays until that succeeds, and expires with the call.

## connect.go

### `Handler.Connect`

- `tm, found := h.transcriptionDefault(c.Request.Context())`: A transcription session bills only its transcribed items; it is probed for one item on the model it would most likely use.
- `ctx := context.WithoutCancel(c.Request.Context())`: The session outlives the HTTP request's own lifecycle once upgraded; it is bound to the client socket, the drain signal and its limits.
- `frame := mustJSON(map[string]any{"type": "session.update", "session": json.RawMessage(binding.Session)})`: The session the client secret was minted with is applied as the first client update, under the same controls.
- `InsecureSkipVerify: true,`: token auth, no cookies: an Origin check protects nothing here
- `_ = created`: The client's first event is session.created with the session as it stands after core's controls, shown with the client's own choices.

### `Handler.transcriptionDefault`

transcriptionDefault is the first priced transcription model: a transcription-only session dials its provider (an OpenAI-shaped provider by construction) before the client names a model, and is probed on it.

### `transcriptionDefaults`

transcriptionDefaults are tried, in order, to find the provider of a transcription-only session.

### `Handler.relay`

relay runs both directions until either side ends the session, then drains.

### `Handler.keepalive`

keepalive pings the client so an idle edge does not cut a quiet session.

### `clientSecretRequest`

clientSecretRequest is OpenAI's POST /v1/realtime/client_secrets body.

## events.go

Event helpers. Frames are relayed as the bytes they arrived as; only the few events core acts on are decoded, and only those core must change (session.update, response.create) are re-encoded.

### `envelope`

envelope is the part of every event core reads.

### `eventType`

eventType reads the keys exactly, the last occurrence winning, as the provider reads the same bytes: decoding into the struct would also take `Type` for `type`, and let one frame be two different events.

### `errorEvent`

errorEvent is an OpenAI realtime `error` server event.

### `object`

object is a decoded JSON object that is re-encoded with every key it arrived with, so a field core does not know about is never dropped.

### `object.ensureChild`

ensureChild returns o[key] as an object, creating it when absent.

### `capTokens`

capTokens reads a max_output_tokens value: a number, or "inf" / absent, which mean unbounded. It answers the value to send: the smaller of the caller's and cap.

### `audioBytes`

audioBytes is how many bytes of audio a base64 payload carries.

### `bytesPerSecond`

bytesPerSecond is the input format's rate: 16-bit PCM at its sample rate, or 8 kHz G.711 (one byte a sample). A PCM rate above 24 kHz, the only one OpenAI decodes, is taken as 24 kHz: a larger figure would only shorten the bound.

## handler.go

Package realtime serves the OpenAI Realtime API: sessions over WebSocket (GET /v1/realtime), ephemeral client secrets for browsers (POST /v1/realtime/client_secrets) and WebRTC calls (POST /v1/realtime/calls, …/hangup).

Core terminates every session. A WebSocket session is relayed frame by frame between the client and the provider; a WebRTC call's media flows between the browser and the provider while core holds the call's control channel. Either way core reads every turn's response.done and every transcribed item's usage, and each is its own billing attempt: admitted before it starts (core turns automatic responses off upstream and creates them itself), settled from its own usage, never re-settled at session end.

Frames are OpenAI's GA events, relayed as sent, with the controls core must apply: the session keeps the model it was opened for, every response is capped at the configured output bound, automatic responses are core's to start, and a transcription model must be a priced catalog model.

### `EphemeralHeader`

EphemeralHeader is set by the gateway, and only by the gateway, on a request it authenticated with a Tokevo ephemeral token (tkrt_…) rather than a credential auth resolved. The gateway strips any client-supplied copy. Core then requires the token's record: single use, bound to a model.

### `TokenPrefix`

TokenPrefix marks a Tokevo ephemeral realtime token.

### `handshakeTimeout`

handshakeTimeout bounds the upstream dial and its first event.

### `resolver.SelectProviderModelAtLegacyPrices`

SelectProviderModelAtLegacyPrices selects as PRICE_SOURCE=legacy does, at provider_models.pricing, in every mode: realtime stays on legacy pricing until its own cutover (decision D-6a2).

### `resolver.CallProviderForModelKey`

CallProviderForModelKey finds the provider of a call recorded before the offering ids were kept, its model perhaps no longer served, with no price read in any PRICE_SOURCE mode, so the call can still be hung up.

### `resolver.ProviderModelByID`

ProviderModelByID reads the offering a call was created on, and its provider, whatever their state, with no selection and no price read.

### `Handler`

Handler serves the realtime routes.

### `Handler.perOrg`

- `perOrg   map[string]int`: capKey -> this replica's open sessions

### `Handler.observe`

observe, when set, sees every settlement (tests).

### `Handler.refuse`

refuse, when set, is asked before every admission and may refuse it (tests).

### `unlimitedAtFloor`

unlimitedAtFloor are the audio settings whose floor (0) means no limit, and unlimitedFallback what a value below that floor runs with.

### `clampWarned`

clampWarned remembers the out-of-range values already logged: settings are read per request, and one warning per value is enough.

### `defaultSettings`

defaultSettings are what an unconfigured handler (tests) runs with.

### `settingsFrom`

settingsFrom reads the audio settings out of cfg, each kept inside the range the platform console accepts (adminconfig.AudioIntBounds), so a value edited out of band never runs unbounded: it is held at the nearer bound, which keeps the operator's intent (a large per-org cap stays large), and logged once.

- `if v < b.Min && unlimitedAtFloor[key] {`: Where the floor means "no limit" (a per-org cap of 0), a value below it is a mistake, and must not lift the limit: it takes the default instead.

### `Handler.conf`

conf is the handler's settings now: the runtime snapshot, so a change in the platform console applies without a restart (a session keeps the limits it opened with). Tests set h.cfg and leave live nil.

### `NewHandler`

NewHandler is the DI constructor.

### `Handler.Drain`

Drain closes every WebSocket session and stops settling this replica's WebRTC calls (another replica re-attaches them). Called once at shutdown.

### `Handler.resolveModel`

resolveModel resolves a catalog model a realtime session or call may be opened for: active, priced for realtime turns, on an OpenAI-shaped provider. problem is the client-facing reason it is not. It is selected and priced as PRICE_SOURCE=legacy does, in every mode (D-6a2): the row carries provider_models.pricing and no offering prices.

### `pricedFor`

pricedFor reports whether the catalog row carries the lines dialect needs.

### `Handler.sameModel`

sameModel reports whether name (as a caller spells it, perhaps an alias) is the catalog model key a token was bound to.

### `Handler.guardrailRefusal`

guardrailRefusal answers whether a guardrail policy applies to the caller's key and does not allow unscreened voice. Audio cannot be screened before it is sent, so a voice session would bypass the policy entirely; it is refused unless the policy's admin turned on allow_unscreened_voice.

### `Handler.newMeter`

newMeter binds the session's billing to the request that opened it.

### `Handler.probe`

probe admits one turn and hands it straight back: the connect-time answer to "can this organization afford a turn at all", without holding credit for a turn that may never come.

### `probeSeconds`

probeSeconds is the item a transcription session's probe admits: about one spoken turn.

### `Handler.probeTranscription`

probeTranscription is probe for a transcription-only session: one item of probeSeconds on model, admitted and abandoned, so an organization that cannot afford it is refused before the upgrade.

### `Handler.enter`

enter counts a session against its cap (capKey).

### `tokenBinding`

tokenBinding is what a Tokevo ephemeral token is bound to.

### `Handler.consumeEphemeral`

consumeEphemeral redeems the token the gateway authenticated this request with, once. ok is false (and the response written) when the request carried the gateway's ephemeral marker and no live record.

- `if ar, ok := contract.AuthorizedRequestFromContext(c); ok && ar.DelegatedToken != "" {`: Not marked by the gateway's tkrt_ path. A client secret is a delegation token, so one that reached core any other way (from inside the network) would otherwise open a session with no single-use or model binding: if this credential is a registered client secret, it is used up and refused.

### `jwtExpiry`

jwtExpiry reads a JWT's exp without verifying it (the gateway already did).

### `wsURL`

wsURL turns the provider's HTTP base into the realtime WebSocket URL.

### `upstreamRefusal`

upstreamRefusal is OpenAI's first event when it is an error: OpenAI completes the upgrade even for a bad key or model and reports the refusal as an event (verified live), so core reads it before upgrading its client.

### `Handler.dial`

dial opens the upstream socket, without compression (frames must stay readable) and without OpenAI-Beta (OpenAI refuses the GA socket that carries it), and returns it with its first event, which must be session.created.

### `Handler.open`

open dials the upstream socket without reading anything from it. A WebRTC call's control channel (?call_id=) sends no session.created on attach: its first event is whatever the call does next, which may be minutes away, and it must reach the session, not be read as a handshake.

### `session.handshake`

handshake sends core's initial session.update and waits for its session.updated, which answers the session object to show the client.

### `noteUnknown`

noteUnknown records an unknown-model miss the way the other dialects do.

## meter.go

### `sourceTurn`

Usage row sources. A realtime turn and a transcribed item are distinct from a text forward ("passthrough") so analytics can tell them apart.

### `outputSlack`

outputSlack is added to the session's output cap when a turn is priced: OpenAI stops a response a few tokens past max_output_tokens (a cap of 25 produced 28, verified live 2026-11-02), and a settlement above its ceiling trips the AZ-29 breaker for every caller of the model.

### `fallbackInputBound`

fallbackInputBound bounds a turn's input when the catalog declares no context length: realtime models truncate their context to the window, so a declared window is the true bound, and without one this is.

### `pricedModel`

pricedModel is a catalog model resolved for one session: the catalog id usage is recorded under, the provider's own id, and the rows.

### `pricedModel.contextBound`

contextBound is the most input tokens one turn can carry.

### `pricedModel.outputCap`

outputCap is the max_output_tokens core puts on every response: the configured cap, lowered so that cap plus slack stays within the catalog's own output limit when it declares one.

### `meter`

meter admits and settles the generations of one session. c is the request the session was opened by (or, for a re-attached WebRTC call, one rebuilt from the stored identity): the credit gate reads the verified principal from it.

### `meter.observe`

observe, when set, sees every settlement (tests).

### `meter.meta`

meta, when set, is the attribution the usage rows carry (API key, agent, client, tags) as collected from the request that opened the session; a re-attached WebRTC call has no such request of its own.

### `ticket`

ticket is one admitted generation.

### `ticket.dispatching`

dispatching is closed when the gate's Dispatch returns; dispatched is its result, written before the close. The upstream reader can see the turn's response.done while Dispatch is still doing its bookkeeping after the write, so a settlement waits for it rather than read a flag that is not set yet and abandon a turn the provider served.

### `dispatchWait`

dispatchWait bounds how long a settlement waits for its Dispatch.

### `ticket.awaitDispatch`

awaitDispatch answers whether the turn went out, waiting for a Dispatch in flight; false when none began.

### `meter.openTurn`

openTurn admits one turn of model, bounded by its context window and outputCap (+ slack). A refusal is the gate's error, rendered by the caller.

### `meter.openBoundedTurn`

openBoundedTurn is openTurn for a turn whose input is known to be at most input tokens (a speech sentence sent out of band), recorded as source.

### `meter.openTranscription`

openTranscription admits one transcribed input item of at most seconds seconds on the transcription model.

### `observeRealtimeLegacy`

observeRealtimeLegacy counts a realtime admission under PRICE_SOURCE=shadow as realtime_legacy (stage hold): realtime is priced from provider_models.pricing in every mode until its own cutover (decision D-6a2), so shadow compares nothing for it and never counts it a match. Outside shadow it counts nothing.

### `ticket.dispatch`

dispatch runs send as the turn's provider call (saga S5-S7). For a turn core starts, send writes response.create upstream; for one the browser started over WebRTC it does nothing, the call already went out.

### `settledUsage`

settledUsage is what one generation reported.

### `ticket.settle`

settle writes the generation's usage row and resolves its attempt. Called once per ticket; a second call does nothing.

- `group := tk.t.ReservationGroupID()`: A bypassed ticket whose row was not written: this is the only place left to discharge its usage-limit reservation.

### `ticket.abandon`

abandon hands back a generation that never started.

### `ticket.claimDone`

claimDone marks the ticket resolved; false when it already was.

### `ticket.event`

event is the usage row the settlement writes. The token columns carry the whole turn (text plus audio plus image); the money is rated per class.

- `if cost, ok := rateLines(tk.model.providerModel, u); ok {`: The catalog estimate prices text tokens only, so an unbilled row carries its own rated cost; a billed one is overwritten by the settlement's charge. The cost to serve is the same legacy lines in every PRICE_SOURCE mode: realtime stays on legacy pricing (D-6a2).
- `turnID := uuid.NewString()`: Every turn of a session, call or speech request runs under one HTTP request id, and an unpartitioned token_usage keeps request_id unique (the schema widens it only when it partitions the table), so a second turn under the shared id was dropped as a replay. Each row is keyed by its own turn instead; the session id below still groups them, and the HTTP request id the client saw is kept as the upstream request id, as passthrough keeps it, so a row still joins the gateway's logs.
- `e.ClientSessionID = &tk.m.sessionID`: The attribution carries the session id a client put in its own body; a realtime session's id groups its turns instead.

### `rateLines`

rateLines prices reported usage at the provider model's lines, with the fallbacks the charge itself uses.

### `outcomeOf`

outcomeOf classifies a response.done status.

## route.go

### `Route`

Route registers the realtime routes.

### `NewRoute`

NewRoute is the DI constructor.

### `Route.Handler`

Handler exposes the handler for the runtime's drain and sweep hooks.

### `Route.RegisterRouter`

RegisterRouter registers the realtime routes. AuthzAuthOnly + ScopeNone, as for the other inference dialects; the gateway's inference key class covers /v1/realtime.

- `audio := contract.NewRegistrar(router.Group("/audio"), nil, contract.ServiceCore, nil)`: Speech is read by a Realtime model, so it is served here; the gateway's /v1/audio inference row covers it.

## session.go

### `typeRealtime`

Session types, as OpenAI names them in session.type.

### `drainWait`

drainWait is how long a closing session waits for the responses and transcriptions it has in flight to report their usage.

### `writeTimeout`

writeTimeout bounds one frame write in either direction.

### `session`

session relays one realtime session and meters it. client is nil for a WebRTC call, whose browser talks to OpenAI directly and whose events core sees on the control channel (upstream) only.

### `session.browserDriven`

browserDriven: the turns are started by a browser core cannot see (WebRTC), so each is admitted when upstream reports it.

### `session.claim`

claim, set for a WebRTC call, takes a response or input item for this replica. Two replicas' control channels see the same events while a call is handed over; only the one holding the claim admits and settles it, so nothing is started or charged twice.

### `session.releasing`

releasing are the generations ("\<kind>:\<id>") this session is settling unreported and has not yet marked released; a report arriving meanwhile is this session's to bill. Guarded by mu.

### `session.release`

release marks a claimed generation settled unreported; reclaim takes such a mark, once, for the replica that later sees it report. Both are in the store, so the report may reach any replica's channel — after a re-attach, a handover, or a sweep adopting the call.

### `session.wantAuto`

- `wantAuto      bool`: the client's create_response

### `session.rate`

- `rate          int64`: input audio bytes per second, as upstream reports it

### `session.pendingRate`

pendingRate is the rate a client's session.update asked for, until upstream's session.updated says what it decodes at. It can only lengthen a bound: a client naming a rate upstream refuses or ignores must not shrink the seconds its audio is admitted for.

### `session.audioTotal`

The input audio timeline, in seconds: audioTotal is all the audio appended (WebSocket); a call's audio reaches upstream as WebRTC media core never sees, in real time, so its timeline is the time since start. commitPoint is where the last committed item ended — the VAD's audio_end_ms (speechEnd) when it reported one, since a VAD commit can leave audio after it in the buffer for the next item.

### `session.rearm`

rearm puts the session on a fresh control channel after the last one dropped, keeping its tickets: the turns in flight settle from what the new channel reports. Only runCall calls it, once the old channel's reader has returned.

### `session.end`

end asks the session to close, once, for reason.

### `session.initialUpdate`

initialUpdate is the session.update core sends before the client's first frame: a finite output cap (OpenAI's default is "inf") and, whatever VAD mode is in force, no automatic responses — a turn upstream starts on its own is a turn core could not admit first.

### `session.presented`

presented rewrites a session object as the client asked for it: core's create_response=false is shown as the client's own choice.

### `session.fromClient`

fromClient applies core's controls to one client frame and forwards it.

- `var a map[string]json.RawMessage`: exact keys, as eventType reads them

### `session.controlSessionUpdate`

controlSessionUpdate enforces the session controls on a client update: the model is the one the session was opened for, the output cap holds, automatic responses stay core's to start, and a transcription model must be a priced catalog model. It answers the frame to send, or an error event for the client and nothing to send.

- `delete(sess, "model")`: OpenAI ignores a changed model silently; core removes it so nothing downstream reads a model the session was not admitted for.

### `session.clientResponse`

clientResponse admits a client's response.create, caps it, and sends it.

### `session.startTurn`

startTurn admits one turn and sends its response.create upstream.

### `session.dropPending`

- `tk.settle(ctx, settledUsage{known: true, outcome: billingsettle.OutcomeProviderRejectedBeforeWork, reason: ...`: It went out and the upstream refused it: nothing was generated.

### `session.refuse`

refuse ends a session whose next generation billing will not admit: the client gets OpenAI's error event (insufficient_quota for a credit refusal, server_error when billing could not answer) and the socket closes with 1008.

- `errType, code, message = "server_error", "billing_unavailable", "billing could not admit the turn; retry sh...`: An outage is not a lack of credit, and is not reported as one.

### `session.fromUpstream`

fromUpstream meters one upstream event and forwards it to the client.

### `session.observeSession`

observeSession tracks the input format a session reports and, for a WebRTC call whose browser updates the session over its own data channel, the transcription model: input transcriptions are metered on it, and one that is not a priced catalog model is turned off.

### `session.inputRateLocked`

inputRateLocked is the input rate a byte count is read at: the one upstream reports, or a lower one a client asked for and upstream has not confirmed (a longer bound). Callers hold mu.

### `session.audioNowLocked`

audioNowLocked is the end of the input audio timeline. Callers hold mu.

### `session.committed`

committed is an input item: the moment its transcription (if any) is admitted, and, with server VAD and automatic responses, the moment core starts the turn the client asked to have started for it.

- `return`: another replica's control channel took this commit
- `now := s.audioNowLocked()`: The item holds at most the audio since the last commit point; what the VAD left after its own end stays in the buffer for the next item.

### `session.responseCreated`

- `s.mu.Lock()`: Another replica admitted this response. A response.create this one sent for it was never charged here.
- `var err error`: The browser started this turn; admit it now. A refusal cancels it and ends the call.
- `log.Warn().Str("session", s.id).Str("response", r.Response.ID).`: Nothing would be charged for it, so it does not go on.

### `realtimeOutputMax`

realtimeOutputMax is the most output tokens one OpenAI Realtime response can carry ("inf" means this), for a catalog model that states no limit.

### `session.browserTurnCap`

browserTurnCap is the output bound a browser-started turn is admitted at. The browser's response.create went straight to the provider, so its own max_output_tokens — as response.created reports it — holds, not core's cap: a larger figure, or "inf", is admitted as such, up to the model's limit. Absent, the session's cap (which core keeps in force) applies.

### `session.unseen`

unseen is the ticket for a call's generation whose start core never saw: it began while the control channel was being re-attached, so its response.created (or committed item) reached no channel. The replica that claims it admits it now and settles it from what it reported; one another replica claimed is theirs. nil when there is nothing to settle here.

- `s.mu.Lock()`: A generation this session is releasing, or one some replica released, is taken back by whichever sees it report; anything else must win its claim.
- `s.refuse(ctx, err, "")`: It was served before it could be admitted; the organization can afford no more, so the call ends.

### `carriedWait`

carriedWait is how long a turn carried over a re-attach may go unreported on the new channel. Its response.done may have been sent while no channel was attached; it then never comes, and the turn's hold is released rather than kept until the call ends. One that does report later (a long turn) is admitted again then and settled from its usage, so it is not lost.

### `session.settleUnreported`

settleUnreported settles, with no rated figure, whichever of carried are still open: their generations reported to no channel.

### `session.releasingLocked`

releasingLocked records left as releasing. Callers hold mu and call it in the same critical section that takes the tickets out of the maps, so there is no moment a report could find neither a ticket nor a releasing entry.

### `session.settleReleased`

settleReleased settles generations that never reported, with no rated figure (the conservative release AT-39 prescribes), and marks each released so that a report arriving later, on any replica, is still billed. Keys are "\<kind>:\<id>"; a pending turn upstream never started has no id.

From the moment a ticket leaves the maps (releasingLocked) until its mark is written, a report for it is this session's; the mark is written only for those no report took, under mu, so the two cannot interleave.

- `continue`: a report took it, and billed it

### `session.upstreamError`

upstreamError releases the turn a response.create error names: it never started, so nothing is charged.

### `session.drain`

drain waits for the generations in flight to report, then settles what never did. It runs once the session is closing; the upstream reader keeps settling while it waits. cancel stops the responses in flight first: right when the conversation is over, wrong for a WebRTC call this replica is only handing over, whose user is still listening to the answer.

- `s.settleReleased(ctx, left, "session_closed_before_usage")`: No usage came back (the session was cut first). On a call that goes on elsewhere, the report can still arrive on another channel.

### `session.watch`

watch closes the session at its maximum duration, after idleness, or when the replica drains.

## speech.go

POST /v1/audio/speech reads text aloud with a Realtime model. A Realtime model generates a reply rather than reading, so each sentence is sent on its own, out of band (no growing conversation), wrapped in \<read> tags the instructions confine it to; its transcript is checked against the text and a sentence not read back verbatim is retried, then tried on the fallback model. Every attempt is an ordinary metered turn. Measured on 2026-11-03: with the tags, 30/30 sentences verbatim on gpt-realtime-2.1 and 29/30 on -mini.

### `speechInstructions`

speechInstructions confine the model to reading.

### `speechTurnTimeout`

speechTurnTimeout bounds one sentence's generation.

### `maxSpeechSpeed`

- `maxSpeechSpeed    = 1.5`: OpenAI refuses more on a Realtime session

### `openAITTSModels`

openAITTSModels are the OpenAI speech models a client written for /v1/audio/speech names; they are served by the configured Realtime model.

### `speechTotals`

speechTotals is the usage a speech request reports in its SSE done event.

### `Handler.Speech`

- `text := map[string]string{"model": name, "input": req.Input}`: The input is text, so the organization's guardrail policy screens it like any prompt (a block answers here; mask and cloak edit it). The instructions go to the model too, so they are screened with it.
- `var totalIn int64`: The whole request is admitted once up front, so an organization that cannot afford it is told 402 before any audio, not part-way through.
- `out := newSpeechWriter(c, req.ResponseFormat, req.StreamFormat)`: The settled attempts are named in X-Tokevo-Execution-Id: all of them on a whole response or a refusal; on a stream the header leaves with the first sentence's audio, so it names that sentence's attempts and the closing SSE event (speech.audio.done or error) carries every one.

### `readSpeechRequest`

readSpeechRequest decodes and validates the body, filling the defaults.

### `speechInputBound`

speechInputBound bounds one sentence turn's input tokens: a text token is at least one byte, plus the message framing.

### `speechOutputCap`

speechOutputCap bounds one sentence's spoken output: measured at ~1.5 audio tokens per character of prose and ~4.5 for digit-heavy text, with headroom, within the Realtime cap.

### `Handler.probeSpeech`

probeSpeech admits the whole request's bound once and hands it back.

### `speaker`

speaker reads sentences on one Realtime connection per model.

### `errSpeechUnverified`

errSpeechUnverified is a sentence no attempt read back verbatim.

### `errSpeechBilling`

errSpeechBilling is a turn billing could not admit or record: an outage, neither a refusal nor a provider failure.

### `speaker.dial`

dial opens a Realtime session configured to read: audio out, no VAD, the voice and speed, the reader instructions.

### `speaker.read`

read speaks one sentence and answers its audio: attempts on the default model (1 + retries), then one on the fallback model when one is set.

### `speaker.turn`

turn is one metered attempt at a sentence: admitted, sent out of band, settled from its response.done, and checked. ok is whether its transcript is the sentence read back.

- `err = fmt.Errorf("%w: %w", errSpeechBilling, err)`: The gate could not record the dispatch; the provider was not asked.

### `speechWriter`

speechWriter emits the audio as the request asked: a whole file, chunked audio, or OpenAI's speech SSE events.

### `speechWriter.begin`

- `_, _ = w.c.Writer.Write(wavHeader(0xFFFFFFFF - 36))`: A streamed WAV states no length: players read to the end.

### `speechWriter.write`

write emits one verified sentence's audio.

- `for len(pcm) > 0 {`: About 1 s of audio per event, as OpenAI's own stream does.

### `speechWriter.fail`

fail answers an error: as the response when nothing was sent yet, or by ending the stream (an SSE error event) when audio already went out.

- `code, message := "upstream_error", "the speech provider did not answer; retry"`: Fixed text for each code: err can carry internal detail, which is logged above and not sent.
- `}`: Chunked audio has no way to say why: the body ends short.

### `wavHeader`

wavHeader is a 44-byte PCM WAV header for dataBytes of 24 kHz 16-bit mono.

## speech_text.go

### `maxSentenceChars`

maxSentenceChars is where a long sentence is split again, at a comma or a space: a short turn is the one a Realtime model reads back verbatim.

### `sentenceEnd`

sentenceEnd matches the end of a sentence: terminal punctuation (and any closing quote or bracket) followed by space, full-width terminal punctuation (no space follows it in Chinese or Japanese), or a line break.

### `splitSentences`

splitSentences cuts text into the sentences a speech request reads one turn at a time. Abbreviations ("Dr.", "e.g.") may split a sentence early; that costs a turn, never a word.

- `cut = maxSentenceChars`: No space to split at (Chinese, Japanese, Thai): cut at the byte limit, stepped back to a character boundary.
- `if next := text[m[1]:]; next != "" && !strings.Contains(text[m[0]:m[1]], "\n") {`: "9 a.m. on Monday": a lower-case word after the stop continues the sentence.

### `abbreviation`

abbreviation is a short dotted token a sentence split must not end on.

### `mergeAbbreviations`

mergeAbbreviations rejoins a split that ended on an abbreviation ("Dr.").

### `plainWords`

plainWords are the words of s a spoken read-back must keep as written: letters only, lower-cased. Anything with a digit or a symbol is left out (a voice says "48213" as "four eight two one three" and "clee@corp.test" as "clee at acme dot ai"), as are one-letter words and dotted abbreviations ("Jan." is read "January").

### `readBack`

readBack reports whether a turn's transcript is the sentence read aloud, not an answer to it: nearly every plain word of the sentence is spoken in order (recall), and the transcript holds few more plain words than the sentence once its digits and symbols are spoken (an answer appended after it, or given in place of it, adds words).

- `return true`: digits and symbols only: the length guard is all there is

### `unspaced`

unspaced reports whether s is mostly written in a script that does not put spaces between words (Han, Hiragana, Katakana, Thai, Lao, Khmer, Myanmar), where plainWords sees one long token, or none.

### `readBackChars`

readBackChars is readBack for unspaced scripts, on letters instead of words: nearly every letter of the sentence is heard in order, and the transcript holds few more letters than the sentence (an answer adds them). A reader may write a homophone in another script (kanji as kana), so recall is looser.

### `letterRunes`

letterRunes are the letters of s, lower-cased, one string each.

### `spokenExpansion`

spokenExpansion bounds the plain words a voice adds reading the digits and symbols of s aloud: "48213" is five words, "$1,250.75" about nine, "@" is "at", "." in an address "dot".

- `n += 2`: "twelve hundred", "twenty twenty seven", "oh three"
- `n += 2`: "dollars", "percent", "at", "plus", "and", "slash"
- `n++`: "dot", "dash", "point", "underscore", "colon"

### `lcs`

lcs is the length of the longest common subsequence of a and b.

## usage.go

### `turnUsage`

turnUsage is one response.done usage block, split into the disjoint classes the price catalog charges separately. OpenAI reports cached tokens as a SUBSET of input and reasoning as a subset of output text (verified live, 2026-11-02), so the text input figure is the uncached remainder and reasoning is not billed on top.

### `parseTurnUsage`

parseTurnUsage reads response.done's response.usage. ok is false when the block is absent or contradicts itself; a contradicted block is not evidence, so the turn settles with no rated figure rather than from numbers that cannot all be true.

- `u.TextCached = d.CachedTokens`: A cached figure with no per-modality split is charged as cached text, the class whose rate the breakdown would most often take.
- `u.TextInput = u.TotalInput`: No breakdown at all: the whole input is text.
- `u.TextInput -= u.TextCached`: Disjoint: the uncached remainder of each modality.

### `itemUsage`

itemUsage is a transcription's usage: duration ({type: "duration", seconds}) for the duration-billed models, the ones this build supports.
