# tokevo-services/services/core/internal/handlers/inference/passthrough

## body_rewrite.go

### `RewriteBody`

RewriteBody applies the ONLY two edits a forward is permitted to make to the caller's JSON body, and leaves every other byte exactly where it was.

1. `model` is replaced with the provider's own model id. The public id is Tokevo's; the provider needs its own. Every top-level occurrence is rewritten (JSON permits duplicate keys, and the provider must read the same model whichever it keeps), and an occurrence that already carries the target value is left untouched.
2. When ensureStreamUsage is set and the body asks for a stream, `stream_options.include_usage` is forced to true. This is metering, not transformation: an OpenAI-dialect stream reports usage only on request, and a generation with no usage frame cannot be settled against evidence (AT-39 then releases it uncharged). The one visible consequence for the caller is a final chunk with empty `choices` carrying `usage`, which is the shape the dialect itself defines.

Keys are matched exactly, after JSON unescaping, because that is how providers read them. Forward refuses a body with a look-alike key such as `Stream`.

Anything else — whitespace, key order, unknown fields, number formatting, duplicate keys — is preserved, which is the whole point of forwarding the raw bytes rather than a struct round-trip.

The body must be a single JSON object. Anything else is an error, because a model cannot be substituted into a body this layer cannot read, and forwarding it unchanged would send the PUBLIC model id to a provider that does not know it.

The time taken is linear in the size of the body, however many keys repeat.

- `var spans []span`: The values to edit, in body order: every `model`, and every `stream_options` (edited only once the body is known to stream).
- `return nil, errors.New("model must be a JSON string")`: A model that is not a string is the caller's mistake; repairing it would forward a request the caller never sent.
- `streaming = streaming || bytes.Equal(value, []byte("true"))`: Any occurrence saying true counts: a first-key-wins decoder would otherwise stream a body whose last `stream` said false.
- `out := make([]byte, 0, len(raw)+64)`: One forward pass: the untouched bytes between edits are copied once.
- `merged, changed, optErr := forceIncludeUsage(raw[sp.start:sp.end])`: Every occurrence is forced, so none can carry an unmetered copy past the guarantee.
- `` replace(closeAt, closeAt, []byte(`,"stream_options":{"include_usage":true}`)) ``: A leading comma is always right: streaming is true only when a `stream` key was seen, so the object is never empty here.

### `forceIncludeUsage`

forceIncludeUsage returns the stream_options object with include_usage set to true. Members are re-emitted from their ORIGINAL bytes in their original order — keys, values, duplicates, unknown fields all survive — with every member whose key folds to include_usage removed (so `Include_Usage` or a Unicode look-alike cannot shadow the injected one in a decoder that folds case). Only whitespace inside the object is normalized. `null` counts as an absent object. Any other non-object is the caller's mistake and is refused rather than repaired.

- `alreadyTrue := false`: the last member dropped is exactly `"include_usage": true`
- `keyStart := dec.InputOffset()`: The key starts at the first byte after the separator; Token() only hands back the decoded string, so its raw bytes are cut from the input.
- `return nil, false, nil`: Exactly one include_usage and it is already true: nothing to change.

### `IsJSONObject`

IsJSONObject reports whether raw is exactly one well-formed JSON object — the only body shape a forward can substitute a model into.

## model_key.go

### `CanonicalModelKey`

CanonicalModelKey is the string every record of a forward is keyed on: the resolved provider model's model_public_id. The caller's own spelling is returned only when the resolution carried no id, so a handler can never end up with an empty key.

The two can differ in three ways — an alias (`anthropic/claude-x[1m]` for `anthropic/claude-x`), the Messages dialect's bare-id normalisation (`claude-x` for `anthropic/claude-x`) and surrounding whitespace — and in each the pricing row, the usage rollups, the per-model limits and the access policies exist under the model_public_id alone. Recording the requested spelling would create an unpriced usage line and split history.

## multipart_field.go

The multipart counterpart of RewriteBody, shared by the two dialects whose bodies are OpenAI multipart/form-data forms: Images API edits and /v1/audio/transcriptions. The form is never decoded and re-encoded (which would change the boundary and the part headers); one part's value bytes are spliced, and every other byte goes out as the caller sent it.

### `RewriteMultipartField`

RewriteMultipartField splices a new value into exactly one named text part.

A body with no such part is an error rather than a pass-through: the handler resolved the model (or screened the prompt) from that very field, so its absence here means the two readings disagree and nothing should be sent. So is a body with TWO such parts: rewriting one would leave an upstream that reads the other on a value that was never resolved or screened, so the whole form is scanned before anything is spliced.

### `indexHeaderEnd`

indexHeaderEnd finds the blank line that ends a part's headers, returning its index and the terminator's length (CRLFCRLF or LFLF).

### `indexNextDelimiter`

indexNextDelimiter finds where a part's value ends: the line break that precedes the next delimiter. The break belongs to the delimiter, not the value, which is why the index points at it.

### `isFieldPart`

isFieldPart reports whether a part's headers name the given form field.

## passthrough.go

Package passthrough is the gin glue for byte-for-byte provider forwarding.

The forwarding itself lives in internal/infra/inference (it needs endpoint selection and provider key resolution). This package holds only the web-layer half — pulling the captured raw body off the request context and handing the ResponseWriter over — so the infra layer never has to import gin.

one parse per request

The model gate, the dialect handler and Forward all read the body's shape (model, stream, output bounds, the client session). They used to parse the same bytes three times; the first reader now parses and the rest reuse it.

### `Forwarder`

Forwarder is the narrow surface this package needs from inference.InferenceProvider, declared here so callers can fake it in tests.

### `UsageRecorder`

UsageRecorder is called once, after the response has been streamed (or the forward failed), with the outcome status and whatever the upstream reported.

It fires when usage was found OR the outcome was a failure (status >= 400, including the synthesized 502 when the upstream was unreachable) — a successful response with no reported usage still records nothing, because zeros would look like a real measurement of a free request. Failed requests carry an error_class with zero tokens instead of vanishing from analytics.

It receives the A0 EX-1 execution id so the usage row carries the canonical generation id (EX-3). It is a parameter rather than something the caller captures, because the id is minted by the admission gate INSIDE Forward and the caller has no other way to see it.

IT RETURNS WHETHER IT TOOK OWNERSHIP OF THE USAGE-LIMIT RESERVATION, and the return value is the whole point of the signature.

Writing the usage row FINALIZES the reservation, so Forward must not also discharge it — finalizing twice double-counts. But it was a void callback, and Forward suppressed its deferred discharge purely on the strength of having CALLED one: a recorder that then wrote no row (no usage service wired in) left the reservation outstanding for the whole limit window with nothing to release it. "I was called" and "I now own this" are not the same claim, and only the recorder can make the second one.

TRUE means: the group is mine, on every path I can still take, including a failed row write. FALSE means Forward's defer still owns it. RecordUsage below is the reference implementation, and it answers FALSE for the failure-only rows main added — those carry no reservation group, so the defer stays in charge and the capacity is accounted exactly once.

### `UsageIdentity`

UsageIdentity is what a usage row must carry beyond the token counts.

ReservationGroupID is here, and its absence was a leak. usagetracking.Record FINALIZES the usage-limit reservation as part of writing the row, keyed on the group on the event — so a recorder that did not receive the group wrote a row that finalized nothing, while Forward's deferred discharge had already been suppressed on the strength of the row being written. Every successful passthrough with reported usage therefore left its reservation outstanding for the whole limit window.

### `UsageIdentity.ExecutionID`

ExecutionID is the A0 EX-1 canonical generation id (EX-3). Typed \*uuid.UUID to match the column and usagetracking.UsageEvent, so the id this process minted is never rendered to text and reparsed on the way to the row.

### `UsageIdentity.ReservationGroupID`

ReservationGroupID is the usage-limit reservation the row discharges.

### `UsageIdentity.CredentialSource`

CredentialSource and PoolCredentialID say which secret served the forward (domain/routing/credentialsource), for token_usage attribution.

### `UsageIdentity.ProviderPricing`

ProviderPricing is the admitted provider model's catalog price lines, so the recorder can write the cost to serve beside the price charged. Nil when the model carries no line; the row's provider_cost_usd is then NULL.

### `UsageIdentity.ShadowCostPricing`

ShadowCostPricing is the serving offering's cost version under PRICE_SOURCE=shadow (shadowCostOf), priced beside ProviderPricing and only compared; nil in every other mode.

### `UsageIdentity.ShadowCostUnavailable`

ShadowCostUnavailable: ShadowCostPricing is not the cost version of the upstream that served the request (shadowCostUnavailable); the cost comparison counts unavailable.

### `UsageIdentity.SellPricing`

SellPricing is the price the request is SOLD at, the admitted row's Pricing (the sell price under PRICE_SOURCE=offerings, the legacy price otherwise): an unbilled transcription's estimate is its seconds at this price, never at the cost to serve. Nil when unpriced.

### `UsageIdentity.Dialect`

Dialect is the producer's own (costDialect): the units the cost to serve and an unbilled estimate are rated in (RateUsage). Empty rates tokens, as a text request.

### `UsageIdentity.OrganizationID`

OrganizationID is the authoritative payer, from the admission's subject. Without it a multi-org caller's row reads organization_id NULL and the org's pool summary (and every org-filtered usage view) misses it.

### `UsageIdentity.Gate`

Gate and Ticket are the settlement seam. They travel HERE rather than being reached for by each of the three callers because the recorder is the place the settlement happens, and the recorder is shared: giving each caller its own way to settle would be three copies of one money decision.

Both are zero in the pre-billing shape (no gate wired), which is what keeps the existing passthrough tests meaningful without a billing stack — the recorder then writes the analytics row on its own, exactly as before.

### `UsageIdentity.UpstreamModel`

UpstreamModel is the provider model id the body was rewritten to, "" when the public id went out unchanged; Source is the usage row's source column ("" means UsageSource). Both mirror the Admission that produced the forward.

### `UsageIdentity.BYOK`

BYOK is set when the organization's own key served the forward: the row is metered at the internal price and charged nothing.

### `BYOKMetering`

BYOKMetering is how a row an organization's own provider key served is metered (domain/routing/orgcredential): at InternalPricing — the owner's price, or Tokevo's list price when the owner set none — with the list value beside it, provider cost zero (the upstream bills the org directly) and cost basis byok_internal.

### `orgKeyFallbackKey`

orgKeyFallbackKey marks a request whose org key failed and which is being served by Tokevo capacity instead, so its row says so.

### `MarkOrgKeyFallback`

MarkOrgKeyFallback tags the rest of the request as a fallback from a failed organization key: the platform-served row it writes carries credential_source org_key_fallback, and is charged as any platform row is.

### `ResetOrgKeyFallback`

ResetOrgKeyFallback forgets a failed organization key before the next model of a fallback chain is tried: the failure was about the previous model.

### `upstreamModelOf`

upstreamModelOf is the model id the UPSTREAM sees, which is what a 429 from that upstream is about.

UpstreamModel is set only when the body had to be rewritten to a provider-specific name; otherwise the caller's own string went out unchanged. Scoping a cooldown by the caller's name when a rewrite happened would park a model the provider never refused and leave the refused one running.

### `Admission`

Admission is the billing gate for a forward.

IT LIVES HERE RATHER THAN IN THE THREE CALLERS, and that placement is the point. Passthrough is a BRANCH inside the chat, messages and responses handlers, not a route — so gating it at each call site would be three copies of one money decision, and the copy that drifts is the one nobody notices. The design lists it as a producer in its own right for the same reason.

A zero Admission (nil Gate) is the pre-billing behaviour: forward, and record usage with no execution id. That keeps the existing passthrough tests meaningful without a billing stack.

### `Admission.Credential`

Credential, when set, replaces the provider row's own key on the forward (the Claude Pool sets it; nil is today's behaviour). OnOutcome, when set, receives the upstream status and headers once the forward has a status line, so the credential source can record the verdict.

### `Admission.Limits`

Limits is the usage-limit service, needed so Forward can DISCHARGE the reservation admission took. Without it the reservation stays outstanding for the whole limit window on every forward.

### `Admission.ModelKey`

ModelKey is the model string the CALLER sent, which is what the price catalog is keyed on. Passthrough never rewrites it, so it is also what lands on the usage row.

### `Admission.EstimatedInputTokens`

EstimatedInputTokens is the caller's prompt estimate. Zero is honest for a forward — the body is opaque bytes this layer does not parse — and the ceiling then rests on the output bound alone, which for passthrough comes from the catalog's max_completion_tokens because nothing may be injected into bytes that must go out unchanged.

### `Admission.DeclaredMaxOutputTokens`

DeclaredMaxOutputTokens is the output limit found in the caller's body. Nil means none was found, and the ceiling then clamps to the catalog cap or refuses 422 if there is none. Forward fills it from the body when the caller left it unset.

### `Admission.Choices`

Choices is the `n` found in the body. Forward fills it; a caller does not set it.

It MULTIPLIES the billable output, and passthrough is the one dialect that cannot clamp it — the bytes go out unchanged — so a value over the configured cap makes the request UNBOUNDABLE rather than being reduced. The alternative is pricing an unbounded count, which AZ-27 forbids. An org that is never charged still gets served: whether an unbounded shape matters is the coordinator's decision, not this layer's.

### `Admission.UnreadableCostField`

UnreadableCostField names a cost-bearing body field that is present but could not be decoded. Forward fills it; a caller does not set it. Non-empty makes the request unboundable, for the same reason and with the same consequences as an over-cap choice count.

### `Admission.RetryCredential`

RetryCredential, when set, lets a credential source rotate on an upstream 401/403/429 before anything is written to the client (the Claude Pool). See inference.PassthroughRequest.RetryCredential.

### `Admission.AllowEmptyBody`

AllowEmptyBody forwards a request that carried no body at all (GET and DELETE on the Responses dialect). Without it a missing body fails closed, because for a generation an empty body means the capture never happened.

### `Admission.UpstreamModel`

UpstreamModel, when set, replaces the body's `model` with the provider's own model id (RewriteBody). Empty means the public id IS the provider's id and the bytes go out untouched. It is also what the usage row records as routing_target, so analytics can tell the requested model from the executed one.

### `Admission.EnsureStreamUsage`

EnsureStreamUsage forces `stream_options.include_usage` on a streaming body so the OpenAI dialect reports usage (RewriteBody). Metering, not transformation — see the rule in docs/architecture/overview.md.

### `Admission.Classification`

Classification, when set, admits under the host route's own producer instead of the generic passthrough one, so a chat forward is still a chat completion in every billing table. Source is the usage row's `source` column for the same reason (default UsageSource).

### `Admission.BYOK`

BYOK, when set, says the organization's own key serves this forward: admission is ChargeExempt (no hold, no charge, the budget reserved at the internal price) and the row is metered by BYOKMetering.

### `Admission.AbandonOnRejection`

AbandonOnRejection, when set, hands an upstream rejection (or a capacity refusal) back to the caller instead of relaying it, before anything is written — Forward then returns an \*AbandonedError and records nothing, so the caller can fall back to Tokevo capacity.

### `Admission.RecordAbandoned`

RecordAbandoned records an abandoned attempt as the failed request it was: the upstream's status with no usage, settled like any upstream error so a CHARGED admission releases its hold at once (ADR-0005 VM-6). A virtual model's fallback sets it; BYOK does not need it, because an org-key admission holds nothing.

### `Admission.Images`

Images, when set, says this forward is an Images API request for that many images (the body's `n`, 1 when absent): admission prices the per_image unit (billingceiling.DialectImages) instead of an output-token bound, which an image body does not have. ImagesCap is the most a single request may ask for; the bytes go out unchanged, so a count above it makes the request unboundable rather than being clamped.

### `Admission.AudioSeconds`

AudioSeconds, when set, says this forward is a duration-billed transcription whose audio is at most that many seconds long: admission prices per_1k_audio_input_seconds for it (billingceiling DialectTranscription) and settlement rates the seconds upstream reports.

### `Admission.AudioUnbounded`

AudioUnbounded names why the audio's duration could not be read. It makes the transcription unboundable: a charged organization is refused (422), an uncharged one is served.

### `Admission.Output`

Output, when set, rewrites the successful answer for the client: the transcription route asks upstream for JSON (which carries usage) and renders the `text` format the caller asked for. Usage is still metered from the provider's own bytes. Output guardrails, when an organization has them, run after it.

### `Admission.RewriteBody`

RewriteBody, when set, replaces RewriteBody (the JSON `model` edit) for a body that is not a JSON object — the Images API's multipart edits form, whose `model` field is rewritten in place. It receives the raw body and the provider's model id, and is called only when UpstreamModel is set.

### `Admission.Screen`

Screen, when set, is how a body that is not JSON is shown to guardrails: it returns the JSON the hook screens in place of the raw body, and a function that applies the screened JSON (a masked or cloaked prompt) back onto the raw body. Nil means the raw body is JSON and is screened as is. A block is written by the hook either way.

### `AbandonedError`

AbandonedError is Forward's answer when AbandonOnRejection took the upstream's rejection back. Nothing was written to the client.

### `largerLimit`

largerLimit is the output bound two independent readings of one body agree on: the bigger of them.

It has to be the bigger. The body goes out unchanged with every spelling it carries, the provider honours whichever it recognises, and this layer cannot know which — so the only bound that holds for all of them is the dearest one.

### `Forward`

Forward proxies the request to the provider, byte-for-byte except for the two edits RewriteBody documents.

Named Forward rather than Handle so it does not trip the route-manifest linter, which treats any `.Handle(` call outside the registrar package as a direct gin route registration (R11).

Returns handled=false only when the raw body was never captured (no CaptureRawBody on the route, or a body past middlewares.MaxRawBodyBytes) or the caller passed no forwarder/provider. Failing closed that way matters — forwarding a body we did not capture would send an empty request upstream.

When handled=true the response has already been written, including on error, so the caller must return immediately without touching the ResponseWriter.

- `if trafficguard.ExemptedAsUnknownModel(c) {`: The model gate let this request skip traffic-guard because it named a model nothing could serve. Forwarding it would serve a request no capacity scope admitted; refuse it instead (fails closed).

Admission, BEFORE the forward.

It has to be before, and not merely early: ForwardPassthrough writes the upstream status line the moment it has one (inference/passthrough.go), and after that nothing can be written — no refusal envelope, no error body. This is the last point at which a 402 is expressible on this path.

handled=TRUE with the refusal as the error, deliberately. It is the same contract the forward-failure branch below already uses: nothing has been written, so the caller renders it — and handled=false would instead fall through to the transforming path, serving a request billing just refused.

- `shape := shapeOf(c, raw)`: First, the two fields in the body that change what the forward can COST. They are read here rather than by the callers because all three would otherwise have to parse the same bytes for the same reason — and the one that forgot would under-bound its requests silently. THE MAXIMUM OF WHAT THE CALLER RESOLVED AND WHAT THE BODY SAYS, not "the caller's if it has one".

  Preferring the caller's value was an under-bound. Each of the three dialect handlers reads its OWN spelling — chat reads max_tokens, responses reads max_output_tokens — and passes that in; the body may carry another spelling with a larger value, and the forward sends all of them. A body with max_tokens 100 and max_output_tokens 900 was therefore bounded at 100 while a provider honouring the larger field could produce 900.
- `if shape.LookAlikeKey != "" {`: A provider that folds key case would take this key for the real one, so the request could be priced for one model, or as unstreamed, and served as another.
- `if adm.EnsureStreamUsage && shape.StreamNotBoolean {`: A provider with a lenient decoder reads `"stream": "true"` or `1` as true and streams an answer that reports no usage, so it is refused.
- `c.Set(usagemeta.ClientSessionKey, usagemeta.BodySession(c, raw))`: The session id the agent put in its own body (Claude Code's metadata.user_id, Codex's prompt_cache_key), read once here and handed to the recorder through the context so usagemeta does not walk the bytes a second time. A label for Insights's join; the body is untouched.
- `screenInput, applyScreen := raw, func(screened []byte) ([]byte, error) { return screened, nil }`: Guardrails (domain/content/guardrail), screened once per request BEFORE the body is rewritten, reserved or admitted, so a block costs nothing. A mask or cloak replaces raw: the rewrite and data capture both see the protected bytes, never the caller's originals. This is the one documented edit beyond the two below, and only when the organization configured it.
- `requestprompthook.Observe(c, capturehook.OrgOf(c, adm.OrganizationID), adm.UserID, raw)`: Prompt summaries for a session the client named no id for: the first user message and a person's new turn, read off the protected bytes and staged in the background (handlers/inference/requestprompthook). Nothing for an organization with prompt summaries off.
- `upstreamHeader = upstreamHeader.Clone()`: The filter reads plain bytes; ask the provider for an unencoded answer.
- `body := raw`: The two permitted edits, applied to a copy; `raw` stays what the caller sent for the estimate above and for anything that logs it.
- `rewritten, rewriteErr := RewriteBody(raw, adm.UpstreamModel, adm.EnsureStreamUsage)`: RewriteBody reads `stream` itself, off the bytes that go out.
- `tokens := trafficguard.ReservationFor(c, path, raw, body)`: Same per-dialect dispatch as trafficguard.Middleware: path is the upstream suffix ("/systemone"), and a System One body bounded at the guard must not be refused as unbounded here. traffic-guard usually parsed the raw body for the same estimate; its plan is reused for the (possibly rewritten) body, which gives the same figure TokenReservationForDialect(path, body) would (trafficlimit ReservationPlan), without a second decode.
- `if limiter, ok := fwd.(interface {`: This is an ANONYMOUS INTERFACE ASSERTION, which means a signature change on the other side compiles cleanly here and silently stops reserving capacity at runtime. TestTheCapacityLimiterAssertionStillMatches pins it.
- `upstreamReached := false`: THE RESERVATION HAS TO BE DISCHARGED ON EVERY EXIT, and this defer is the whole of that obligation for this producer.

  Admission takes a usage-limit reservation whenever a gate is wired in — in both of the gate's modes, so a live deployment always has one to release. With no gate at all (adm.Gate nil, the pre-billing shape kept for the tests) the ticket is zero, the group is nil, and every call below is a no-op: the guard helpers and AbandonBeforeDispatch are all nil-tolerant, so this defer costs nothing rather than needing a mode check of its own.

  Without this, every forward — successful or failed — left the reservation outstanding until the limit window expired, which for the default five-hour window means a handful of passthrough requests could exhaust a customer's quota for the rest of the day.

  The arms are the distinction every producer makes, and it is a real one: if the upstream WAS reached, the capacity was genuinely consumed and the reservation must be FINALIZED (cancelling would hand back capacity for work that happened); if it was not, it must be CANCELLED. `record` finalizes it itself when the upstream reported usage, so this only runs when it did not.

  WHO FINALIZES IT is decided by the ticket, not here — reservationExitFor. This defer is the shared lattice for chat, messages, responses and the raw passthrough route alike (all four forward through this function), and it used to finalize at the ADMISSION ESTIMATE on every reach-without-usage exit. For an admitted attempt those exits are exactly the ones AT-8 leaves to the fenced finalizer — the attempt strands UNCERTAIN and is settled later against evidence — and FinalizeReservationGroup touches only rows still `reserved`, so the estimate written here made the finalizer's real figure unwritable forever. An admitted ticket's reservation therefore belongs to whichever settlement commits it (Settler.commit, step 3), and this defer leaves it alone; only a BYPASSED ticket, which no settlement will ever visit, is finalized at the estimate. Temporarily over-reserved beats permanently under-counted.
- `adm.Gate.AbandonBeforeDispatch(context.Background(), ticket,`: AT-8 permits compensation only before the dispatch boundary, and AbandonBeforeDispatch refuses past it — so this is safe to call unconditionally and does nothing when the forward was actually issued.
- `pending := capturehook.Begin(c, capturehook.OrgOf(c, adm.OrganizationID))`: Data capture decides here, before the forward, so the forward keeps a response head only for a request that will be recorded. nil for every organization with capture off (docs/reference/data-capture.md).
- `dispatchStart := time.Now()`: main's dispatch clock, kept: it is what fills DurationMs on the 502 path, where the upstream never reported anything of its own.
- `dispatched := false`: billing_dispatch is the gate's pre-dispatch saga step, and the closure's entry is the end of admission (stage=total). Both are observed once, at the moment the forward is about to go upstream.
- `SessionKey: sessionroute.EndpointKey(c),`: The routing-only session key: the endpoint is hashed from it with bounded load, so a session's turns stay on the replica holding its prefix. Internal; nothing is sent upstream.
- `upstreamReached = callErr == nil`: AFTER the call, and conditioned on it. Setting this before the forward meant a connection-level failure — DNS, refused connection, a TLS handshake that never completed — still took the FinalizeGroup arm of the defer above, charging the customer's quota a request and its estimated input tokens for work no provider ever did. The defer's own comment says the opposite ("if it was not [reached], it must be CANCELLED"), so the code contradicted its own stated rule.

  ForwardPassthrough errors ONLY when no status was ever obtained from the upstream — so an error here means the provider was not reached, and the reservation must be handed back rather than consumed. Usually nothing has been written either; the one exception is a CommittedStreamError, where core had already started the stream for a slow upstream and has ended it with an error event (see the error branch below).
- `recordAbandoned := func(status int, errorBody string) {`: recordAbandoned writes the failure row an abandoned attempt owes when the caller asked for one (RecordAbandoned): the status, no usage, and the ticket, so the settler releases an admitted attempt's hold now instead of leaving it to the finalizer.
- `if adm.OnOutcome != nil {`: The caller asked for this answer back (an org key that cannot serve, a virtual model's candidate): nothing was written, and the request is about to be served another way. The credential source still observes what the upstream said.
- `var committed *inference.CommittedStreamError`: A client that went away is not an org key that failed: never re-admit (and charge) a request nobody is waiting for. Nor one whose stream core already started (early commit): the client has a 200 and its error event; there is nothing left to serve another way.
- `log.Warn().Err(err).Str("provider", provider.DisplayName).Msg("[passthrough] forward failed; handing back f...`: The org key's upstream could not be reached at all; the caller serves the request another way, so there is no failure row to write here.
- `var committed *inference.CommittedStreamError`: Nothing was written on this path, so an error envelope is still safe to send — except after a CommittedStreamError: core had already started the stream for a slow upstream (with the execution id among its headers) and ended it with an error event, so nothing more is written.
- `if !streamStarted {`: The ticket was admitted, so its execution id is owed to the caller even though no upstream answered; the 502 the route renders carries it.
- `if record != nil {`: The upstream never produced a status; 502 is what the caller's route renders for a ForwardError, and analytics records the same so failed passthrough requests stop being invisible. The recorder now returns ownership, and this call deliberately discards it: the forward never reached the upstream, so the row carries no reservation group and the defer above is what cancels the hold.
- `failed := usage`: The failed forward is a capture record too: status 0 (or the committed stream's 200) with transport_error / the error class.
- `if streamStarted {`: A stream core had already started for a slow upstream: the client holds a 200 and has been sent an error event in its own dialect, so there is nothing left to render. Everything above — the 502 row, the reservation handed back — is the same as for any failed forward.
- `served := adm.Credential`: The credential that produced the answer the client saw. RetryCredential may have rotated past adm.Credential; a rotation to the provider key reports nil.
- `if record != nil {`: THE RECORDER IS CALLED EVEN WHEN THE UPSTREAM REPORTED NO USAGE, and the guard that used to stop that (`usage != nil && usage.Found`) was a hold left standing.

  A forward whose upstream answered without a usage block still consumed the customer's authorization, and with the call skipped the attempt stayed PROVIDER_ACCEPTED until the finalizer swept it — a hold reserved for the sweep interval on every such forward. The settler classifies "the provider served the request and evidenced nothing" as the conservative release AT-39's default rule requires, and it cannot do that if nobody asks it.

  The recorder still DECLINES ownership of the reservation when there is nothing to record and no gate to settle with, which is what keeps the defer above in charge on the pre-billing path.
- `usageRecorded = record(status, usage, UsageIdentity{`: usageRecorded is what the recorder ANSWERED, not the fact that it was called. A recorder that declines ownership leaves the defer below in charge, which is the only way the reservation cannot be lost between the two.

  A failed forward records a row too. That row carries no reservation group (RecordUsage only hands the group over when the upstream actually reported counts), so it answers false and the defer below finalizes — analytics gains the failure row without the capacity being discharged twice.
- `ReservationGroupID: ticket.ReservationGroupID(),`: The group travels WITH the row, because Record finalizes the reservation as part of writing it. Suppressing the defer below without handing the group over is what left every successful forward's reservation outstanding.
- `Gate:          adm.Gate,`: And the settlement seam: the recorder settles rather than writing an analytics row on its own whenever a gate admitted this forward.
- `pending.Finish(c, capturehook.Forward{`: Capture LAST, for EVERY forward — a transport failure, a synthesised 502 and a cancelled stream are records too. Finish is one non-blocking channel send; the response is already with the client.

### `captureUsage`

captureUsage hands the capture hook what the forward observed.

### `executionHeader`

executionHeader is the one header a forward adds to the provider's response: the canonical generation id (A0 EX-1), so a caller can look the settled charge up on GET /v1/generation without the body having been touched. Nil when no gate minted an id (the pre-billing shape), so nothing is added.

### `ExecutionIDHeader`

ExecutionIDHeader carries the generation id on every forwarded response.

### `GateRequest`

GateRequest is the credit-gate request a forward made with adm would admit through: the translation from an Admission (and the body's cost fields) into ceiling units. Exported so a dialect handler can pin, in its own tests, that the Admission it builds prices what it means to — the Images API's count, for one — without standing up a gate.

### `admitForward`

admitForward is the seam Forward admits through.

It is a variable so a test can observe the Admission that ACTUALLY reaches admission, which is the only way to prove the body-shape merge is wired in rather than merely correct in isolation: a test that calls parseBodyShape and largerLimit itself passes just as happily if Forward stops assigning their result. The gate is a concrete \*creditgate.Gate, so there is no interface to substitute instead.

### `admit`

admit runs the credit gate for a forward, or returns the zero ticket when billing is not wired in.

### `costDialect`

costDialect is the dialect the forward is admitted in (forwardGateRequest's branches), which its cost to serve is rated in (RateUsage).

### `forwardGateRequest`

forwardGateRequest is the admission request a forward makes.

Split out of admit so it can be asserted without a live gate: the gate is a concrete \*creditgate.Gate needing a coordinator and a billing peer, and the translation from a parsed body into ceiling units is the part that decides what the request costs.

- `Dialect:     billingceiling.DialectPassthrough,`: Passthrough forwards bytes unchanged, so it is the ONE dialect that may not have an output limit injected. Its bound comes from the caller's own declared limit or the catalog's max_completion_tokens, and a model with neither is refused 422 rather than admitted unbounded (AZ-27).
- `Choices:  adm.Choices,`: The body's own `n`, priced in full. The gate CLAMPS it for the dialects that build their own outbound request; this one forwards the caller's, so it is priced as declared and RefuseChoicesAboveCap below is what keeps the declared value from being unbounded.
- `RefuseChoicesAboveCap: true,`: Passthrough cannot reduce `n` — the bytes are the customer's — so a count over the cap makes the request unboundable rather than clamping its price to a number the forward will not honour.

### `imagesGateRequest`

imagesGateRequest is forwardGateRequest for an Images API forward.

The cost unit is an image, not a token: the ceiling prices the catalog's per_image / per_request lines for the declared count (DialectImages) and has no output bound to find. The count is priced as DECLARED and never clamped — the body is the customer's — so one above ImagesCap is reported unboundable, which a charged organization sees as a 422 and an uncharged one as nothing at all. An edit's image bytes are not a prompt, so the input reserve is the handler's text estimate alone.

### `transcriptionGateRequest`

transcriptionGateRequest is forwardGateRequest for a duration-billed transcription: the seconds bound is the whole cost (DialectTranscription), and there is no output bound to find.

### `reservationExit`

reservationExit is what Forward's deferred lattice does with the usage-limit reservation when the recorder did not discharge it.

### `reservationCancelled`

reservationCancelled: the upstream was never reached, so the capacity was never consumed and the reservation is handed back.

### `reservationFinalizedAtEstimate`

reservationFinalizedAtEstimate: the upstream was reached, the ticket is BYPASSED (no attempt, so no settlement will ever visit it), and the producer is the only party left to discharge the reservation — at the admission estimate, the best figure it has.

### `reservationLeftToSettlement`

reservationLeftToSettlement: the upstream was reached on an ADMITTED attempt. The reservation belongs to whichever settlement commits the attempt — the in-handler one, or the fenced finalizer for an attempt stranded UNCERTAIN — and the producer must not write a figure the settlement can then never replace.

### `reservationExitFor`

reservationExitFor is the defer's decision, factored out of the closure so it can be pinned without standing up a gate. See the defer in Forward for why an admitted ticket's reservation is not the producer's to finalize.

### `dispatch`

dispatch wraps the outbound forward in saga steps S5 through S7 when a gate is present, and runs it plainly when one is not.

- `return fn(ctx)`: The core-minted request key is deliberately NOT forwarded upstream. The forward is byte-for-byte and its headers are the caller's: adding an idempotency header would change the request the customer sent, which is exactly what passthrough exists not to do. The key stays core-side as the committed identity of the interaction, which is what a crash-retry needs.

### `firstNonEmpty`

firstNonEmpty is the first of values that is not empty, or "".

### `unreadableFieldReason`

unreadableFieldReason turns a field name into the ceiling's reason string, and the empty name into the empty reason (nothing wrong, nothing to report).

### `bodyShape`

bodyShape is what the ceiling needs from a forward body that this layer otherwise treats as opaque bytes.

PARSING IT IS NOT A CONTRADICTION OF PASSTHROUGH. Passthrough's promise is that the bytes are FORWARDED unchanged, not that they are never read: the usage scanner already reads the response for the same reason. What the promise does forbid is MUTATION, which is why the choice count below is refused rather than clamped — clamping would mean rewriting the customer's body.

### `bodyShape.Model`

Model is the caller's `model` when it is a string, and Stream whether the body asked for SSE. Both are read for the same reason as the cost fields — the bytes are forwarded, not decoded — and neither is a cost field, so a missing or odd value here never makes the request unboundable.

Their keys are matched exactly and the last occurrence wins, as a provider's own parser reads them.

### `bodyShape.StreamNotBoolean`

StreamNotBoolean reports a `stream` that is neither a boolean nor null.

### `bodyShape.LookAlikeKey`

LookAlikeKey is a key that equals model, stream or stream_options only when letter case is ignored.

### `bodyShape.Unreadable`

Unreadable names a cost-bearing field that is PRESENT but could not be interpreted. It is not the same as absent, and treating it as absent was a real under-bound: the body still goes out unchanged, so a `max_tokens` this layer could not read is a limit the provider may well honour.

It carries through to the ceiling as an unboundable request, which for a charged org is a 422 and for an uncharged one is nothing at all.

### `bodyShape.ClientSession`

ClientSession is usagemeta.ClientSessionFromBody's answer, read in the same walk instead of a second decode of the body. bodySessionScan reproduces that function exactly; a test pins it.

### `parseBodyShape`

parseBodyShape extracts the two fields that change what a forward can cost.

It reads all three dialects' spellings because a passthrough provider may be serving any of them, and a field this layer fails to find is a field priced at its default — which for `n` means pricing one completion for a request that may produce twenty.

IT WALKS THE OBJECT KEY BY KEY rather than decoding it into anything, and each of the three reasons is a bound that was not holding.

EVERY FIELD INDEPENDENTLY. A single Unmarshal into a struct made every cost-bearing field hostage to every other one: `"max_tokens": "512"` (a string, which some clients send) failed the whole decode, and the empty shape it returned was priced as "no limit declared and one completion" while forty completions were forwarded.

EVERY OCCURRENCE OF A DUPLICATE KEY. JSON does not forbid `{"n":40,"n":1}`, and decoding into a map or a struct keeps only the LAST — while an upstream parser that keeps the first would produce forty. This layer cannot know which the provider does, so it takes the MAXIMUM over all occurrences, which is the only value that bounds both readings.

THE COST FIELDS CASE-INSENSITIVELY, because encoding/json's own struct matching is: `MAX_TOKENS` bound a struct field and would silently vanish from an exact-match map, taking the declared limit with it.

A body that is not a JSON object at all yields the zero shape and the ceiling falls back to the catalog's own bounds. That is honest degradation rather than a refusal, and it has to be: multipart and audio passthrough bodies are not JSON, and 422-ing them would take those endpoints offline. A field that is PRESENT but unreadable is different — nothing declared is not evidence of a small request, but an undecodable limit is positive evidence of one this layer cannot bound — and is reported through Unreadable.

### `walkBodyShape`

walkBodyShape is parseBodyShape's walk. Every member it decodes is also shown to session, which stops at exactly the members ClientSessionFromBody would have read (the two walks use the same decoder calls, so they end at the same malformed byte).

- `out.Unreadable = malformedBody`: Truncated or malformed past this point, so this layer cannot claim to have seen every cost field. Conservative rather than optimistic: what was read is kept, and the request is marked unboundable.
- `switch key {`: `model` and `stream` decide what is sent, so they are read exactly as the provider reads them: exact key, last occurrence.
- `folded := foldCostField(key)`: EqualFold, not ToLower, because encoding/json matches struct field names by UNICODE CASE FOLDING and this has to agree with it. They differ: a key spelled `max_tokenſ` (U+017F LONG S) binds a field tagged `max_tokens` under json's fold and survives ToLower unchanged, so a lowercase comparison would have missed a limit the provider's own decoder will honour.
- `n, ok := count(value)`: The LARGEST declared limit wins across BOTH spellings and duplicates. The provider honours one of them and this layer cannot know which, so the bound has to cover the dearest possibility: a ceiling computed on the smaller value would be exceeded by a provider that honoured the larger.
- `closing, closeErr := dec.Token()`: More() returning false is NOT proof the object closed. It also returns false at EOF and at either closing delimiter, so `{"n":2` and `{"n":2]` both walked out of the loop looking complete — and a body this layer only partly read is a body it cannot claim to have seen every cost field in. The bytes still reach upstream parsers of varying leniency, so AZ-27 wants the conservative answer.
- `if _, tailErr := dec.Token(); tailErr != io.EOF {`: And nothing may follow it. Trailing content means the document is not the single object it was read as, and whatever else is there was not inspected.

### `bodySessionScan`

bodySessionScan is usagemeta.ClientSessionFromBody folded into the shape walk: the same keys, the same "later value replaces" rules, and the same early stop once both a metadata session and a prompt_cache_key are found.

### `sameBytes`

sameBytes reports whether a and b are the same slice (not merely equal contents): the memo is only ever reused for the very buffer it was built from.

### `shapeOf`

shapeOf is parseBodyShape(raw), computed once per request and buffer. The client session it read is handed to usagemeta (RememberBodySession), so the routing session key and the usage row reuse it instead of decoding the body again. It does not set ClientSessionKey: Forward still does, as before, so usage attribution order is unchanged.

### `IsJSONObjectRequest`

IsJSONObjectRequest is IsJSONObject for the request's body, validated at most once per request and buffer (the model gate and the dialect handler both ask).

### `ModelOfRequest`

ModelOfRequest is the caller's `model`, read from the raw body and parsed at most once per request (the model gate and the dialect handlers both ask). It is "" when the body is not an object or its `model` is not a string.

### `malformedBody`

malformedBody is the Unreadable value for a body whose structure, rather than one field, defeated the reader.

### `foldCostField`

foldCostField canonicalises a body key to the cost field it names, or "".

It exists so the match agrees with encoding/json's own, which folds by Unicode simple case-folding rather than by lowercasing — the two differ on characters like U+017F LONG S, and the difference is a declared limit this layer would otherwise not see while the provider's decoder does.

### `count`

count reads one occurrence of a cost-bearing field.

(0, true) is absent or null. ok=false is present and undecodable, which is reported as unboundable rather than treated as absent.

IT ROUNDS A FRACTIONAL VALUE UP, and accepts one at all, because `100.0` is what several JSON serializers emit for an integer and refusing it would 422 ordinary traffic. Rounding UP is the direction that keeps the value a bound: `100.5` becomes 101, which covers a provider that truncates and one that rounds.

A value past int64 is UNREADABLE rather than clamped. It is not a number this layer can bound anything with, and silently substituting MaxInt64 would produce a ceiling nobody could pay.

- `if v[0] == '"' {`: A QUOTED value is not a number, even when its contents look like one. encoding/json will happily read `"512"` into a json.Number, and accepting it would be an under-bound rather than a convenience: a provider whose parser rejects the string ignores the field and applies its OWN default, which can be larger than the 512 this layer would then have bounded at. Unreadable is the honest answer — the field is present and this layer cannot say what it means.
- `if !safeToEvaluate(string(num)) {`: EXACT ARITHMETIC FROM HERE, not float64, because float64 loses exactly the digits that decide the answer. `100.00000000000000001` rounds DOWN to 100 before any ceiling can be taken; `9223372036854775808` and math.MaxInt64 both become the same float, so the range check passed and the conversion overflowed to a negative int64 — which then read as "no limit declared" and left the request unbounded. Every one of those is an under-bound, and AZ-27 pays for it as platform loss.
- `if !r.IsInt() {`: AN INTEGER-VALUED NUMBER OR NOTHING. `100.0` is accepted because several JSON serializers emit an integer that way and refusing it would 422 ordinary traffic; a GENUINE fraction is refused, because no provider takes a fractional token count and so nobody can say what one means.

  Rounding a fraction up instead looked conservative and was not: `1e-400` ceils to 1, so a body declaring a nonsense limit would have been authorized for a single token while a provider that ignored the field generated its full default. Unreadable is the answer that cannot be gamed.

### `maxNumberLiteral`

maxNumberLiteral bounds a cost field's raw JSON digits, and maxNumberExponent bounds its scale. A real token limit is four or five characters with no exponent at all; both are generous by orders of magnitude.

### `safeToEvaluate`

safeToEvaluate reports whether a JSON number literal is small enough to hand to big.Rat.

THE LENGTH ALONE IS NOT THE BOUND, and believing it was left a hole. `1e1000000` is nine characters and inside big.Rat's own limit, so SetString happily builds 10^1000000 — some three million bits — for a body that fits in a tweet. That is CPU and memory amplification on the request path, before admission, and it lands on DISABLED, SHADOW and unenrolled requests too: a billing inspection nobody is charged for becoming an outage.

So the EXPONENT is bounded explicitly. 10^100 is already far past int64, so nothing inside the bound can be a usable limit that this refuses, and nothing outside it costs more than a string scan to reject. Refusing is safe in both directions: unreadable is 422 for a credit-authorized row and nothing at all for an uncharged one.

- `return true`: an exponent of zero, however it was spelled
- `return false`: at least 1000, without needing to parse it

### `EstimateBodyTokens`

EstimateBodyTokens is the prompt estimate for an OPAQUE forward body.

It exists because passing nothing was a real under-bound: the ceiling then priced the entire input side at zero, so a forward's hold covered only its output bound and any request with a substantial prompt exceeded it — quietly, on every request, until AZ-29's breaker took the route offline.

The body is exactly the bytes that will be sent upstream, so its size is the one thing this layer knows without parsing, and the same characters-over-four heuristic the metered paths use (usagelimits.EstimateJSONStringTokens) turns it into a figure comparable with theirs. It is an ESTIMATE and inherits the same caveat as theirs. This figure remains useful for usage-limit estimates. Billing also receives the raw byte count and applies its own envelope allowance and safety margin; the usage heuristic alone must not determine the credit hold.

Zero is returned only when no body was captured, which is also the case in which Forward refuses to forward at all.

### `ForwardError`

ForwardError wraps a passthrough forward failure.

Callers that would otherwise substitute a friendly fallback response must detect this and surface a real error status instead. A passthrough caller explicitly opted out of every response transformation, so handing them a synthetic 200 "having trouble reaching the model" body would hide a real upstream failure behind a success — the exact opposite of what the flag asks for.

### `ForwardError.ClientMessage`

ClientMessage is what may be shown to the caller. Deliberately generic: client.Do failures surface as \*url.Error, whose string embeds the full target URL — scheme, internal hostname or IP, and port. Returning Error() verbatim would tell any authenticated caller the admin-configured provider's internal address every time it is briefly unreachable. The detailed cause is logged server-side in Forward.

### `UsageSource`

UsageSource tags token_usage rows produced by a passthrough forward.

Distinct from the normal "proxy" source on purpose: their counts come from the upstream's own accounting rather than anything core measured, so anyone reading usage data needs to be able to tell them apart.

### `RecordUsage`

RecordUsage writes one token_usage row for a forwarded request. Shared by every endpoint that honours the flag so the rows are identical in shape.

Every forwarded outcome remains a request fact, including successful responses without usage. usage_reported=false distinguishes unknown counts and cost from measured zeroes; the provider's finish reason and error class remain intact.

Capture follows the response. Production Submit durably journals the event before accepting it; a persistence failure is logged rather than changing the response the client has already received.

It returns whether it took OWNERSHIP of the usage-limit reservation, which is why it needs the limit service. Writing the row finalizes the reservation, and finalizing twice double-counts, so exactly one of this function and Forward's defer must discharge it — the return value is how they agree which. Every path that answers true discharges the group itself, including the ones where the row is never written.

- `if !usage.Found {`: Neither a usage service nor a gate: the row will never be written, and the finalize that rides on writing it will never happen either. Forward handed ownership over the moment it called this function, so returning silently here would leak the reservation for the whole limit window.

  FINALIZE, not cancel: this branch is reached only after the upstream was reached and reported real counts. When it reported none (a failure-only row) there is no group to hand back and the caller's defer still owns it.
- `usagelimitguard.FinalizeActualGroup(context.Background(), limits,`: ALL FOUR CLASSES. A cached forward consumes the cache-read tokens as surely as the uncached ones, so finalizing at prompt+completion let a heavily cached caller run 128k tokens against a limit that recorded 12.

  UNLESS THE REPORT CONTRADICTS ITSELF. The gated path two branches down refuses to rate an inconsistent report; this path has no gate and used to sum the four raw figures regardless, so a negative or overlapping upstream count finalized the quota below (or above) what was consumed. LimitTokens applies the unrated rule here: the headline pair plus the disjoint cache-write class, clamped at zero.
- `return false`: Neither counts nor a recordable failure. Nothing was handed over.
- `statusVal := status`: Passthrough is byte-for-byte: the client saw exactly what the upstream returned, so status IS the upstream's status. It is still recorded a second time as upstream_status, because the synthesized-502 path below (no status line ever obtained) leaves that column NULL — and "did the upstream answer at all" is the question an analyst asks first when a provider misbehaves. Without the second column every passthrough row read as "never reached", which is what sent the 2026-09-04 dev investigation into the gateway and Cloudflare before anyone curled the provider directly.
- `ExecutionID:   executionID(ids),`: A0 EX-1/EX-3, from the ONE minter. It falls back to a fresh mint only when no gate was wired in (the pre-billing configuration), because migration the schema relies on this column being populated unconditionally.
- `CacheReadTokens:     usage.CacheReadTokens,`: THE CACHE CLASSES, which this producer could not even decode before. Under Anthropic's schema they are DISJOINT from input_tokens, so a cached Claude Code forward reporting 120k cache-read, 8k cache-creation and 4 input was billed for four prompt tokens — about $0.000012 against a real ~$0.066 — and `token_usage.cache_read_tokens` was 0 on every passthrough row, so no dashboard showed the gap.
- `CacheCreation1hTokens: usage.CacheWrite1hTokens,`: The 1h part of the cache writes, a subset of CacheCreationTokens.
- `TotalTokens:   usage.LimitTokens(),`: The four classes are recorded as the provider SAID them — the evidence of an anomaly when they disagree — but the TOTAL is the figure the limit is finalized at (the row's writer finalizes the reservation from it, and so does the bypassed-ticket finalize below), so a contradicted report does not sum its impossible parts into the quota.
- `TeamID: usagetracking.PrincipalTeamID(c.Request.Context()),`: Same container as every other capture path. Passthrough is byte-for-byte on the RESPONSE, not on attribution — the spend is still the credential's, and the credential still belongs to a team.
- `UsageLimitReservationGroupID: reservationFor(ids, usage),`: Record FINALIZES the reservation as part of writing the row, so the group has to be on the event. Without it the row was written, Forward's deferred discharge was suppressed because it had been, and nothing released the reservation.

  ONLY when the upstream reported counts. A failure-only row discharges nothing — Forward's defer owns that reservation, and this function answers false to say so.
- `cost, priced := RateUsage(ids.Dialect, ids.ProviderPricing, usage)`: Cost to serve, from the provider model's catalog lines and the counts the upstream reported. Only the row with counts can be priced; the failure row above stays NULL, as does every request whose model has no price line.
- `if usage.AudioSeconds > 0 {`: A transcription has no token figures for the catalog estimate to price, so an unbilled row carries its seconds' price explicitly: at the price it is SOLD at, which under PRICE_SOURCE=offerings is not the cost to serve.
- `applyLatencyAndUpstream(&event, usage)`: The failure-only row above always carried latency and the request metadata; this row — the one every SUCCESSFUL forward writes — carried neither, so token_usage had duration, user agent, request id and api key on its 502s and NULL on its 200s (every success row, while every failure row carried them). Latency monitoring, per-key attribution and request-id lookups all keyed off the wrong half of the table.
- `if c != nil {`: The metadata includes the caller's workload class (X-Tokevo-Workload-Class): stamping it here is what puts the class on the rows that recorded tokens.
- `if ids.Gate != nil {`: SETTLE, synchronously (ADR-0002 AT-16/AT-17)

  The fire-and-forget goroutine that used to write this row is GONE. AT-16 names it directly: a settlement dropped because the process restarted mid-goroutine is a charge nobody can reconstruct or a hold nobody releases, and the goroutine's own compensating finalize could not run either. The settle context is derived inside the gate with context.WithoutCancel, which is what used to require context.Background() here — cancellation was the only thing that needed dropping, and Background() also threw away the trace and the request id.
- `log.Error().`: The provider contradicted its own schema — a negative count, or an OpenAI `cached_tokens` larger than the prompt it is a subset of. Logged where an operator will see it, and settled with NO rated figure rather than from numbers that cannot all be true. Repairing it would invent a breakdown the provider never reported.
- `Outcome:         passthroughOutcome(status, usage),`: The upstream answered and reported usage — usage.Found is the guard above. Status and delivery errors classify the outcome. Reported tokens remain usable on a 4xx; policy V1 charges evidenced cost (AT-39).
- `UsageKnown:       !usage.Inconsistent,`: Presence, less any report that contradicts itself. It was an unconditional `true` while only two classes existed and nothing could disagree.
- `CacheReadTokens:  usage.CacheReadTokens,`: Priced on their OWN catalog lines (per_1k_cache_read_tokens, per_1k_cache_creation_tokens), which is the whole reason the prompt figure above is the DISJOINT one.
- `CacheWrite1hTokens: usage.CacheWrite1hTokens,`: The 1h part of the writes, priced at per_1k_cache_creation_1h_tokens or, on a catalog without that line, at the cache-creation rate.
- `Images: int64(usage.Images),`: The Images API's whole-unit count: what the per_image line rates.
- `AudioInputSeconds: int64(usage.AudioSeconds),`: A transcription's billed seconds: what per_1k_audio_input_seconds rates.
- `usagelimitguard.FinalizeActualGroup(context.Background(), limits,`: THE RESERVATION IS ONLY DISCHARGED HERE FOR A BYPASSED TICKET, which is the one case with no attempt and no finalizer behind it. An earlier version finalized on every failure using `event.CostUSD` — which this producer never populates, so it was a literal ZERO — and FinalizeReservationGroup selects only rows still `reserved`, so that zero would survive the real settlement and let a customer walk past their cost limit permanently.

  FINALIZE rather than cancel: the upstream was reached and the capacity was genuinely consumed, so handing it back would be as wrong as keeping it held.
- `if err := svc.Record(c.Request.Context(), event); err != nil {`: No gate: the pre-billing shape, kept so the passthrough tests stay meaningful without a billing stack. Synchronous for the same reason as above.

### `applyBYOK`

applyBYOK meters a row the organization's own key served: the internal price as the row's cost, the list value beside it, and zero cost to serve — the upstream bills the organization, not Tokevo. usage is nil on the failure-only row, which then costs nothing.

The byok_internal cost basis also keeps an auto-routed row out of the routing report's savings: usagetracking.withRouteBaseline records no baseline for it, since a catalog-priced baseline beside the internal price would report the organization's discount as a routing saving.

### `executionID`

executionID is the canonical A0 EX-1 generation id for a passthrough row.

The gate's id when there is one; a fresh mint when no gate is wired in. It is never left nil: the schema drops the interim uniqueness guard on the proxy request_id namespace and relies on this column being populated on every row in every mode (EX-3).

### `reservationFor`

reservationFor is the usage-limit group a row discharges, and it is nil unless the upstream actually reported counts.

Putting the group on a FAILURE-only row would finalize the reservation from inside Record while Forward's defer — which that row does not suppress, because RecordUsage answers false for it — finalizes it again. Exactly one of them may.

### `poolCredentialID`

poolCredentialID is the pool id of a credential, nil for the provider key.

### `principalTeamOf`

principalTeamOf is the credential's container, nil-safe in c.

### `sourceOf`

sourceOf is the usage row's source column: the host route's own when it gave one, UsageSource otherwise.

### `routingTargetOf`

routingTargetOf is the model actually executed upstream: the substituted provider id when the body was rewritten, the caller's model otherwise.

### `upstreamRequestIDOf`

upstreamRequestIDOf is the request id the CLIENT saw on this response: the upstream's own request-id header when it sent one (the forward mirrors it), else the gateway request id the RequestID middleware put on the response. It is what Claude Code records as api_request.request_id, so Insights can join the telemetry event to this row without guessing from time.

A stream core started early carried Tokevo's headers, not the upstream's, so the id the client saw there is the gateway's.

### `applyLatencyAndUpstream`

applyLatencyAndUpstream copies what the relay measured onto a usage event: wall-clock duration, time to first byte, and the status the upstream actually answered with. Zero values mean "not measured" / "never answered" and are left NULL rather than written as 0, so a NULL upstream_status keeps its meaning as the unreachable marker.

## providercost.go

Cost to serve: what the PROVIDER charged for a request, from the catalog's price lines for the provider model that served it.

The row's estimated_cost_usd is the price Tokevo charges, priced from the catalog by model id. This is the other side of that margin. It is computed here, on the request path, because this is the one place that holds both the provider model (with its Pricing) and the token counts the upstream reported — recomputing it later from history would mean guessing which catalog row a request used at the time.

The catalog stores integer micro-USD per THOUSAND tokens. The arithmetic stays in integers until the final scaling: micro \* tokens / 1000 / 1e6, so what is written is exact to the twelve decimals the column carries.

### `RateUsage`

RateUsage prices the usage the upstream reported against pricing, in the units of dialect, the producer's own (UsageIdentity.Dialect): what the request IS, never what its response looks like.

AN IMAGE OR A TRANSCRIPTION IS RATED ON ITS WHOLE UNITS ALONE, as the settlement rates its charge (billingceiling Dialect.RatedUsage): the image count or the billed seconds the upstream reported. Every other dialect is rated on its tokens, even when its response carries a top-level `data` array the usage scanner counts as images.

- `if fiveMin, oneHour := tokenusage.CacheCreationSplit(usage.CacheWriteTokens, usage.CacheWrite1hTokens); one...`: One-hour cache writes on their own line when the provider model has one, and at the cache-creation rate otherwise.
- `quote := routingcost.ForRequest(*pricing, units)`: A request-only tariff is a complete alternative to token pricing.

### `providerPricingOf`

providerPricingOf is the price the cost to serve is rated at, or nil when there is none. With PRICE_SOURCE=offerings it is the serving offering's cost version (its Pricing holds the sell price by then); otherwise the provider model's own lines, the legacy price.

### `sellPricingOf`

sellPricingOf is the price pm is sold at: its Pricing, which PRICE_SOURCE=offerings has set to the serving offering's sell price and every other mode leaves at the legacy price; nil when it has none.

### `shadowCostOf`

shadowCostOf is the offering cost version the cost to serve is compared with under PRICE_SOURCE=shadow: nil outside shadow, and a pointer to an empty price when the offering has no cost version.

### `shadowCostUnavailable`

shadowCostUnavailable reports, under PRICE_SOURCE=shadow, that pm's cost version is not the producer's: the served offering was remapped, rebound or removed since its row was cached (Offering.ProducerChanged).

### `observeShadowCost`

observeShadowCost counts the shadow comparison of the cost to serve: the legacy figure (written) against the offering cost version's (compared only). Two sides with no figure are unavailable, never a match, and so is a row whose usage was not reported (observeShadowCostUnavailable).

### `observeShadowCostUnavailable`

observeShadowCostUnavailable counts a shadowed row with no reported usage: neither side has a cost to compare.

## stage_metrics.go

### `ModelResolutionOutcome`

ModelResolutionOutcome classifies a dialect handler's provider-model selection for the model_resolution admission stage: found on the platform catalog is ok, an unknown model is rejected (it may still be served by the organization's own key, which byok_route times), and any other resolver failure is an error.

### `ObserveModelResolution`

ObserveModelResolution records the model_resolution stage (`tokevo/auto` routing plus provider-model selection) from start.
