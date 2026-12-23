# tokevo-services/services/core/internal/handlers/inference/modelgate

## modelgate.go

Package modelgate resolves a generation request's model BEFORE traffic-guard.

Traffic-guard is router middleware and used to run before anything knew the model, so a request for a model the catalog does not carry paid the whole capacity transaction (bucket build, advisory locks, lease rows, RPM windows) before its handler answered 404. In production that could be most inference traffic: a client asking again and again for a model Tokevo does not have.

The gate reads `model` from the captured body without decoding the rest, resolves it once through the provider handler's cache, and then does one of two things:

- The model resolves, or might be served some other way: the request goes on to traffic-guard exactly as before. Its resolution sits on a per-request memo, so the dialect handler reads it instead of resolving again (B15).
- Nothing can serve the model (not the platform catalog, not the organization's own keys): the request is marked, traffic-guard lets it through without the capacity transaction, and the dialect handler answers its usual 404 from the memo. The 404 body is the handler's own, so it is unchanged byte for byte.

Anything the gate cannot decide cheaply is left to the old path: an unreadable or oversized body, no `model`, `tokevo/auto`, a failed lookup, a Claude id the Messages handler may still discover, an organization that holds provider keys, or no organization on the principal.

A repeat is cheaper still: the 404 a handler wrote for a proven-unservable request is recorded per (route, organization, model) and replayed for the same organization's next request naming that model, before its body is validated or parsed and before the user load. See replay.go for the safety argument and its two documented differences.

Deliberate consequences, for the PR and the runbook: an unknown-model 404 no longer counts toward RPM windows or writes lease rows, and it now comes before traffic-guard's own 422, 429 and 503 (a request that is both unknown and over its limit gets 404). A body past 32 MiB still gets 413: its model is never read.

### `Resolver`

Resolver answers whether a public model id resolves to a servable candidate. \*models.ProviderHandler implements it through its cache and the per-request memo the dialect handlers read.

### `OrgKeys`

OrgKeys answers whether an organization has no provider key of its own that could serve a model the platform does not carry. \*orgcredential.Service implements it.

### `Dialect`

Dialect is how one generation route names its model.

### `Dialect.Path`

Path is the route's full path (gin FullPath), e.g. "/v1/chat/completions".

### `Dialect.Lookups`

Lookups is every id the dialect handler resolves for the requested model, in the order it tries them. Nil means the id as sent.

### `Dialect.UsesOrgKeys`

UsesOrgKeys: the handler tries the organization's own key (BYOK) for a model the platform does not carry, so a platform miss alone is not proof the request is unservable.

### `Dialect.MayDiscover`

MayDiscover reports a model the handler keeps looking for after a miss (the Messages handler refreshes native Claude models). The gate leaves such a request to the handler.

### `DefaultDialects`

DefaultDialects are the generation routes, with the lookups their handlers make. The Images API resolves its model the same way chat does and has no organization-key fallback; its multipart edits body is not JSON, so the gate leaves those to the handler.

### `Gate`

Gate is the pre-traffic-guard model resolution step. A nil \*Gate lets every request through untouched.

### `Gate.rejects`

rejects is the unknown-model replay (replay.go); nil turns it off.

### `Gate.virtual`

virtual answers whether a model id names a virtual model (ADR-0005). Such an id is no catalog model, yet the handler serves it through its candidates, so it must never be marked unknown; nil means none exist.

### `VirtualModels`

VirtualModels is what the gate needs from domainmodel.VirtualModelService.

### `Gate.WithVirtualModels`

WithVirtualModels makes the gate leave virtual model ids to their handlers.

### `New`

New builds a gate. A nil resolver disables it. A nil keys means no organization has keys of its own (BYOK not wired). The unknown-model replay starts on with DefaultRejectTTL; WithRejectTTL changes it.

### `Gate.WithRejectTTL`

WithRejectTTL sets the unknown-model replay's record lifetime (config.UnknownModelRejectTTL); zero or negative turns the replay off. Call it before the gate serves traffic.

### `NewGate`

NewGate is the DI constructor: the provider handler resolves, the org credential service answers for BYOK, over DefaultDialects.

### `Gate.Middleware`

Middleware must run before trafficguard.Middleware on the same routes.

- `version := domainmodel.CatalogVersion()`: Read before the resolution: a catalog write that lands while this request resolves moves the version on, and its record is then never replayed.
- `outcome := inferencemetrics.OutcomeOK`: model_gate admission stage: a request proved unservable is answered 404 by its handler, so it counts as rejected here.

### `Gate.replay`

replay answers a request from a recorded unknown-model 404 when one applies (replay.go). It reports the model it answered for; false leaves the request untouched apart from capturing its body, which every route here does anyway.

- `if _, ok := contract.AuthorizedRequestFromContext(c); !ok {`: Authenticated callers only: an anonymous request must never learn anything about the catalog from how fast or how it is refused.
- `ctx := c.Request.Context()`: The gate's own decision, again, from the caches it reads: a record is only ever a rendering of a decision that still holds.

### `Gate.nextAndRecord`

nextAndRecord runs the rest of the chain for a request the gate proved unservable and records the handler's 404 for replay.

### `Gate.check`

check marks the request as an unknown model when it can prove it, and otherwise leaves it for traffic-guard. It never writes a response. It returns the model it marked, and "" when it marked nothing.

- `if _, ok := contract.AuthorizedRequestFromContext(c); !ok {`: Traffic-guard answers 401 for a request without an authorized principal; leave that to it.
- `middlewares.CaptureRawBody(c)`: The dialect route captures the body anyway; capturing it here first costs nothing extra, and CaptureRawBody keeps the first capture.
- `return ""`: the handler answers 400 or 413
- `return ""`: 400, or tokevo/auto's own routing
- `if g.virtual != nil {`: A virtual model is served through its candidates (ADR-0005); marking it unknown would make the forward refuse it (ErrUnknownModelForward).
- `if d.MayDiscover != nil && d.MayDiscover(model) {`: Checked BEFORE the memo is attached: the Messages handler refreshes the native Claude models after a miss and resolves again, and a memoized miss would hide the model the refresh just wrote. Such a request still reads the process-wide cache, which the refresh's writes invalidate.
- `lookups := []string{model}`: Active models only, for every principal; the dialect handlers apply the same rule.
- `orgID := usagelimitguard.PrincipalOrgID(c)`: The organization the handlers look the org key up for. Without one here, the handler may still find one from the user's memberships; leave that request to the old path.

## peek.go

### `peekModel`

peekModel reads the top-level `model` string of a JSON object body without validating or decoding the rest of it.

It exists for the replay path only: a request whose organization was just answered 404 for a model is looked up by the model it names, and json.Valid plus the shape parse were most of core's cost of answering such a request again (about 80% of a 50 KiB body's handling in BenchmarkUnknownModelFlood).

It agrees with passthrough.ModelOfRequest wherever it answers, and refuses (ok false) wherever the two could disagree, so the caller falls back to the full path:

- the last top-level member whose key is exactly "model" wins, as with the decoder walk;
- any key or model value containing an escape is refused (an escaped key might spell "model"; an escaped value would need decoding);
- a `model` that is not a string (null, a number, an object) is refused;
- a body that is not one object, or has trailing bytes, is refused.

What it does NOT do is validate the values it skips: a body that is malformed somewhere inside another member still yields its model. The replay therefore answers such a body with the recorded 404 where the full path would have answered 400. Both are refusals and neither forwards anything; the difference is documented on the gate.

- `return "", false`: Also an empty object or a trailing comma: no model to read.
- `return "", false`: not a valid JSON string

### `stringEnd`

stringEnd returns the index just past the closing quote of the string that opens at raw[i], and whether it contains a backslash escape; -1 when the string is unterminated.

- `n := 0`: Count the backslashes immediately before the quote: an odd run escapes it.

### `skipValue`

skipValue returns the index just past the value that starts at raw[i], or -1. Containers are skipped by bracket depth with strings stepped over whole; scalars run to the next delimiter. Nothing is validated.

## replay.go

The unknown-model replay.

The gate already spares an unknown model the traffic-guard transaction, but a client looping on one still paid, per request, the core user load, the body read, json.Valid, the shape parse and the dialect handler: in production one such client could be nearly all inference requests and json.Valid alone a noticeable share of core CPU.

So when the gate proves a request unservable and its handler answers 404, the gate records that answer (status, Content-Type and body; nothing else) under (route, organization, model). A later request from the same organization naming the same model on the same route is answered from the record, in the gate, without validating or parsing its body and before the route's user load:

- Only after authentication: the gate runs behind the gateway's identity check and core's delegation chain, and replays only for a request that carries an authorized principal with an organization. An anonymous caller can never reach it, so it reveals nothing about the catalog.
- Per organization: bring-your-own-key makes availability org-specific, so one organization's record never answers another's request.
- Never stale: every replay re-runs the gate's own decision first, the catalog resolution (the process-wide resolution cache, a map read) and the organization's key check, and drops the record when either now says the model might be served. A record is also dropped when the catalog version moves (any provider, model, alias or catalog write in this process) and when its TTL (30 s) ends. A model becomes servable on the replay path exactly when it does on the full path.
- Byte-identical: the replayed status, Content-Type and body are the handler's own, captured from its response. A handler response that set any other header is not recorded at all.
- Bounded: at most rejectMaxEntries records of at most rejectMaxBodyBytes each, for models of at most rejectMaxModelBytes.

Deliberate differences from the full path, for the PR and the runbook: a replayed request skips the user load, so a principal whose core user row is missing or disabled but whom the gateway still authenticated gets the 404 instead of the route's 401; and a body that is malformed somewhere other than its top-level structure and `model` gets the 404 instead of a 400 (see peekModel). Both are refusals; neither forwards anything.

### `DefaultRejectTTL`

DefaultRejectTTL is the replay's default record lifetime.

### `rejectCache.hasScope`

hasScope is the cheap pre-check every gated request pays: one read-locked map lookup. Only a scope with a record goes on to read the body.

### `rejectCache.get`

get returns a live record for model in scope.

### `rejectCache.evictLocked`

evictLocked drops stale and expired records, and everything when none is. Losing a record only sends that organization's next repeat down the full path, which records it again.

### `recordingWriter`

recordingWriter tees what the handler writes, up to rejectMaxBodyBytes, so the gate can record an unknown-model 404 exactly as it was sent.

### `recordingWriter.keep`

keep reports whether n more bytes still fit the record.

### `recordableContentType`

recordableContentType reports the Content-Type the handler set, and false when it set (or changed) any other header: such a response is not replayed, because a header the handler derived from the request could not be reproduced byte for byte.
