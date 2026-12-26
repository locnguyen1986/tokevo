# tokevo-services/services/core/internal/infra/inference

## capacity.go

### `capacityGroup`

capacityGroup identifies the upstream ENDPOINT — the thing whose capacity is actually shared — rather than the provider row, so two rows pointing at one base URL share a bucket.

### `modelScopeKey`

modelScopeKey identifies ONE MODEL ON ONE ENDPOINT, which is the granularity an upstream 429 usually describes.

The group comes first and the model is appended after a "|": a model name is caller-supplied and may contain almost anything, including a colon (openai/gpt-5:latest), so putting it last keeps a crafted name from forging a different scope — trafficlimit splits an override key on its FIRST colon, and everything after it is opaque.

### `InferenceProvider.capacityBuckets`

capacityBuckets is the admission list.

The model bucket carries NO LIMITS of its own unless an operator writes a "model:\<group>|\<name>" override — it is here so that a model-scoped cooldown is actually READ on admission. Concurrency and rate still aggregate at the provider and account buckets exactly as before; adding a third bucket with a zero limit changes nothing about what is enforced.

### `InferenceProvider.cooldownBuckets`

cooldownBuckets picks what a 429 parks: THE NARROWEST SCOPE THAT IDENTIFIES WHAT THE UPSTREAM REFUSED.

It used to park the whole provider, which is how one model's quota took every other model on that endpoint down with it — on this deployment, repeatedly. A 429 names a model far more often than it names an endpoint, so the model is what gets parked and the sibling models keep flowing.

The exception is a POOL credential, and it is not a compromise: a pool's whole mechanism is rotating away from an exhausted token, which requires cooling the ACCOUNT so the next attempt picks a different one. Parking the model instead would block it across every token in the pool and defeat the rotation. A pool knows which account was refused; a provider key does not, so for a provider key the model is the finest thing available.

The cost of narrowing: a genuinely endpoint-wide exhaustion now takes one 429 per model to park fully, instead of one 429 for all of them. That is the deliberate trade — a few extra upstream refusals against never again taking out models the upstream never complained about.

- `if cred.IsPool() || cred.IsOrgKey() {`: An organization's own key is the same shape: the 429 is about that org's upstream account, and parking the model would refuse the model for every other organization on the endpoint.
- `return []trafficlimit.Bucket{ip.capacity.Bucket("provider", group)}`: Nothing identified the model — an unparsed body, or a route that does not carry one. Falling back to the endpoint keeps a real refusal from being dropped on the floor, which is worse than being too broad.

### `InferenceProvider.ReservePassthrough`

Called before billing admission for the first attempt, and again before each credential rotation. Raw credentials never enter the capacity database.

### `defaultCooldownMax`

defaultCooldownMax is the ceiling applied when no configured one is available -- a nil config in tests, or a non-positive setting. It matches the shipped INFERENCE_COOLDOWN_MAX (60 s), so a provider built without a configuration parks no longer than a configured one.

### `runtimeCooldownMax`

runtimeCooldownMax resolves INFERENCE_COOLDOWN_MAX from the live configuration snapshot, so an admin edit applies to the NEXT upstream 429 rather than the next deployment.

That timing is the whole point. A cooldown is written when an upstream refuses us and it parks that provider for every caller until it expires; the moment an operator wants this number smaller is while they are watching a stale Retry-After hold their own traffic down. Requiring a restart to change it means the setting is least reachable exactly when it matters most.

### `InferenceProvider.cooldownMaxNow`

cooldownMaxNow is the nil-safe read. A provider built by a test that never set the resolver still gets the shipped ceiling rather than a zero one, which retryDelay would otherwise read as "no ceiling configured".

### `retryDelay`

retryDelay converts an upstream Retry-After into a cooldown, never exceeding maxDelay. Every branch is clamped: an upstream that asks for an hour, a date far in the future, and the no-header fallback alike.

- `if int64(seconds) >= int64(maxDelay/time.Second) {`: Compare in seconds before scaling: a large Retry-After multiplied into a Duration first would overflow int64 and go negative.

## inference_provider.go

### `InferenceProvider.cooldownMax`

cooldownMax is READ PER 429, never captured. It bounds how long one upstream refusal parks a provider for every caller, so an operator shortening it is usually doing so DURING the outage it is causing — a value fixed at construction would make them wait for a restart to end an incident. See cooldownMaxNow.

### `InferenceProvider.keepAlive`

keepAlive and idleTimeout are read per forward for the same reason: they are the switches an operator reaches for while streams are failing.

### `NewInferenceProvider`

- `return &InferenceProvider{`: The boot value is not read here: cooldownMaxNow resolves it from the runtime snapshot on every use, and that snapshot starts as this cfg.

### `listWithManualModels`

listWithManualModels is the provider's own model list plus the ids an administrator typed for it (domainmodel.ManualModelIDs). Typed ids replace the list only when the provider answers that it has none; a refused key or a failed call stays an error, so it can never read as a shorter list.

### `InferenceProvider.createRestyClientWithKey`

createRestyClientWithKey builds the upstream client. cred selects the secret and its scheme (domain/routing/credentialsource): nil means the provider row's own key in its native per-kind header; a Claude Pool credential arrives as SchemeBearer.

- `var apiKey string`: Determine the credential: use the one handed in if any, otherwise resolve the provider's stored key (auth-service marker → fetch; legacy ciphertext → local decrypt).
- `var upstreamHeaders map[string]string`: upstreamHeaders are the configured extra headers of the credential that is used: the handed-in one's, else the provider row's own.
- `if strings.TrimSpace(apiKey) != "" && strings.ToLower(apiKey) != "none" && scheme == credentialsource.Schem...`: Set authorization header, using the scheme each provider kind expects. SchemeBearer overrides the per-kind switch: a Claude subscription setup-token is accepted by api.anthropic.com only as Authorization: Bearer (x-api-key answers 401), and still wants Anthropic-Version.
- `for name, value := range upstreamHeaders {`: After the defaults, so a configured Anthropic-Version wins; a configured header can never name an auth header (NormalizeUpstreamHeaders).

## memory_writer.go

### `MemoryWriter`

MemoryWriter is the http.ResponseWriter a server-made call streams into: the answer collected in memory, capped at a limit. Writes past the cap report success so the copy runs to completion and usage is still measured; the surplus is dropped. It is not safe for concurrent use: read it only once the forward has returned.

### `NewMemoryWriter`

NewMemoryWriter returns a writer that keeps at most limit bytes.

### `MemoryWriter.Bytes`

Bytes is what was kept.

## native_models.go

### `NewInferenceProviderWithPool`

NewInferenceProviderWithPool is the production constructor. It is the only one that reaches connected computers.

### `InferenceProvider.listNativeModels`

- `doc, err := fetchNativePrices(ctx, cfg.PricingURL)`: No subscription secret is ever attached to the operator's price feed.

## passthrough.go

### `PassthroughUsage`

PassthroughUsage is what a passthrough forward manages to learn about token consumption. Every field is best-effort: a provider that reports no usage leaves Found false, and billing falls back to whatever the caller estimated.

### `PassthroughUsage.PromptTokens`

PromptTokens is the prompt figure DISJOINT from CacheReadTokens, because that is the shape the price catalog charges: per_1k_prompt_tokens and per_1k_cache_read_tokens are separate lines. The two dialects arrive differently — Anthropic's cache classes are already disjoint from input_tokens, OpenAI's cached_tokens is a SUBSET of prompt_tokens — and wireUsage normalizes both onto this shape. See mergeWireUsage.

### `PassthroughUsage.Images`

Images is the number of entries in a JSON response's top-level `data` array: what an Images API answer (`/images/generations`, `/images/edits`) produced. It is the evidence for the per_image unit, so a response that carries images counts as Found even when the upstream sent no usage block. Zero on every other dialect.

### `PassthroughUsage.AudioSeconds`

AudioSeconds is the billed duration a transcription reported in its `usage: {"type": "duration", "seconds": n}` block, rounded up to whole seconds. Zero on every other dialect.

### `PassthroughUsage.CacheReadTokens`

CacheReadTokens and CacheWriteTokens are the two cache classes, and they are NOT optional extras on a billed row.

This scanner used to have no field for either, so `cache_read_input_tokens` and `cache_creation_input_tokens` could not even be decoded. Under Anthropic's schema those are disjoint from `input_tokens`, so a cached Claude Code forward reporting 120k cache-read, 8k cache-creation and 4 input was charged for FOUR prompt tokens: about $0.000012 against a real ~$0.066 — and recorded as a fully-evidenced capture with loss_kind NONE, so nothing alerted and `token_usage.cache_read_tokens` was 0 on every passthrough row.

### `PassthroughUsage.CacheWrite1hTokens`

CacheWrite1hTokens is the part of CacheWriteTokens that was written with a one-hour TTL (Anthropic's usage.cache_creation.ephemeral_1h_input_tokens). It is a SUBSET of CacheWriteTokens, not a fifth class, so every total above is unchanged by it; the rest of CacheWriteTokens is 5m. An upstream that reports only the flat cache_creation_input_tokens leaves it zero, and those writes are metered as 5m.

### `PassthroughUsage.Inconsistent`

Inconsistent marks a report that contradicts its own schema — a negative count, or an OpenAI `cached_tokens` larger than the `prompt_tokens` it is a subset of. It is REFUSED rather than repaired: clamping a negative difference to zero prices the whole prompt at the cache-read rate and manufactures a charge from a breakdown the provider never reported. Evidence that does not satisfy the dialect's own schema is not evidence, so it takes AT-39's default rule.

### `PassthroughUsage.Contradiction`

Contradiction is what the provider actually sent, kept so the log names the anomaly rather than the value we happened to derive from it.

### `PassthroughUsage.Model`

Model is the model id the upstream echoed back, when it sent one. Recorded for observability only — passthrough never rewrites it.

### `PassthroughUsage.DurationMs`

DurationMs is upstream dispatch → last byte copied; FirstByteMs is dispatch → first response byte written to the client (the passthrough TTFT). Zero means unmeasured.

### `PassthroughUsage.UpstreamStatus`

UpstreamStatus is the HTTP status the provider answered with, or 0 when no status line was ever obtained (the forward failed before one arrived). Passthrough relays that status to the client verbatim, so it usually equals the row's status — but the ONE case where they differ is the one worth telling apart: a 502 the upstream said versus a 502 core synthesized because the upstream was unreachable. The recorder writes this into token_usage.upstream_status and leaves it NULL for the synthesized case, so the column is the "did we reach them" marker.

### `PassthroughUsage.ResponseHeader`

ResponseHeader is the upstream response header set as observed by core, for a credential source to read rate-limit and utilization figures. The client-facing copy is written by copyResponseHeaders, which strips the pooled account's own headers when a pool credential served the forward.

### `PassthroughUsage.ErrorBody`

ErrorBody is the head of the upstream body when the status was >= 400, so a credential source can tell a real rate limit from Anthropic's identity-shape rejection (which says only "Error"). Empty on success.

### `PassthroughUsage.ResponseID`

ResponseID is the upstream's own id for what it produced (`id` on an OpenAI completion or Responses object, `message.id` on an Anthropic stream), when one was seen. Lets a later request that names that id be routed to the same provider.

### `PassthroughUsage.BodyHead`

BodyHead is the first PassthroughRequest.CaptureBody bytes of the decoded upstream body, for data capture. Nil when nothing was asked for.

### `PassthroughUsage.Credential`

Credential is the credential that produced the response the client saw — the last one tried when RetryCredential rotated. Nil is the provider key.

### `PassthroughUsage.EarlyCommitted`

EarlyCommitted is set when core started the stream before the upstream answered (earlyCommit): the client got Tokevo's headers, not the upstream's, so the request id it saw is the gateway's.

### `PassthroughUsage.TotalTokens`

TotalTokens is the volume this forward consumed, summed across ALL FOUR disjoint classes so it cannot disagree with them.

It is what the usage-limit reservation is finalized at, and it used to be `prompt + completion` — which silently excluded the cache classes once they were decodable, letting a heavily cached caller consume 128k tokens against a limit that recorded 12.

### `PassthroughUsage.LimitTokens`

LimitTokens is the figure a usage-limit reservation is finalized at, and the total the usage row records.

For a CONSISTENT report it is TotalTokens: all four classes, for the reason given there. For a report that contradicts itself — a negative count, or an OpenAI `cached_tokens` larger than the prompt it is a subset of — the four figures cannot all be true, and summing them anyway lets a malformed upstream count finalize a limit far from what was consumed: a negative class releases more quota than the request used, and an overlapping cache class charges the same tokens twice. The money path already refuses to RATE such a report (`UsageKnown: !Inconsistent`, settled through `limitTotalFor`'s unrated branch); this is the same rule for the quota, on the path that has no gate to apply it. The unrated branch's shape: the headline pair plus the cache-write class, which is disjoint in every dialect that reports it, each clamped at zero — never negative, never doubled. Cache-read is left out because in a contradicted OpenAI report it IS the contradicted figure, and in Anthropic's disjoint schema a contradiction is a negative count, never an overlap.

### `hopByHopHeaders`

hopByHopHeaders must not be forwarded across a proxy hop (RFC 7230 §6.1). Connection-specific by definition; copying them corrupts framing.

### `callerAuthHeaders`

callerAuthHeaders carry the CALLER's credential. They are dropped and replaced with the provider's own — an upstream must never see a Tokevo API key or delegation JWT.

### `callerIdentityHeaders`

callerIdentityHeaders are set on the request by core's own auth middleware (and by the gateway before it) once the caller is known: who they are, their email, scopes and organization. They exist for core's handlers, not for the provider — a third-party model API has no business learning a member's email or org id — so a forward drops them along with the X-Tokevo-Authz-\* family.

### `networkHeaders`

networkHeaders describe the path the caller's request took to Tokevo: the caller's address, the public host and the proxies in between. A provider must not learn them. networkHeaderPrefixes are whole families of the same.

### `browserHeaders`

What a browser says about the page that called Tokevo. Some providers refuse any request with an `Origin`, so an app in a browser, or the CLI's administrator calls, got an empty 403. A provider has no use for the page's address either. `browserHeaderPrefixes` are whole families of the same.

### `tokevoClientHeaders`

tokevoClientHeaders are Tokevo's own request metadata: the launch and run ids `tokevo launch` and the outcome API mint, the workload class, the client name the launchers declare, the request tags, the member's data capture choice (docs/reference/tags.md) and the fallback models a request names. Core reads them for usage attribution (handlers/inference/usagemeta, outcomes) and fallback (handlers/inference/modelroute) and no upstream does, so a forward drops them rather than leak internal identifiers to a third party.

Deliberately NOT here: X-Claude-Code-Session-Id (an upstream model relay uses it for session affinity), the anthropic-\* family (part of the Messages API), and x-codex-turn-metadata (the relay reads it, optionally scrubs it, and forwards it upstream; stripping it here would change what the relay sends upstream).

### `internalHeaderPrefix`

internalHeaderPrefix is the gateway → core authorization family; nothing under it may leave core.

### `PassthroughRequest`

PassthroughRequest describes one byte-for-byte forward.

### `PassthroughRequest.Path`

Path is appended to the provider's selected endpoint, e.g. "/messages" or "/chat/completions". The endpoint already carries the API version prefix (base_url is ".../v1"), matching how the non-passthrough clients build their URLs.

### `PassthroughRequest.Body`

Body is the caller's request body, unmodified. Forwarded verbatim.

### `PassthroughRequest.Header`

Header is the caller's request header set. Hop-by-hop and caller-auth headers are removed; everything else (including anthropic-version, anthropic-beta and Accept) is forwarded as sent.

### `PassthroughRequest.Credential`

Credential, when set, replaces the provider row's own key (domain/ credentialsource). The Claude Pool sets it; nil is today's behaviour.

### `PassthroughRequest.ResponseHeader`

ResponseHeader is added to the client-facing response on top of the upstream's own headers (the forward's generation id). Headers, never body.

### `PassthroughRequest.RetryCredential`

RetryCredential, when set, is asked once per upstream credential rejection (401, 403, 429) BEFORE anything is written to the client: it receives the status, headers and the head of the error body and answers with the next credential to try, or false to relay this answer as is. The Claude Pool rotates through its tokens here. The request bytes are re-sent unchanged; only the credential differs.

### `PassthroughRequest.CaptureBody`

CaptureBody asks for the first N bytes of the upstream body to be kept on PassthroughUsage.BodyHead (data capture). 0 keeps nothing.

### `PassthroughRequest.Model`

Model is the model id the UPSTREAM sees — the rewritten name where one was applied, the caller's otherwise. It scopes the capacity bucket a 429 parks, so it has to be the name the provider is rate-limiting, not the one the caller happened to type.

Empty is tolerated and falls back to parking the endpoint; see cooldownBuckets.

### `PassthroughRequest.AbandonOnRejection`

AbandonOnRejection, when set, is asked about every upstream answer the credential could not serve (401, 403, 429, 5xx) BEFORE anything is written to the client — never after an early commit started the stream. Answering true returns an \*AbandonedError instead of relaying the answer, so the caller can serve the request another way — an organization's own key (bring your own key) falling back to Tokevo capacity. Nothing reaches the client on that path.

### `PassthroughRequest.SessionKey`

SessionKey is the request's routing-only session key (domain/routing/sessionrouting Endpoint: HMAC over the organization and the client's session). When set, the endpoint is chosen by rendezvous hashing with bounded load instead of round-robin, so a session's turns stay on the replica holding its prefix cache. Zero keeps round-robin. It is internal: nothing about it is sent upstream.

### `PassthroughRequest.Stream`

Stream is whether the caller asked for a streamed response. It lets a forward on one of the three dialects start the stream itself when the upstream is slow to answer (earlyCommit); false keeps every other forward exactly as it was.

### `PassthroughRequest.OnUsage`

OnUsage, when set, is given the usage the provider has reported so far while an event stream is still running (usageProgress). It is called on the goroutine that relays the stream, so it must not block. The usage this forward returns is the final one and is never handed to it.

### `PassthroughRequest.Output`

Output, when set, rewrites a successful answer on its way to the client (guardrails: restore cloaked stand-ins, mask or block output). Usage is still metered from the provider's own bytes. nil keeps the answer byte-for-byte, which is every forward without output guardrails.

### `ResponseFilter`

ResponseFilter rewrites an answer for the client. Body handles a complete non-streaming JSON answer (returning the status and body to send); Stream wraps the client writer of an event stream (Close flushes what it held).

### `ResponseFilter.Unfilterable`

Unfilterable is asked when an answer cannot be screened (too large to hold, an encoding core cannot decode): refuse false relays it as is, otherwise status and body replace it.

### `readCloser`

readCloser reads a decoded answer and closes the provider's body.

### `maxFilteredBody`

maxFilteredBody bounds a non-streaming answer held for output guardrails; a larger one follows the filter's Unfilterable answer.

### `AbandonedError`

AbandonedError is ForwardPassthrough's answer when AbandonOnRejection took an upstream rejection back: nothing was written, and the caller owns the request again. It carries what the upstream said so the credential source can still observe it.

### `isAbandonable`

isAbandonable is the status set AbandonOnRejection is consulted for: the credential rejections, a 404 (the account does not have the model), and 5xx.

### `rejectionBodyCap`

rejectionBodyCap bounds how much of a rejected attempt's body is read before deciding to rotate credentials; Anthropic's shape rejection is a few bytes and a rate-limit envelope is well under a kilobyte.

### `maxCredentialRotations`

maxCredentialRotations is a defensive ceiling on RetryCredential rotations per forward. The credential source bounds itself (the Claude Pool's per-request retry cap); this exists so a hook that never declines still terminates.

### `isCredentialRejection`

isCredentialRejection is the status set RetryCredential is consulted for.

### `sessionPicker`

sessionPicker is the session-aware endpoint choice infra/router provides. Declared here so a test router that only round-robins still works.

### `InferenceProvider.pickEndpoint`

pickEndpoint chooses the endpoint for one forward; release (never nil) ends its in-flight count.

### `InferenceProvider.ForwardPassthrough`

ForwardPassthrough proxies one request to a provider with no transformation of the request at all, streams the response straight back to w, and reports whatever usage it could scrape on the way past.

The response is copied to the client as it arrives — required for SSE, where buffering would destroy the streaming the caller asked for. Usage is extracted by tee'ing the same bytes through a scanner, so observing it never changes what the caller receives.

Returns the upstream status code (0 when the request never got that far) so the caller can record it. Once the first byte has been written, the status is already committed: a later read error can only be logged, not reported.

- `selectedURL = req.Provider.BaseURL`: Same fallback ladder as createRestyClientWithKey: an unhealthy or unset endpoint list still tries base_url before giving up.
- `if (base == "https://api.deepseek.com/v1" || base == "https://api.deepseek.com") &&`: DeepSeek serves the Anthropic dialect under a separate versioned prefix.
- `endpoint := inferencemetrics.EndpointFamily(req.Path)`: Upstream timing and one span per attempt; see passthrough_timing.go. None of it touches the request or the answer.
- `dataWriter := newFlushWriter(w, func() { firstByteAt = time.Now() })`: dataWriter is the client writer every upstream byte goes through; it stamps the first-byte time, which keep-alives bypass.
- `keepAliveEvery := ip.keepAliveNow()`: Early commit needs keep-alives: a stream started with nothing to follow would be cut by the edge's idle timeout all the same. So STREAM_KEEPALIVE_INTERVAL=0 turns both off (see config).
- `var idle *idleWatch`: failed is every error return from here on: before the stream was started it is the forward error it always was; after, the client already has a 200, so it gets an error event and the caller a CommittedStreamError.
- `replay    []byte`: replay is the head of a rejected attempt's body that was read to decide on rotation and must still reach the client when rotation stops.
- `defer func() {`: The open attempt's span (the relayed one, or one handed back) ends with the function; a rotated or failed attempt ended its own.
- `upstreamReq, err := http.NewRequestWithContext(httptrace.WithClientTrace(attemptCtx, upstreamConnTrace), me...`: bytes.NewReader, not strings.NewReader(string(...)): the latter copies the whole body just to wrap it, which matters for a proxy carrying multi-MiB requests. Rebuilt per attempt because a body reader is single-use. The trace only counts whether the connection was a pooled one (tokevo_upstream_conn_reused_total); it changes nothing on the wire.
- `upstreamReq.ContentLength = int64(len(req.Body))`: Content-Length must describe the body we actually send, not whatever the caller declared (a proxy in front of us may have re-chunked it).
- `if idle == nil && idleTimeout > 0 {`: The idle clock starts with the first attempt and restarts with each one; admission above is not upstream silence.
- `inferencemetrics.ObserveCooldownPark(string(req.Provider.Kind), trafficlimit.ClampCooldown(park))`: What was stored, after the store's own clamp — not what the upstream asked for.
- `abandon := func() bool {`: Only while nothing has been written: once core started the stream (earlyCommit), the client holds a 200 and the rejection is relayed as an error event like any other; there is no request left to hand back.

  Credential rotation goes FIRST (ADR-0005 VM-5): a 429 on one pooled account moves to the next account of the same provider, and only when the credential source declines is the attempt handed back for a fallback to another candidate.
- `head, _ := io.ReadAll(io.LimitReader(resp.Body, rejectionBodyCap))`: A credential rejection, and a caller who may have another credential. Nothing has been written to the client yet, so this is the one place a rotation is still possible.
- `replay = head`: Preserve the provider's actual rejection and billing evidence when another account cannot be admitted. No retry was sent.
- `var filteredBody []byte`: Mirror the upstream's own headers and status before touching the body, so content type, SSE framing and rate-limit headers reach the caller intact.

  Request-Id is the one header BOTH sides set: the RequestID middleware puts the gateway's id there so every client sees one, and an upstream that sends its own (Anthropic does) must replace it rather than be appended to it — the client records exactly one id, and the usage row records the same one (usagemeta.UpstreamRequestID).

  A stream core already started (earlyCommit) sent its status line and Tokevo's own headers; the upstream's arrive too late for the wire and are left alone. They are still on usage.ResponseHeader for the credential source, and the usage row records the gateway request id the client did see (PassthroughUsage.EarlyCommitted). Output guardrails (req.Output): a successful plain answer is either held whole and filtered (non-streaming) or relayed through the stream filter. The provider's own bytes still feed the usage scanner below.
- `outputFiltered := false`: outputFiltered means req.Output screens this answer on one of the paths below; a committed stream answered with a whole body is screened where it is re-sent as a stream.
- `decoded, closeDecoder, decodeErr := decodeResponseWithLimit(resp.Body, enc, 1<<62)`: The forward asked for identity, but nothing makes the provider comply. Decode here so the filter (and the client) see the plain answer; the client is sent it unencoded.
- `outputFiltered = true`: screened when re-sent as a stream, below
- `for name, values := range req.ResponseHeader {`: Tokevo's own headers are authoritative: an upstream that happens to send one of them (or a proxy in between) must not shadow the value the ticket minted, so mirrored values are replaced, not appended to.
- `w.Header().Set("X-Accel-Buffering", "no")`: An NGINX in front of Tokevo buffers proxied responses by default, which holds SSE chunks back; this header opts the stream out. It is set, not mirrored: an upstream's value was meant for the upstream's own proxy, not for Tokevo's edge.
- `w.Header().Set("Content-Type", typed.ContentType())`: A filter that renders another format (the transcription route's text from upstream JSON) names its own type.
- `var observer io.Writer = scanner`: The content detector rides along only on a successful event stream; every other answer is observed by the scanner alone, as before.
- `decoded, closeDecoder, decodeErr := decodeResponseWithLimit(body, encoding, 1<<62)`: The client was promised a plain stream, so an encoded answer is decoded on the way through, and observed as the plain text it is.
- `cancelUpstream()`: An encoding core cannot decode (zstd, say) cannot be passed on as the plain stream the client was promised, and holding it to fail later would only let the provider generate an answer nobody will get. Stop the upstream now and end the stream; with nothing delivered, nothing is evidenced or charged.
- `failStatus, message := http.StatusBadGateway, "the provider's response encoding is not supported"`: An error keeps its own status, so the event's type and code still say what the provider said (a 429 stays a rate limit).
- `var heldBody *cappedBuffer`: heldBody holds what the upstream sent when a committed stream cannot relay it as is: an error status, whose head becomes an error event, or a success that is not an event stream, which is re-sent as one.
- `clientWriter = io.Discard`: already written whole; the copy below only feeds the usage scanner
- `if content != nil && plainEncoding(encoding) {`: Only a stream observed as plain text: a compressed one is trusted once its checksum has been read, at the end.
- `undelivered := false`: undelivered is a committed answer core could not pass on. It is not charged: the client never received it, and not because it went away.
- `head := []byte(scanner.ErrorBody())`: The upstream's own error, decoded, when the scanner kept one; the raw head otherwise.
- `whole := heldBody.Bytes()`: A streaming request answered with a whole non-streaming body. It is re-sent as the stream the dialect would have produced, so the client receives exactly what the usage row charges for.
- `status, filtered := req.Output.Body(resp.StatusCode, whole)`: Output guardrails run on the whole answer before it is re-sent: a refusal ends the stream as the dialect's error event.
- `log.Warn().Err(copyErr).`: The status line is already out; all we can do is record it.
- `usage := scanner.Usage()`: Never nil: error rows need latency even when no usage was parsed, and callers already treat Found=false as "no usage".
- `log.Warn().Err(observationErr).Str("provider", req.Provider.DisplayName).`: A decoder can produce a complete-looking usage object before failing its checksum. Never settle from unverified observation bytes.
- `usage = &PassthroughUsage{}`: An undelivered answer keeps no usage evidence, so settlement releases the hold instead of charging for what core threw away.
- `if commit.committed() || isEventStream(resp.StatusCode, resp.Header) {`: A stream the client was reading — an event stream the upstream answered with, or one core started itself — is counted by how it ended. An upstream error status relayed as an SSE error event on a started stream is an upstream error; so is an in-stream error event the scanner saw.

### `copyForwardableHeaders`

copyForwardableHeaders copies every caller header except the hop-by-hop set, the caller's own credentials and identity, the headers that describe its network path, and Tokevo's own client metadata. Anything else — anthropic-version, anthropic-beta, Accept, Content-Type, custom headers — is forwarded as sent, because a passthrough provider may depend on headers core knows nothing about.

- `if http.CanonicalHeaderKey(name) == "Content-Length" {`: Content-Length is set from the real body length by the caller.

### `copyResponseHeaders`

copyResponseHeaders mirrors the upstream response headers, minus hop-by-hop.

- `if pooled && isPooledAccountHeader(name) {`: A pooled credential is a shared subscription account. Its rate-limit utilization, reset times and organization/workspace ids describe the account, not the caller, and must not reach members.

### `maxRelayedRetryAfter`

maxRelayedRetryAfter bounds the Retry-After an upstream 5xx carries to the client. Codex 0.158+ sleeps until that deadline at both of its retry layers before re-sending a turn, and an organization's own provider key (BYOK, no fallback) relays the provider's 5xx as sent, so an upstream asking for an hour would hold a coding turn for an hour. A 429 is relayed exactly: Codex treats every 429 as final, and other clients read its value as the provider's own rate-limit answer (cooldown_cap_test.go). Tokevo's own refusals ask for 1-5 s and are written after this, untouched.

### `capRelayedRetryAfter`

capRelayedRetryAfter rewrites a relayed Retry-After that asks for longer than maxRelayedRetryAfter (delta-seconds or an HTTP date) to that bound in delta-seconds. Shorter, past and unparsable values are left as sent.

### `isPooledAccountHeader`

isPooledAccountHeader reports whether a response header describes the upstream account rather than the response.

### `applyProviderAuth`

applyProviderAuth injects the provider's credential using the same per-kind scheme as createRestyClientWithKey, so passthrough and transformed requests authenticate identically.

- `credentialsource.ApplyUpstreamHeaders(h, cred.Headers)`: The credential's configured upstream headers (anthropic-workspace-id and the like) replace any caller value of the same name, and go first so the defaults below (Anthropic-Version) apply only when none was configured. No configured header can name an auth header (NormalizeUpstreamHeaders), so nothing set here is overwritten by, or overwrites, the key.
- `if cred.Scheme == credentialsource.SchemeBearer {`: The caller's own Authorization was already stripped by callerAuthHeaders, so setting it here cannot collide with anything the customer sent.

### `flushWriter`

flushWriter flushes after every write so SSE chunks reach the client as they arrive instead of sitting in the response buffer. A ResponseWriter that cannot flush degrades to plain writes rather than failing. onFirst fires once, before the first write, so the caller can timestamp the passthrough TTFT; nil disables it.

### `meteredDelivery`

Once delivery fails, continue reading metering evidence without retrying writes to the disconnected client. The upstream context bounds the drain.

## passthrough_commit.go

### `defaultStreamEarlyCommit`

defaultStreamEarlyCommit is used when no configuration snapshot is available (a nil config in tests) or a provider was built without the resolver.

### `runtimeStreamEarlyCommit`

runtimeStreamEarlyCommit resolves STREAM_EARLY_COMMIT_AFTER from the live snapshot on every forward, like the other stream settings. Zero is off.

### `streamDialect`

streamDialect is the API a streaming request arrived on. It decides the shape of the error event an early-committed stream ends with.

### `streamDialectOf`

streamDialectOf names the dialect a forward path belongs to, or "" for a path early commit does not handle (the raw passthrough route, count_tokens).

### `CommittedStreamError`

CommittedStreamError is a forward that failed after the stream had already been started for the client (see earlyCommit): no upstream status was ever obtained, exactly like any other forward error, but the response is already out — a 200 and an error event in the request's own dialect — so the caller must record the failure and write nothing more.

### `earlyCommit`

earlyCommit starts a streaming response before the upstream has answered.

Some upstreams send no response headers until their first token, and a reasoning model can think for minutes first. Until then core has nothing to write, so the proxies in front of Tokevo see a silent connection and cut it (Cloudflare after 100s): streams whose first byte took longer than 100s were cut, across Anthropic, OpenAI and Google models, and were billed anyway.

So for a streaming request on one of the three dialects, core waits `after` for the upstream's headers. An upstream that answers inside it — nearly every one, including every fast 429, 401 and 400 — is relayed exactly as before, real status and headers included. Past it, core commits the stream itself: a 200 `text/event-stream` with Tokevo's own headers, then keep-alive comments while it keeps waiting. When the upstream does answer, a streamed success is relayed as usual; anything else ends the stream with one error event in the dialect's own mid-stream error shape, and the usage row still records the upstream's real status.

### `earlyCommit.header`

header is Tokevo's own response headers (the ticket's execution id).

### `earlyCommit.data`

data is the writer the upstream's bytes go through once relayed; it is what stamps the first-byte time, which a keep-alive must not.

### `earlyCommit.model`

model is the model the upstream was asked for; a synthesized response.failed carries it, like a real one.

### `earlyCommit.do`

do sends one attempt. Before the stream is committed it waits at most until `after` has passed since the first dispatch, then commits and keeps waiting.

### `earlyCommit.commit`

commit writes the stream's status line and headers and starts the keep-alives. The first comment goes out at once: the headers alone may sit in a proxy's buffer, a body byte does not.

### `earlyCommit.failedResponse`

failedResponse is the Response object a synthesized response.failed carries: the fields a real one always has (id, object, created_at, model, status, output), so strict stream decoders read it as a classified failure. No upstream response exists, so the id is Tokevo's own.

### `earlyCommit.stop`

stop ends the keep-alives; safe to call when nothing was committed.

### `earlyCommit.fail`

fail ends a committed stream with an error event. upstreamBody is the provider's own error body when it sent one; message is what the caller sees when that body carries no usable error. Nothing names an internal address: transport errors embed the provider URL, so callers pass a generic message.

### `streamErrorEvent`

streamErrorEvent renders one error in the dialect's own mid-stream error shape — the shape the provider itself would send, which the OpenAI and Anthropic SDKs, Claude Code and Codex already handle:

- Chat Completions: `data: {"error":{...}}` (the OpenAI SDKs raise on it);
- Messages: `event: error` with `{"type":"error","error":{...}}`;
- Responses: `event: response.failed` with `response.error.code`, which Codex classifies by code (rate_limit_exceeded, unknown_error, ...).

A provider error body already in that shape is passed on as it is.

response is the Response object a Responses failure is built on (see earlyCommit.failedResponse); nil gives the bare object, status and error.

### `parseUpstreamError`

parseUpstreamError reads message, type and code from the error bodies the providers send: OpenAI `{"error":{"message","type","code"}}` and Anthropic `{"type":"error","error":{"type","message"}}`.

### `errEarlyCommitNotStreamed`

errEarlyCommitNotStreamed marks an upstream success that was not an event stream, which a committed stream cannot carry.

### `cappedBuffer`

cappedBuffer keeps the first limit bytes written to it and accepts, but drops, the rest: the metered copy must still drain the whole body.

### `maxSynthesizedBody`

maxSynthesizedBody bounds a non-streaming answer held to be re-sent as a stream. Past it the answer is not held whole, so it is not re-sent (and not charged).

### `earlyCommit.deliver`

deliver ends a committed stream with events built from a whole answer. They go through the data writer, so the first-byte time is when the answer reached the client.

### `synthesizeStream`

synthesizeStream re-renders a complete, non-streaming answer as the stream the dialect would have sent for it, for a provider that ignored `stream: true` on a stream core had already started. It answers false for a body it does not recognise as that dialect's answer.

- Chat Completions: one chat.completion.chunk carrying each choice's whole message as its delta (tool calls numbered), the usage, then [DONE].
- Messages: message_start, each content block as start / delta / stop (text_delta, input_json_delta, thinking_delta + signature_delta; other block types whole in their start), message_delta, message_stop.
- Responses: response.created; each output item added, its content filled in with the events a live stream carries (content_part.added, output_text / refusal delta and done, content_part.done for a message; function_call_arguments delta and done for a function call), and done; then the terminal event for the response's status.

### `writeResponsesItem`

writeResponsesItem writes one output item the way a live Responses stream does: added with its content still empty, the content filled in by delta events — which is what SDK stream helpers and UIs render text from — then done with the item whole.

### `writeResponsesPart`

writeResponsesPart fills in one content part of a message item.

### `anthropicBlockEvents`

anthropicBlockEvents splits one content block into the block a content_block_start carries and the deltas that fill it in.

## passthrough_encoding.go

### `maxDecodedObservationBytes`

Bound CPU spent observing compressed bodies while allowing large JSON/SSE responses. Delivery remains byte-for-byte even when observation is abandoned.

### `copyMeteredResponse`

copyMeteredResponse delivers the original wire bytes while observing decoded JSON/SSE. Decoding is streaming and does not buffer the response. An unsupported or corrupt encoding disables usage observation, never delivery to the caller.

### `copyMeteredResponseWithLimit`

- `_, drainErr := io.Copy(io.Discard, wire)`: A failed decoder may have stopped early. Bytes it read ahead already went to dst; forward every remaining byte once, including after disconnects.
- `if errors.Is(observationErr, raw.err) {`: Retain the existing partial-stream evidence policy on transport failures; decoder corruption is a separate observation failure.

### `decodeResponseWithLimit`

- `decoded = &decodedObservationReader{reader: decoded, remaining: &limit}`: All layers charge the same budget, including intermediate output.

### `decodedObservationReader.Read`

- `if int64(n) > *r.remaining {`: Reading this decoder can recursively charge inner layers. Re-check after the read so a chain cannot overdraw the shared counter.

## passthrough_keepalive.go

### `defaultStreamTimeout`

Shipped values, used when no configuration snapshot is available (a nil config in tests) or a provider was built without the resolvers.

### `sseKeepAliveComment`

sseKeepAliveComment is an SSE comment line plus the blank line that ends an event. The SSE spec has clients ignore lines that start with ':', and the OpenAI and Anthropic SDKs, Claude Code and Codex all do.

### `errStreamIdle`

errStreamIdle is what a body read returns once STREAM_IDLE_TIMEOUT has cut an upstream that stopped sending.

### `runtimeStreamKeepAlive`

runtimeStreamKeepAlive and runtimeStreamIdleTimeout resolve their settings from the live configuration snapshot on every forward, so an operator can switch keep-alives off, or change either, without a restart. Zero or a negative value means off; anything else is clamped to config's bounds.

### `InferenceProvider.exchangeCeiling`

exchangeCeiling is STREAM_TIMEOUT, or the shipped hour for a provider built without a config: a zero here would be a deadline that has already passed.

### `warnClampedStreamSetting`

warnClampedStreamSetting says once, at construction, that an environment value is outside the bounds and which value is in effect instead; platform settings refuses such values, the environment cannot.

### `InferenceProvider.keepAliveNow`

keepAliveNow and idleTimeoutNow are the nil-safe reads: a provider built as a bare struct gets the shipped values rather than zero, which would read as "off".

### `isEventStream`

isEventStream reports whether an upstream response is a successful SSE stream. Every one gets the buffering opt-out, compressed or not.

### `isPlainEventStream`

isPlainEventStream is an SSE stream whose bytes reach the client as plain text. Only those get keep-alives: a compressed stream is relayed encoded, and a comment written into it would corrupt the client's decoder.

### `plainEncoding`

plainEncoding reports whether a Content-Encoding leaves the body as is.

### `sseKeepAlive`

sseKeepAlive writes an SSE comment to the client whenever the upstream has been silent for the interval, so a reasoning model that emits nothing for a minute does not look like a dead connection to the proxies in front of Tokevo. Without it, NGINX's 60s read timeout and Cloudflare's 100s one cut streams that were still working, and the request was billed anyway.

It sits between the metered delivery and the client writer. Response bytes pass through Write unchanged; the comments are written straight to the client, so they never reach the usage scanner (fed from the upstream reader) and never set the first-byte time. A comment is only written on an event boundary: an upstream that stalls halfway through an event gets none, since a comment line inside an event would become part of it.

### `sseKeepAlive.tail`

tail holds the last bytes written, enough to see whether they end an event: an empty line in any of the three SSE line endings.

### `sseKeepAlive.atBoundary`

atBoundary reports whether the bytes written so far end an event. Nothing written yet counts: a comment is a valid start to a stream.

### `sseKeepAlive.Stop`

Stop ends the keep-alive goroutine and waits for it, so nothing writes to the client after the handler returns. It is safe to call more than once.

### `sseKeepAlive.Sent`

Sent is how many keep-alive comments were written.

### `idleWatch`

idleWatch cancels the upstream exchange once d passes with nothing from the upstream: no response headers while waiting for them, then no body byte. It is armed before the request is sent, because an upstream that accepts the connection and never answers would otherwise hold the forward, its connection and its capacity lease until the ceiling (STREAM_TIMEOUT), long after the client has gone. A working stream resets the clock with every chunk, so only an upstream that has stopped is cut.

A non-streaming answer sends no header until it is complete, so it is also bounded by d. That matches the gateway, which stops waiting for core's first byte after GATEWAY_RESPONSE_HEADER_TIMEOUT (5m), and the edge, which gives up sooner still.

### `idleWatch.Touch`

Touch restarts the clock: something arrived, or a new attempt starts.

### `idleWatch.Pause`

Pause stops the clock while core is busy on the client side, so time spent blocked writing to a slow client is not counted as upstream silence. Touch resumes it.

### `idleWatch.Writer`

Writer wraps the client writer so the clock is paused for each write and restarted when it returns: only the upstream's own silence cuts it.

### `idleWatch.Stop`

Stop disarms the timer. Fired reports whether it cut the exchange.

### `idleWatch.Reader`

Reader wraps an upstream body so every byte read touches the watch, and a read the watch cut reports errStreamIdle rather than a bare cancellation.

## passthrough_metrics.go

### `streamEndReason`

streamEndReason names why a stream the client was reading ended (tokevo_inference_stream_end_total).

A client that went away wins over an upstream failure: once nobody is reading, whatever the upstream did next is not what cut the stream.

### `upstreamConnTrace`

upstreamConnTrace counts, per upstream attempt, whether the transport handed back an idle pooled connection or dialled a new one (tokevo_upstream_conn_reused_total). It is shared and stateless: GotConn runs once per connection obtained, and httptrace composes it with any trace already on the context (otelhttp's).

## passthrough_progress.go

### `usageProgressInterval`

usageProgressInterval is the least time between two reports for one stream. Some providers restate their running total on every chunk.

### `usageProgress`

usageProgress reports what a provider says a stream has used while the stream is still running, so a core that dies before the end leaves a record of it.

Anthropic reports the input side on the first event, and providers with continuous usage restate their total as they go. OpenAI reports nothing before the last chunk, and that stream has no progress to report.

### `usageProgress.observe`

observe reports the running total after an event that carried usage. It leaves out a stream that has finished, whose usage is about to be settled, and a total that cannot be charged from: a contradiction, or a provider's own estimate.

### `sseUsageLedger.estimated`

estimated reports whether any completion in the stream has only an estimate.

## passthrough_timing.go

Upstream timing and the provider-attempt span.

Nothing here changes a byte on the wire: the span lives on the request's context only (the upstream client's transport is not otelhttp-wrapped, so no traceparent is injected into a provider request), and the content detector reads the decoded copy the usage scanner already receives.

### `upstreamTracer`

upstreamTracer is resolved through the global provider, so it is the exporting SDK tracer when OTEL_ENABLED installed one (runtime/otel.go) and a non-recording no-op otherwise.

### `attemptSpanKind`

attemptSpanKind is built once: span options are values, and rebuilding them per attempt would allocate even when tracing is off.

### `startAttemptSpan`

startAttemptSpan opens the span for one upstream attempt. Its attributes are code-owned enums and a small integer: no URL, header, credential, model, body or tenant identifier is ever attached. They are only built for a recording span, so with tracing off an attempt costs the no-op Start.

### `endAttemptSpan`

endAttemptSpan closes an attempt span with its status class ("2xx" … "5xx", or "none" when no status line arrived). Nil-safe.

- `span.SetStatus(codes.Error, "no response from the provider")`: A fixed description: the transport error text can carry the provider's internal host.

### `firstContentScanCap`

firstContentScanCap bounds how much of one SSE line the detector looks at. The fields it classifies on (`type`, `choices[].delta`'s keys) sit at the front of every dialect's event; a line longer than this is classified on its head and the rest is skipped, so the detector's memory is fixed.

### `firstContentDetector`

firstContentDetector finds the first server-sent event that carries generated content, as the client would see it:

- Anthropic Messages: a `content_block_delta` event (text, thinking or tool-input delta);
- OpenAI Responses: any `response.*.delta` event (output text, reasoning, refusal, function-call arguments);
- OpenAI chat completions: a chunk whose delta carries non-empty `content`, `reasoning_content`, `reasoning` or `refusal`, or any `tool_calls`.

For any other endpoint family (generic) the first non-empty data event other than `[DONE]` counts. It is a byte matcher over the line head, not a JSON decoder: once it has fired every further Write is one branch.

### `firstContentDetector.buf`

The current line's head, and whether it was already classified because it outgrew the head.

### `newFirstContentDetector`

- `}`: the remaining endpoints use the generic detector

### `firstContentDetector.Found`

Found reports when the first content event was seen.

### `sseEventCarriesContent`

sseEventCarriesContent classifies one data payload (see firstContentDetector).

### `jsonStringValue`

jsonStringValue returns the raw (still escaped) string value of the first occurrence of key in b that is followed by `:` and a string. A key followed by any other value is skipped and the next occurrence tried.

- `return rest, true`: The value runs past the scanned head: it is non-empty.

### `timedObserver`

timedObserver feeds the usage scanner first, exactly as before, and the content detector after it.

## passthrough_usage.go

### `maxUsageScanBytes`

Kept as a large-response fixture boundary; live capture retains a structural projection of at most 64 KiB, independent of generated content length.

### `usageScanner`

usageScanner observes forwarded bytes without changing them.

### `usageScanner.progress`

progress reports the usage of a stream that is still running, nil when nobody asked for it.

### `usageScanner.lastOut`

lastOut and lastEnv memoize the most recent event's decode. Consecutive events usually project to identical bytes (generated text is replaced by null), and decoding identical bytes yields an identical envelope, so a repeat is not decoded again. Sound only because the ledger never mutates an envelope it is handed.

### `usageScanner.Head`

Head returns the captured body head, nil when none was asked for.

### `errorBodyCap`

errorBodyCap bounds the captured error body.

### `usageScanner.ErrorBody`

ErrorBody returns the captured head of a failure body, "" otherwise.

### `usageScanner.feedSSE`

feedSSE splits the chunk on newlines, folding every completed line into the ledger and carrying the unfinished remainder over to the next Write.

### `usageScanner.bufferLineFragment`

- `for len(frag) > 0 && u.line.Len() < 5 {`: Only a line's first five bytes are kept, to recognise "data:"; the rest of a data line goes to the projection as one slice.

### `usageScanner.flushSSELine`

- `if !u.projection.continuable() {`: Keep only incomplete JSON for multi-line SSE data. A complete but invalid payload (including [DONE]) must not poison the next event.

### `usageScanner.eventEnvelope`

eventEnvelope is projection.envelope for one completed SSE event, decoded at most once per distinct projected payload.

### `usageScanner.captureJSON`

captureJSON keeps the head up to the cap and, past it, a sliding tail window.

### `wireUsage`

anthropicUsage / openAIUsage cover both wire shapes. Fields are pointers so a missing key is distinguishable from a real zero.

### `wireUsage.CacheReadInputTokens`

Anthropic's cache classes. THEY ARE DISJOINT FROM input_tokens — separate classes, not a breakdown of it — so they add to the prompt figure rather than being carved out of it, and each is priced on its own catalog line. Cache WRITES are typically dearer than ordinary prompt tokens, so dropping that class under-rates a settlement more than dropping cache-read does.

### `wireUsage.CacheCreation`

CacheCreation is Anthropic's per-TTL breakdown of cache_creation_input_tokens: writes made with the default five-minute TTL and with `ttl: "1h"`. The two are priced differently upstream (1.25x and 2x base input at list), so the 1h half is metered on its own. An upstream that sends only the flat figure has all of it treated as 5m.

### `wireUsage.PromptTokensDetails`

PromptTokensDetails is OpenAI's cache breakdown, and its `cached_tokens` is a SUBSET of prompt_tokens rather than disjoint from it — the opposite relation to Anthropic's. Passing the raw pair through would charge every cached token twice, once at the full prompt rate and again at the cache-read rate, so the subset is subtracted out. See mergeWireUsage.

### `wireUsage.InputTokensDetails`

Responses uses input_tokens_details for the same inclusive cache breakdown.

### `wireUsage.Type`

Type and Seconds are the duration form of OpenAI's transcription usage, `{"type": "duration", "seconds": 3}` (whisper-1, gpt-transcribe): the whole billed seconds, upstream's own figure.

### `wireUsage.Estimated`

Estimated marks a provisional mid-stream count. Not part of the OpenAI spec — vLLM and the routing front-ends built on it add it to interim frames whose numbers describe the upstream's own rewritten prompt, not the caller's. See sseUsageLedger for why that distinction is load-bearing.

### `wireCounts`

wireCounts is one usage object normalized onto the four DISJOINT classes the price catalog charges separately, plus whether the report contradicted itself.

The normalization is where the two dialects stop differing: Anthropic hands over classes that are already disjoint, OpenAI hands over a prompt total with a cached subset inside it. Both leave here as "prompt tokens that were NOT served from cache" plus the cache classes.

### `wireCounts.cacheWrite1h`

cacheWrite1h is the one-hour part of cacheWrite, a subset rather than a fifth class. Nil when the report states no TTL split.

### `wireCounts.any`

any reports whether the object carried a counter at all. It is what presence keys on: a usage object that states nothing evidences nothing.

### `wireUsage.counts`

counts normalizes one wire usage object. Never called on a nil receiver.

- `if out.cacheWrite == nil && (cc.Ephemeral5mInputTokens != nil || cc.Ephemeral1hInputTokens != nil) {`: THE FLAT FIGURE IS THE TOTAL WHEN IT IS PRESENT. The breakdown only says how much of it was written at 1h; whatever the 1h part does not cover is 5m, which is also how a flat-only report is read. Only a report with a breakdown and no flat figure takes its total from the breakdown.
- `var cachedTokens *int`: The Anthropic class first, because it needs no arithmetic: it is already disjoint from input_tokens.
- `cached := *cachedTokens`: OpenAI's shape. cached_tokens is part of prompt_tokens, so the disjoint prompt figure is the difference.
- `if cached > *out.prompt {`: AN INCONSISTENT PAIR IS REFUSED, NOT REPAIRED. More cached than prompt is a contradiction under the dialect's own schema, and the "obvious" repair — clamp the difference to zero — prices the entire prompt at the cheaper cache-read rate, which is a charge invented from a breakdown the provider never reported. The Responses dialect settled this question the same way; see disjointInputTokens.
- `for _, c := range []struct {`: A negative count is not a small number, it is a broken report.

  Walked in a FIXED order rather than over a map, so the contradiction an operator reads names the same field every time the same body arrives.
- `if out.cacheWrite1h != nil && out.cacheWrite != nil && *out.cacheWrite1h > *out.cacheWrite {`: The 1h figure is PART of the cache-write total, so a larger one cannot be true. Refused like every other contradiction rather than clamped: clamping would pick one of the two figures and charge from it.

### `wireEnvelope.ID`

ID identifies the completion an OpenAI frame belongs to. A router that retries or chains upstream calls emits several ids in one client stream.

### `wireEnvelope.Message`

Anthropic streaming nests the initial usage under `message`.

### `wireEnvelope.Response`

The Responses dialect streams `response.created` etc. with the object nested under `response`; its id is what a later retrieve/cancel names.

### `wireEnvelope.failed`

failed is usageProjection.failed: the event has an `error` of its own.

### `wireEnvelope.responseID`

responseID is the upstream object id this frame carries, "" when none.

### `wireEnvelope.isOpenAIChunk`

isOpenAIChunk reports whether this event follows OpenAI's per-completion usage schedule. Anthropic events carry a `type` and no `object`, so anything unrecognised falls through to the conservative merge fold.

### `usageScanner.Usage`

Usage returns what could be extracted. Never nil.

Both wire shapes are handled because a passthrough provider may serve either, and core does not get to inspect the request to know which — that is the whole point of the flag.

- `u.flushSSELine()`: A stream that ended without a trailing newline still owes its last line.
- `if u.projection.images > 0 {`: The Images API evidences its work with the images themselves: a response that carries some is a measured outcome whether or not the upstream also reported a usage block.

### `sseUsageLedger`

sseUsageLedger folds one stream's usage events into a single total.

The two dialects report usage on incompatible schedules, so they cannot share a fold:

- Anthropic sends ONE logical message and splits its counters across two events: input_tokens on message_start, the final output_tokens on message_delta. Keeping the larger of each counter reassembles the halves, because a later event never reports fewer tokens than an earlier one.
- OpenAI sends one AUTHORITATIVE frame per completion, on the terminal chunk (`choices: []`, requested via stream_options.include_usage). Providers may also emit interim frames mid-stream. Those are not comparable to the terminal one: on a routing upstream they count the prompt the router rewrote and sent to its backend, not the prompt the caller sent. Observed against a live RouterHGNN front-end, one completion reported prompt_tokens 2045 on its interim frame (flagged `"estimated": true`) and 9 on its terminal frame — the same request, two different accounting bases, 227x apart.

Folding those by max therefore billed callers for the provider's internal prompt expansion, and mixed an estimated prompt with a measured completion into one usage row. So the OpenAI fold keeps the last authoritative frame per completion id and sums across ids — the sum also covers a router that splices several completions into one client stream, where taking any single frame would silently drop the others.

### `sseUsageLedger.merged`

merged holds Anthropic and unrecognised events, max-folded.

### `sseUsageLedger.openAI`

openAI holds one entry per completion id, in first-seen order.

### `openAIUsageFrame`

openAIUsageFrame is the best usage known for one OpenAI completion.

cacheRead is carried per frame rather than folded into the ledger's merged half because it is part of the frame's own accounting basis: an interim estimate's cached count describes the prompt the router rewrote, and the first measured frame replaces it wholesale along with everything else.

### `sseUsageLedger.add`

- `l.addOpenAI(&wireEnvelope{ID: env.Response.ID, Usage: env.Response.Usage})`: Responses reports usage on the nested terminal response object. Fold by response id so repeated terminal snapshots count only once.

### `sseUsageLedger.addOpenAI`

- `if frame.found && frame.authoritative && !authoritative {`: Once a completion has reported measured counts, no later estimate may walk them back.
- `if authoritative && !frame.authoritative {`: The first measured frame replaces any estimate wholesale: the two count different things, so carrying a field over would blend the bases. The cache classes go with them for the same reason — and so does the contradiction, which belonged to the basis being discarded.
- `frame.cacheWrite = *c.cacheWrite`: The TTL split travels with the total it splits: a later report that restates the total without a split is all 5m, so the 1h part can never outlive the figure it is part of.

### `sseUsageLedger.total`

- `if frame.inconsistent {`: ONE CONTRADICTED FRAME CONTRADICTS THE STREAM. The frames are summed, so a breakdown that cannot be believed poisons the sum it is part of — there is no honest figure to charge for the rest.

### `mergeWireUsage`

mergeWireUsage folds one usage object into the running total, keeping the larger of each counter so a split Anthropic stream ends up with both halves.

ALL FOUR CLASSES ARE FOLDED, and the cache pair is the half that used to be missing entirely. Anthropic splits its counters across two events — message_start carries the input side INCLUDING both cache classes, message_delta carries the running output count — so a fold that only knew about two of them dropped the cache figures even when the wire carried them.

- `if c.any() {`: FOUND MEANS "A USAGE OBJECT WAS DECODED", not "a counter went up".

  Setting it only when a count STRICTLY EXCEEDS the running total — which starts at zero — meant a provider that explicitly reported an all-zero usage object never set it. The settler then read that evidenced-zero interaction as unevidenced and took AT-39's default rule: no charge, the whole ceiling booked as platform exposure, the route flagged. For a generation the provider had told us was free.

  The counters keep their max-merge — a split Anthropic stream still ends up with both halves — but presence is now a property of the report existing.
- `takeLarger(&out.CacheWrite1hTokens, c.cacheWrite1h)`: Max-folded on its own. Each event's 1h figure is within that event's total, so the larger 1h figure stays within the larger total.
- `if u.Type == "duration" && u.Seconds != nil {`: A duration report is evidence on its own, with no token counter: the transcription is priced per second. Rounded up, as upstream bills.

### `takeLarger`

takeLarger is the max-merge, one counter at a time.

## realtime_upstream.go

### `RealtimeUpstream`

RealtimeUpstream is what a realtime session needs to reach its provider: the HTTP base URL (the WebSocket URL is the same with the scheme switched) and the header that authenticates the provider's own key. The key never leaves core; the handler puts the header on its upstream dial only.

### `InferenceProvider.ResolveRealtimeUpstream`

ResolveRealtimeUpstream picks the provider's endpoint and resolves its key, the same two steps ForwardPassthrough takes for an HTTP forward.

### `ChainFilters`

ChainFilters runs first, then second, on an answer. Either may be nil.

### `chainedFilter.ContentType`

ContentType is the first filter's, when it declares one.

## reference_prices.go

### `referencePriceList`

referencePriceList is a public price list, fetched on first use and kept for an hour. The request carries no key and no customer data. A failure means no suggestions, never a failed preview, and is retried after a minute.

### `InferenceProvider.SuggestReferencePrices`

SuggestReferencePrices fills ReferencePricing on a first-party provider's previews that have no price of their own.

### `referencePriceList.load`

- `l.expires = time.Now().Add(referencePricesRetry)`: The last good list stays better than none.

### `priceString`

priceString keeps a price's exact text whether it is sent as a string or a number.

## usage_projection.go

### `usageProjection`

usageProjection strips unneeded JSON values while bytes arrive. It retains only the envelope and metering fields, so arbitrarily large output strings and arrays cannot evict usage or masquerade as top-level usage in a tail.

### `usageProjection.images`

images counts the direct members of the envelope's top-level `data` array (the Images API's result list). The members themselves are not kept: a base64 image is megabytes the projection must not retain.

### `usageProjection.undecodable`

undecodable records that the envelope already holds a string value under its top-level `delta` key. wireEnvelope.Delta is an object, so json.Unmarshal must fail with a type error, and envelope() answers nil without running the decoder. This is the shape of every Responses `*.delta` event, whose text is otherwise decoded only to be refused.

### `usageProjection.failed`

failed records a top-level `error` that says something: a non-empty object or string. OpenAI-style streams report a failure that way, with no event type. The value itself is not kept. errorText is set while the first byte of such a string is awaited.

### `projectionRole`

- `return "scalar"`: A transcription's duration usage: {"type": "duration", "seconds": n}.
- `switch key {`: Anthropic's per-TTL split of cache_creation_input_tokens.

### `usageProjection.Write`

- `if !p.keepToken && !p.keyToken && !p.escape {`: Inside a string that is neither kept nor a key, a byte other than a quote, a backslash or a control character changes no state, so the run of them (generated text, almost all of a stream) is skipped in one tight loop instead of one state step per byte.

### `usageProjection.inError`

inError reports whether the scanner is at the value of the event's own `error` key (depth 1) or inside the object it holds (depth 2).

### `plainStringByte`

plainStringByte marks the bytes that, inside a string literal, are neither its closing quote, an escape introducer nor a control character.

### `scalarDelimiter`

scalarDelimiter reports whether b ends a bare scalar (number, true, false, null): JSON whitespace or a structural close/separator.

### `decodeProjectionKey`

decodeProjectionKey decodes a complete object-key token (quotes included).

It returns exactly what json.Unmarshal into a string returns. A key with no escape and valid UTF-8 decodes to its own bytes, which is the only form a real upstream sends, so that case is answered without a decoder; every other key (escapes, invalid UTF-8 needing U+FFFD replacement) still goes through json.Unmarshal. The keys the projection acts on are returned as constants, so the common case allocates nothing.

### `internProjectionKey`

internProjectionKey returns a constant for the keys streams repeat on every frame. It is only an allocation cache: a key missing here is still decoded correctly, as a fresh string.

### `usageProjection.reset`

reset empties the projection for the next SSE event while keeping the buffers it has already grown, so each event does not reallocate them.

### `usageProjection.imagesArrayNext`

imagesArrayNext reports whether the value about to open is the envelope's top-level `data` array: the Images API's result list, which the projection does not keep but whose members it counts.

### `usageProjection.countImage`

countImage counts a value that starts as a direct member of the top-level `data` array. Called at every value start; it is a no-op elsewhere.

### `usageProjection.continuable`

continuable distinguishes truncated JSON from a malformed completed prefix. SSE data lines may split an object, but cannot split a JSON string literal across their inserted newline. The projection and pending token are bounded.

## transport.go

### `computerTransport`

Hosts under `.connect.tokevo.internal` go to the relay and every other host to the shared pool. The suffix is decided here, so such a name is never looked up in DNS.

## model_check.go

### `CheckModels`

One very short request for each model, before a provider is saved. The formats are tried in the order chat completions, chat completions without a token limit, Responses, Messages: a model that only speaks one of them is usable. An answer about access (401, 402, 403) ends the tries of that model. A 404 does not, because it can mean that the format is missing.

The provider's message goes to the administrator. The key, and any text that looks like one, is replaced, because some providers repeat the key they got.

### `modelCheckAgain`

Some relays allow only a few requests at the same time, and so does Tokevo's own limit for a provider key. That answer says nothing about the model, so it is asked again until the check's time is over.

### `modelCheckParallel`

The number of requests one provider key may have open by default (`trafficlimit.DefaultPolicy`). The setup page and the command send as many models in each call, so every one has the whole time.

### `modelCheckTimeout`

The gateway gives up on an admin request after 30 seconds without an answer. A check that waited as long for one slow model would lose the results of all the others.
