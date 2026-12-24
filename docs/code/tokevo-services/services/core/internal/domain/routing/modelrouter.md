# tokevo-services/services/core/internal/domain/routing/modelrouter

## cache.go

### `ttlCache`

ttlCache is a bounded LRU whose entries also expire. It is per process: replicas each warm their own, which costs at most one extra classifier call per replica per conversation turn.

### `ttlCache.maxAge`

maxAge, when set, makes the TTL sliding: a hit extends the entry to ttl from now, but never past maxAge after it was stored.

### `newSlidingTTLCache`

newSlidingTTLCache is a ttlCache whose hits extend an entry's life to ttl from the hit, up to maxAge after it was stored.

### `ttlCache.purge`

purge drops every entry, for writes that change what the cache answers.

## classify.go

### `classifierBudgetGrace`

classifierBudgetGrace is how far past the policy's ClassifierTimeout the router itself stops waiting. The classifier enforces the timeout on its upstream call; this is the backstop for everything around that call (the classifier's own provider lookup, a classifier that ignores its deadline), so no auto-routed request waits longer than ClassifierTimeout plus this before it takes the fallback tier.

### `ErrClassifierTimeout`

ErrClassifierTimeout is matched (errors.Is) by every "no answer within the budget" failure, whichever side noticed it first.

### `ClassifierTimeoutError`

ClassifierTimeoutError is a classifier that gave no answer within Timeout.

### `ClassifierTimeoutError.Is`

Is makes errors.Is(err, ErrClassifierTimeout) hold.

### `classifySource`

classifySource is where a request's classification came from.

### `sourceCalled`

sourceCalled: this request's own classifier call, or the shared call whose usage it claimed (classifyFlight.usageClaimed).

### `sourceCache`

sourceCache: an earlier request's call, from the cache.

### `sourceCoalesced`

sourceCoalesced: an identical concurrent request's call, waited for.

### `cachedClassification`

cachedClassification is a cached answer and the claim on its call's usage, shared with the flight that made it. A call whose every waiter went away before it answered has no decision to carry its tokens and latency; the first request that then reuses the answer claims them instead, so a completed call is counted exactly once either way.

### `cachedClassification.source`

source is sourceCalled for the hit that claims the call's still-unclaimed usage, and sourceCache for every other.

### `classifyFlight`

classifyFlight is one classifier call that identical concurrent cache misses share. done is closed once cls/err are set. usageClaimed hands the call's tokens and latency to exactly one waiter: the first to receive the answer, whether or not it started the call, so the call is still counted once when the request that started it has gone away.

### `Router.classify`

classify answers the tier question, from the cache when the same human turns of the same caller scope were classified under the same policy revision. A live miss joins an identical call already in progress rather than making its own (classifyShared); a preview always makes its own call and touches neither the cache nor the backoff.

- `if cacheOnly {`: A cache-only request (count_tokens) records no usage, so it reuses the answer without claiming a call's pending usage; the next generation does.
- `if until, backingOff := r.backingOff(backoffKey(policy)); backingOff {`: Live traffic honours the backoff; a preview always asks, because it is how an operator checks whether the classifier is back.

### `Router.classifyShared`

classifyShared makes the classifier call for key, or joins the one already in flight for it. The key is the full classification cache key, so only requests that would have reused each other's cached answer anyway — same caller scope, policy revision, classifier and extracted state — ever share a call.

The call runs detached from every caller's cancellation: a caller that goes away stops waiting (its own context) but never cancels the answer the others are waiting for. It is bounded by the policy's classifier budget instead, and on its end the answer is cached (a valid tier) or the failure starts the backoff, exactly once whatever the number of waiters. A failure is handed only to the requests waiting at that moment; it is never cached, so the next request after the flight asks again (or meets the backoff).

- `if err := ctx.Err(); err != nil {`: A caller already gone neither waits nor starts a call on its behalf.
- `if hit, ok := r.cache.get(key); ok {`: A flight finishing between the cache read above and this lock has already cached its answer (it caches before it leaves r.flights).

### `waitFlight`

waitFlight waits for a flight's answer or for the caller to go away. The first waiter to receive an answer reports it as its own call (sourceCalled, carrying the tokens and latency); every other waiter reports it shared.

### `Router.runFlight`

runFlight makes the shared call and publishes its result.

### `Router.finishFlight`

finishFlight records a flight's outcome once — the cache on a valid answer, the backoff on a failure — and then releases its waiters.

- `inferencemetrics.ObserveModelRouterClassification(inferencemetrics.ClassificationFailed)`: Nothing cancels the detached call; a classifier reporting a cancellation is not evidence that it is down.
- `r.startBackoff(backoffKey(policy), policy.ClassifierModel, f.err)`: The call is detached from the callers, so its failure is the classifier's, never a caller that went away.
- `inferencemetrics.ObserveModelRouterClassification(inferencemetrics.ClassificationFailed)`: An answer that is no tier routes to the fallback and is not kept.

### `classifierBudget`

classifierBudget is the longest the router waits for one classification.

### `Router.callClassifierWithin`

callClassifierWithin is callClassifier bounded by the classifier budget, even for a classifier that does not honour its context: past the budget the call is abandoned (its late answer discarded) and a ClassifierTimeoutError returned.

### `Router.callClassifier`

callClassifier makes one classifier call.

### `extraQuestions`

extraQuestions are the questions asked beside the tier, in the same call: the kind of work when the policy names kinds, and on a follow-up whether it corrects an earlier answer when the policy acts on corrections (Policy.AsksCorrection). The correction question costs ~90 input tokens and, on 46 labelled prompts, changed no kind-of-work answer and 2 tier answers, both to the labelled tier — small, but not nothing, so a policy that uses neither follow-up setting is not asked it and routes exactly as it did.

### `backoffKey`

backoffKey scopes a backoff to one policy's use of its classifier, so an organization whose own timeout is too short for the classifier backs off alone instead of sending every organization to its fallback tier.

### `Router.startBackoff`

startBackoff records a failure. It is logged once per backoff window, not per request, so an outage reads as a handful of warnings.

### `cacheKey`

cacheKey is the classification cache key, and the key identical concurrent misses share one classifier call under. It hashes, and only these decide the answer or who may reuse it:

- the caller scope: the requester's organization, or for a principal with no organization its user and API key. A platform-default policy governs many organizations; without this an organization would reuse — and, through `cached` and the latency it skipped, observe — another organization's classification of the same text.
- the policy: scope, owning organization, revision (any edit of tiers, tasks, follow-up settings or timeout advances it) and classifier model. The classifier's answering version (jev-1.13.0 behind jev-latest) is known only after the call; an alias moving is bounded by classificationCacheMaxAge.
- the extracted state: the latest human turn and the two before it, as the classifier sees them. Tool results, assistant turns, system prompts and the wrappers coding agents inject are not in it, so every tool-loop request of one human turn has the same key; which questions are asked (extraQuestions) follows from the policy and the state.

The user, team, API key (within an organization), session and the request body beyond the state are deliberately absent: none changes the answer, and what does differ per subject — access policies, the context window — is applied after classification, per request.

### `observeDecision`

observeDecision counts one live routing outcome by reason; a request no candidate could serve is "unroutable".

## escalation.go

### `toolFailures`

One entry per human turn: how many steps failed, and how often the threshold was reached in a row. The streak starts again after it was reached, so six failures at a threshold of three move the turn up twice. A turn is what humanTurns calls one.

### `mayHaveFailures`

A cheap look for the text any tool result carries, so a conversation without tools is not parsed a second time.

### `failureText`

Chat Completions and Responses have no error flag. Only the start and the end of a long output are read: a log or a file that mentions an exit code in the middle is not a failure.

### `Router.escalationSpendHeld`

A failed read is cached like a good one, so a slow database does not delay every request of a stuck agent.

### `cachedSpend`

A figure, or the fact that it could not be read.

## policy.go

Package modelrouter implements the `tokevo/auto` virtual model: a request that names it is served by a real catalog model chosen per request.

The choice is two steps. A System One classifier (TypeSafe Jev, a provider of kind `jev`) reads the latest human request and answers one Choice question — which of the policy's tiers, ordered cheapest to strongest, is the cheapest one that would answer it well. The router then takes the first candidate model in that tier that is servable, generative, large enough for the request and permitted by the caller's access policies, escalating to the next tier when none is.

The chosen catalog id replaces the requested one BEFORE the dialect handler resolves it, so admission, usage limits, pricing, the provider forward and the usage row are exactly those of a request that had named that model. Nothing downstream knows the request said `tokevo/auto` except the routing record (token_usage.routing_decision.model_route).

### `VirtualModelID`

VirtualModelID is the model id clients send to be auto-routed. It is defined in the model domain so the alias validation there can refuse it.

### `IsVirtualModel`

IsVirtualModel reports whether a requested model id names the router. Matching is case-insensitive and ignores surrounding whitespace. (Catalog ids themselves are lowercase — NormalizeModelKey slugs them — which is why Normalize can lowercase a policy's candidates.)

### `DefaultClassifierModel`

DefaultClassifierModel is the catalog id of TypeSafe's flagship System One model as a `jev` provider syncs it.

### `DefaultMinConfidence`

DefaultMinConfidence is the confidence floor below which the classified tier is escalated one step. 0.5 was the best threshold on the 34-prompt evaluation (0.3 missed the one low-confidence under-route, 0.7 over-routed three prompts).

### `DefaultClassifierTimeout`

DefaultClassifierTimeout bounds the classifier call. A warm Jev call takes ~250-300 ms; past the bound the request goes to the fallback tier instead of waiting.

### `DefaultTaskMinConfidence`

DefaultTaskMinConfidence is the floor below which the classified kind of work is ignored and the tier's own order serves. 0.5, as for the tier: the lowest answer over 46 labelled prompts was 0.67.

### `DefaultStickyMinContextTokens`

DefaultStickyMinContextTokens is the context size a new policy draft keeps a conversation on its model from. Past ~20K tokens a switch forfeits a provider prompt cache worth more than the cheaper model saves: a cache read costs a tenth of fresh input, so staying is cheaper whenever the cheaper model's input price is above a tenth of the current model's.

### `Tier`

Tier is one quality level: a description the classifier judges the request against, and the candidate models that serve it in preference order.

Strengths names, per candidate, the kinds of work (Policy.Tasks) it is the better choice for within this tier. A request classified as one of them tries the models strong at it first, in their listed order, then the rest — so a frontier tier can send math to one model and front-end work to another instead of always to its first model.

### `Tier.StrongAt`

StrongAt reports whether model is listed as strong at task in this tier.

### `Task`

Task is one kind of work the classifier can name — coding, math, writing — with the description it judges the request against.

### `Policy`

Policy is one routing configuration. The platform default has a nil OrganizationID; an organization's own row overrides it entirely, including switching the virtual model off for that organization.

### `Policy.FallbackTier`

FallbackTier serves requests the classifier could not judge (error, timeout, no human text). Empty means the strongest tier: when the router cannot show a cheaper model is good enough, it does not guess.

### `Policy.Tiers`

Tiers are ordered cheapest first. The order is the escalation order.

### `Policy.Tasks`

Tasks are the kinds of work the classifier names alongside the tier, in the same call. Empty: no task question is asked and tier strengths are not allowed. TaskMinConfidence is the floor below which the answer is ignored.

### `Policy.PreferNativeAPI`

PreferNativeAPI orders a tier's candidates so a request tries the models of the family whose API it speaks first: anthropic/\* for the Messages API (Claude Code), openai/\* for the Responses API. Chat Completions is every family's second API, so it has no preference. Strengths come first; this breaks ties.

### `Policy.EscalateOnCorrection`

EscalateOnCorrection: when the classifier says a follow-up corrects the previous answer ("that didn't work", "try again") and that answer came from below the strongest tier, the follow-up starts one tier above it.

### `Policy.StickyMinContextTokens`

StickyMinContextTokens: from this estimated request size on, a new turn of a session stays on the model that served the previous one instead of moving to another model of the same or a cheaper tier, so it keeps that model's prompt cache. A stronger tier still wins. 0 turns it off.

### `Policy.Scope`

Scope names where the effective policy came from, for the routing record.

### `Policy.TaskIndex`

TaskIndex returns the position of a task by name, or -1.

### `Policy.TierIndex`

TierIndex returns the position of a tier by name, or -1.

### `Policy.AsksCorrection`

AsksCorrection reports whether the classifier is asked, on a follow-up, whether it corrects the previous answer: when the policy escalates on a correction, or keeps long conversations on their model (a correction must not stick). Neither on — every policy from before that schema change — asks nothing new.

### `Policy.modelTier`

modelTier returns the tier a model serves from, or -1: the tier at rank when it lists the model (a model may sit in several tiers), else the first that does.

### `Policy.FallbackIndex`

FallbackIndex is the tier used when the classifier gives no usable answer.

### `Policy.Normalize`

Normalize trims every field and lower-cases ids, the form the catalog keys on. Validate expects a normalized policy.

### `ValidationError`

ValidationError is a policy the router cannot run. The message names the field so an administrator can fix it.

### `Policy.Validate`

Validate checks the structural rules. Whether the named models exist in the catalog is checked by the service, which can see it.

### `Policy.validateTasks`

validateTasks checks the kinds of work and the tier strengths that name them.

### `DefaultTiers`

DefaultTiers is the three-tier template the evaluation used: 34/34 prompts routed correctly with the default confidence floor. Administrators add the models; the descriptions are what the classifier reads, so edit them to the organization's own bar.

### `DefaultTasks`

DefaultTasks is the taxonomy of the task evaluation, with the catch-all TypeSafe recommends so an unusual request is not forced into a kind it is not. In the same call as the tier question it named the kind correctly on 45 of 46 prompts; the miss chose `other`.

## router.go

### `Classifier`

Classifier answers the tier question. The production implementation calls a `jev` provider's /systemone through the ordinary provider forward.

### `ClassifyRequest`

ClassifyRequest is one tier question about one state.

### `ClassifyRequest.Model`

Model is the classifier's catalog id (e.g. jev/jev-latest); the implementation resolves it and sends the provider's own id.

### `ClassifyRequest.Extra`

Extra are further questions asked in the SAME call, by id (the kind of work, TaskQuestionID). One call per request whatever it asks: the classifier bills the state once and each question's own tokens.

### `Classification`

Classification is the classifier's answer to the tier question.

### `Classification.Version`

Version is the model that answered, as the provider reports it (jev-latest is an alias; the response names jev-1.13.0).

### `Classification.Extra`

Extra holds the answers to ClassifyRequest.Extra that came back, by id.

### `Resolver`

Resolver finds the provider model that would serve a catalog id — the same resolution the dialect handlers run, so a candidate that passes here is one the handler can dispatch.

### `Subject`

Subject is who the request is for, the attach points access policies use.

### `AccessPolicies`

AccessPolicies loads the enabled access policies that apply to a subject.

### `Request`

Request is one auto-routed request.

### `Request.EstimatedInputTokens`

EstimatedInputTokens sizes the request against candidate context windows (0 skips the check).

### `Request.CacheOnly`

CacheOnly answers from an earlier classification of the same turns or else takes the fallback tier, never calling the classifier: for calls that generate nothing (count_tokens), where a classifier call would be cost with no generation to justify it.

### `Request.Continuation`

Continuation is set when the request continues state a provider holds (a Responses previous_response_id).

### `Request.Session`

Session is the conversation id the client attached (a session header, Claude Code's metadata.user_id session, Codex's prompt_cache_key). Empty when it sent none; the conversation's first human turn identifies it then.

### `Request.PreviousModel`

PreviousModel stands in for the session memory: the model that served the previous turn. The admin preview sets it to try a follow-up; live requests leave it empty and the router remembers.

### `Continuation`

Continuation is what is known about the conversation a request continues. The provider holds that conversation, so the request stays on the model that produced it when that model is still one of the policy's candidates, and otherwise on that provider; its own text ("yes, do it") is not enough to judge the conversation by.

### `Continuation.Model`

Model is the catalog model that produced the previous response; empty when unknown.

### `Continuation.ProviderID`

ProviderID is the provider that holds the conversation; 0 when unknown.

### `Decision.FallbackFrom`

FallbackFrom is the models tried before the one that answered, in the same request.

### `Decision.Alternates`

Alternates are the next models to try when the chosen one cannot answer: the rest of its tier, then stronger tiers, then weaker ones, at most two. Each passed the same access policy, window and availability checks. A preview, a token count and a continuation have none.

### `Decision.UseAlternate`

UseAlternate is the decision as served by an alternate. It returns a copy, so the abandoned attempt's own record keeps the model it tried, and it makes the session remember the model that answered. The classifier's cost stays on it: reports skip abandoned rows, so each call is counted once.

### `Reason`

Reason says how the tier was chosen.

### `ReasonClassified`

ReasonClassified: the classifier's tier, at or above the confidence floor.

### `ReasonLowConfidence`

ReasonLowConfidence: the classifier's tier was below the floor, so the next stronger tier was used — uncertainty escalates, it never downgrades.

### `ReasonClassifierFailed`

ReasonClassifierFailed: no usable answer (error, timeout, unknown option); the fallback tier was used.

### `ReasonNoRequestText`

ReasonNoRequestText: the body held no human text to judge.

### `ReasonClassifierSkipped`

ReasonClassifierSkipped: a CacheOnly request whose turns had not been classified yet; the fallback tier was used.

### `ReasonContinuation`

ReasonContinuation: the request continues a conversation, so it stays on the model that produced the previous response.

### `ReasonCorrectionEscalated`

ReasonCorrectionEscalated: the request corrects the previous answer, so it started one tier above the tier that answer came from (or on the strongest, when it came from there) instead of the lower tier the classifier chose (Policy.EscalateOnCorrection).

### `PickedByStrength`

Why a model other than the tier's first servable one served.

### `RejectOtherProvider`

RejectOtherProvider: a continuation's conversation is held by another provider.

### `maxRecordedRejections`

maxRecordedRejections bounds the routing record; a policy has at most MaxTiers\*MaxModelsPerTier candidates.

### `Decision.JSON`

JSON renders the decision for the routing record.

### `NoCandidateError`

NoCandidateError means the policy is enabled but no candidate could serve the request. Denied is true when every candidate was refused by an access policy, so the caller can answer 403 rather than 503.

### `classificationCacheTTL`

classificationCacheTTL is how long a classification outlives its last use: every tool-loop request of one human message reuses the first classification, which keeps the turn on one model (the classifier is stable but not bit-identical). Each reuse extends it, so an agent turn that runs longer than the TTL is not reclassified halfway through.

### `classificationCacheMaxAge`

classificationCacheMaxAge caps that extension, so an answer from a classifier version an alias (jev-latest) has since moved past is not kept alive forever by a busy key.

### `classifierBackoff`

classifierBackoff is how long a failed classifier is skipped. Without it an outage would make every request wait out the full timeout before taking the fallback tier; with it the first failure pays and the rest go straight to the fallback until the classifier is tried again.

### `accessPolicyCacheTTL`

accessPolicyCacheTTL bounds how long a subject's access policies are reused. Nothing writes access policies through the API yet; the bound is for the SQL edits operators make.

### `errClassifierSkipped`

errClassifierSkipped is a CacheOnly request's cache miss.

### `Router`

Router chooses the model for `tokevo/auto` requests.

### `Router.flights`

flights are the classifier calls in progress, by classification cache key: an identical concurrent miss waits for the call already asking instead of making its own (classifyShared).

### `Router.backoff`

backoff maps a policy's classifier (backoffKey) to the time it may be tried again.

### `NewRouter`

NewRouter wires the router. access may be nil (no access policies apply).

### `Router.Enabled`

Enabled reports whether the organization can use the virtual model; the model listing asks it before advertising `tokevo/auto`.

### `Router.Route`

Route chooses a model for a request that named VirtualModelID. It returns (nil, nil) when the subject's organization has no enabled policy — the caller then resolves the id as it would any other, which is the same 404 a deployment without the router gives.

### `Router.Preview`

Preview runs a policy — saved or a draft — against a request without forwarding it or touching the classification cache or the session memory.

### `Router.route`

route decides one request. live is false for a preview, which reads and writes no cache, backoff or session memory.

- `return nil, fmt.Errorf("load access policies: %w", err)`: Fail closed: without the policies, the router cannot show the model it would dispatch is permitted.
- `if !d.Cached {`: A cached or shared answer cost nothing this time; only the call that made it carries its tokens and latency, so summing them counts each once.
- `if d.Correction && policy.EscalateOnCorrection && prevRank >= 0 {`: A correction says the previous answer was not good enough: start above the tier that gave it — or on the strongest, when that gave it — unless the classifier already chose higher.
- `d.ContinuationUnpinned = true`: Nothing on the provider that holds the conversation: route as a fresh request rather than refuse; the upstream answers as it would for a request naming that model.

### `Router.stick`

stick keeps a long conversation on the previous turn's model when the pick moved it to another model of the same tier or a cheaper one: that model holds the conversation's prompt cache, which the move would forfeit. A stronger tier still wins, and so does a correction — the person just said that model's answer was wrong. Sticky marks only the decisions it changed.

### `Router.previousTurn`

previousTurn fills the decision's previous route — the preview's stated one, else the session memory's — and returns its tier in the policy, or -1 when there is none or the policy no longer lists that model.

- `recorded := prev.rank`: Recorded as it was routed; a policy edit has since dropped it.

### `Router.decided`

decided completes a routed decision: the baseline for the report, and the route remembered for the session's next turn. A CacheOnly call generates no answer, so it is no turn to remember.

### `Router.baselineModel`

baselineModel names the always-strongest counterfactual for the routing record (Decision.BaselineModel): the model the request would have run on had every request gone to the strongest tier. A request served from that tier is its own baseline. Otherwise the strongest tier's candidates are taken in order and the first that passes the checks a pick applies wins — a candidate this request already refused is skipped without a second lookup, and one it never reached is checked now. An inactive or access-denied model could not have answered, and a saving priced against it is not one; it also has no catalog price, so every request below the strongest tier would go unpriced. Empty when no strongest candidate can serve.

- `if rj.Reason != RejectOtherProvider {`: A continuation's other-provider refusal says nothing about a fresh request, which is what the baseline is.

### `Router.keepConversationModel`

keepConversationModel serves a continuation from the model that produced the previous response, when the policy still lists it and it still passes every check.

### `Router.accessPolicies`

accessPolicies loads a subject's policies, reusing a recent load.

### `Router.pick`

pick walks the candidates from the start tier upward (stronger), then downward, and takes the first one every check passes. A candidate refused only for its context window is kept as a last resort: the request estimate is bytes/4 of the JSON body and overstates real tokens, so refusing every candidate on it alone would turn a servable request into an error.

### `preference`

preference orders a tier's candidates for one request: those strong at the classified kind of work first, then — when the policy prefers the request's native API — that API's model family, then the tier's own order. The sort is stable, so within each group the administrator's order stands.

### `preference.pickedBy`

pickedBy says why model served rather than the tier's own first choice: the first of its candidates in listed order this request did not reject. Equal means the order decided (""), whatever the preferences were.

### `nativeAPI`

nativeAPI reports whether model belongs to the family whose API the dialect is: Anthropic's for Messages, OpenAI's for Responses. Chat Completions is the second API of nearly every family, so nothing is native to it. The catalog id's vendor prefix is the signal — providers are no help, since one router provider commonly serves every family on every API.

- `}`: values not listed above need no handling here

### `Router.check`

check returns the rejection reason for one candidate ("" when it passes) and whether an observe-mode access policy flagged it. pin, when not 0, is the provider a continuation's conversation lives on.

### `Router.judge`

judge asks the classifier and returns the tier to start from and the kind of work that applies. Rules call it at most once per request, and only when one needs its answer.

### `Router.place`

place walks the candidates and, for a pinned continuation nobody on the pinned provider can serve, walks them again without the pin. Trials use it too, so what a shadow records is what the rule would really have got.

## rules.go

### `Rule.UnmarshalJSON`

Unknown fields are refused everywhere a rule is read, the API and the database included. Ignoring a misspelt condition would leave a rule that matches every request.

### `Rule.normalize`

A list that was given but holds only blanks stays an empty list, not nil, so validation refuses it instead of reading it as "any".

### `ruleMatch`

What one request brings to the rules. `live` is false in a preview, where a canary is shown as applied: the sample has no conversation to place on a side.

### `Router.matchRules`

matchRules returns the first live rule that matches and records the ones that matched before it without deciding, at most maxRecordedTrials. A rule after the live match is never looked at, so shadows go above the rules they are compared with.

### `Rule.inCanary`

The side comes from the session key, or without one from the caller and the first human turn. The rule's name is part of the hash, so two canaries do not pick the same conversations.

## service.go

### `Repository`

Repository stores routing policies: at most one platform default (OrganizationID nil) and one per organization.

### `Repository.Get`

Get returns the policy for an organization, or the platform default when organizationID is nil; (nil, nil) when there is none.

### `Repository.Upsert`

Upsert creates or replaces the row for p.OrganizationID, advancing its version, and returns the stored policy.

### `Repository.Delete`

Delete removes an organization's override; false when there was none.

### `Catalog`

Catalog answers which provider kind serves a catalog id, so a policy can be checked before it is saved: the classifier must be a System One model, and no candidate may be one (Jev does not generate text).

### `Catalog.ProviderKind`

ProviderKind reports the kind of the provider that would serve the id, and false when no provider model carries it.

### `effectiveCacheTTL`

effectiveCacheTTL bounds how long a replica keeps serving a policy another replica changed. Writes on this replica purge immediately.

### `Service`

Service reads and writes routing policies.

### `NewService`

NewService builds the policy service. catalog may be nil, which skips the catalog checks (tests).

### `Service.Effective`

Effective returns the policy that governs an organization: its own row when it has one, otherwise the platform default; nil when neither exists. organizationID 0 (a principal with no organization) gets the default.

### `Service.Get`

Get returns one stored row (nil organizationID = platform default), or nil.

### `Service.List`

List returns every stored policy.

### `Service.Save`

Save validates and stores a policy for p.OrganizationID (nil = platform default).

### `Service.Delete`

Delete removes an organization's override so the platform default governs it again.

### `Service.Check`

Check normalizes a policy and validates it, including against the catalog. Previews run a draft through it too, so a draft that could not be saved is not previewed as if it worked.

## session.go

### `sessionTurn.escalated`

The turn was moved up for failing tools. Stickiness ignores such a turn, or one stuck turn would hold the conversation on the stronger model.

### `sessionMemoryTTL`

sessionMemoryTTL outlasts a pause in a working session. What it feeds — the previous turn's model for a correction, and the model whose prompt cache a long conversation keeps — is worth nothing after the provider's own cache (5 minutes to an hour) has gone cold anyway.

### `correctionThreshold`

correctionThreshold is the Noul probability from which a follow-up is a correction. The labelled follow-ups split cleanly around it.

### `minFirstTurnRunes`

minFirstTurnRunes is the shortest first human turn that names a conversation on its own. "hi" or "continue" opens many conversations of one caller; keyed on it, one conversation's previous route would steer another's escalation and stickiness.

### `sessionTurn`

sessionTurn is how one human turn of a session was routed.

### `sessionTurn.turn`

turn fingerprints the human turns the route was for; the requests of one agent turn (its tool loop) share it.

### `sessionEntry`

sessionEntry keeps a session's latest routed turn and the one before it: a tool-loop request of the latest turn asks for the turn before, not for its own turn's first request.

### `sessionRef`

sessionRef locates one request in the session memory.

### `sessionMemory`

sessionMemory is the per-session memory of routes: what served the previous human turn of a conversation. It is per process, like the classification cache; a session whose requests land on another replica simply has no previous turn there, which costs the correction escalation and the stickiness for that turn and nothing else.

### `refOf`

refOf identifies a request's session and turn. The session is the client's own id when it sent one, else the conversation's first human turn — Chat Completions and Messages clients resend the whole conversation, so that turn names it for as long as the conversation lasts. Either is scoped to the caller, so two people who both start with "hi" never share a session. A first turn shorter than minFirstTurnRunes names no conversation, so without a client id it gets the zero ref, as does a body with no human text: no memory.

### `sessionMemory.previous`

previous returns the route of the turn before ref's, or nil.

### `sessionMemory.record`

record stores how ref's turn was routed. The read and the write are not one step: two concurrent requests of a session may race and the later write wins. The memory steers a later turn's start and stickiness; it is never what makes a route permitted or servable.

## state.go

### `Dialect`

Dialect is the public API family a request arrived on. It decides where the conversation lives in the body.

### `DialectMessages`

- `DialectMessages  Dialect = "messages"`: /v1/messages: messages[] with content blocks

### `DialectResponses`

- `DialectResponses Dialect = "responses"`: /v1/responses: input (string or items)

### `maxRequestRunes`

maxRequestRunes bounds the latest request sent to the classifier. Jev's accuracy falls as the state fills with detail the question does not need (docs.typesafe.ai/model-jaggedness), and a pasted file is mostly that: the head says what is being asked, the tail usually repeats the ask.

### `earlierRequests`

earlierRequests is how many previous human turns ride along. Without them a short follow-up ("yes, do it") after a hard question classified as the cheapest tier at 0.95 confidence; with two it routed correctly in every case measured in the routing evaluation.

### `State`

State is what the classifier evaluates: the latest human request and the ones before it, oldest first. Tool results, assistant turns, system prompts and images are left out on purpose; they describe the conversation, not what the person asked for.

### `State.Empty`

Empty reports whether no human text was found at all.

### `clientWrapper`

clientWrapper matches the blocks coding agents inject into user turns on the person's behalf — Claude Code's \<system-reminder> and local-command echoes, Codex's \<environment_context> and \<user_instructions>. They are large, identical across requests and not the ask; a turn that is nothing but these is not a human turn.

### `ExtractState`

ExtractState reads the human-authored turns out of a request body. A body that is not valid JSON, or holds no human text, yields an empty State; the router then uses the policy's fallback tier.

### `humanTurnsOf`

humanTurnsOf reads every human turn of a request body, oldest first, whole.

### `stateOf`

stateOf keeps what the classifier reads of the turns: the latest, bounded, and the earlierRequests before it.

### `messageUserTurns`

messageUserTurns covers both Chat Completions and Anthropic Messages: a `messages` array whose user entries carry a string or an array of typed parts. Only `text` parts count; tool results, images and documents do not.

### `responsesUserTurns`

responsesUserTurns reads the Responses `input`: a bare string is one user turn; otherwise an array of items where messages carry role and content and everything else (function_call_output, reasoning, …) is skipped.

### `contentText`

contentText flattens a message content: a string, or the text of every `text` / `input_text` part joined by newlines.

### `truncateMiddle`

truncateMiddle keeps the head and the last tailRunes of s within max runes.

## systemone.go

### `TierQuestionID`

TierQuestionID is the key the tier question is asked under. TypeSafe does not send question ids to the model, so the name is only ours.

### `tierInstructions`

tierInstructions is the Choice question. The wording matters: "cheapest one that would answer well" is what made the classifier prefer the lower of two adequate tiers, and the follow-up clause is what made a bare "continue" inherit the difficulty of the conversation it continues.

### `TaskQuestionID`

TaskQuestionID is the key the kind-of-work question is asked under.

### `taskInstructions`

taskInstructions is the kind-of-work Choice. "The work the user wants done, not the subject they mention" is TypeSafe's advice for routing questions (a request that mentions React while asking for a SQL query is SQL work), and the follow-up clause is the tier question's.

### `CorrectionQuestionID`

CorrectionQuestionID is the key the correction question is asked under.

### `correctionInstructions`

correctionInstructions is the Noul asked on a follow-up: does the person say the previous answer failed? It flagged 18 of 18 labelled follow-ups correctly, including "try again" and a Vietnamese "still broken, fix it", and none of the accepting or extending ones ("thanks, that worked", "now add tests").

### `SystemOneRequest`

SystemOneRequest is the body of POST /v1/systemone (docs.typesafe.ai/api): one state evaluated against named questions.

### `ChoiceQuestion`

ChoiceQuestion picks one option from Criteria. With Type "noul" it is a yes/no statement instead, answered with the probability that it is true, and Criteria describes the two outcomes.

### `Criterion`

Criterion is one option of a Choice and the rubric that describes it.

### `OrderedCriteria`

OrderedCriteria marshals as a JSON object whose keys keep the tier order. A Go map would sort them alphabetically, and the classifier reads the options in the order they are written — cheapest first is part of the question.

### `TierQuestion`

TierQuestion builds the Choice over a policy's tiers.

### `TaskQuestion`

TaskQuestion builds the Choice over a policy's kinds of work.

### `CorrectionQuestion`

CorrectionQuestion builds the Noul that flags a follow-up correcting an earlier answer. A Noul's criteria describe its two outcomes.

### `SystemOneResponse`

SystemOneResponse is the part of the answer the router reads.

### `ChoiceAnswer`

ChoiceAnswer is one answer: for a Choice, the chosen option, a probability per option and a confidence derived from their spread; for a Noul, the probability that the statement is true.
