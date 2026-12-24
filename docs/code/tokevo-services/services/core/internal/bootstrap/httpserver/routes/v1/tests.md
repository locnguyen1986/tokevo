# tokevo-services/services/core/internal/bootstrap/httpserver/routes/v1: tests

## auth_config_test.go

### `TestAuthConfigAdvertisesProviderButtons`

- `body = getAuthConfig(t, &config.Config{PreviewAuthMode: "oauth", LoginMethods: []string{"none"}})`: "none" is how an admin hides every provider button.

## frozen_api_pin_test.go

### `TestFrozenPublicAPI_WireContract`

TestFrozenPublicAPI_WireContract pins the wire-level surface of the three frozen public-API endpoints:

```text
POST /v1/chat/completions
GET|POST /v1/messages and /v1/messages/count_tokens
POST /v1/responses (and 8 sub-paths)
```

The plan says the wire contract is immutable — path, method, accepted Authorization shapes (Bearer JWT or Bearer sk_\*), request shape, response shape, SSE event names. This test asserts the path + method matrix; response-shape pinning belongs in a separate captured-baseline test once the handlers are exercisable from inside the test process.

This is the automated guard that future changes to chat/responses/messages handlers must not alter wire contract without intent.

- `stub := func(c *gin.Context) { c.Status(http.StatusOK) }`: Mount stub handlers at every frozen path. We deliberately don't pull in the real handler types — what matters here is that the registered method+path tree matches the frozen spec exactly.
- `root.GET("/responses", stub)`: The real router registers GET /responses only to answer a WebSocket upgrade with 426 (B8); handlers/inference/responses/websocket_upgrade_test.go tests that registration, which this stub tree cannot see.
- `want := []string{`: Compare against the golden frozen spec. Both lists are sorted so the diff message is stable when something drifts.

### `TestFrozenPublicAPI_BearerAcceptance`

TestFrozenPublicAPI_BearerAcceptance asserts that every frozen endpoint accepts BOTH Bearer-JWT and Bearer-sk_ shapes — the AuthzAPIKeyOrJWT contract. The test mounts the routes behind a stub auth middleware that records which auth shape the request carried, then drives a request per shape.

## hotpath_bench_test.go

The passthrough hot path in process (before/after).

A known model on /v1/chat/completions runs the real /v1 admission chain (model gate, traffic-guard with a TPM limit so it reads the body), the real chat handler and the real InferenceProvider, forwarding to a stub upstream on loopback. The capacity store is in memory, so this measures core's own CPU per request (body parses, resolution, forwarding), not Postgres; the capacity transaction is measured separately in trafficlimitrepo.

```text
go test -run '^$' -bench BenchmarkPassthroughHotPath ./internal/bootstrap/httpserver/routes/v1/
```

p50-us and p95-us are per request, measured around ServeHTTP. To compare two revisions, build this test binary at each (go test -c) and run them interleaved on the same host, since a loaded host moves both.

## oidc_token_test.go

### `newOIDCTestRoute`

newOIDCTestRoute wires a V1Route whose Keycloak points at a stub upstream. It returns the route plus a pointer to the form values the stub last saw, so tests can assert what Core actually sent on the wire.

### `TestPostOIDCTokenAuthorizationCodeInjectsServerSideClient`

The happy path is the whole point of the endpoint: the browser sends only code + verifier, and Core supplies the client and redirect from config.

### `TestPostOIDCTokenRejectsUnknownRedirectAndPinsClient`

A caller must not be able to steer the exchange at another client, and a redirect target outside the allowlist must be refused outright rather than quietly replaced — a silent substitution would mask a misconfigured frontend as a confusing upstream error.

### `TestPostOIDCTokenHonoursAllowlistedRedirectURI`

The admin console lives on its own origin with its own callback, so a second, allowlisted redirect_uri has to be redeemable.

- `route.cfg.OAuthRedirectURIsExtra = []string{"  " + adminCallback + " "}`: Whitespace around configured entries must not defeat the match — env lists are hand-edited.

### `TestResolveOIDCRedirectURIMatchesExactlyOnly`

resolveOIDCRedirectURI is the security-critical comparison, so pin it directly — especially the near-miss shapes a prefix or suffix match would wrongly admit, each of which would hand a victim's code to another host.

- `"https://dev.example.com/auth/callback?next=https://evil.example",`: Query/fragment appended to an otherwise-allowed value.
- `"http://dev.example.com/auth/callback",`: Scheme downgrade and userinfo.
- `"https://DEV.example.com/auth/callback",`: Case variation on the host is still not a byte match, and Keycloak compares bytes too.

### `TestPostOIDCTokenPassesUpstreamErrorThrough`

Keycloak's own error must survive untouched, so the SPA keeps seeing real OAuth error codes instead of a Core-invented one.

### `TestPostOIDCTokenRejectsOversizedUpstreamResponse`

An oversized upstream body must fail loudly. Forwarding it truncated under a 200 would hand the browser invalid JSON and surface as an inscrutable client-side parse error instead of a diagnosable server one.

### `TestPostOIDCTokenAllowsResponseExactlyAtCap`

A response exactly at the cap is still valid and must pass through — the cap-detection read must not treat the boundary as an overflow.

### `TestPostOIDCTokenForwardsClientIP`

The end user's IP is forwarded for attribution in Keycloak's event log. It is best-effort only (see the X-Forwarded-For note in oidc_token.go); this pins that the header is populated, not that it can be trusted.

### `TestPostOIDCTokenRequiresOAuthConfig`

An unconfigured deployment must say so rather than dial an empty URL.

## refusal_golden_test.go

### `TestFrozenRefusalBodies_Golden`

TestFrozenRefusalBodies_Golden pins every admission-refusal body the three frozen dialect routes can answer with — the response-shape half the path pin above leaves out ("response-shape pinning belongs in a separate captured-baseline test").

Each case goes through the REAL writers and the REAL middleware on the real frozen path: creditgate.WriteAdmissionRefusal, which every dialect route calls for billing and usage-limit refusals, and trafficguard.Middleware, which runs on the /v1 group ahead of every route. Refusals are built from the ADR-0001 §9 table (billingcontract.AdmissionRefusals), not typed here, so the status and retryability are the contract's.

The golden files live in internal/testhelpers/refusalgolden/testdata; a change to any refusal body is a diff there. Every case runs twice (B3): with the route on the flat AZ-30 envelope (`<case>.golden`, the shape that shipped before the dialects and still ships by default) and with the route switched to its own dialect (`<case>.dialect.golden`). Diffing the two files of a case is the review of the AZ-30 revision.

### `TestDialectRefusals_ASwitchedRouteLeavesTheOthersFlat`

TestDialectRefusals_ASwitchedRouteLeavesTheOthersFlat pins that the switch is per route: turning on messages changes nothing on chat or responses. The Images API is not behind the switch at all: it always answers in OpenAI's shape, because its clients are the OpenAI SDKs.

### `refusalCase.admission`

Exactly one of the three is set.

- `admission error`: rendered by creditgate.WriteAdmissionRefusal

### `refusalCase.traffic`

- `traffic   error`: returned by the traffic-limit repository

### `refusalCase.policy`

- `policy    func() trafficlimit.Policy`: a policy that refuses before Acquire

### `billingRefusal`

billingRefusal builds the refusal the domain would, from the §9 table.

### `goldenTrafficRepo`

goldenTrafficRepo is an in-memory trafficlimit.Repository whose Acquire answers with a scripted error.

### `refusalEngine`

refusalEngine is the /v1 middleware stack the golden cases run behind, in the order v1_route.go mounts it.

## route_collision_test.go

### `TestNoTwoHandlersClaimTheSameV1Path`

TestNoTwoHandlersClaimTheSameV1Path is the guard that was missing when core stopped booting.

Analytics A6 registered GET /v1/generation through the usage handler, and billing C3a added a dedicated handlers/inference/generation package that registers the same path plus its plural. Both merged. gin does not tolerate a second registration of a path — it panics inside mountRoutes:

```text
panic: handlers are already registered for path '/v1/generation'
```

So core did not serve one of the two. It did not start AT ALL, and every symptom pointed somewhere else: the gateway answered 502, which reads as a provider outage rather than as core being dead.

NOTHING TESTED ROUTE MOUNTING. The unit suites exercise handlers directly and never build the router, so a collision between two packages that never import each other was invisible until a live stack tried to boot.

This walks the handler packages' route files and refuses two registrations of the same (method, path). It is deliberately SOURCE-based rather than a real mount: constructing the server needs a database, a JWKS endpoint and a dozen services, and a guard that only runs in an integration environment is a guard that does not run.

- `if p == "" || p == "/" || strings.HasPrefix(strings.TrimPrefix(p, "/"), ":") {`: SCOPED TO THE REAL RISK, because a bare source scan cannot see gin groups: every route string is relative to whatever group its handler mounts under, so an empty path or a bare ":id" collides constantly and harmlessly. What is NOT harmless is two DIFFERENT packages claiming the same named path — neither can see the other, and the loser is not shadowed, it panics the process.

### `handlersRoot`

- `root := filepath.Clean(filepath.Join(wd, "..", "..", "..", "..", "handlers"))`: .../internal/bootstrap/httpserver/routes/v1 -> .../internal/handlers

## session_routing_test.go

Session-aware routing end to end: a self-hosted provider with three replicas, each keeping a prefix cache per session. Multi-turn sessions through the real /v1 chain and chat handler hit a replica's prefix cache on every turn after the first with session hashing, and mostly miss with the old round-robin. The session never reaches the upstream as a header.

### `prefixReplica.seen`

- `seen     map[string]bool`: conversation prefixes this replica has cached

### `selfHosted`

selfHosted is N replicas. A request "hits" when the replica already holds the conversation's previous turn: the body minus its last message.

- `r.seen[s[:len(s)-2]] = true`: this turn's conversation, for the next one

### `turnBody`

turnBody is turn n of a conversation: every earlier turn plus a new one.

### `TestSessionHashingRaisesSelfHostedPrefixCacheHits`

- `const sessions, turns = 11, 6`: 11 sessions: not a multiple of the replica count, so round-robin does not happen to land every turn of a session on one replica.
- `best := float64(turns-1) / float64(turns)`: The best possible: every turn after the first hits.

### `TestSessionRoutingEndToEndRepeatCounter`

The same session id in two organizations is placed independently, and an identical resend counts once on tokevo_inference_repeat_prompt_total.

## unknown_model_flood_bench_test.go

### `BenchmarkUnknownModelFlood`

The unknown-model flood: one authenticated client asking again and again for a model the catalog does not carry. This measures core's per-request cost of answering it through the real /v1 admission chain and the real dialect handler, at a small body and at the body sizes a coding agent sends, so the cost that scales with the body (the read, json.Valid and the shape parse) is visible:

```text
go test -run '^$' -bench BenchmarkUnknownModelFlood -benchmem ./internal/bootstrap/httpserver/routes/v1/
```

- `if rec := s.post("/v1/chat/completions", "application/json", body); rec.Code != http.StatusNotFound {`: Warm: the first miss reads the catalog and renders the 404.

## unknown_model_golden_test.go

The golden unknown-model test for model-first resolution. It runs the REAL dialect handlers behind the real /v1 admission chain (generationGuards), once without the model gate (the old order: traffic-guard, then the handler's own resolution) and once with it, and pins:

- the public 404 body, byte for byte, per dialect: unchanged by the gate;
- that the 404 costs no traffic-guard/capacity transaction with the gate, and exactly one without it;
- the new order: an unknown model's 404 now comes before traffic-guard's 422, 429 and 503; a body past 32 MiB still gets 413.

catalog fakes: a real ProviderHandler over in-memory repositories

traffic-guard store fake: counts capacity transactions

auth stub: the app user the route-level auth chain would resolve

### `appUserGate.loads`

loads counts user loads (the route-level auth chain), when set.

### `goldenCase.want`

- `want string`: the public 404 body, pinned

### `goldenCases`

The four dialects' unknown-model 404s, as their handlers render them. These strings ARE the wire contract; the gate must not change a byte of them.

The chat `code` is the resolver's trace id. API-key callers used to resolve through the including-inactive lookup and got its id (1c8f485c-…); every principal now resolves active models only, so they get the active lookup's id, the same body a session caller always got.

### `TestUnknownModel404IsGoldenAndCostsNoCapacityTransaction`

- `after.store.err = &trafficlimit.Refusal{Code: "rate_limit", RetryAfter: 3}`: A known model still goes through traffic-guard. The store refuses it, so the request stops there and never needs an upstream.

### `TestUnknownModel404ForAUserPrincipalIsUnchanged`

JWT (user) callers get the same active-only 404 as API-key callers.

### `TestUnknownModel404NowPrecedesTrafficGuardRefusals`

The order change, pinned. With the gate, an unknown model is answered 404 ahead of traffic-guard's own refusals; without it, the refusal won.

- `` huge := `{"model":"ghost/model","messages":[{"role":"user","content":"` + strings.Repeat("x", 32<<20) + `"}]}` ``: A body past 32 MiB: its model is never read, so traffic-guard's 413 still answers, as before.

### `TestUnknownModelFloodCostsNoTransactionsAndNoCatalogReads`

B2's load gate, in process: a flood of unknown-model requests runs no traffic-guard transaction at all and, after the first miss, no catalog read. It logs the per-request cost beside the old order's, for the PR.

- `after.post("/v1/chat/completions", "application/json", body)`: the first miss reads the catalog
- `t.Logf("%d unknown-model requests: gated %s (%s/req, 0 capacity transactions, %d catalog reads); guard-firs...`: The old-order figure uses an in-memory capacity store and the same cached resolver, so it understates the real gap: in prod each of those transactions is 20+ statements under an advisory lock.

## unknown_model_replay_test.go

### `TestUnknownModelRepeatIsReplayedByteForByte`

The unknown-model replay against the REAL dialect handlers behind the real /v1 admission chain: a repeat is answered by the model gate with the handler's own 404, byte for byte and header for header, without the user load and without the handler; and it stops the moment the catalog carries the model.

- `s.catalog.mu.Lock()`: The model appears in the catalog: the next request is no longer refused. The store refuses it with 429, so it never needs an upstream.
