# tokevo-services/services/core/internal/domain/routing/modelrouter: tests

## classify_bench_test.go

### `slowClassifier`

slowClassifier is a concurrency-safe classifier with an injected latency. It honours its context unless ignoreCtx is set (a classifier that does not is what the router's own budget is for).

### `burst`

burst routes n requests for the same organization and human turn at once and returns each request's latency.

### `staggered`

staggered is burst with request i arriving i\*gap after the first.

### `BenchmarkRoute_ConcurrentIdenticalMisses`

BenchmarkRoute_ConcurrentIdenticalMisses is the before/after harness: a burst of identical tokevo/auto requests (one human turn, e.g. an agent's parallel tool-loop requests landing on one replica) against a cold cache and a classifier with the production median latency. It reports classifier calls per burst and the per-request p50/p95. It uses only Route, so it runs unchanged against the code before singleflight.

### `BenchmarkRoute_StaggeredIdenticalMisses`

BenchmarkRoute_StaggeredIdenticalMisses: the same turn's requests arriving spread across one classifier call (every 10 ms over the 120 ms call), as an agent's requests do. A request that arrives while the call is in flight waits only for the rest of it instead of making its own full call.

### `BenchmarkRoute_SlowClassifierBudget`

BenchmarkRoute_SlowClassifierBudget measures how long an auto request waits for a classifier that never answers in time (it sleeps 3 s and ignores its context) under the minimum policy timeout, before taking the fallback tier.

## classify_test.go

### `TestClassify_ConcurrentIdenticalMissesShareOneCall`

N identical concurrent misses make one classifier call. Exactly one decision carries the call's cost; the rest are marked cached (and coalesced when they waited on the call), so summing classifier tokens still counts it once and the routing report does not count the shared turn N times.

- `_, decisions = burst(r, 1, 7, "refactor the billing module")`: The shared answer was cached: the next request of the turn calls nothing.

### `TestClassify_NeverSharedAcrossOrganizations`

The same text from two organizations under the one platform-default policy is two classifications: no call is shared and no answer is reused across organizations, concurrently or later.

- `assert.Equal(t, "mock/small", d.Model)`: not require: off the test goroutine
- `k1 := cacheKey(validPolicy(), Subject{UserID: 1, APIKeyID: "a"}, State{Request: "x"})`: A principal with no organization is scoped to itself, not to org 0.
- `team := uint(3)`: Within an organization the user, team and key do not change the answer.

### `TestClassify_CancelledCallerDoesNotCancelTheSharedCall`

A caller that goes away stops waiting, but the call the others share runs to its end: they get the answer, it is cached, and no backoff starts.

- `require.False(t, follower.Cached)`: The request that started the call is gone, so the waiter that received the answer carries the call's usage: the call is still counted once.
- `d, err := r.Route(context.Background(), Request{Subject: Subject{OrganizationID: 7, UserID: 3}, Dialect: Di...`: ...and its answer was cached for the rest of the turn.

### `TestClassify_AbandonedCallUsageIsClaimedByTheNextHit`

A call whose only waiter went away still answers and is cached; with no decision to carry its usage, the first request that reuses the answer does, and later hits are ordinary cache hits. The call is counted once.

- `peek, err := r.Route(context.Background(), Request{Subject: Subject{OrganizationID: 7, UserID: 2}, Dialect:...`: A cache-only request (count_tokens, which records no usage) reuses the answer but leaves the usage for the next generation.

### `TestClassify_ErrorsAreSharedButNotCached`

A failed shared call is handed to the requests waiting on it, starts the backoff once, and is not cached: once the backoff ends the same turn asks again.

- `_, decisions = burst(r, 1, 7, "explain this stack trace")`: Backing off: no call.

### `TestClassify_SlowClassifierIsBoundedByTheBudget`

A classifier that never answers costs at most the policy timeout plus the router's grace before the fallback tier, even when it ignores its context; the timeout is counted and starts the backoff.

### `TestSlidingCacheExtendsOnUseUpToMaxAge`

The classification cache slides: each reuse keeps a long agent turn's answer alive for another TTL, up to the max age.

- `for range 5 {`: reused every 14 minutes: 70 minutes in all

### `TestSlidingCacheIdleEntryExpires`

- `plain := newTTLCache[string, int](4, 15*time.Minute, func() time.Time { return now })`: A plain ttlCache does not slide.

### `TestEveryReasonHasADecisionSeries`

Every Reason is on the decision counter's allow-list, so no live reason is filed as "other".

## router_test.go

strengths and the native API

### `memRepo.mu`

- `mu    sync.Mutex`: concurrent Routes read the repo (classify tests)

### `TestRoute_AccessPolicyExcludedCandidateIsNeverChosen`

- `set := accesspolicy.NewSet(accesspolicy.Policy{`: The org allows only the medium model, in block mode. Classified fast, the router must skip mock/small and land on mock/medium — never the excluded model, whatever the classifier says.

### `TestRoute_ContextWindow`

- `res.models["mock/medium"].TokenLimits.ContextLength = 8000`: Nothing declares a window big enough: the first window-only rejection serves rather than refusing on a bytes/4 estimate.

### `TestRoute_ClassificationIsCachedPerHumanTurn`

- `` loop := []byte(`{"model":"tokevo/auto","messages":[{"role":"user","content":"write a function"},` + ``: A tool-loop turn: same human text, new tool results. Same model, no second classifier call.
- `_, err = r.policies.Save(context.Background(), validPolicyWithVersion(repo.def.Version))`: A new policy revision is a new question.
- `_, err = r.Preview(context.Background(), repo.def, Request{Dialect: DialectChat, Body: chatBody("write a fu...`: Previews never read or write the cache.

### `TestRoute_OrganizationOverrideGovernsItsOrganization`

- `d, err = r.Route(context.Background(), Request{Subject: Subject{OrganizationID: 8}, Dialect: DialectChat, B...`: Other organizations keep the platform default.
- `off := validPolicy()`: Switching the override off disables the virtual model for org 7 only.

### `TestRoute_CacheOnlyNeverCallsTheClassifier`

- `_, err = r.Route(context.Background(), Request{Subject: count.Subject, Dialect: DialectMessages, Body: coun...`: Once the turn has been classified by a generation, a count reuses it.

### `TestRoute_BackoffIsPerPolicyAndIgnoresCancelledRequests`

- `_, err := route(t, r, chatBody("ask 1"))`: Org 7's own policy fails and backs off...
- `_, err = r.Route(context.Background(), Request{Subject: Subject{OrganizationID: 8}, Dialect: DialectChat, B...`: ...but the platform policy other organizations use still asks.
- `r2, _ := newTestRouter(validPolicy(), &fakeClassifier{err: context.Canceled}, resolverWith("mock/small", "m...`: A caller that went away does not start a backoff.

### `TestRoute_RecordsTierRankAndBaseline`

- `r, _ := newTestRouter(validPolicy(), cls, resolverWith("mock/small", "mock/medium", "mock/large-b"), nil)`: mock/large is not in the catalog: the walk rejects it and serves mock/large-b, which is then the baseline too.
- `cls := &fakeClassifier{answer: classified("fast", 0.99)}`: mock/large is out of the catalog (an inactive model): a cheap route never looks at it, but a baseline naming it has no catalog price, so the report would count no saving for any request below the strongest tier.

## session_test.go

### `conversation`

conversation is a Chat Completions body of alternating user and assistant turns ending on the last user turn.

### `toolLoop`

toolLoop is the same conversation one tool call later: no new human turn.

### `TestRoute_ACorrectionEscalatesAboveThePreviousTurnsTier`

- `cls.answer = withCorrection(classified("fast", 0.9), 0.97)`: "That didn't work", classified fast again: it starts above fast.
- `d = routeTurn(t, r, turnRequest{body: toolLoop(ask, retry)})`: The same turn's tool loop: its previous turn is still the first, so it does not escalate again off its own first request.
- `cls.answer = withCorrection(classified("fast", 0.9), 0.95)`: A second correction climbs from the turn that just failed.
- `d = routeTurn(t, r, turnRequest{body: conversation(ask, retry, again, "no, still broken")})`: A correction of the strongest tier's answer stays on the strongest.

### `TestRoute_ACorrectionIsRecordedButNotActedOnWhenTheSwitchIsOff`

- `p := validPolicy()`: Stickiness on, escalation off: the question is asked (a correction must not stick) but a correction does not move the start.

### `TestRoute_ALongConversationStaysOnItsModel`

- `cls.answer = classified("fast", 0.95)`: A cheaper turn deep into the conversation keeps the model and its cache.
- `d = routeTurn(t, r, turnRequest{body: conversation(ask, next, "and a benchmark"), estimated: 19999})`: Below the threshold the classifier's tier serves.

### `TestRoute_StickyMarksOnlyTheDecisionsItChanged`

- `d := routeTurn(t, r, turnRequest{body: conversation(ask, next), estimated: 30000})`: Frontier again: the pick lands on mock/large by itself.

### `TestRoute_StickinessKeepsALateralModel`

- `res.models["mock/large"] = res.models["mock/large-b"]`: mock/large is back and first in the tier; the conversation stays put.

### `TestRoute_StickinessYieldsToACorrectionAndToAnUnservableModel`

- `cls.answer = withCorrection(classified("fast", 0.9), 0.97)`: The person said that model's answer was wrong: moving is the point.
- `delete(res.models, "mock/small")`: The previous model can no longer serve: the ordinary pick.

### `TestRoute_SessionsAreTheCallersAndTheirConversations`

- `routeTurn(t, r, turnRequest{body: conversation("first"), session: "sess-1"})`: A client session id links turns whatever their text: an agent that trims its history keeps its session.

### `TestRoute_ACallThatGeneratesNothingIsNoTurn`

- `d := routeTurn(t, r, turnRequest{body: conversation(ask, next), cacheOnly: true})`: count_tokens for a turn that is never sent takes the fallback tier on a cache miss; remembering it would blame the wrong model next turn.

### `TestRoute_APolicyEditMovesThePreviousModelsTier`

- `edited := stickyPolicy()`: v2 moves mock/small up to balanced; a fast turn is now a downgrade from it, so the conversation stays.
- `dropped := stickyPolicy()`: Dropped from the policy: recorded as routed, and nothing to stick to.

## state_test.go

### `TestExtractState_MessagesSkipsToolResultsAndClientWrappers`

- `` body := `{"model":"tokevo/auto","system":[{"type":"text","text":"You are Claude Code"}],"messages":[ ``: The shape Claude Code sends mid tool loop: the human turn carries a system-reminder block before the ask; later user turns are tool results with a reminder appended, which are not human turns at all.
