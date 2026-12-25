# tokevo-services/services/gateway/internal/server

## admission.go

### `pathHealthz`

Infrastructure paths the gateway answers itself, from memory, without touching an upstream.

### `isHealthProbe`

isHealthProbe reports whether a request is an orchestrator health probe.

Health probes must bypass admission control entirely, and the reason is a feedback loop rather than a nicety: the concurrency ceiling and the rate limiter are mounted globally, so at saturation they answer 503 BEFORE the health handler runs. The container healthcheck then fails, the orchestrator kills the pod, and its share of the load moves to the remaining replicas — which saturate sooner. Load shedding is supposed to protect the process; routed through the healthcheck it destroys it instead.

This is a path check rather than a reordering of router.Use, deliberately. Mounting the health routes before the middleware would work today and break silently the first time someone adds a route above the Use block — and implicit registration-order coupling is what produced the defect in the first place.

### `isSelfServedInfra`

isSelfServedInfra reports whether a request targets an endpoint the gateway answers from its own memory for the PLATFORM rather than for a customer: the orchestrator's health probes, and the delegation JWKS every other service fetches to verify gateway-minted tokens.

Both are infrastructure traffic that arrives from infrastructure addresses and must not be governed by controls written for customer traffic. What they are exempt from is stated at each use site — this predicate only says which endpoints they are.

### `isConcurrencyExempt`

isConcurrencyExempt reports whether a request must not be shed by the in-flight ceiling.

Health probes, for the loop above. JWKS as well, for a similar one a level up: every other service verifies gateway-minted tokens by fetching that document, so shedding it under load does not degrade the gateway, it stops core and billing from accepting ANY request. It is a small, cacheable, in-memory response that costs nothing to serve, and it stays subject to the rate limiter — exempting it from shedding is not exempting it from abuse control.

### `normalizeMethod`

normalizeMethod bounds the `method` metric label.

gin routes an unregistered method to the NoRoute handler, so any valid HTTP token reaches the metrics middleware. Passing it straight into a persistent CounterVec lets a caller mint a new child series per distinct method and grow gateway memory without limit — the same cardinality discipline the `route` label already follows by carrying the matched policy pattern rather than the request path.

## authz_client.go

### `newAuthHTTPClient`

newAuthHTTPClient builds the client both auth hops share.

Both the identity call and the authorize call run on the hot path of every authenticated request, and both previously used Go's default transport, whose MaxIdleConnsPerHost is 2. At any real concurrency that forces a fresh TCP connection (and, in a TLS deployment, a fresh handshake) for most calls to the single most-contacted dependency in the service — while the core reverse proxy alongside it pools 200 per host.

The timeout is a whole-call ceiling, deliberately short: auth is a same-cluster lookup, and the failure mode a long timeout produces is a pile of gateway goroutines waiting on a service that is already down.

### `newAuthorizationClient`

newAuthorizationClient wires the authorize hop onto the shared auth client. A nil client falls back to a self-built one so a test can construct the type without a Config.

### `recordAuthzDecision`

recordAuthzDecision labels by the permission the POLICY declared, never by anything the caller supplied, so the series stays inside the bounded vocabulary of the route table.

## bodylimit.go

### `scopePeekLimit`

scopePeekLimit bounds how much of a request body the scope resolver may read. It is process-wide because resolveRequestScope takes an \*http.Request and is reached from several call sites that hold no Config; the value is written once during router construction and only read afterwards, so an atomic keeps that honest without threading a parameter through every caller.

### `limitRequestBody`

limitRequestBody caps the inbound body at the route class's ceiling.

Two mechanisms, because one is not enough. A declared Content-Length over the limit is refused immediately, before a byte is read — the cheap case, and the one a well-behaved client hits. A chunked or lying Content-Length is bounded by http.MaxBytesReader, which fails the read once the limit is passed; that is what stops a body that claims 1 KiB and sends 10 GiB.

Before this the gateway read every JSON body into memory in full to look for a scope, checked the 1 MiB cap AFTER the allocation, and separately buffered every non-JSON body whole so the proxy could rewind it. Neither path had a ceiling.

### `bodyDeadlineKeyType`

setBodyReadDeadline bounds how long a caller may take to SEND its request.

The size ceiling alone is not enough, and reasoning that it was is what left this open: MaxBytesReader bounds total BYTES, not DURATION. A client can drip a chunked body forever while staying under the byte cap, and because concurrency admission runs before body limiting, enough such connections occupy every in-flight slot and shed unrelated traffic with 503 — a slow-loris that moved from the header phase to the body phase.

A read deadline is the right instrument precisely because it is asymmetric: http.Server's read side governs the REQUEST only, so bounding it cannot truncate an SSE stream or a long generation, which are response-side. That is the distinction the write deadline gets wrong and this one gets right.

Per class, because a 256 MiB upload over a slow link legitimately takes minutes while a control-plane POST does not. bodyDeadlineKey marks that this request carried a body read deadline, so a cancellation can be told apart from a client hanging up. It lives on the REQUEST context rather than the gin context because the only consumers are the ReverseProxy error handlers, which see \*http.Request and nothing else.

### `bodyDeadlineFired`

bodyDeadlineFired reports whether this request's body deadline has passed. Used to distinguish our own timeout from a client disconnect, which reach the error handler as the same context.Canceled.

## concurrency.go

### `concurrencyLimiter`

concurrencyLimiter bounds requests in flight.

It is not a second rate limiter. A request-rate limit governs how often a caller may ask; this governs how many answers can be in progress at once, and the two diverge precisely where this service is most exposed: an inference proxy holds a connection open for minutes, so a rate well under any sane RPM limit still accumulates unbounded concurrent goroutines, sockets and buffers. Kong gets this from nginx worker limits; Go's net/http will happily accept until the process dies.

Inference has its own smaller pool nested inside the global one, so a burst of long generations cannot starve the control plane of the capacity it needs to answer a health check or a billing read.

The two ceilings are atomic rather than plain ints because an operator can retune them from the admin console while the gateway is serving; see trafficPlane.

### `concurrencyLimiter.setLimits`

setLimits retunes both pools. It never touches the in-flight counters: the requests already admitted under the old ceiling keep their slots and release them normally, so a tightened limit takes effect by admitting fewer new requests rather than by abandoning accounting for the current ones.

### `concurrencyLimiter.acquire`

acquire reserves a slot, returning a release func and whether admission succeeded. The release func is always safe to call.

- `global := l.global.Load()`: Both ceilings are read ONCE, here, and the release closures are built from what was read rather than from a second look.

  A limit can change while a request is in flight. A release that re-tested `l.global > 0` would then decline to decrement a counter its own acquire had incremented — every request straddling a change to an unbounded ceiling would leak a slot, and the pool would drift shut with no traffic to explain it. Deciding at acquire time makes each release exactly undo its acquire, whatever the settings did in between.

### `limitConcurrency`

limitConcurrency sheds with 503 rather than queueing. A queued request on an overloaded gateway is a request whose caller has already given up.

- `if isConcurrencyExempt(c.Request.Method, c.Request.URL.Path) {`: Health probes and JWKS must never be shed: refusing them converts load shedding into pod death and cluster-wide verification failure respectively. See isConcurrencyExempt.

## config.go

### `Config`

Config is the gateway's complete runtime configuration.

Every field is populated from the environment by LoadConfig, and every field has a default that is safe for local development. The production values that differ are recorded in the generated configuration reference, docs/reference/generated-environment.md.

The struct is deliberately flat rather than nested per-feature: the deployment surface is a flat set of environment variables, and a nested struct would invent a hierarchy that nothing on the wire has.

### `Config.BillingURL`

BillingURL is the cluster-private tokevo-billing base URL. Empty (the default) means the /v1/billing/\* proxy is NOT mounted at all — presence of the env gates the mount, so a deployment without the billing service never advertises a surface that would 502.

### `Config.AllowedOrigins`

AllowedOrigins are the browser Origins for which the gateway echoes the Origin and sets Access-Control-Allow-Credentials: true. Required for the cookie-based auth calls (preview-login / refresh-token / logout) which use fetch `credentials: "include"` — browsers reject a wildcard "\*" origin on credentialed requests.

### `Config.CORSStrict`

CORSStrict drops the permissive wildcard fallback for origins that are not on AllowedOrigins. False keeps the historical posture.

### `Config.WriteTimeout`

WriteTimeout is a wall-clock deadline on the WHOLE response, so any non-zero value truncates SSE streams and long non-streaming generations mid-flight. It stays 0 unless an operator knowingly overrides it; slow bodies are bounded by size (MaxBody\*) instead.

### `Config.ShutdownDrainDelay`

Shutdown (F2) ShutdownDrainDelay is the pause between failing /readyz and closing the listener, so the load balancer deregisters this instance before it stops accepting. ShutdownGrace bounds in-flight completion and should be at least ResponseHeaderTimeout.

### `Config.DisableRateLimitHeaders`

DisableRateLimitHeaders and the other Disable\* flags are negative on purpose. A bool's zero value is false, and normalize() cannot tell "operator turned this off" from "struct literal never set it" — so a positively-named SecurityHeaders/BreakerEnabled/RateLimitHeaders field silently disables the protection for every caller that builds a Config directly. Naming the flag for the OFF state makes the zero value the protected one, which is the invariant this type is supposed to hold.

### `Config.NotFoundLimitMode`

NotFoundLimitMode and RLKeyNotFoundRPM are the per-key budget for inference requests answered 404 (a client looping on a model Tokevo does not carry). Independent of RateLimitMode so it can observe while the main limiter is off. Default observe at 120/min: would-be refusals are counted on tokevo_gateway_ratelimit_events_total{dimension="key_not_found"} and nothing is refused. "enforce" answers the gateway's own 429 and is a follow-up decision (it is not a dialect-shaped body). Boot-time only.

### `Config.RuntimeConfigEnabled`

Runtime traffic config The rate-limit and admission settings above are the DEPLOYED baseline. When RuntimeConfigEnabled is set, the gateway also polls core for the subset an operator has overridden in the admin console and applies them without a restart; see runtime_config_poller.go. Clearing an override in the console reverts that setting to the deployed value, which is why the baseline still has to be right.

### `Config.PolicyUnmatched`

Policy (F14) PolicyUnmatched decides what happens to a path no route policy matches. "authenticated" is the historical fail-open behaviour; "warn" logs and counts it; "deny" refuses with 404.

### `Config.Issues`

Issues collects configuration values that could not be parsed.

It exists because this service's most persistent defect was a setting whose typo silently disabled the protection it named — several separate instances. Warning is not enough for the ones that gate security: an operator who writes GATEWAY_REQUIRE_PERSISTENT_KEY=ture means to turn it ON, and a parser that answers "false" hands them the opposite of what they asked for, in production, quietly. NewRouter refuses to build while this is non-empty.

### `defaultReadHeaderTimeout`

Internal tuning that is deliberately NOT an environment variable.

Every knob is a liability: a value that can be set wrong, a row in the generated deployment contract, and — as this service learned repeatedly in review — another place a protection can be switched off by accident. These are implementation details with no deployment decision behind them, so they are constants and that failure mode goes away with them.

Two would be actively dangerous as settings. ReadTimeout and WriteTimeout are wall-clock deadlines on the whole request and the whole RESPONSE: any non-zero WriteTimeout silently truncates SSE streams and long generations mid-flight, which is a data-loss bug an operator has no reason to expect from something named like a timeout. Slow bodies are bounded by SIZE instead (MaxBody\*), which is the dimension that actually separates abuse from a large legitimate upload.

### `minRuntimeConfigPollInterval`

minRuntimeConfigPollInterval floors how often the gateway asks core for admin overrides. Settings changes are rare and operator-driven; polling faster than this is load without freshness worth having.

### `defaultReadTimeout`

ReadTimeout is a BACKSTOP, not the primary control.

Per-class deadlines in limitRequestBody are the precise instrument, but they only reach requests that get that far: CORS answers every OPTIONS before the body middleware runs, and health probes skip it by design. With no server-level deadline, net/http drains those unread bodies after the handler returns, so a client could drip one indefinitely and hold a goroutine and a connection without passing any admission gate. Set to the most generous class ceiling so it never truncates a legitimate large upload; the per-class deadlines tighten it from there.

WriteTimeout stays zero: it bounds the whole RESPONSE, so any value truncates SSE and long generations. The asymmetry is the point — read deadlines govern the request, write deadlines govern the stream.

### `LoadConfig`

- `allowedOrigins = []string{`: Local-dev defaults: web on :3001, docs on :3000. Prod sets CORS_ALLOWED_ORIGINS explicitly.
- `TimeoutInference: durationEnv("GATEWAY_TIMEOUT_INFERENCE", responseHeaderTimeout()),`: The inference ceiling DEFAULTS to the older, documented GATEWAY_RESPONSE_HEADER_TIMEOUT rather than to a fresh literal. Splitting one global first-byte timeout into per-class ones must not quietly turn the variable operators already tune into a no-op: an operator who set it to 90s would have kept getting 5m with no way to tell the setting had stopped working.

### `readyzPeers`

readyzPeers returns the peers whose reachability gates /readyz.

Billing is deliberately absent from the default: the gateway mounts its routes only when TOKEVO_BILLING_URL is set, and a billing outage must degrade ONE route family rather than removing the instance from the load balancer and taking the whole public API with it.

### `splitAndTrimCSV`

splitAndTrimCSV splits a comma-separated env value into trimmed, non-empty entries.

### `durationEnv`

durationEnv reads a Go duration (e.g. "90s", "5m"). An unparseable or negative value logs and falls back rather than failing boot: a typo in one tuning knob must not take the public listener down.

### `bytesEnv`

bytesEnv reads a byte size: a plain integer, or a value suffixed with KB/MB/GB (decimal) or KiB/MiB/GiB (binary).

### `checkedEnumEnv`

strictBool parses a boolean that gates security posture. An unrecognized value is recorded as a configuration ERROR rather than silently answering "false", because for these settings false is the permissive answer and a typo would hand the operator the opposite of their intent. checkedEnum reads a documented enum and records an issue for any value outside it.

The same trap as the booleans, one level up: each of these enums has a PERMISSIVE member as its default, so `GATEWAY_RATELIMIT_MODE=enfore` silently selected "off" and any fail-mode typo silently selected "open". The generated catalog types them as free-form strings, so nothing downstream catches it either.

### `intEnv`

intEnv is serviceruntime.IntEnv that says so when it falls back. A silent fallback on a malformed limit is how a tuning mistake becomes invisible.

A NEGATIVE value falls back too, and that is the more dangerous case of the two. Every consumer of these settings treats "> 0" as enabled — the rate rules, the retry count, the in-flight ceilings — so Atoi's happy acceptance of GATEWAY_RL_ANON_IP_RPM=-60 did not produce a strange limit, it produced NO limit, on a service that started and looked configured. Zero keeps its documented "disabled" meaning; nothing below it means anything at all.

### `boolEnvDefault`

boolEnvDefault is serviceruntime.BoolEnv with a true-by-default variant: BoolEnv treats "unset" and "false" identically, which cannot express a setting that is on unless explicitly turned off.

- `log.Warn().Str("var", name).Str("value", raw).Bool("using", fallback).`: An unrecognized value is a typo, and reading it as "false" is the worst available answer: every caller here negates the result into a Disable\* flag, so `GATEWAY_SECURITY_HEADERS=tru` silently turned the headers off while the service started normally. Falling back to the DEFAULT keeps the protective value — the same reasoning that made these flags negative in the first place.

### `responseHeaderTimeout`

responseHeaderTimeout returns the core-proxy first-byte timeout — GATEWAY_RESPONSE_HEADER_TIMEOUT (Go duration, e.g. "90s", "5m"), defaulting to 5m to accommodate non-streaming LLM generations.

### `Config.normalize`

normalize fills zero-valued fields with the same defaults LoadConfig applies.

It exists because Config is a plain struct that tests and future callers construct as a literal, and a zero value there would otherwise mean "unlimited body", "no upstream timeout" or "no burst" — silently disabling exactly the protections this type carries. Normalising at router construction makes the safe value the default in every path, not just the environment-loading one.

- `if c.ReadTimeout <= 0 {`: These no longer come from the environment, so normalize is where they are applied — including to a Config literal built by a test.
- `if c.TimeoutInference <= 0 {`: Follows ResponseHeaderTimeout (normalized just above) so the legacy variable keeps driving the inference ceiling.
- `for _, ceiling := range []int64{c.MaxBodyDefault, c.MaxBodyInference, c.MaxBodyUpload, c.MaxBodyIngest} {`: The peek must never exceed the smallest body ceiling, or the peek read trips MaxBytesReader before it finishes and the scope resolver has to recover from an error it should never have provoked.
- `if c.MaxInflight <= 0 {`: acquire() treats a zero ceiling as unlimited, so a Config literal that omits these disables both pools — the same zero-value trap the Disable\* flags exist to avoid.
- `if c.RuntimeConfigPollInterval < minRuntimeConfigPollInterval {`: A very short interval turns a console the operators open once a week into steady load on core's settings table, and buys nothing: the delivery is eventually-consistent by design and the console says so. Floor rather than reject — an over-eager interval is a tuning mistake, not a reason to refuse to start.
- `if math.IsNaN(c.BreakerErrorRatio) || math.IsInf(c.BreakerErrorRatio, 0) || c.BreakerErrorRatio <= 0 {`: failures/total can never exceed 1, so a ratio above it is not a stricter setting — it is a breaker that can never open, silently. Clamp rather than reject: this is a tuning knob, and taking the public listener down over it would be a worse answer than running with the strictest value the arithmetic admits.

### `rateLimitMode.active`

active reports whether the limiter should run at all. The zero value of rateLimitMode is the empty string, which must mean "off" — comparing against rateLimitOff alone would leave a Config literal with limiting silently half-enabled.

## credential_cache.go

### `credentialRouteCacheHeaders`

credentialRouteCacheHeaders protects browser-session credential responses at the public edge, including refusals produced before the request reaches Auth or Core. The downstream services enforce the same policy for responses they generate; this layer covers gateway body, admission, access, rate and transport errors.

### `isCredentialRoute`

- `return strings.HasPrefix(path, "/auth/password/") || strings.HasPrefix(path, "/auth/email-code/") ||`: /auth/mcp/ mirrors Auth's own no-store scope for MCP OAuth, whose token and approval responses carry codes and tokens.

### `credentialCacheWriter.Unwrap`

Unwrap preserves net/http ResponseController capabilities for middleware installed after this wrapper, including request-body read deadlines.

## key_class.go

### `keyClassRefusedCode`

Stable machine-readable codes clients match on. They are part of the response contract: do not reword them.

keyClassRefusedCode is a DEFINITE mismatch — auth named the class and it is not the one the route admits.

### `keyClassUnverifiedCode`

keyClassUnverifiedCode is an INDETERMINATE class: the caller authenticated with an API key but the identity response carried no class, so the gateway cannot prove the key may spend credits.

### `keyClassInferenceOnManagementCode`

keyClassInferenceOnManagementCode is the other definite mismatch: an inference-class key on a route that admits only management keys (the /v1/billing mutations). A separate code from keyClassRefusedCode because the two refusals have different remedies — "mint a management key" versus "this key must never reach here".

### `enforceKeyClass`

enforceKeyClass applies the API-key CLASS gate declared by the matched route policy (gatewayRoutePolicy.KeyClass). It returns true when the request may proceed and false when it has already written a 403.

Class enforcement is an EXACT match between the key's class and the class the route declares: only an inference-class key may invoke an inference route, and only a management-class key may invoke a management route (the /v1/billing mutations). It runs BEFORE the authorization call and before any proxying, so a refused request produces zero upstream hits and zero RBAC round-trips.

Fail-closed shape:

- a caller with no resolved identity is not gated here (the surrounding handler already rejects credential-less traffic on non-public paths);
- a route with no class admits every credential class (/v1/me, a caller's own usage, /v1/models, and the /v1/billing GET/HEAD rows);
- a NON-API-key principal — session bearer, service token — carries no class by construction and is never gated;
- an API-KEY principal on a classed route must present exactly the class the route admits. Management, unrecognized AND ABSENT are all refused.

That last rule is the important one, and it is deliberately not "absent means legacy, allow". An upgraded auth service can never return an empty class for an API key: the schema makes api_keys.kind NOT NULL with a backfilled default and ValidateAPIKey always selects it. So for an API-key principal, absent means "this identity response came from an auth instance that does not know about classes" — exactly the state a rolling deploy produces. Treating that as "allow" would let a management key minted by a new auth instance be laundered through an old one onto an inference route.

DEPLOY ORDER (load-bearing): auth must be rolled out BEFORE the gateway. Auth owns the column and the identity field; a new gateway in front of an old auth refuses API-key inference traffic by design. Conversely a new auth behind an OLD gateway can mint management keys that the old gateway will not gate at all — so management-key issuance must stay unused until the enforcing gateway is live. See docs/architecture/url-pattern.md.

- `if principalType(identity.AuthMethod) != pkgdelegation.PrincipalAPIKey {`: Non-API-key credentials have no class to check.

  This makes auth's auth_method value load-bearing: an API-key request mislabeled with an empty or unrecognized auth_method would be classified as a user principal and skipped. That is safe today because ValidateAPIKey is the ONLY producer of an api_keys row and it always stamps AuthMethod = "api_key" on the identity it returns — the class and the label come from the same lookup, so they cannot disagree.

## metrics.go

### `metricRequests`

Gateway-owned Prometheus series.

Before this file the busiest component in the stack published only Go runtime, process and build-info collectors: no request count, no status breakdown, no latency, no authorization outcome. Every threshold in the rate limiter and the circuit breaker needs these numbers to be set honestly, which is why they land in the same change.

Cardinality discipline: no series is labelled with a raw request path. `route` carries the MATCHED POLICY's pattern — one of the bounded set of entries in gatewayRoutePolicies — so the label space is the size of the policy table rather than the size of the internet.

### `metricRequestOutcomeDuration`

The same duration split by how the request ended. tokevo_gateway_request_duration_seconds is unchanged; this series lets a latency panel exclude refusals, which in October 2026 were 98.7% of inference traffic (one client looping on an unknown model) and made the inference p50 a measure of how fast a 404 is.

### `metricIdentityResults`

The four outcomes are the distinction the identity code already draws with care and reported nowhere: "auth rejected this credential" is the caller's problem, "auth could not answer" is ours, and paging on the sum of the two wakes the wrong person.

### `metricStreamAbort`

Who ended a proxied response early. The request series already file these as 499 or 502; this names the cause directly, so a cluster of client_gone at one duration (the edge's timeout) reads off a dashboard without reconstructing it from status codes.

### `streamAbortClientGone`

Stream abort causes; the only two values tokevo_gateway_stream_abort_total carries.

### `init`

- `metricStreamAbort.WithLabelValues(streamAbortClientGone)`: Both series exist from boot, so "no aborts" reads as 0 rather than as a missing series.

### `clientWentAway`

clientWentAway reports whether the caller's connection is already gone.

net/http cancels a request's context when the peer disconnects, so this is the only signal available once a mid-stream failure has been flattened into a panic value. A nil request is treated as "still there" so an unattributed failure is counted as a server fault rather than quietly written off.

### `statusClientClosedRequest`

statusClientClosedRequest is nginx's 499: the caller went away before the response completed. Not a standard code, but the conventional one, and it keeps abandoned streams out of both the success and the 5xx series.

### `markClientClosed`

markClientClosed records 499 on the writer without emitting anything.

gin's ResponseWriter.WriteHeader only REMEMBERS the code until the first write, so on a connection the caller already dropped this is pure bookkeeping: it changes what observeRequests reports and nothing the caller could have seen either way. Without it the writer keeps its default 200 and an abandoned request is counted as a served one.

### `registerMetrics`

registerMetrics adds the gateway collectors to the scraped registry. serviceruntime.RegisterMetrics tolerates duplicate registration, so a test that builds two routers in one process does not panic.

### `observeRequests`

observeRequests is the RED middleware. It records the matched policy rather than the path, and splits gateway overhead from upstream time by subtracting the upstream duration recorded on the context.

- `defer func() {`: Deferred, because gin's Recovery middleware sits OUTSIDE this one: a panic in a downstream handler unwinds past here before Recovery catches it, so anything written after c.Next() simply never runs. The in-flight gauge would then be permanently incremented — it only ever goes up — and the recovered 500 would be missing from the request and duration series entirely.
- `if r := recover(); r != nil {`: Gin's Recovery sits OUTSIDE this middleware, so on a panic we unwind FIRST and the writer still reports its default 200 — the 500 the client actually receives is written later. Recording the observed status would file every recovered panic as a success and quietly flatten the error rate an alert watches. Re-panic so Recovery still does its job.
- `if err, isErr := r.(error); isErr && errors.Is(err, http.ErrAbortHandler) {`: ReverseProxy panics with http.ErrAbortHandler whenever the response-body copy fails mid-stream — and that covers two opposite faults with one value: the CLIENT hung up on an abandoned generation, or the UPSTREAM reset the connection and truncated a response the client was still reading.

  The panic value cannot tell them apart; the request context can. net/http cancels it when the peer goes away, so a live context at this point means the client is still there and the truncation was the upstream's. Mapping both to 499 filed every upstream reset as ordinary client behaviour and hid it from the error rate an alert watches — the exact blind spot 499 was introduced to remove, pointed the other way.

### `requestOutcome`

requestOutcome folds a status onto the bounded outcome label.

### `routeLabelForContext`

routeLabelForContext returns the memoized policy-pattern label.

### `matchedRouteLabel`

matchedRouteLabel returns the policy pattern a request matched, or "unmatched". Never the request's own path.

## notfound_limit.go

The per-key 404 budget.

In October 2026 one authenticated client looped on POST /v1/chat/completions naming a model Tokevo does not carry, ~4.4 requests a second and 98.7% of inference traffic. Every one of those requests cost an auth identity call, a delegation mint and a core round trip before its 404. The main per-key rule cannot tell that loop from a busy, healthy client; a budget charged only by 404 answers can.

Shape: like the brute-force gate, the bucket is charged AFTER the response, and only when core answered 404, and checked (without charging) BEFORE the request is forwarded. A key that stays under RLKeyNotFoundRPM 404s a minute is never affected; one that keeps asking for something that is not there drains its bucket.

It ships observe-only (GATEWAY_NOTFOUND_LIMIT_MODE=observe): the would-be refusals are counted on tokevo_gateway_ratelimit_events_total with dimension "key_not_found" and outcome "would_block", and every response is unchanged. "enforce" refuses with the gateway's rate-limit 429. That body is not in the route's own error dialect, which on the frozen inference routes needs its own review before anyone turns it on.

Scope: API-key principals on inference-class POST routes only. Sessions are governed by a person at a keyboard, and every other route class has its own meaning for 404 (a lookup of a missing resource is an ordinary answer).

### `notFoundBudget`

notFoundBudget is one request's view of its key's 404 bucket.

### `checkNotFoundBudget`

checkNotFoundBudget peeks the caller's 404 bucket. It reports false when the request was refused (enforce mode only); the budget it returns is settled once the response is known. A nil budget means the request is not governed.

### `notFoundBudget.settle`

settle charges the bucket when the forwarded request was answered 404.

## ratelimit.go

enforcement points

Limiting happens in TWO places, and the split is the point.

The edge pass runs before identity resolution, so an abusive anonymous source is refused without costing an auth round-trip — the dependency most in need of protection is the one a pre-auth limiter protects.

The principal pass runs after the identity is known, because the dimensions that matter for a paying tenant (per key, per organization) cannot be derived from an IP address. It shares its insertion point with enforceKeyClass so that both credential-shaped refusals happen before any upstream hit and before the RBAC round-trip.

### `rateLimitMode`

rateLimitMode is the three-state rollout switch.

"observe" exists because enforcement is the one change in this service that can refuse a request which used to succeed. Running observe in production emits the would-block metric for every dimension without touching a single response, so limits are sized against real tenant traffic before they bind.

### `rateRule`

rateRule is one limit: a sustained rate plus a burst allowance.

### `rateRule.Dimension`

Dimension names the bucket family for metrics and for the refusal body. It is a bounded vocabulary, never a caller-supplied string.

### `rateVerdict`

rateVerdict is the outcome of evaluating one rule.

### `rateBucket.capacity`

capacity and refillPerSec are carried on the bucket so eviction can prove a bucket is reclaimable. Eviction is only safe when the bucket would have refilled to capacity anyway — then dropping it is observably identical to keeping it, because the next request recreates it in exactly the state it would have been in. Deleting a DEPLETED bucket instead hands its key a fresh full burst, which is a limiter that can be reset by going quiet.

### `rateBucket.refilled`

refilled reports whether the bucket would be back at capacity by now.

### `rateLimiter`

rateLimiter is a bounded token-bucket store.

It is in-process, and that is a REAL limitation rather than a conservative one.

Each replica owns an independent bucket map holding the FULL configured RPM and burst, so a load balancer spreading one principal across N pods admits roughly N x the configured rate. These settings are a PER-POD ceiling, not a tenant-wide one: divide by the replica count to get the effective tenant limit, or wire shared state before treating them as a guarantee.

An earlier version of this comment asserted the opposite — that a per-pod limiter is "stricter than configured, never looser". That was wrong in the direction that matters: it would have led an operator to trust a ceiling that is too permissive by a factor of the replica count.

The map is hard-bounded so key churn (one bucket per client IP) cannot grow it without limit.

### `rateLimiter.failOpen`

failOpen decides what a SATURATED bucket map does. It is the one place GATEWAY_RATELIMIT_FAIL_MODE applies today, and it has to apply somewhere: a setting that is documented, plumbed through Config and never read is indistinguishable from one that does not work.

Atomic because the fail mode is admin-editable at runtime, and the only reader is on the path this type exists to keep cheap.

### `rateLimiter.setFailOpen`

setFailOpen retunes the saturation behaviour. Buckets already in the map are untouched — the fail mode only decides what happens to a key the map has no room to admit, so there is nothing about existing state for it to invalidate.

### `rateLimiter.sweep`

sweep evicts buckets that are idle AND fully refilled. Dropping such a bucket is observably identical to keeping it: the next request for that key lazily recreates it in the same full state.

### `rateLimiter.peek`

peek reports whether the key currently has a token, without consuming one. Used by the auth-failure gate, which must charge a token per FAILURE while still refusing every request once the bucket is empty.

### `rateLimiter.peekExisting`

peekExisting is peek for a key that may never have been charged: a key with no bucket is allowed WITHOUT creating one, so a gate checked on every request but charged only on failures does not put every caller in the map.

### `rateLimiter.consume`

consume takes a token when one is available.

### `rateLimiter.refund`

refund returns one token taken by a prior consume, never exceeding the bucket's capacity. It creates nothing: a bucket that has already been swept is fully refilled by definition, so there is nothing to give back.

### `rateLimiter.evaluate`

- `if len(l.buckets) >= l.maxKeys && !l.evictOneLocked(now) {`: Bounded map: when full, reclaim before inserting. If nothing is reclaimable the outcome follows the configured fail mode. The default is OPEN — a limiter that started refusing traffic because its own map was full would turn a memory bound into an outage — but a deployment that would rather shed than admit unaccounted traffic can say so, and the metric fires either way.
- `b.capacity, b.refillPerSec = capacity, refillPerSec`: A key can be reached by more than one rule over its lifetime (a rule's RPM is reconfigured, or a burst is tuned); keep the bucket's own copy current so eviction reasons about the live shape.

### `rateLimiter.evictOneLocked`

evictOneLocked drops a single fully-refilled bucket. Caller holds the lock.

### `authFailBurstFloor`

authFailBurstFloor is the brute-force gate's capacity when the configured rate is lower.

Reserving a token per unverified credential (below) bounds concurrent guesses as well as their rate — but capacity and rate are the same number in a token bucket, so a 20/min gate would also have capped ONE source at 20 simultaneous in-flight requests. A NAT is one source: a customer's office, or a burst of inference keys sharing an egress IP, would have hit a brute-force ceiling while every credential in flight was valid, and below the 60-burst the inference key rule itself grants.

A floor on capacity separates the two properties. Sustained rate stays exactly what the operator configured; what the floor buys is headroom for concurrency, and what it costs is that a guesser may burst this many attempts before the sustained rate binds. Against the alternative — an unbounded burst, limited only by the 2000-request global ceiling — that is the trade this whole reservation exists to make.

### `edgeRateLimit`

edgeRateLimit is the pre-identity pass: IP-keyed limits for anonymous traffic plus the credential brute-force gate.

- `t := src.traffic()`: The rules are built per request, not once at closure time. Their RPMs are admin-editable now, and a rule captured when the router was built would have pinned this middleware to the values the process booted with — the one path where an operator's edit would silently not apply, on the two dimensions that face unauthenticated traffic.
- `hold := &credentialHold{limiter: limiter, key: "authfail:" + ip, rule: authFail}`: The brute-force gate RESERVES a token for every request that carries a credential, and refunds it the moment the credential proves good.

  Checking without charging — the obvious shape, and the one this started as — bounds the RATE of failed attempts but not their CONCURRENCY. Tokens were only taken after a 401 had been written, so every request in a parallel burst read the same full bucket before any of them had been answered: an attacker could put as many guesses in flight as the global in-flight ceiling allows (2000 by default) against a limit of 20 per minute, and each one cost Auth a full identity lookup. Reserving first makes the bucket bound in-flight guesses as well as their rate.

  The refund is what keeps the original property — a caller with valid credentials is never throttled here no matter how much traffic it sends — and it happens at markCredentialAccepted, which runs as soon as Auth answers rather than when the response finishes. That distinction is load-bearing: an inference stream holds its connection open for minutes, and holding the token for that long would let one tenant's own concurrency exhaust a gate meant for guessers.
- `defer settleCredentialHold(c, limiter, hold, authFail)`: Settlement is DEFERRED, not written after c.Next(), because this middleware has several early returns and the handlers below it can panic. A reservation abandoned on one of those paths is never given back: a credential-bearing request that met an exhausted anonymous bucket was refused 429 \*and\* kept its brute-force token, so repeating a refusal that validated no credential at all drained the gate and eventually locked out the valid traffic behind that NAT.
- `v := limiter.consume(hold.key, authFail)`: OTLP ingest is excluded deliberately. Its X-API-Key is validated by CORE, which answers 200 even on a bad key so exporters do not retry-storm, so an ingest request can never be a credential rejection and can never charge this bucket. Reserving for one would only let a burst of telemetry throttle real logins.
- `if v := limiter.peek(hold.key, authFail); !v.Allowed {`: Nothing to guess with, but an IP that has already burned its brute-force budget stays refused.
- `if !hasCallerCredential(c.Request) || !principalPassCharges(c.Request.Method, c.Request.URL.Path) {`: Anonymous traffic only: an authenticated caller is governed by the principal dimensions, which are fairer (one tenant behind one NAT must not throttle another) and enforceable per key. The IP bucket covers anonymous traffic AND anything the principal pass will never charge.

  Keying the exemption on hasCallerCredential alone was a hole: the header is UNVERIFIED here, since identity resolution has not run yet, so `Authorization: junk` bought an exemption. On a public route that is the whole story — wrapServiceProxy returns before identity resolution, so the principal pass never runs and POST /v1/billing/webhooks/stripe with a junk header was charged to no limiter at all.

### `settleCredentialHold`

settleCredentialHold decides who pays for the request that is ending.

Only a credential the upstream actually REJECTED keeps its token. Charging every 401 made an auth outage self-amplifying: identity failures that are our problem rather than the caller's were mapped to 401, so a few minutes of auth being down burned the shared bucket for an entire NAT and kept answering 429 after auth recovered. The refusal has to name a bad credential, not a bad day — and a refusal this middleware wrote itself, or a panic below it, names nothing at all.

- `if !hold.held {`: A rejection with no reservation behind it is an anonymous request to a private route: refused before Auth was ever called, and charged here as it always was.

### `credentialHold`

credentialHold is the brute-force token reserved for one request at the edge. Every handler for a request runs on one goroutine, so it needs no lock of its own; the limiter it refunds to has one.

### `credentialHold.release`

release gives the reserved token back. Safe to call more than once and on a request that never reserved one.

### `credentialHoldKey`

credentialHoldKey carries the reservation for the duration of a request.

### `markCredentialAccepted`

markCredentialAccepted reports that Auth verified the caller's credential, returning the brute-force token immediately instead of at the end of the response. See the reservation comment in edgeRateLimit for why the timing matters.

### `credentialRejectedKey`

credentialRejectedKey marks a 401 that names a BAD CREDENTIAL, as opposed to one produced by a dependency failure. Only the former may charge the brute-force bucket.

### `authProxyRejectedCredential`

authProxyRejectedCredential attributes a 401 that AUTH itself wrote.

The /api/auth and /v1/me/\* mounts are served by a plain proxy with no identity resolution, so nothing on that path ever calls markCredentialRejected — which left the most direct credential-checking endpoints in the system as the ones the brute-force gate did not cover. A guesser pointed at /api/auth/identity got the anonymous IP rule at best, and nothing at all when that rule is disabled.

Reading the status is a safe attribution HERE and nowhere else: on these routes the 401 is auth's own answer about the credential, and auth reports its own dependency failures as 5xx. On the forwarding paths a 401 can also mean "the gateway could not reach auth", which is why those paths carry an explicit marker instead — charging a caller for our outage is what made an auth incident self-amplifying the first time.

### `isDirectProxyPath`

isDirectProxyPath reports whether a path is served by one of the plain proxy mounts, which run no identity resolution of their own.

### `principalPassCharges`

principalPassCharges reports whether the principal pass will actually charge this request, which is the only thing that justifies exempting it from the IP bucket at the edge.

The credential is unverified at this point, so "has a header" can never be the whole test — `Authorization: junk` on /api/auth/preview-login, which ignores that header entirely, was free unmetered traffic against the one dependency every other request depends on.

Which routes reach the principal pass is a fact about the MOUNT, not about the route's visibility, and the two proxy families differ:

- The auth mounts are a plain serviceProxy with no forwarder, so principalRateLimit is never invoked for any of them.
- wrapServiceProxy returns early on a Public route, before identity resolution — so a public billing route is edge-metered only.
- coreProxy.handler does NOT return early: it resolves whatever credential a public request carries and runs the principal pass. Saying otherwise charged those requests TWICE, once to the shared anonymous IP bucket and again to the caller's key and organization — so a client that attaches its API key globally burned inference quota polling /v1/version, and was throttled by strangers behind the same NAT while doing it.

An anonymous request to any of these is charged the IP bucket regardless: the exemption needs a credential AND a pass that will charge it.

### `serviceProxyPrefixes`

serviceProxyPrefixes are the mounts served through wrapServiceProxy, which returns early on a Public route and resolves no identity. Mirrors NewRouter; a prefix that is not mounted falls through to the core proxy, which is the conservative direction — that route keeps both passes rather than neither.

### `directProxyPrefixes`

directProxyPrefixes are the mounts served without a forwarder, mirroring NewRouter's authProxy mounts.

### `principalRateLimit`

principalRateLimit is the post-identity pass. It returns true when the request may proceed and false when a refusal has already been written.

- `continue`: Observe mode: keep evaluating so every breached dimension is counted, not just the first.

### `strictestKeyRPM`

strictestKeyRPM is the tighter of the two API-key class limits, used when the class or the key id cannot be established.

### `principalRules`

principalRules builds the ordered dimension list for a resolved caller.

Ordering is narrowest-first so the refusal a caller sees names the limit they actually hit: their own key before their organization's shared ceiling.

- `if principalType(identity.AuthMethod) == pkgdelegation.PrincipalAPIKey {`: An API-key principal is ALWAYS governed by a key rule, even when auth omitted the key id.

  Falling through to the session branch in that case was a privilege inversion: a management key, whose whole point is a tighter ceiling, would land on the looser session limit — and if the principal id were empty too it would get no credential bucket at all. Auth omits the id only during a rolling upgrade, which is exactly when the gateway should be conservative rather than permissive, so an unidentified key is keyed on the principal and charged the STRICTEST class rule.
- `rule = rateRule{Dimension: "key_unidentified", RPM: strictestKeyRPM(t)}`: Unknown id or unknown class: take the tighter of the two class limits rather than guessing in the caller's favour.
- `if class == classBilling && !isReadMethod(method) {`: Billing mutations get their own tight bucket on top of whatever credential rule already applied: the cost of an abusive deposit loop is not measured in CPU.

### `ingestRateLimit`

ingestRateLimit governs the OTLP bypass, which never reaches the principal pass because it never resolves an identity (F12). It keys on the runner's own API key header — the only stable identifier available on that path — and falls back to the client IP when none is present.

- `if ip := callerIP(c); ip != "" {`: The IP dimension is charged FIRST and unconditionally.

  The runner key here is unverified — core validates it, and answers 200 on failure so exporters do not retry-storm — so bucketing on the key alone let an unauthenticated caller mint a fresh full burst by sending a fresh random X-API-Key on every request, and churn the bucket map until its fail-open path admitted everything. A dimension the caller cannot rotate has to carry the floor. Both dimensions are evaluated unless enforcement actually stops the request. `return !refuse(...)` on the IP breach alone looked equivalent and was not: in OBSERVE mode refuse returns false, so the early return reported success and skipped the key check — omitting every ingest_key would_block exactly when both dimensions were breached, which is the case the rollout metrics exist to size.

### `refuse`

refuse writes the 429 and reports whether the request was actually stopped. In observe mode it records the verdict and returns false, so the caller continues as if the limit did not exist.

- `retry := int(math.Ceil(v.ResetAfter.Seconds()))`: Retry-After is integer seconds (RFC 9110 §10.2.3); round up so a sub-second reset never renders as "0" and invites an instant retry.

### `writeRateLimitHeaders`

writeRateLimitHeaders emits the RateLimit-\* family.

Deliberately NOT X-RateLimit-\*: core already publishes that family for usage BUDGETS (cost and token ceilings, in usagelimitguard), and a caller that cannot tell "you are going too fast" from "you have spent your month's credits" cannot act correctly on either.

## readiness.go

### `errDraining`

errDraining is the readiness failure during graceful shutdown. It is distinct from a peer failure so an operator reading the probe body can tell "this pod is going away" from "a dependency is down".

### `readinessCheck`

readinessCheck gates /readyz on every peer whose loss makes this instance useless.

It used to check core alone. Auth sits on the critical path of EVERY authenticated request — identity resolution and the authorization call both go there — so an auth outage left the gateway reporting ready, staying in the load-balancer rotation, and answering the entire API with 502s. Liveness deliberately still ignores peers: a gateway that cannot reach auth should be taken out of rotation, not restarted.

Billing is excluded by default and that exclusion is load-bearing: its routes are mounted only when TOKEVO_BILLING_URL is set, and a billing outage must degrade one route family rather than remove the whole public API from service.

- `return nil, fmt.Errorf("GATEWAY_READYZ_PEERS: unknown peer %q (valid: core, auth, billing)", raw)`: A name nobody recognizes is a typo, and silently dropping it disables exactly the check it was asking for: with GATEWAY_READYZ_PEERS=authz the selection is empty and /readyz answers 200 unconditionally forever. Refusing to boot surfaces the typo at deploy time instead of during the outage it was supposed to catch.
- `log.Warn().Str("peer", name).`: Known peer, no URL configured. Unlike a typo this is a legitimate deployment shape — a chart that always lists billing and clears its URL per environment — so it warns rather than failing boot.
- `names := make([]string, 0, len(selected))`: Probe order is fixed so the peer a failure NAMES is reproducible. Map iteration is randomized, so with two peers down the probe blamed a different one on each scrape and the reported cause changed under an operator mid-incident.
- `errs := make([]error, len(names))`: Peers are probed CONCURRENTLY because they share the caller's deadline. MountHealth hands the whole check one two-second context, so probing in sequence spent the budget cumulatively: two peers that each answer in 1.1s — both inside their own two-second peer timeout — made /readyz report 503 because the second probe inherited the nearly-exhausted parent. The gateway then took itself out of rotation over the arithmetic of its own health check.
- `if draining.Load() {`: Draining is answered from this process's own state and is never cached: a pod that has begun shutting down must leave the rotation on the very next probe, not up to a TTL later.

### `readyzCacheTTL`

readyzCacheTTL bounds how often a readiness verdict is recomputed.

/readyz is PUBLIC and, as an orchestrator probe, exempt from the IP gate, the concurrency ceiling and the rate limiter — all three deliberately, so a saturated gateway cannot fail its own healthcheck and get itself killed. That exemption used to make it the one unauthenticated endpoint with an unbounded fan-out: every GET launched a fresh probe into core AND auth, so anyone could turn a flood of a cheap public request into a flood against the dependency every authenticated request needs. Load shedding protects the gateway and the health path routes around it; the health path has to bound itself.

One second is short enough that a real state change is visible well inside any orchestrator's probe interval, and long enough that a million requests per second still cost each peer one probe per second.

### `readinessGate`

readinessGate caches the verdict for readyzCacheTTL and coalesces the concurrent probes that miss it, so N simultaneous callers cost one fan-out rather than N.

### `readinessProbe`

readinessProbe is one in-flight fan-out and the result its followers wait for. The result travels on the probe rather than through the cache so a verdict that must not be cached can still be answered to the callers that were waiting for it.

### `readinessGate.check`

- `return ctx.Err()`: This caller's own deadline, not the probe's. Waiting past it would hold a connection the prober has already given up on.
- `if ctx.Err() == nil {`: A verdict reached because THIS caller's context expired describes the caller, not the peers, and must not be served to anyone else for a second. Followers still get it — they were waiting on this probe — but the next arrival re-probes.

### `peerReady`

peerReady probes a peer's /readyz, not its /healthz.

The distinction is the whole point of the check. MountHealth makes /healthz unconditional — it answers 200 whenever the process is running — so probing it proves only that the peer is reachable. Auth's /readyz is where it pings its database. An auth database outage therefore left the gateway reporting ready, staying in rotation and answering every authenticated request with a 502, which is the exact failure this readiness check exists to prevent; probing /healthz would have caught only the narrower case of auth being entirely gone.

This is deliberately gateway-local rather than a change to serviceruntime.PeerReady: that helper is shared, and other callers depend on its liveness semantics.

The trade-off is a readiness cascade — a peer that reports itself unready makes the gateway unready too. That is correct for core and auth, because a gateway that cannot reach them cannot serve, and it is why billing is not in the default peer set.

### `readinessClient`

readinessClient is pooled so a probe on every scrape interval does not open a fresh connection each time. The per-probe deadline comes from the caller's context.

## realtime.go

The OpenAI Realtime surface (core's handlers/inference/realtime) brings two things no other route has: a WebSocket that lives for minutes, and a browser credential.

A browser cannot set an Authorization header on a WebSocket, so OpenAI's browser clients authenticate with the subprotocols `realtime` and `openai-insecure-api-key.<token>`; a WebRTC browser posts its SDP with `Authorization: Bearer <token>`. Tokevo accepts ONLY its own ephemeral token in those places: `tkrt_` followed by the delegation JWT this gateway minted for the caller's POST /v1/realtime/client_secrets, which core returned as the client secret. The gateway verifies its own signature and expiry, forwards the JWT as core's inbound credential, and marks the request so core requires the token's single-use, model-bound record. A long-lived API key in a browser-visible subprotocol is refused, though OpenAI itself would accept one there.

### `realtimeEphemeralHeader`

realtimeEphemeralHeader is core's handlers/inference/realtime.EphemeralHeader: set only here, stripped from every inbound request.

### `isRealtimeTokenPath`

isRealtimeTokenPath reports the routes a tkrt_ token may open.

### `liftRealtimeToken`

liftRealtimeToken finds a tkrt_ token in the subprotocols or the bearer, and removes it from where it was. present=false means the request carries none; refused names a browser credential the gateway will not accept.

### `coreProxy.serveRealtimeToken`

serveRealtimeToken forwards a request authenticated by a tkrt_ token. It answers false when the request carries no such token, leaving it to the ordinary credential path.

- `Revocation: revocationCheckedByCore{},`: Revocation is core's to check: it verifies this same token again as its inbound credential, against the revocation list, before anything runs.
- `identity := identityFromClaims(claims)`: The token's principal goes through the same principal rate limit, 404 budget and key-class gate as any other credential. Route authorization needs no second check: the realtime routes are auth-only, and the token was minted for a caller the gateway authorized minutes ago (its signature, audience and expiry are verified above).

### `identityFromClaims`

identityFromClaims is the principal a verified delegation token names, in the shape the rate limiter, 404 budget and key-class gate read.

- `}`: keeps the "session" default

### `isWebSocketUpgrade`

isWebSocketUpgrade reports a WebSocket opening handshake.

### `keepUpgradeOpen`

keepUpgradeOpen lifts the server's read and write deadlines for a WebSocket upgrade. net/http's ReadTimeout (10 minutes here, config.go) survives the hijack ReverseProxy makes for a 101, and would cut every realtime session at ten minutes; core bounds the session itself.

### `revocationCheckedByCore`

revocationCheckedByCore defers the jti revocation check to core, which owns the revocation list and verifies the token again on arrival.

## resilience.go

### `errBreakerOpen`

errBreakerOpen is returned instead of dialling when an upstream's circuit is open. It reaches the proxy's ErrorHandler, which maps it to 503 with a Retry-After rather than the flat 502 every failure used to become.

### `circuitBreaker`

circuitBreaker fails fast while an upstream is known bad.

Without one, a dead core turns every inbound request into a connection attempt that occupies a goroutine until its timeout — so the gateway converts an upstream outage into its own resource exhaustion, and recovers slowly afterwards because the backlog dials all at once.

The window resets rather than sliding continuously: an error RATIO is only meaningful over a bounded sample, and MinRequests keeps a window with two calls in it from tripping on one failure.

### `circuitBreaker.probing`

probing marks that a half-open trial request is already in flight. Without it every concurrent caller took the default branch and was admitted, so recovery threw the whole backlog at an upstream that had just proved it was unwell — the opposite of what half-open is for.

### `circuitBreaker.probeSeq`

probeSeq identifies the CURRENT half-open trial. allow hands it to the one request it admits as the probe, and record/abandon act on the half-open state only for the holder of that number.

Without the identity check, `record` asked only whether the breaker is half-open NOW. A long request admitted while the breaker was still closed — a streaming generation outlives an openFor window easily — finishes during someone else's trial and decides it: its success closes the circuit and releases the whole backlog onto an upstream the real probe has not answered for yet, and its failure re-opens a circuit that was recovering. The verdict of a request that started before the outage says nothing about the upstream's health after it, so it is discarded rather than misapplied.

### `probePermit`

probePermit identifies the half-open trial a request was admitted as. noProbe is what every ordinary (closed-state) admission carries.

### `circuitBreaker.allow`

allow reports whether a request may be attempted, and — when it is the half-open trial — the permit that entitles it to decide the outcome.

- `b.setStateLocked(breakerHalfOpen, now)`: Probe with a single request; a success closes, a failure re-opens.

### `circuitBreaker.beginProbeLocked`

beginProbeLocked takes the single trial slot and mints its permit.

### `circuitBreaker.isProbeLocked`

isProbeLocked reports whether permit belongs to the trial in flight now.

### `circuitBreaker.abandon`

abandon releases a half-open probe slot without recording a verdict, for an attempt that produced no evidence about the upstream.

### `circuitBreaker.record`

- `if !b.isProbeLocked(permit) {`: Only the request holding the current permit may decide the trial. Anything else finishing now started in a different state and has nothing to say about this one.
- `if permit != noProbe && uint64(permit) != b.probeSeq {`: A stale probe verdict arriving after the trial already concluded must not be folded into the fresh window either.

### `resilientTransport`

resilientTransport adds retry, circuit breaking, upstream timing and error classification around a base RoundTripper.

Retries are confined to methods that are idempotent BY DEFINITION — GET, HEAD, OPTIONS — and to transport-stage failures, never to an HTTP status. That confinement is not conservatism: a retried POST to an inference dialect is a second generation, a second provider charge and a second settlement, and no amount of latency improvement is worth double-billing a customer for one request.

### `resilientTransport.RoundTrip`

- `if allowed, permit = t.breaker.allow(); !allowed {`: A retry is a fresh admission: it needs its own verdict on the breaker's state and, if it becomes the trial, its own permit. It is asked for only when an attempt will use it, because a permit nobody records or abandons leaves the circuit refusing every later request.
- `t.breaker.record(!isUnhealthyUpstreamStatus(resp.StatusCode), permit)`: A reachable upstream is not a healthy one. The breaker used to see only TRANSPORT failures, so a core answering 503 to everything kept the circuit closed forever — and worse, a half-open probe that came back 503 counted as a success and released the whole backlog onto it. The response is returned untouched either way; all that changes is what the breaker learns from it.
- `if isCallerFault(reason) {`: Classify BEFORE counting. A body that outgrew its ceiling, or a caller that hung up, is not an upstream failure — counting it in upstream_errors inflates the series an alert watches with traffic the upstream never saw. The oversized case belongs in the body rejection counter, alongside the eager Content-Length path, so both refusals appear in one place.
- `t.breaker.record(false, permit)`: Some failures say nothing about the upstream's health, and must not move the breaker:

  ```text
  canceled       — the CALLER hung up. A burst of abandoned
                   streaming requests would otherwise trip the
                   circuit for everyone else.
  body_too_large — the GATEWAY's own body ceiling rejected the
                   request. The upstream never saw it. Counting it
                   hands any client a trivial denial of service:
                   twenty oversized bodies meet the default floor
                   and ratio, the core circuit opens, and every
                   other tenant starts getting 503 — while each
                   offending request is itself correctly answered
                   413.
  ```

  Both must ABANDON rather than simply return. When the attempt is the half-open probe, allow() has already taken the single probe slot; returning without telling the breaker anything leaves it held forever and no further probe is ever admitted.

### `isUnhealthyUpstreamStatus`

isUnhealthyUpstreamStatus reports whether a response status is evidence about the SERVICE rather than about one request.

502, 503 and 504 are the upstream saying it could not serve — its own dependency failed, it is shedding, or it timed out — which is exactly the condition the breaker exists to stop hammering.

500 is deliberately excluded. Core returns it for application faults that belong to a single endpoint or a single malformed input, and one buggy handler must not open the circuit for every other tenant: that is the same shape as the body-limit defect, where a client could trip the breaker for everyone by sending oversized requests. A genuinely broken upstream reaches 502/503/504 through its own health machinery.

Nothing here retries. Retries stay transport-only, because a retried POST to an inference dialect is a second generation and a second charge.

### `resilientTransport.prepareRetry`

prepareRetry rewinds the body and waits out the backoff. It returns false when the attempt cannot be replayed safely.

- `if req.Body != nil && req.Body != http.NoBody && req.ContentLength != 0 {`: http.NoBody is a non-nil ReadCloser that yields nothing, and it is what a bodiless GET actually carries — so a plain `req.Body != nil` check treats every retryable request as unreplayable and silently disables retries entirely.
- `delay := t.backoff << (attempt - 1)`: Exponential backoff, bounded by whatever deadline the caller set: a retry that sleeps past the client's own timeout helps nobody.

### `isCallerFault`

isCallerFault reports whether a failure is attributable to the caller or to the gateway's own admission rules rather than to the upstream.

### `classifyUpstreamError`

classifyUpstreamError reduces a transport error to a bounded metric label and, via upstreamErrorStatus, to an HTTP status that tells the caller something true about whose problem it is.

- `var maxBytes *http.MaxBytesError`: A body that outgrew its ceiling fails when the TRANSPORT reads it, not in the middleware that installed the limit — the middleware can only refuse eagerly on a declared Content-Length. Classifying that as a generic upstream fault reported the same oversized request as 502 when it was chunked and 413 when it declared its length.

### `upstreamErrorStatus`

upstreamErrorStatus maps a classified failure to the status the caller gets. The distinction that matters: 503 means "come back", 504 means "we waited and it never answered", 502 means "it answered wrongly". Before this, every one of them was 502 — which tells a client to give up on a condition that clears itself in ten seconds.

## route_authorization.go

### `gatewayAuthorizationRequest`

gatewayAuthorizationRequest builds the AuthorizationCheckRequest the gateway sends to Auth for a given service + method + path + resolved scope. The route policy table is consulted in order of specificity; when no entry matches, the gateway emits an authenticated-only request (the service handler is expected to apply its own checks).

A scope the caller named survives only on a route that declares a permission, where Auth decides about exactly that scope. Everywhere else nobody verifies it, so the request keeps just the scope kind the policy declares. The path, query and body still reach the service unchanged.

- `if policy.ScopeSource == contract.ScopeStatic {`: ScopeStatic policies carry NO per-request scope: the target is implicit (the platform, or the caller's active org). Strip every request-derived scope attribution, not just Scope.ID.

  OrganizationID in particular must not survive: Auth's org-admin gate binds to req.OrganizationID when it is non-zero and only falls back to the caller's ACTIVE org when it is zero (authorize.go). Since resolveRequestScope reads organization_id from the query string and body, leaving it populated let a caller nominate the org the permission is checked against while Core still acted on their active org (contract.Principal.OrgID via orgscope) — a cross-org privilege escalation on every /v1/admin/active-org/\* and /v1/admin/rbac route.

### `signedScope`

signedScope returns the scope a delegation token may carry for this decision. A service treats every organization in the token as authenticated, so nothing the caller merely named may pass: ids are kept only when Auth was asked about the request, and an organization only when it is the one Auth evaluated the permission at — the scope id of an org-scoped check, or the caller's own organization, which Auth reports back.

## route_class.go

### `routeClass`

routeClass is the traffic-shaping dimension of a route: the property that decides its body cap, its upstream timeout, its concurrency pool and which rate-limit rule applies.

It is deliberately SEPARATE from the three authorization dimensions the policy table already carries. Permission answers "may this principal do this?", KeyClass answers "may this kind of credential reach this surface at all?", ScopeKind answers "which tenant is this about?" — and none of them answers "how much of this traffic will we carry, and for how long". A billing read and an inference call can share a permission model and still need a 30-second and a 5-minute timeout respectively.

### `classRealtime`

classRealtime is the OpenAI Realtime surface: a WebSocket session that holds its connection for up to the session limit. It shares only the global concurrency pool, never the inference one, so open voice sessions cannot starve text generations; core caps each organization's sessions.

### `routeClassKey`

routeClassKey / routeLabelKey memoize the policy-table lookup on the gin context.

Resolving the class means scanning the policy table, and five separate stages want the answer on every request — metrics, concurrency, the edge limiter, the body cap and the proxy handler. Five linear scans per request is real work on the hottest path in the service for a value that cannot change mid-request.

### `classForContext`

classForContext returns the request's class, resolving it once.

### `classForRequest`

classForRequest resolves the class for a request.

Order is load-bearing: the OTLP ingest bypass is checked FIRST because those paths never reach the policy table (handler() short-circuits them before identity resolution), so a table lookup would classify them by whatever prefix happens to match and give them a control-plane body cap.

### `gatewayRoutePolicy.class`

class returns the policy's declared class, falling back to a value derived from what the policy already says. The fallback keeps every existing table entry meaningful without a Class on every row: a Public entry is public traffic, a billing-service entry is billing traffic, and everything else is control plane.

### `Config.maxBodyBytes`

maxBodyBytes returns the request body ceiling for a class.

### `Config.bodyReadDeadline`

bodyReadDeadline returns how long a caller may take to send its request body. It is generous for uploads and tight for the control plane, and it bounds only the request — never the response, so streaming is unaffected.

### `unmatchedMode`

unmatchedMode decides what happens to a path no policy row matches.

### `unmatchedAuthenticated`

unmatchedAuthenticated is the historical behaviour: emit an authenticated-only authorization request and let the upstream service apply its own checks. Fail-open on policy.

### `unmatchedWarn`

unmatchedWarn behaves identically but logs and counts, so an operator can measure the gap before closing it.

### `unmatchedDeny`

unmatchedDeny refuses with 404. Safe only once CI proves core's route manifest is a subset of the gateway table.

### `coreAuthorizationPathFor`

coreAuthorizationPathFor is the path-only half of coreAuthorizationPath, usable where no \*http.Request is in hand.

### `isRetryableMethod`

isReadRequest reports whether a method is safe to retry.

## route_policies.go

### `gatewayRoutePolicy`

gatewayRoutePolicy is one entry in the Gateway's typed authorization table. The table replaces the hand-maintained Core path/permission switch — entries are matched in order; the first hit wins. Matching is either exact (ExactPath) or path-prefix (PathPrefix). When Method is empty the entry matches any HTTP method.

ScopeKind / ScopeSource / ScopeParam come from contract so the manifest can be regenerated against the same vocabulary the in-process route registrar already uses; eventual codegen will populate this table from the Registrar call sites.

### `gatewayRoutePolicy.Service`

Service controls how the resulting check request is labelled and routed by Auth.

### `gatewayRoutePolicy.Method`

Method narrows the match; empty matches every method.

### `gatewayRoutePolicy.ExactPath`

ExactPath wins over PathPrefix when both are set on the same entry.

### `gatewayRoutePolicy.ParameterSuffix`

ParameterSuffix limits a prefix to one nonempty path segment and this suffix.

### `gatewayRoutePolicy.Permission`

Permission is the RBAC permission required to call the route. Empty means "auth required, but no specific permission check beyond authentication" (the gateway treats this as auth.authenticated).

### `gatewayRoutePolicy.ScopeKind`

ScopeKind / ScopeSource / ScopeParam tell the gateway how to read the scope for this route. ScopeSource and ScopeParam may be unused today (the existing resolveRequestScope reads from query/body/path uniformly), but the metadata is captured so a future generator can emit it.

### `gatewayRoutePolicy.KeyClass`

KeyClass declares which API-key CLASS may invoke the route. It is orthogonal to RBAC: Permission answers "may this principal do this?", KeyClass answers "may this kind of credential reach this surface at all?".

```text
contract.KeyClassInference — the LLM dialects. A management-class
  key is refused with 403 (see enforceKeyClass), so a leaked
  control-plane key cannot spend credits.
contract.KeyClassUnset (zero) — no class restriction: any credential
  class that passes authentication + RBAC may call the route.
```

Non-API-key callers (session bearers, service tokens) carry no class and are never gated here.

```text
contract.KeyClassManagement — control-plane mutations. An
  inference-class key is refused with 403, so a key that was minted
  to buy tokens cannot also move money: today that is the method-less
  /v1/billing catch-all (POST/PUT/PATCH/DELETE), while the GET/HEAD
  rows stay class-neutral so the credential that spent the credits
  can still read the balance it spent them from.
```

The check is exact-match (enforceKeyClass): a key of class X passes a route declaring X and is refused on a route declaring anything else.

### `gatewayRoutePolicy.Class`

Class is the traffic-shaping dimension: body cap, upstream timeout, concurrency pool and rate-limit rule. Empty derives a sensible value from Public/Service (see gatewayRoutePolicy.class), so only rows whose traffic shape differs from their authorization shape need to set it.

### `gatewayRoutePolicy.Public`

Public marks a route the gateway forwards without identity. Mainly for /swagger and other documentation endpoints.

### `gatewayRoutePolicy.PurposeBased`

PurposeBased flags internal routes the delegation JWT identifies by purpose rather than RBAC permission (today only Core's /v1/internal/\*).

### `administrative`

administrative says which rows are administration: everything under /v1/admin and everything with platform scope. `init` gives those rows KeyClassManagement whatever they declare, so a new route cannot be left open by forgetting the field ([ADR-0027](../../../../../adr/0027-model-keys-do-not-administer.md)).

### `gatewayRoutePolicies`

gatewayRoutePolicies is the authoritative table of Gateway-side route policies. Ordered most-specific to least-specific: longer prefixes go first so /v1/admin/rbac wins over /v1/admin.

New entries land here when a service adds a new public route. The matching helper sorts on init() to enforce specificity even if entries are added out of order, so reviewers can group by service in the source file.

- `{Service: contract.ServiceAuth, Method: http.MethodPost, ExactPath: "/auth/mcp/register", Public: true},`: MCP dynamic client registration (RFC 7591): a client has no credential before it registers. Auth accepts public clients only and rate-limits by address.
- `{Service: contract.ServiceCore, Method: http.MethodGet, ExactPath: "/v1/auth-config", Public: true},`: Pre-login config probes — the SPA needs these reachable BEFORE the user authenticates so it can discover the Keycloak realm and redirect target. Read-only metadata; safe to expose.
- `{Service: contract.ServiceCore, Method: http.MethodPost, ExactPath: "/v1/auth/oidc/token", Public: true},`: The PKCE token exchange, proxied by Core so the browser never has to reach Keycloak directly (Chrome blocks public-origin fetches aimed at Keycloak's private address). Public because the caller is mid-login and has no credential yet — the authorization code plus PKCE verifier is the authorization, and Keycloak validates both.
- `{Service: contract.ServiceCore, Method: http.MethodGet, ExactPath: "/v1/status", Public: true},`: The redacted deployment status a status site polls: component names and states only, cached in core for 30s.
- `{Service: contract.ServiceCore, Method: http.MethodGet, ExactPath: "/healthcheck", Public: true},`: Gateway-local liveness aliases. `/healthz` and `/readyz` are mounted directly on the gateway router via MountHealth; `/healthcheck` is the legacy alias documented in the architecture doc. Listed here so the policy table is the single source of truth.
- `{Service: contract.ServiceAuth, Method: http.MethodGet, ExactPath: "/v1/me/identity"},`: Caller-self reads — auth required, no permission check.
- `{Service: contract.ServiceAuth, Method: http.MethodGet, ExactPath: "/v1/me/organizations"},`: Org switcher: list the caller's organizations and set the active one. Auth-required, no permission check — auth validates membership before writing active_organization_id.
- `{Service: contract.ServiceCore, Method: http.MethodGet, ExactPath: "/v1/me/org-provider-models"},`: Which models the active org's own provider keys serve, and at what internal price: any member may read it (the Setup guide and the read-only Providers view). No secret or key id is in the answer.
- `{Service: contract.ServiceCore, PathPrefix: "/v1/invites/",`: Invitation redemption. Authenticated but NOT org-scoped: the recipient is by definition not yet a member of the organization they are joining, so an org-scoped permission would refuse exactly the people these routes exist for. The single-use token plus the recipient's own address is the authorization, checked in auth before the token is burned.
- `{Service: contract.ServiceCore, PathPrefix: "/v1/admin/providers", Permission: "admin.models.manage",`: Providers/provider-models/model-catalogs are platform-wide, admin-only surfaces (confirmed: the schema's per-org scoping was an in-flight, never-shipped experiment — the frontend already moved this nav under the platform-only rail). Gated at platform scope with admin.models.manage so only a platform admin/owner can touch them.
- `{Service: contract.ServiceCore, PathPrefix: "/v1/admin/active-org/usage", Permission: "org.usage_limits.man...`: Usage-limit policy delegation for the caller's ACTIVE org. Dedicated org.usage_limits.manage permission (granted to org Owner/Admin) rather than blanket org.admin; longest-prefix sorting makes this win over the /v1/admin/active-org entry below. Covers both /usage-limits (policy CRUD + effective) and /usage (scoped analytics).
- `{Service: contract.ServiceCore, PathPrefix: "/v1/admin/active-org/usage/analytics/activity", Permission: "o...`: Insights and Activities on the same analytics surface (usage/route.go registerAnalyticsSurface: the /activity/\* and /sessions\* routes) name people, their sessions and — with prompt summaries on — what they worked on. That is an organization-administrator view: org.admin (owners and admins), not the usage permission a billing administrator also holds. Longer prefixes, so they win over the row above; spend, requests and the rest of the analytics family keep org.usage_limits.manage. Core declares these routes AuthzAuthOnly and relies on this gate, as it does for the whole surface.
- `{Service: contract.ServiceCore, Method: http.MethodGet, ExactPath: "/v1/admin/active-org/members", Permissi...`: Readable people/team directories do not imply management authority. Team handlers additionally verify the named team's organization before reading.
- `{Service: contract.ServiceCore, Method: http.MethodGet, ExactPath: "/v1/admin/active-org/team-kinds", Permi...`: Team kinds are the labels the Teams page renders next to every team, so reading them is a directory read too. Writes fall through to the org.admin prefix below.
- `{Service: contract.ServiceCore, PathPrefix: "/v1/admin/active-org/provider-credentials", Permission: "org.p...`: Bring your own key. Provider keys are third-party secrets, so their surface carries the dedicated org.providers.manage permission (owner and admin) AND the management key class: an inference API key — the class every key is minted as by default — can never list, test, rotate or delete a provider key, even for an org whose owner holds the permission. Internal model prices use the existing org.models.manage under the same class gate. The usage split is a billing read (org.billing.view: owner, admin and billing admin), and the budget split a budget read (org.usage_limits.manage). Both are management-class too: they name the org's keys and each member's spend on them, which an inference key has no business reading. Core re-checks each with RequireOrgPermission (R7).
- `{Service: contract.ServiceCore, PathPrefix: "/v1/admin/active-org/capture-", Permission: "org.admin",`: Data capture controls and captured data. What an organization records, where it goes, and the records themselves are org.admin reads and writes AND management-class only: an inference API key must never read captured prompts or change a bucket, even when its owner is an admin. Core re-checks org.admin (R7).
- `{Service: contract.ServiceCore, PathPrefix: "/v1/me/captures",`: A member's OWN captured data: any member exports the requests they sent, when the organization's administrators allow it. No permission — the subject is the caller — but the organization is pinned STATIC to the caller's own (a query or body organization_id never picks it) and the key class is management, as above: an inference key never reads captured prompts, its owner's included. Core re-checks the key class, refuses agent and service principals and confirms the live membership itself.
- `{Service: contract.ServiceCore, PathPrefix: "/v1/admin/active-org/usage-report", Permission: "org.admin",`: Monthly usage reports: every member's spend and, with Insights on, their coding sessions, so org.admin (owners and admins) and management-class only — not the org.usage_limits.manage a billing administrator holds. Prefix matching is raw HasPrefix, so without this longer row /usage-reports and /usage-report-settings would fall under the /v1/admin/active-org/usage row above. Core re-checks org.admin (R7).
- `{Service: contract.ServiceCore, PathPrefix: "/v1/admin/active-org/guardrail", Permission: "org.admin",`: Guardrails: an organization's content policies, key bindings, settings and matches (/guardrails\*, /guardrail-settings). org.admin and management-class only: an inference key must never change what screens its own traffic. Core re-checks org.admin (R7).
- `{Service: contract.ServiceCore, Method: http.MethodPost, PathPrefix: "/v1/admin/active-org/members/", Permi...`: People settings: POST /members/:user_id/disable and /enable. org.admin like the PUT/DELETE member writes (they fall under the /v1/admin/active-org prefix below); stated explicitly so the new writes are pinned even if that prefix row changes. Who may act on whom (owner vs admin, never yourself) is core's authorizeMemberMutation.
- `{Service: contract.ServiceCore, PathPrefix: "/v1/admin/active-org", Permission: "org.admin",`: Organization Admin — members & settings of the caller's ACTIVE org. Gated on org.admin at org scope (same as /v1/admin/rbac), so an org admin manages only their own org. Longest-prefix match keeps this distinct from the platform-scoped /v1/admin/organizations and /v1/admin entries below.
- `{Service: contract.ServiceCore, PathPrefix: "/v1/admin/directory", Permission: "admin.users.manage",`: The People directory's two non-/users reads. Same gate as /v1/admin/users because they answer the same question about the same people: the header strip counts accounts, and the audit reader replays operator actions against them. Listed explicitly rather than left to the /v1/admin fallback so the gate is visible here — the fallback asks for admin.workspace.manage, which is a different grant, and an operator who can open the directory must be able to read its header.
- `{Service: contract.ServiceCore, PathPrefix: "/v1/admin/organizations", Permission: "admin.workspace.manage",`: Multi-org platform management — platform admins only. Org admins manage their own org's resources via the org-scoped prefixes above, not orgs themselves. Must precede the generic /v1/admin fallback.
- `{Service: contract.ServiceCore, PathPrefix: "/v1/admin/analytics", Permission: "admin.workspace.manage",`: Platform usage analytics (analytics A10). Cross-organization by nature, so it sits at platform scope behind admin.workspace.manage like the other platform-management prefixes. Listed explicitly rather than left to the /v1/admin fallback below so the gate is visible in this table.
- `{Service: contract.ServiceCore, PathPrefix: "/v1/admin/billing/pricing-breakers", Permission: "admin.worksp...`: Tripped pricing breakers: read them, and clear one after review.
- `{Service: contract.ServiceCore, ExactPath: "/v1/admin/config", Permission: "admin.settings.manage",`: Platform settings (admin config). The one admin surface carrying the TYPED permission admin.settings.manage instead of the workspace catch-all: configuration writes are their own capability, and these two rows are the permission's enforcement site (core's route middleware is the second gate). Exact row for the collection, slash-terminated prefix for the children — prefix matching is raw HasPrefix, so a bare "/v1/admin/config" prefix would also capture unrelated siblings like a future /v1/admin/configuration.
- `{Service: contract.ServiceCore, Method: http.MethodGet, ExactPath: "/v1/admin/status", Permission: "admin.s...`: The full deployment status summarises the environment reports above, so it carries their capability rather than the catch-all's.
- `{Service: contract.ServiceCore, ExactPath: "/v1/admin/traffic-policy", Permission: "admin.settings.manage",`: The admission limits carry the SAME capability as the rest of platform settings — they are one of those settings, only reached through a typed shape. Rows are listed before the /v1/admin catch-all for the same reason the config rows are: the catch-all would otherwise hand them the weaker admin.workspace.manage.
- `{Service: contract.ServiceCore, ExactPath: "/v1/admin/audio-settings", Permission: "admin.settings.manage",`: The audio settings (speech, Realtime): platform settings too, through a typed shape, above the catch-all for the same reason.
- `{Service: contract.ServiceCore, ExactPath: "/v1/admin/sign-in-methods", Permission: "admin.settings.manage",`: How people sign in: the provider buttons and the email sign-in switches. Choosing sign-in methods is a platform setting, so it carries the same capability as the rest of them and must not fall to the weaker /v1/admin catch-all below.
- `{Service: contract.ServiceCore, Method: http.MethodGet, ExactPath: "/v1/generation",`: The generation reads. Authenticated, org-scoped, no permission check — and the absence of `org.billing.view` is deliberate: OpenRouter parity means the credential that MADE the generation can look it up, and an inference API key's delegation does not carry a billing permission. Core filters every row by the caller's own organization, and the one figure these endpoints publish — the charge — was already in the `usage.cost` of the response that same credential received (AT-30). Wallet-wide reads stay on /v1/billing, which is gated.
- `{Service: contract.ServiceBilling, Method: http.MethodPost,`: Billing: the unauthenticated leg The provider webhook and the checkout callbacks sit OUTSIDE the identity group, and that is a necessity rather than a convenience: Stripe holds no Tokevo credential, and the browser it redirects back after a checkout carries no Authorization header on a top-level navigation. Behind the identity middleware, every payment notification would be a 401.

  What authenticates them instead:

  - the webhook — the Stripe signature over the RAW body, plus a livemode/band guard, both in billing. The route is not even mounted when the signing secret is unset (presence gates mounting).
  - the callbacks — a capability. The success leg takes either the provider-issued `session_id` or the service-issued token minted at purchase; the cancel leg reads no state at all.

  These are ExactPath/prefix entries so they win over the method-less /v1/billing catch-all below. Getting that wrong in the other direction would demand org.billing.manage from Stripe.

  The callbacks live under their own /v1/billing/checkout/ prefix rather than under /v1/billing/deposits/\<id>/callback/... precisely so this table can express them. A prefix entry cannot match a path whose variable segment comes BEFORE the distinguishing one, so the deposits-nested form would have needed `Public` on the whole /v1/billing/deposits/ prefix — which would also have made the authenticated per-deposit read public. The URL shape is chosen to keep the authorization statement expressible.
- `{Service: contract.ServiceBilling, Method: http.MethodPost,`: One EXACT entry per payment provider webhook (multi-provider plan MP-12): billing mounts a provider's route only when that provider's signing secret is configured, and a prefix here would make every future path under /v1/billing/webhooks/ public. Airwallex authenticates by HMAC over timestamp‖body, verified in billing before anything is stored.
- `{Service: contract.ServiceBilling, Method: http.MethodGet, PathPrefix: "/v1/billing", Permission: "org.bill...`: Billing Prepaid credits, deposits and refunds are org-shared state, gated on the org.billing.\* permissions already seeded by auth migration the schema. Reads (balance, history) need org.billing.view; anything that moves money or changes payment configuration needs org.billing.manage.

  All three entries share the PathPrefix "/v1/billing", and the sort in init() below compares ONLY ExactPath-ness and prefix LENGTH — never Method, never Permission — so among these three it returns false both ways and the tie is broken by nothing but position in this literal. sort.SliceStable guarantees that position survives: the GET row, then the HEAD row, then the method-less catch-all, exactly as written here, and matchRoutePolicy takes the first hit. Reordering these lines is a policy change, not a tidy-up: put the catch-all first and every GET under /v1/billing would need org.billing.manage and a management-class key. The authorship order is deliberate — an unforeseen or newly-standardized HTTP method falls through to the STRICTER permission rather than the weaker one — and a sort keyed on anything finer than length would have to be re-verified against it.

  The catch-all also declares KeyClassManagement: an inference API key (the class every key is minted as by default) cannot POST a deposit, PUT a payment method or DELETE anything under /v1/billing. Sessions and service tokens carry no class and are unaffected; a management key passes both the class gate and, if it holds org.billing.manage, the RBAC gate. GET/HEAD stay class-neutral on purpose — see the generation reads above for why the spending credential may read.

  Every new route another PR mounts under /v1/billing/… — deposits, receipts, config, payment methods — is covered by these three prefix rows with no table change: reads need org.billing.view, everything else needs org.billing.manage AND a management-class credential. Only a route that must be PUBLIC (the webhook, the checkout callbacks) needs its own row, and it needs a reason as good as theirs (AGENTS.md R12).
- `{Service: contract.ServiceCore, PathPrefix: "/v1/media", Class: classUpload,`: Media and files: the upload traffic class Core registers these AuthzAuthOnly + ScopeNone (handlers/inference/media/route.go), and these rows mirror that exactly — they add no authorization, they name the TRAFFIC shape. Without them these paths fall through to the NoRoute proxy, classForRequest finds no match and returns classControl, and the 256 MiB upload ceiling is never selected: an upload between the 10 MiB control-plane cap and 256 MiB is refused with 413 while the documented setting sits inert.

  Prefixes, so the /v1/files OpenAI-compatible alias and any sibling inherit the class rather than silently reverting to the control cap. ScopeStatic strips caller-supplied scope before minting: media belongs to the identity's organization, never an org named in a query/body.
- `{Service: contract.ServiceCore, Method: http.MethodGet, PathPrefix: "/v1/models",`: Org-scoped read surfaces (formerly public/no-auth). Auth is now required; Core's repository layer isolates rows by the caller's active organization, so the gateway pins the org scope and forwards an authenticated request.
- `{Service: contract.ServiceCore, PathPrefix: "/v1/usage/me",`: The caller-facing usage surface

  Authenticated, org-scoped, NO permission — the same shape as the generation reads above and for the same reason: these are a caller's OWN figures, an inference API key's delegation carries no usage permission, and the org-admin and platform levels live behind their own gates on /v1/admin/active-org/usage\* and /v1/admin/analytics. Core additionally restricts the team and active-org views in-handler: roster membership for a team, and for the active-org member view the organization's own member_usage_transparency feature (ON by default, switched OFF per organization by a platform operator) — being the platform default org is not what opens it; the per-organization feature lookup is.

  The entries exist to declare the org scope: with no permission nobody verifies a scope the caller names, so the organization is the caller's own, resolved server-side, exactly as on /v1/admin/rbac.

  The rows do NOT close the handler side on their own: the gateway forwards query strings untouched, so the parameter still arrives at core. It is handled where it is read — handlers/usage/usage/limits.go currentStatusOrg, which validates a nomination against the caller's memberships.

  \# WHY FIVE PREFIXES AND NOT ONE `/v1/usage`

  Two different surfaces are interleaved under `/v1/usage`, with two different declared policies, and a single prefix cannot express both:

  - the caller surface below (usage/route.go: AuthzAuthOnly), and
  - a PLATFORM surface mounted off the /admin group but living at these same paths — `/v1/usage` itself plus /by-organization, /organizations/:orgId, /stats, /statistics, /trends/daily, /leaderboard, /users, /pricing (admin_route.go: AuthzInternalEmail, ScopePlatform, gated by RequireInternalEmail inside core).

  A blanket `/v1/usage` row would declare ScopeOrg over routes core declares ScopePlatform — two manifests disagreeing about the same route, which is what R11 exists to prevent. So these rows name the caller subtrees exactly, and the PLATFORM subtree has rows of its own below, in this same literal under "THE PLATFORM USAGE SURFACE", each mirroring core's manifest for that route: ScopePlatform, static, no permission — because core's gate there is AuthzInternalEmail (RequireInternalEmail inside core), which is not an RBAC permission and must not be re-declared as one here.

  They are prefixes rather than exact paths so a sibling under an existing subtree inherits the pin, and method-less so a future write cannot reach the surface with less scope discipline than the reads. Longer prefixes still win, so /v1/admin/active-org/usage keeps org.usage_limits.manage. A NEW caller subtree needs a row of its own — see the test in route_policies_usage_test.go, which enumerates them.
- `{Service: contract.ServiceCore, PathPrefix: "/v1/workload-experiments/", Method: "POST", Permission: "org.o...`: Outcome reporting (Tokenomics value link): a caller reports what its spend produced and lists its own reports. Org scope pinned STATIC for the same reason as the usage rows — core stamps the reporter's organization from the principal and filters every read on it. Reporting requires org.outcomes.report; verification additionally requires management-class authority and org.outcomes.verify. Own reads remain credential-scoped. Org-wide reading is the analytics value view, behind each surface's own gate. Pinned by route_policies_outcomes_test.go.
- `{Service: contract.ServiceCore, ExactPath: "/v1/usage",`: \# THE PLATFORM USAGE SURFACE (admin_route.go's `usageGroup`)

  `/v1/usage` itself plus its aggregates are mounted OFF the /admin group and declared AuthzInternalEmail + ScopePlatform + ScopeStatic in core, gated by RequireInternalEmail there. These rows say the same thing on the gateway side, and only that: a platform scope pinned STATIC (so a query-string organization_id cannot become the authorization scope, exactly as for the caller rows) and no Permission (an internal-email gate is not an RBAC permission, and inventing `admin.workspace.manage` here would make the gateway refuse the internal users core admits — two manifests disagreeing, which is R11's defect in the other direction).

  Pinning the scope platform zeroes the organization on the delegation token for these routes. That is correct for them: they are cross-tenant aggregates that read no active organization, and the two that name an organization take it from the PATH (`/organizations/:orgId`), which core resolves itself.

  Shapes: `/v1/usage` and the leaf aggregates are EXACT paths, so `/v1/usage` cannot swallow `/v1/usages` or `/v1/usage-limits` (route_policies_usage_test guards the neighbours); `/organizations/`, `/trends/` and `/users/` are prefixes so their children (`/:orgId/trends/daily`, `/:userId/enhanced`) inherit the pin. Exact paths outrank every prefix in the sort, and the prefixes are all longer than the caller rows' `/v1/usage/me` family and disjoint from it, so neither surface can reach the other.
- `{Service: contract.ServiceCore, PathPrefix: "/v1/chat/", KeyClass: contract.KeyClassInference, Class: class...`: Inference surfaces: key-class gated The billable LLM dialects. These carry no RBAC permission (auth-only, exactly as before — core's own auth chain scopes them by caller), and exist in this table solely to declare the credential class the surface admits. Byte-for-byte passthrough is not a distinct route: core forwards it from inside these same three dialect handlers, so gating the dialect prefixes covers passthrough too.

  Prefixes rather than exact paths on purpose: a future sibling under /v1/chat/, /v1/messages, /v1/responses, /v1/images or /v1/systemone inherits the class gate instead of silently opening a management-key hole.
- `{Service: contract.ServiceCore, Method: http.MethodGet, ExactPath: "/v1/agent-pool/launch-auth"},`: Compatibility stub for older CLI releases (auth only; core answers 404).
- `{Service: contract.ServiceCore, PathPrefix: "/v1/audio", KeyClass: contract.KeyClassInference, Class: class...`: The OpenAI voice surfaces (core handlers/inference/audio, handlers/inference/realtime). Transcription is an inference upload (32 MiB cap covers OpenAI's 25 MB file limit); a realtime session holds a WebSocket for minutes, so it has its own class. A browser's tkrt_ token is verified in realtime.go before this row is consulted.
- `{Service: contract.ServiceCore, PathPrefix: "/v1/systemone", KeyClass: contract.KeyClassInference, Class: c...`: TypeSafe Jev System One (POST /v1/systemone): a fourth billable dialect, forwarded by core's handlers/inference/systemone. Same class gate as the others.
- `{Service: contract.ServiceCore, PathPrefix: "/v1/web_search", KeyClass: contract.KeyClassInference, Class: ...`: Web search and fetch (core handlers/inference/websearch): one billed call to a search provider each. Same class gate, so a management key cannot buy searches either.

### `init`

- `sort.SliceStable(gatewayRoutePolicies, func(i, j int) bool {`: Sort entries so longer / more specific prefixes match first while preserving authorship order within the same length. Exact paths outrank prefixes regardless of length.

### `matchRoutePolicy`

matchRoutePolicy returns the first policy in the table whose method + path match. The boolean is false when nothing matched.

## runtime_config_poller.go

### `runtimeConfigServiceName`

The gateway holds no database, so the only way an admin edit can reach it is to ask the service that does. This poller is that ask: it reads the override set core is holding for "gateway" and publishes it into the traffic plane.

It is a GET on a fixed interval rather than a push, because push would need core to know where every gateway replica is and to retry each one — a delivery guarantee core would then have to hold. A poll makes each replica responsible for its own currency, which is also what makes a replica that was unreachable, or one that started five minutes ago, converge without anybody replaying anything at it.

runtimeConfigServiceName is the name core files these settings under. It is the service identity, not the hostname: every replica polls the same row.

### `runtimeConfigMaxBody`

runtimeConfigMaxBody bounds the response. The payload is a dozen short key/value pairs; anything near this is a protocol error, and reading it into memory unbounded would make the settings endpoint a way to pressure the gateway rather than configure it.

### `runtimeConfigPoller.applied`

applied is the fingerprint of the snapshot currently published. Core digests the DELIVERED CONTENT, so this only moves when something the gateway actually cares about changed — a core-only setting edited in the same console does not churn it.

### `runtimeConfigPoller.unsupported`

unsupported latches the "core does not serve this endpoint" case so a version skew logs once instead of every interval, forever.

### `startRuntimeConfigPoller`

- `p.pollOnce(ctx)`: Poll BEFORE the first tick so a restarting replica converges on the current settings immediately, rather than serving one interval of stale limits every time a pod comes up.

### `runtimeConfigPoller.pollOnce`

pollOnce fetches and, if anything changed, publishes.

Every failure below keeps the snapshot already published. That asymmetry is the whole safety argument: an unreachable core, an expired token or a malformed body must read as "no news", never as "the operator cleared every override" — which is what applying an empty set on error would mean, and it would remove the gateway's limits during exactly the incident when they matter most.

### `runtimeConfigPoller.fetch`

- `if !p.unsupported {`: Core has no settings surface for this service: either it predates the endpoint, or the allowlist no longer names the gateway. Neither is a reason to drop overrides that are already applied — a rolling core deploy would otherwise flap the limits on every replica.
- `if payload.Service != runtimeConfigServiceName {`: A snapshot addressed to another service must never be applied. The runtime names are unique across services precisely so a mix-up cannot land silently, but checking the envelope catches it one step earlier and without relying on that uniqueness holding forever.
- `log.Warn().Msg("runtime traffic config: response carries no fingerprint; ignoring")`: Without a fingerprint every poll would look like a change and re-publish a snapshot, which is cheap but makes the applied log line meaningless as a record of when settings actually moved.

## scope_scan.go

### `scopeFromJSON`

scopeFromJSON reads the scope claims out of a request body in one pass over its top-level keys. It used to decode the whole body, 50-118 KB for an agent's request, into map[string]any to read at most eight keys.

It returns exactly what that decode did, including the behaviours a "cleaner" port would be tempted to fix, because these keys set the scope the gateway authorizes against (scope_scan_corpus_test.go pins each one against the old implementation):

- the body must be valid JSON as a whole (encoding/json's own validator, so the nesting limit and every syntax rule are the same), and no number anywhere in it may overflow a float64 — json.Unmarshal into `any` failed on such a number, and a failed decode yields no scope;
- a top-level `null` decoded into a nil map (no scope, no error); any other non-object failed;
- keys match exactly, after JSON unescaping; the last duplicate wins;
- a number counts only when its float64 value is integral (so 1e3 and 1.0 count, a negative number passes, precision is lost above 2^53, and the conversion is the same float64 → int64 round trip);
- a string is trimmed and parsed as base-10 int64: a negative string is 0, and an overflowing digit string saturates at MaxInt64;
- anything else (bool, null, object, array) is 0 and falls through to the next spelling.

- `if body[i] == 'n' {`: null: a nil map, decoded without error

### `scopeKeySpellings`

scopeKeySpellings are tried in this order within each kind: organization (0-3), team (4-5).

### `scopeKeyIndex`

scopeKeyIndex matches a raw, quoted key against the spellings, unescaping it first when it carries an escape (as the decoder would).

### `scopeValueInt64`

scopeValueInt64 is the old anyInt64 over a raw JSON value: what the decoded float64 or string would have yielded.

### `scanTopLevel`

scanTopLevel walks the members of the object at b[i] (b is valid JSON), calling member with each raw quoted key and raw value. It checks every number in the whole object, nested ones included, and reports false when one would overflow a float64.

### `skipJSONString`

skipJSONString returns the index just past the string at b[i] == '"'.

### `skipJSONValue`

skipJSONValue returns the index just past the value at b[i], checking every number inside it.

- `default:`: whitespace, ',' and ':' between nested members

### `numberFitsFloat64`

numberFitsFloat64 reports whether the decoder could have turned this number literal into a float64. Without an exponent, a literal needs over 300 digits to approach MaxFloat64 (about 1.8e308), so only those and exponent forms are parsed; underflow is not an error.

## security.go

### `forwardCallerIP`

Tells auth the address that `resolveClientIP` worked out, for keys that are limited by address ([ADR-0024](../../../../../adr/0024-api-keys-limited-by-address.md)). The value comes from the request context, because the calls to auth have no gin context.

### `clientIPResolver`

clientIPResolver derives the real caller address from the connection address plus X-Forwarded-For, honouring only proxies the operator has declared trustworthy.

Gin's default is to trust every proxy, which makes ClientIP() return a value the caller chose. That is harmless for a log line and not harmless for a rate-limit bucket: an attacker who picks a fresh X-Forwarded-For per request gets a fresh bucket per request. This resolver walks the forwarded chain from the right and stops at the first hop that is NOT in the trusted set — that hop is the furthest address the infrastructure actually vouches for.

With no trusted proxies configured it ignores the header entirely and uses the peer address, which is the correct fail-closed default: an unconfigured deployment should under-trust, not over-trust.

### `newClientIPResolver`

newClientIPResolver parses a CIDR list, refusing anything it cannot understand.

It returns an error rather than skipping bad entries, and that matters most for the access lists. A skipped entry is invisible, and when the ONLY entry in GATEWAY_IP_ALLOW is a typo the parsed list comes back empty — which ipAccessControl reads as "no restriction configured" and answers with a pass-through handler. A typo in a sole restriction would therefore disable the restriction, silently, in the direction that admits traffic. Failing boot surfaces it at deploy time instead.

- `if ip := net.ParseIP(raw); ip != nil {`: A bare address is a /32 or /128.

### `mustResolver`

mustResolver is for the handful of call sites that genuinely cannot fail — tests, and an empty list.

### `clientIPResolver.resolve`

- `if len(chain) > 0 {`: Every hop was trusted: the leftmost entry is the originating client.

### `callerIPKey`

callerIPKey is the gin context key the resolver writes and the rate limiter reads, so the derivation happens exactly once per request.

### `hashCredential`

hashCredential reduces a secret to a short, non-reversible bucket key.

Rate-limit keys are held in memory, appear in eviction scans and can end up in a heap dump; keying them on the raw API key would put live credentials there. The truncation to 128 bits is ample for bucket identity and keeps the map entries small.

### `ipAccessControl`

ipAccessControl refuses denied sources before anything else runs, so a blocked address costs no auth round-trip and no upstream hit.

Allow is evaluated first and is exclusive when non-empty: an allow-list deployment refuses everything it does not name.

- `if isSelfServedInfra(c.Request.Method, c.Request.URL.Path) {`: Neither the orchestrator's probe nor a peer's JWKS fetch may be locked out. A deployment that allow-lists ingress or client CIDRs has no reason to think about cluster-internal addresses, and every caller of these two endpoints arrives from one:

  ```text
  health — the container's own `curl localhost/healthz` is refused
    403 before it reaches the health route, so a perfectly healthy
    gateway reports unhealthy forever and gets restarted, solely
    because its prober is not a customer.
  JWKS — core and billing fetch the delegation key set straight
    from this gateway (their compose and rendered manifests default
    TOKEVO_DELEGATION_JWKS_URL to it) from pod addresses that no
    client allow-list names. A 403 there is not a degraded edge: it
    is core and billing unable to VERIFY any gateway-minted token,
    so the whole API fails closed on the first cold start or key
    rotation after the allow-list is turned on.
  ```

  The JWKS document is public key material by construction, so serving it to an address the allow-list does not name discloses nothing. This gate is also the outermost of the two — the rate limiter still sees both endpoints.

### `securityHeaders`

securityHeaders sets the response headers a public API edge should own.

HSTS is emitted only when a max-age is configured AND the request arrived over TLS — announcing HSTS on a plaintext hop is either ignored or, behind a terminating proxy, a promise the origin cannot keep.

### `isTLSRequest`

- `values := r.Header.Values("X-Forwarded-Proto")`: Only the immediate configured proxy may assert a single scheme. Lists, duplicate fields and malformed values fail closed, never choose a hop.

## server.go

### `Run`

- `cfg := LoadConfig().normalize()`: Normalize ONCE, here, so every consumer sees the same safe values. NewRouter normalizes its own copy, which left serve() holding the raw config: an explicit GATEWAY_SHUTDOWN_GRACE=0s or MAX_HEADER_BYTES=0 then bypassed the defaults entirely and disabled the very protections this config exists to hold.
- `listening := func() {`: Core verifies the gateway's own calls with the keys this listener serves, so they start once it accepts connections.

### `serve`

serve runs the public listener until SIGTERM/SIGINT, then drains. It calls listening once the port is open.

Two things were missing and both mattered on every deploy. The listener ran on a zero-value http.Server, so no timeout bounded a client that opened a connection and sent nothing — the classic slow-loris shape, and the reason ReadHeaderTimeout is the one timeout that is always safe to set here. And there was no shutdown path at all: SIGTERM killed the process outright, cutting requests that this very service permits to run for five minutes. A rolling restart therefore truncated live generations and surfaced in core as cancelled provider calls.

WriteTimeout stays whatever the config says (0 by default) on purpose. It is a deadline on the whole response, not on progress, so any non-zero value silently guillotines long SSE streams. Slow bodies are bounded by size instead — see limitRequestBody.

- `markNotReady()`: Fail readiness FIRST, then pause. A load balancer needs at least one failed probe interval to stop sending new work; closing the listener before that turns a graceful drain into refused connections for whatever the LB sends in the meantime.

### `draining`

draining flips when shutdown starts so /readyz answers 503 while in-flight work finishes.

### `NewRouter`

NewRouter builds the public router. It is the constructor every caller outside Run uses; Run needs the traffic plane as well, so the body lives in newRouterWithPlane and this stays the narrow view of it.

### `newRouterWithPlane`

newRouterWithPlane also returns the trafficPlane the router's limiters read, so the runtime-config poller can publish into the same one. The plane is returned rather than reached through a package-level variable because two routers in one test process must not share admission state.

- `limiter := newRateLimiter(cfg.RateLimitMaxKeys, cfg.RateLimitFailOpen)`: Middleware order is the design, not a detail.

  1. CORS first, so a preflight is answered even for a request that everything below would refuse.
  2. Client IP next, because every gate after it keys on the answer.
  3. IP access control before anything expensive: a blocked source must cost no auth round-trip and no upstream hit.
  4. Security headers and the ingress-header strip, which must run for EVERY route including the public ones that never reach the policy table.
  5. Metrics, so the observation spans the work below it.
  6. Concurrency, then the edge rate limiter, then the body cap — cheapest refusal first, and all three before identity resolution.
- `plane := newTrafficPlane(cfg, limiter, newConcurrencyLimiter(cfg))`: One plane, shared by the middleware and the core proxy, so an admin edit reaches the edge pass and the principal pass in the same swap. Two planes would let a request be admitted under one generation of the settings and charged under another.
- `router.Use(credentialRouteCacheHeaders())`: Install before every gateway refusal so credential-route errors produced by admission, access, rate, body-limit or proxy middleware are never cacheable. Non-credential routes retain their existing behavior.
- `ready, err := readinessCheck(cfg)`: MountHealth: /healthz is always 200 (liveness ≠ peer); /readyz runs the ready closure below.
- `router.GET("/healthcheck", func(c *gin.Context) {`: Legacy alias documented in architecture as "always 200 — kept for back-compat".
- `if strings.TrimSpace(cfg.BillingURL) != "" {`: tokevo-billing. Mounted only when TOKEVO_BILLING_URL is set: the money service is not part of every deployment yet, and advertising /v1/billing/\* without an upstream would turn 404 into

  502. Unlike core and auth the gateway does not gate its own

  readiness on billing, so an outage there degrades one route family instead of the whole public API.

### `newBillingProxy`

newBillingProxy builds the authenticated /v1/billing/\* reverse proxy.

It reuses the existing scaffolding rather than duplicating it: wrapServiceProxy applies the gateway route-policy table (401 with no credential, 403 when Auth denies the required org.billing.\* permission), and coreProxy.mintForward re-issues the caller's identity as a billing-scoped delegation JWT while stripping the raw caller credentials. `core` is only the holder of the shared identity client, authorization client and minter — no request is proxied to core here.

### `serviceProxy`

- `proxy, err := serviceruntime.NewReverseProxy(serviceruntime.ProxyOptions{`: Strip CORS headers the upstream service set so only the gateway's own CORS middleware contributes. Without this, a proxied response from Core surfaces TWO Access-Control-Allow-Origin headers (one set by Core's CORSMiddlewareWithConfig, one by the gateway), which Chrome treats as a CORS failure ("Failed to fetch") even though every header value is "\*". Same hazard exists for the auth-service proxy long term; using the same hook keeps the contract uniform.
- `Transport: newResilientTransport(newClassAwareTransport(cfg), targetName, cfg),`: Auth and billing get the same resilience the core proxy has. They were on the generic transport: a fixed 30s header timeout, no circuit breaker, no retry and no upstream metrics — so a hung auth upstream could hold gateway concurrency with none of the controls this change exists to add, and the breaker protected exactly one of the three upstreams.
- `ErrorHandler: upstreamErrorResponder(targetName),`: The body ceiling is installed by gateway middleware but trips while the TRANSPORT reads an under-declared body, so the refusal surfaces here. Without this the auth and billing proxies answered 502 for exactly the request the core proxy answers 413 for — the limit is the gateway's, so the status has to be the gateway's too.
- `c.Request.Header.Set("X-Forwarded-For", callerIP(c))`: Auth is cluster-private and trusts the gateway's forwarded address. Replace caller-supplied chains with the address resolved against our configured trusted proxies before auth keys its rate limits.

### `upstreamErrorResponder`

upstreamErrorResponder maps a transport failure to the status that tells the caller whose problem it is, and records it.

- `if reason == "body_deadline" {`: No metricUpstreamErrors increment for transport failures here: resilientTransport already counts every failed ATTEMPT, so counting the terminal error again reported one failed POST twice and a three-attempt GET four times. The exception is the body deadline, which is classified here and nowhere else.

### `coreProxy.settings`

settings is the hot half of cfg. It defaults to cfg itself — a proxy built outside NewRouter keeps exactly its boot-time behaviour — and NewRouter replaces it with the shared trafficPlane.

### `coreProxy.authClient`

authClient is the gateway's own client for the identity hop.

This was http.DefaultClient, which has NO timeout — a hung auth service parked a gateway goroutine until the caller gave up — and http.DefaultTransport, whose MaxIdleConnsPerHost is 2. Every authenticated request makes two calls to auth, so the busiest dependency in the service was reached over a two-connection pool while the core proxy beside it pooled two hundred.

### `coreProxy.keys`

keys verifies this gateway's own delegation tokens, which is what a realtime ephemeral token (tkrt_) carries (realtime.go). Nil refuses them.

### `newCoreProxy`

- `transport := newClassAwareTransport(cfg)`: Non-streaming LLM inference (POST /v1/messages, /v1/chat/..., /v1/responses) sends response headers only after the full upstream generation completes — routinely longer than 30s on large models. A hardcoded 30s made this proxy 502 those requests ("timeout awaiting response headers") and the abort cascaded into core as a canceled provider call mid-generation. The inference ceiling therefore stays generous; classAwareTransport keeps every OTHER route from inheriting it. Dead upstreams still fail fast at TCP connect, and a client disconnect still cancels the hop, so the generous ceiling only bounds the connected-but-silent case.

### `stripSpoofableIngressHeaders`

stripSpoofableIngressHeaders deletes, from every inbound request, the headers only the gateway is allowed to assert.

It is a router-level middleware and not a step inside forwardMinter.Mint, which is where the first version of this lived and which was not enough: `wrapServiceProxy` returns early on a `Public: true` route and never calls Mint at all. `/v1/billing/checkout/*` and `POST /v1/billing/webhooks/stripe` are exactly those routes — they have to be public, because Stripe holds no Tokevo credential and the browser it redirects back carries no Authorization header — so a client could have sent an acting-organization header of its own choosing straight through to billing. The core fall-through routes do not go through wrapServiceProxy either.

Billing reads no `X-Tokevo-*` request header today, so nothing was actually exploitable. That is the wrong thing to rely on: the header exists precisely so that a downstream will one day trust it, and a strip that covers only the authenticated paths is a strip that stops working on the day someone reads it.

Mounted BEFORE every route so there is no ordering question, and after CORS so a preflight is still answered.

- `c.Request.Header.Del(realtimeEphemeralHeader)`: Only the gateway marks a request as opened by a realtime ephemeral token (realtime.go); a client's copy is never believed.

### `stripUpstreamHeaders`

stripUpstreamHeaders drops response headers only the GATEWAY may set.

The CORS set is the original reason: without it browsers see duplicate Access-Control-Allow-Origin (e.g. "\*" AND "http://localhost:3001") plus Access-Control-Allow-Credentials: true alongside a wildcard origin, which the CORS spec rejects.

The acting-organization header is here for a stricter reason. ReverseProxy copies upstream headers onto the ResponseWriter ADDITIVELY, so an upstream that also emitted it would produce two values and leave a client picking one — which is precisely the ambiguity the header exists to remove. Deleting it here means the only writer is assertActingOrganization, from the same number the delegation token asserts.

The identity family is stripped for the opposite reason: it must never reach a client at all. Core's auth middleware stamps the resolved principal onto the REQUEST for its own handlers (X-User-Email, X-Principal-Id, X-Scopes and the X-Tokevo-Authz-\* delegation headers). A version of core that also mirrored them onto the response leaked a member's email, numeric id and scope list on every /v1/models and inference call. Core no longer does that, and this strip is the second engine: an upstream that regresses cannot re-open the leak through the proxy.

### `internalAuthzHeaderPrefix`

internalAuthzHeaderPrefix is the gateway -> service authorization family. Nothing under it is addressed to a client, whichever spelling a service used (contract.AllAuthzHeaders lists the current names; core's legacy X-Tokevo-Authz-Organization-ID is not among them, and a prefix catches both).

### `coreProxy.handler`

- `if isOTLPIngestPath(c.Request.Method, c.Request.URL.Path) {`: OTLP ingest paths carry a per-dispatch runner API key that Core's OTLPAPIKey middleware validates directly. The gateway must NOT try to resolve the key via the Auth service (Auth only knows user JWTs / platform API keys; the runner's OTLP key would be 401'd there) and must NOT mint a delegation JWT over the X-API-Key. Forward the inbound credentials verbatim; Core's middleware does the rest, and crucially answers 200 + {} on validation failure so the OTLP exporter doesn't go into a retry storm. The path shape mirrors otlpingest.RegisterPublicRouter.

  Because it never resolves an identity, this path also never reaches the principal rate limiter — so it gets its own dimension here, keyed on the runner's key. Without it the one unauthenticated POST surface on the public listener is also the one with no ceiling of any kind.
- `var idErr identityError`: Separate "auth rejected this credential" from "auth could not answer", exactly as the forwarding path already did. Collapsing both into 401 told a client with a perfectly good token to re-authenticate while a dependency was down — and, once the brute-force limiter began charging on 401, made an auth outage burn the shared IP bucket for every caller behind one NAT.
- `markCredentialAccepted(c)`: The credential verified, so give the brute-force token back now rather than when the response ends — an inference stream can hold this request open for minutes.
- `if !principalRateLimit(c, p.settings, p.limiter, identity, ok) {`: Key-class gate before authorization and before any proxying: a management key on an inference route must cost zero upstream hits. Charge the principal buckets BEFORE the class gate.

  Ordering matters more than it looks. The edge pass skips the anonymous bucket once a credential is present, on the grounds that the principal pass will charge it — but a valid wrong-class key is rejected by enforceKeyClass with a 403 that is neither a credential rejection (so the brute-force gate ignores it) nor a principal charge. The request was therefore free, and it still cost a full identity lookup against auth on the way. Metering first closes that and costs a correct request nothing.
- `notFound, admitted := checkNotFoundBudget(c, p.cfg, p.limiter, identity, ok, class)`: The per-key 404 budget (notfound_limit.go): checked here, charged below once core has answered.
- `c.Request.Header.Del("X-API-Key")`: The delegation JWT is the canonical inbound credential for core; drop the raw caller credentials so core never sees both. mintForward does the same for the service-forwarding path.

### `coreProxy.enforceUnmatchedPolicy`

enforceUnmatchedPolicy applies GATEWAY_POLICY_UNMATCHED.

A path that matches no row in the policy table currently falls through to an authenticated-only authorization request, which is fail-OPEN on policy: a core route that nobody added a gateway entry for is reachable by any authenticated caller, with whatever check core happens to apply itself. "deny" closes that, and is safe only once CI proves core's route manifest is a subset of this table — so the default stays permissive and "warn" exists to measure the gap first.

- `}`: forwarded as authenticated-only without a log line

### `coreProxy.director`

- `r.URL.Scheme = p.upstream.Scheme`: Deliberately no body buffering.

  This used to io.ReadAll every body without a GetBody — i.e. every non-JSON body, including multipart media uploads — purely so the proxy had something rewindable. Nothing rewinds it: the only consumer of GetBody is a retry, and retries are confined to GET/HEAD/OPTIONS, which carry no body. The buffer bought nothing and cost one full copy of every upload in gateway memory.

### `coreProxy.errorHandler`

- `if reason == "body_deadline" {`: Counted by resilientTransport per attempt; see upstreamErrorResponder.
- `if reason == "canceled" {`: A caller that hung up gets no BODY: there is no connection left to write to, and logging it at error level turns normal client behaviour (an abandoned streaming request) into noise that hides real faults.

  The status still has to be recorded. Returning silently left gin's writer at its default 200, so observeRequests filed every abandoned generation as successful traffic — the request series then counts requests the caller never received as the success rate an availability alert reads. markClientClosed writes no bytes; it only tells the writer what happened.

### `coreProxy.authHTTPClient`

authHTTPClient returns the pooled auth client, falling back to a shared default for a zero-value coreProxy built by a test.

### `identityResponse.APIKeyID`

APIKeyID is the canonical tokevo_auth.api_keys id (UUID) when the caller authenticated with an API key, empty otherwise. Minted into the delegation JWT as tokevo.principal.api_key_id.

### `identityResponse.KeyClass`

KeyClass mirrors api_keys.kind ("inference" | "management"), empty for non-API-key credentials. Drives class routing — see enforceKeyClass.

### `identityResponse.BillingSubjectID`

BillingSubjectID is the canonical billing subject (`org_…`) that pays for this request, minted as the tokevo.billing.subject_id claim. Empty ⇒ unbound principal ⇒ free-models-only (contract PB-3).

### `identityResponse.AgentType`

AgentType / AgentID / AgentRevision are the API key's manual agent classification (contract/agentattr) as auth observed it for this request; empty for non-API-key credentials and for unassigned keys. Minted as the tokevo.principal.agent_\* claims. AgentType is decoded for completeness but never trusted: agentAttribution() recomputes the type from AgentID, so a disagreeing upstream value cannot be minted.

### `identityResponse.ServiceAccountID`

ServiceAccountID is the owning agent (sa_…) of an agent key, minted as tokevo.principal.service_account_id.

### `identityResponse.CaptureCap`

CaptureCap is the agent's data-capture ceiling (contract/capturecap), minted as tokevo.principal.capture_cap. Empty means inherit.

### `identityResponse.Name`

Name is the principal's display name. For an agent key it is the agent's current name (auth keeps the backing principal's users.name in step with the agent), minted as tokevo.principal.service_account_name so core's analytics can label the agent. Unused for people.

### `identityResponse.serviceAccountID`

serviceAccountID returns the agent behind an agent key, only for API-key principals, mirroring agentAttribution's guard.

### `identityResponse.captureCap`

captureCap returns the agent's capture ceiling as a claim value, only alongside the agent it belongs to. A value auth sent but the gateway does not know is minted as "off": a ceiling that cannot be read must not become "record everything" downstream.

### `identityResponse.serviceAccountName`

serviceAccountName returns the agent's display name, only alongside the agent it names. A name that is not a plausible agent name is dropped, never refused: it is a label, and a bad one must not fail the request.

### `identityResponse.agentAttribution`

agentAttribution returns the key's agent classification only for API-key principals, and only when the identity is well-formed. Guarding on the auth method mirrors apiKeyID(): a stray agent field on a session identity must not be minted into a delegation JWT. A malformed identity, or one without the positive revision every assignment carries, is dropped rather than forwarded, so nothing downstream ever binds an unvalidated value — and the minter, which enforces the same shape, never has to refuse the request.

### `identityResponse.billingSubjectID`

billingSubjectID returns the payer claim value.

It deliberately does NOT fall back to the numeric organization_id when the field is absent. Contract BS-3 forbids money from keying on either numeric org id, and PB-8 keeps scope and payer independent — for an API key the numeric id can resolve to the owner's live active org, which is not what the key bills. An absent subject means "unbound", and PB-9 makes core answer 503 for an enforced org rather than guessing; substituting a plausible-looking org id here would replace that fail-closed refusal with a wrong payer.

### `identityResponse.credentialClass`

credentialClass returns the class only for API-key principals, matching the minter's validation (a class on a session principal is refused there).

### `identityResponse.keyClass`

keyClass returns the caller's credential class, normalized. The zero value (KeyClassUnset) means "not an API-key principal, or a key minted before the class column existed" — never "management".

### `identityResponse.apiKeyID`

apiKeyID returns the canonical key id only for API-key principals. Guarding on the auth method (rather than trusting the field alone) keeps a stray api_key_id on a session identity from being minted into a delegation JWT.

An API-key identity with no id is NOT rejected here: an upgraded auth always supplies one, so this can only be version skew, and failing the mint would turn skew into a total outage on every API-key route (including the unclassed ones the class gate does not cover). It is logged instead, because the consequence is a missing per-key attribution rather than an authorization hole — and the point where that matters, per-key spend enforcement (billing plan C3), must make its own fail-closed decision on an absent id rather than inheriting one from here.

- `missingAPIKeyIDLogger.Warn().Str("principal", i.ID).`: Sampled: version skew affects EVERY api-key request for the length of a rollout, and an unsampled warning per request would bury the rest of the gateway log in duplicates of one fact.

### `missingAPIKeyIDLogger`

missingAPIKeyIDLogger samples the version-skew warning above. BasicSampler keeps 1 in N so the condition stays visible without flooding.

### `identityError`

identityError classifies a failed identity resolution.

CredentialRejected separates the two outcomes that must NOT share an HTTP status: Auth looked at the caller's credential and refused it (the caller's problem — 401), versus the gateway could not obtain an answer from Auth at all (our problem — 502, so the client retries instead of re-authenticating). Collapsing both into 401 tells a client with a perfectly good token that its credentials are bad while Auth is down.

### `identityError.StatusCode`

StatusCode is Auth's HTTP status, or 0 for transport/decode failures.

### `identityError.CredentialRejected`

CredentialRejected is true only when Auth answered about this specific credential (a 4xx), not when it failed to answer.

### `coreProxy.resolveIdentity`

- `if values, present := r.Header[http.CanonicalHeaderKey(insightsaccess.EmailHeader)]; present {`: Forward the email header only when the client sent one: for a person's OAuth grant, absent means "the grant's account" while a present blank value is a (failing) assertion.
- `metricIdentityResults.WithLabelValues("unavailable").Inc()`: Transport failure: connection refused, DNS failure, timeout, client-side context cancellation. Auth never rendered a verdict.
- `if refusal, ok := decodeIdentityRefusal(resp); ok {`: The MIRRORED refusal is replayed verbatim, before anything decides between 401 and 502: it is Auth's own answer about a credential that is valid and not yet usable, and it already carries the status, the code and the Retry-After. Classifying it ourselves would turn a "your org is still provisioning" into a flat "unauthorized".
- `rejected := resp.StatusCode >= 400 && resp.StatusCode < 500`: A 4xx is Auth's verdict about this credential (401 invalid/expired, 403 disabled principal). Anything else — 5xx, or a redirect/1xx we don't follow — means Auth could not decide.
- `metricIdentityResults.WithLabelValues("unavailable").Inc()`: A 2xx Auth response we cannot parse is a broken dependency, not a bad credential.
- `email := insightsaccess.NormalizeEmail(r.Header.Get(insightsaccess.EmailHeader))`: A service token acts for its organization (or, if issued to an agent earlier, that agent), with scopes it may hold only: as that owner (no email, its fixed permissions), or for the member the caller's email names (that member's email, permissions never beyond the token's).
- `switch {`: Three shapes, one per request: the organization itself (no actor header), a member by delegation (ActForHeader: the grant must name that account and its consent), or the legacy member by email.
- `if !delegation.ValidServiceAccountName(grant.ServiceAccountName) {`: Labels: drop a bad one rather than fail the request.
- `return identityResponse{}, false, identityRefusal{StatusCode: http.StatusForbidden, Code: "email_mismatch",...`: A person's OAuth grant names its account, so a standard MCP client sends no email; one that does, blank included, must name that account.

### `identityRefusal`

identityRefusal is a refusal auth expressed with a machine-readable code that the gateway must PASS THROUGH rather than flatten.

Every other identity-resolution failure becomes a 401 here, which is right for a bad credential and wrong for a credential whose org is still being provisioned: contract PP-2 requires 503 + Retry-After while provisioning is in progress and 403 once it cannot succeed, and a 401 would tell the caller to replace a key that is in fact fine. Flattening it also loses the Retry-After, so a client has nothing to back off on.

### `passthroughIdentityCodes`

passthroughIdentityCodes is the closed set of auth codes the gateway mirrors. An allowlist rather than "mirror any 4xx/5xx with a code": auth's other refusals (invalid credential, store unavailable) have gateway-side answers of their own, and blindly forwarding a status the gateway does not understand is how an auth-side 500 would start reaching callers verbatim.

- `"sso_required":        true,`: The session is genuine but its organization requires its own identity provider: the client must send the person there, not to a new password.
- `"member_not_found": true,`: A service token asked to act for someone who is not a live member of its organization: the token is fine, so this is no 401.
- `"delegation_required":                      true,`: An application's token acting for a member: no live delegation, a delegation sharing no scope with the token, a legacy email request the organization no longer accepts, or both actor headers. The token is fine; the caller must fix the request or the member must consent, so none of these is a 401.

### `writeIdentityRefusal`

writeIdentityRefusal replays a mirrored refusal to the caller. Returns false when err is not one, so callers keep their existing 401 path.

### `coreProxy.mintCoreToken`

- `scope := signedScope(authzReq, authzResp)`: The scope and the organization come from the identity or from what Auth decided, never from the request alone (see signedScope).
- `return p.minter.Mint(delegation.MintRequest{`: The billing subject is NOT cleared alongside orgID for a platform-scoped route (see mintedOrganizationID). The two claims answer different questions (PB-8): the org id is a scope, and leaving it on a platform route makes core's orgscope filters exclude platform-wide resources, which is why it is zeroed. The subject is a payer, and a platform-scoped request is still paid for by somebody — dropping it would make an enforced org's platform calls unattributable and, per PB-9, fail closed.

### `mintedOrganizationID`

mintedOrganizationID is the one answer to "which organization does the delegation token carry". Both mint paths and the response header use it, so the token and the assertion cannot disagree.

- `if scope.Kind == contract.ScopePlatform {`: authzReq.Scope.Kind is resolved from the matched route policy (gatewayAuthorizationRequest / matchRoutePolicy), so it reflects what the route actually requires. A platform-scoped route must mint a platform-scoped token with NO org attribution at all — leaving the caller's active org on it would make Core's orgscope.\* filters (which trust Principal.OrgID/Scope.OrganizationID unconditionally) silently exclude platform-wide resources whenever the caller's active org doesn't happen to own them.

### `assertActingOrganization`

THE ANSWER NAMES THE TENANT IT IS ABOUT. Every authenticated response from billing and from core does, wherever the token carries an organization: the core handler and forwardMinter.Mint both call this. Only forwardMinter.Mint used to, so the generation lookup in the web app, which refuses an answer without the header, could never load.

The acting organization is server-side session state: a client asks for "my billing" and the gateway decides whose. Another tab — or another device — can change that answer between the moment the client decided to ask and the moment this runs. A client could narrow that window (refuse to issue during a switch, re-confirm immediately before a purchase) and never close it, because it was trusting its own belief about a value it does not own.

The value names the organization the token acts for. On a route where core also validates an organization named in the query, such as `/v1/usage/limits`, the rows can be about that other organization while the header still names the acting one.

It is written on the ResponseWriter before the proxy runs. The other two halves of "the gateway is its only writer" are elsewhere, and both are needed: stripSpoofableIngressHeaders deletes the inbound request copy for EVERY route (including the public ones this function never runs for), and stripUpstreamHeaders deletes it from every upstream response — because ReverseProxy copies upstream headers ADDITIVELY, so a header an upstream also set would arrive alongside this one and a client would have to choose.

- `c.Writer.Header().Del(contract.ActingOrganizationHeader)`: A platform-scoped route mints with no org attribution at all, so there is nothing to assert and the header is absent rather than "0". A client reading an absent header knows it was not told; a client reading "0" would have to know that 0 means "no organization".

### `forwardMinter`

forwardMinter terminates caller credentials for one downstream audience/purpose (e.g. tokevo-billing / billing-access). It implements serviceForwarder: ResolveIdentity asks Auth who the caller is, and Mint issues a 60s delegation JWT for THAT identity, writing it back as the request's Authorization header so the downstream service's AcceptGatewayJWT middleware accepts it.

Resolution and minting are separate methods on purpose. wrapServiceProxy resolves first, authorizes the resolved principal, then mints from the same identity plus that decision — so the permission Auth granted and the principal the token names cannot describe different organizations.

### `coreProxy.mintForward`

mintForward returns the forwarder for a downstream audience/purpose.

### `forwardMinter.ResolveIdentity`

ResolveIdentity resolves the caller against Auth.

Fail-closed contract, with the two failure classes kept distinct so a client can tell "fix your credential" from "try again later":

- Auth rejected the credential (4xx) → 401. Resolving here rather than after the authorize call is what turns a bogus credential into a clean 401 instead of Auth's authorize-time 502.
- Auth unavailable, erroring (5xx), or returning an unparseable response → 502 "authorization unavailable". The caller's credential may be perfectly good; telling them otherwise would send them into a pointless re-authentication loop while a dependency is down.
- ok=false (no credential present) → 401, return false. wrapServiceProxy already filters anonymous traffic for non-public routes; this is a belt-and-suspenders guard so a bug in the policy table can never let an anonymous delegation JWT be minted (wider blast radius than a clean 401).

Both error paths return before any authorize call is made, so neither reaches Auth's /authorize nor the upstream service.

- `if writeIdentityRefusal(c, err) {`: Auth's own answer about a usable credential goes to the caller as it is, exactly as on the core path.
- `markCredentialAccepted(c)`: As in the core path: the credential verified, so the brute-force token it reserved at the edge is returned here rather than at response end.
- `if !principalRateLimit(c, f.proxy.settings, f.proxy.limiter, identity, ok) {`: The same class gate as the core proxy, so a downstream service mounted through wrapServiceProxy inherits it rather than re-deriving it. It belongs on the RESOLUTION step: the class is a property of the credential, and refusing it before the authorize call means a management key never reaches Auth's /authorize for a route it may not use at all. Same ordering as the core path: meter before the class gate, or a wrong-class key rides free on an identity lookup it already paid auth for.

### `forwardMinter.Mint`

Mint issues the delegation JWT for an already-resolved identity. It refuses to mint when Auth's decision does not describe that identity (see verifyDecisionBinding).

- `scope := signedScope(authzReq, authzResp)`: As in mintCoreToken: never an organization the request merely named.
- `if err := verifyDecisionBinding(identity, authzReq, authzResp, orgID); err != nil {`: The token is about to assert orgID/snapshot downstream. Refuse if that is not what Auth decided about.
- `assertActingOrganization(c, orgID)`: AFTER verifyDecisionBinding, so the organization asserted to the client was checked against what Auth decided.

### `_`

Compile-time conformance: the forwarder wrapServiceProxy consumes.

### `callerScopeHeaders`

callerScopeHeaders are scope attributions a downstream service may read as authoritative. A caller that could set them could name another tenant's usage subject and budget, so they are stripped on the way in; the signed delegation claim is the only channel that may carry scope.

### `stripCallerScopeHeaders`

stripCallerScopeHeaders removes caller-supplied scope attributions before the request is forwarded under a delegation token.

### `resolveRequestScope`

resolveRequestScope reads the scope this request is acting on.

Sources are consulted in strict precedence order — path, then body, then query string — and the first source that supplies a value wins that field. Precedence matters for authorization: the URL path is what the route policy matched on and what the upstream service resolves the target entity from, so it must not be overridable by a query parameter. Before this ordering existed the sources were rank-merged, which let `?organization_id=` (and query-over-body on ScopeFromBody routes) nominate a scope the caller had rights at while the upstream still acted on the path/body entity.

### `requestScope.mergeAuthoritative`

mergeAuthoritative fills only the fields this scope has not resolved yet, so an earlier (higher-precedence) source is never overwritten by a later one. Within a single source, the highest-ranked kind still wins — that part is unchanged (see merge).

### `requestScope.merge`

merge keeps the rank-based semantics used while collecting the scope out of a SINGLE source (scopeFromPath walks every path segment pair and merges each hit, so a nested path must settle on the most specific entity).

### `scopeFromBody`

- `limit := scopePeekLimit.Load()`: Read at most one byte past the peek limit, never the whole body. The previous shape read the body in full with io.ReadAll and only THEN compared its length against the 1 MiB cap — so the cap rejected the scope while the allocation had already happened, and a large upload was materialised in gateway memory before anything could refuse it.
- `r.Body = struct {`: The read consumed a prefix before failing — which happens when the route's MaxBytesReader ceiling sits below the peek limit, reachable by configuring a body cap under 1 MiB. Returning here without putting those bytes back forwards a TRUNCATED body upstream: the caller's request silently becomes a different request. Stitch the prefix back in front of the remainder and forward it unchanged; the ceiling still refuses it, but it is refused honestly rather than mangled.
- `r.Body = struct {`: Too big to inspect. Stitch what was read back in front of the remainder so the proxy still forwards the exact bytes the caller sent, and leave GetBody nil: this request is not replayable, which costs nothing because retries are confined to bodiless idempotent methods.
- `return scopeFromJSON(body)`: One pass over the top-level keys, with the full decode's semantics (scope_scan.go), instead of decoding the whole body into a map.

### `isOTLPIngestPath`

isOTLPIngestPath matches the task-scoped and user-scoped OTLP ingest endpoints registered by otlpingest.RegisterPublicRouter. The runner's OTEL exporter posts protobuf telemetry here with an X-API-Key that Core (not Auth) validates. Pattern: /v1/metrics/\<taskId>/v1/{logs,metrics} and /v1/telemetry/users/\<userId>/v1/{logs,metrics}. The "/v1/metrics" suffix isn't a registered handler today, but the runner still POSTs to it; both go through the same bypass so the exporter's retry behavior stays uniform.

### `isPublicCorePath`

- `if policy, ok := matchRoutePolicy(method, path); ok && policy.Public {`: Consult the typed route policy table so any entry marked Public is honored without duplicating the list here. Honor the request's actual method — previously this was hardcoded to GET, which silently dropped POST/PUT/DELETE Public entries (notably the GitHub webhook) and 401'd them before they could reach core.

### `copyCredentialHeaders`

- `for _, key := range []string{"Authorization", "X-API-Key", "Cookie", "X-Request-ID"} {`: Use Values/CanonicalHeaderKey rather than direct map indexing: Go stores header keys in canonical form (e.g. "X-Api-Key", "X-Request-Id"), so a raw map lookup with "X-API-Key"/"X-Request-ID" misses and silently drops the credential. That dropped X-API-Key on the gateway→Auth identity/authorize calls, so API-key callers got 401 on core routes while Bearer worked.

### `corsMiddlewareWithMode`

corsMiddlewareWithMode sets the gateway's CORS headers. A wildcard "\*" origin is incompatible with credentialed requests (fetch `credentials: "include"`): browsers reject "\*" when cookies are sent, which broke the cookie-based preview-login / refresh-token / logout calls cross-origin (web on :3001, gateway on :8080 in local dev). For an allowed Origin we echo it back and add Access-Control-Allow-Credentials: true (+ Vary: Origin); any other origin keeps the permissive non-credentialed wildcard so prod's existing CORS posture is unchanged until CORS_ALLOWED_ORIGINS is set.

In strict mode an unlisted origin receives NO Access-Control-Allow-Origin at all, so the browser refuses the response — which is what a public API edge should do once its real origins are known. The permissive default stays so that enabling GATEWAY_CORS_STRICT is an explicit deployment decision rather than something that silently breaks an unlisted internal tool.

- `h.Set("Access-Control-Expose-Headers", "WWW-Authenticate, X-Request-Id, X-Tokevo-Execution-Id, Content-Leng...`: The acting-organization header is EXPOSED, or a browser cannot read it. The web app runs on a different origin from the gateway in dev and in every split-host deployment, and an unexposed response header is invisible to fetch() — the assertion would be made and never received. RateLimit-\* and Retry-After are exposed for the same reason the acting-organization header is: on a split-host deployment the web app is cross-origin, and an unexposed response header is invisible to fetch(). A client that cannot read the limit or the retry delay cannot implement the backoff these headers exist to enable.
- `"X-Tokevo-Budget-Remaining, X-Tokevo-Budget-Reset, "+`: Budget headroom (core creditgate): what the tightest blocking budget has left after the request, and when it next frees up.
- `"Location, "+`: A browser's WebRTC call reads its call id from Location to hang up (POST /v1/realtime/calls, as OpenAI answers it).

### `identityResponse.principalTeamID`

Credential attribution is accepted only from auth's API-key identity.

## service_proxy_authz.go

### `serviceForwarder`

serviceForwarder terminates the caller's credential for exactly one downstream service. It deliberately exposes identity resolution and minting as two steps so wrapServiceProxy can do all three of the following against ONE resolved principal:

1. reject an unidentifiable caller before Auth is asked to authorize,
2. authorize that principal's organization,
3. mint the delegation JWT for that same principal and decision.

The earlier shape (authorize first, then a mint closure that independently re-resolved identity) had a time-of-check/time-of-use gap: two separate /api/auth/identity round-trips could observe different state, so Auth could approve a permission for organization A while the JWT handed downstream identified organization B. It also surfaced an invalid credential as Auth's 502 from the authorize call rather than a clean 401, because nothing had validated the credential first.

### `serviceForwarder.ResolveIdentity`

ResolveIdentity resolves the caller against Auth exactly once per request. It writes the HTTP response and returns false when the caller cannot be identified.

### `serviceForwarder.Mint`

Mint rewrites the inbound Authorization header with a fresh, service-scoped delegation JWT for the ALREADY-RESOLVED identity and the authorization decision taken for it. It writes the HTTP response and returns false when minting cannot proceed.

### `wrapServiceProxy`

wrapServiceProxy returns a gin handler that performs route-policy-driven authorization for an upstream service before forwarding via `inner`. The handler reads the typed gateway route policy table:

- public + webhook routes pass through without auth or minting; the upstream service is responsible for its own credential check.
- purpose-based routes (internal/\* surfaces) require a valid caller credential but no permission check — they still get a freshly minted delegation JWT so the upstream's AcceptGatewayJWT verifies.
- auth-only routes (no Permission) authenticate the caller and mint a token; the upstream applies its own scope check.
- permission routes additionally call Auth's /api/auth/authorize and reject with 403 on deny before minting.

Ordering is load-bearing: identity is resolved BEFORE authorization, and the authorization decision is bound to that identity before a token is minted. See serviceForwarder.

`forwarder` may be nil for proxies that don't need to terminate caller credentials (today none — all peer services accept delegation JWTs).

- `var identity identityResponse`: Resolve the caller ONCE, before Auth is asked to authorize. An invalid credential therefore fails as a clean 401 here instead of surfacing Auth's authorize-time 502, and every step below refers to this one principal.
- `if policy.Permission == "" || policy.PurposeBased {`: Empty Permission (auth-only) or PurposeBased routes skip the /api/auth/authorize call but still need a fresh delegation JWT.
- `if authzReq.OrganizationID == 0 {`: Bind the check to the resolved principal's organization when the request itself named none. Auth applies the same defaulting server-side, but stating it here is what makes "authorized for org X" and "token minted for org X" the same X by construction rather than by coincidence.

### `errDecisionIdentityMismatch`

errDecisionIdentityMismatch reports that the authorization decision does not describe the identity the delegation JWT is about to be minted for.

### `verifyDecisionBinding`

verifyDecisionBinding fails closed when Auth's decision and the token about to be minted disagree about WHO was authorized.

Two fields have to agree:

- organization: Auth echoes the organization it evaluated. If that is not the organization the token will carry, the downstream service would act on org B under a permission granted for org A. Skipped at platform scope, where the token deliberately carries no org attribution at all (see mintCoreToken).
- rbac snapshot: both /api/auth/identity and /api/auth/authorize read the same live rbac_meta.schema_version, so a difference means an RBAC write landed between the two calls and the decision was taken against state the token would misreport. Rejecting is transient and retryable; accepting would publish a stale-permission token.

A zero field is NOT a wildcard. On a permission-checked route (a real /authorize round-trip happened, so authzReq.Permission is set) a decision that omits the organization or the snapshot cannot vouch for a token that asserts one, so the omission itself is a mismatch. Treating zero as "skip the comparison" is what let a response omitting those fields walk straight through the guard.

The exemption survives only for synthesized decisions — auth-only and purpose-based routes, where wrapServiceProxy fabricates {Allowed: true} without calling /authorize and therefore has nothing to bind against. Those are identified by an empty Permission.

- `permissionChecked := strings.TrimSpace(authzReq.Permission) != ""`: permissionChecked reports whether Auth actually rendered this decision (as opposed to wrapServiceProxy synthesizing it).
- `if permissionChecked {`: Defensive: Mint falls back to the decision's organization, so at non-platform scope this should be unreachable. If it ever happens the token would carry no attribution for a decision scoped to one.
- `if permissionChecked && identity.RBACVersion != 0 {`: Mint uses identity.RBACVersion when the decision carries no snapshot, so a decision without one cannot vouch for that value.
- `case identity.RBACVersion != authzResp.SnapshotVersion:`: Mint falls back to the decision's snapshot, so the token carries exactly what Auth decided against — they agree by construction.

## traffic.go

### `trafficSettings`

trafficSettings is the hot-swappable half of Config: the rate-limit and admission-control knobs an operator can retune from the admin console while the gateway is serving.

It is a separate type rather than a second Config because the boundary has to be explicit. Everything NOT in here is boot-time by decision, not by omission: the timeouts and pool sizes are copied into transports and breakers at construction, so a "hot" label on them would lie to the operator, and the authorization wall must not have a runtime knob at all. Adding a field here makes it changeable without a redeploy, which is a decision to take deliberately rather than a refactor to drift into.

### `trafficSettings.DisableRateLimitHeaders`

DisableRateLimitHeaders has no environment variable and no console row. It rides along so this snapshot is a complete substitute for Config on every path that used to read one — a field left behind would have to be read from a value-copied Config beside a live snapshot, which is exactly the split-brain this type exists to remove.

### `trafficSource`

trafficSource is what the admission and limiting code reads instead of a Config value.

Config satisfies it with a VALUE receiver, so every caller that already passed a cfg — production paths before the plane exists, and every test that builds a Config literal — keeps compiling and keeps its boot-time behaviour. \*trafficPlane satisfies it by loading the published snapshot, so the same handler picks up an admin edit on its next request without being rebuilt.

### `rtRateLimitMode`

Runtime names as the platform-settings catalog spells them. The gateway's own environment variables are GATEWAY_\*; core stores and delivers them under the TOKEVO_GATEWAY_\* runtime name, which is the only name that is unique across the four services sharing one settings table.

### `trafficSettings.intField`

intField maps a delivered runtime name to the field it sets. Returning a pointer keeps the name list and the assignment in one place: a key added to one and forgotten in the other cannot compile.

### `trafficSettings.set`

set applies one delivered value, or reports why it could not.

Every parse failure is an ERROR here, never a silent fallback. The environment readers in config.go fall back on a typo because the alternative is refusing to boot; this path has a better answer available — keep the value the gateway is already running — and the operator who typed it is looking at a console that can show them the row was rejected.

- `if mode == rateLimitOff && !strings.EqualFold(v, "off") {`: parseRateLimitMode answers "off" for anything it does not recognize. That is the right answer for an environment variable at boot and the wrong one here: quietly switching enforcement OFF is the opposite of what an operator editing this row can possibly intend, so an unrecognized value keeps the running mode instead.
- `if n < 0 {`: Negative is rejected rather than clamped for the reason intEnv gives: every consumer treats "> 0" as enabled, so a negative limit does not produce a strange ceiling, it produces NO ceiling.

### `trafficSettings.sanitize`

sanitize applies the same floors normalize() applies at boot, so a delivered snapshot can never express a configuration the environment could not.

The in-flight ceilings are the ones that matter. acquire() reads a zero limit as UNBOUNDED, which is why normalize() has always rewritten a zero to the default; letting a delivered zero through would turn one console edit into "remove the admission ceiling", on a service whose whole job is to still be up when something upstream is not. The RPM rules keep zero as "this dimension is off", which is what their rows say and what rateRule already means by it.

### `trafficPlane`

trafficPlane publishes one immutable trafficSettings snapshot and swaps it whole.

Readers never block and never observe a half-applied change: a request that starts under one snapshot finishes under it, even if an edit lands mid-flight. That matters most where a single request consults several dimensions — the refusal a caller is shown has to name a limit that was actually in force for them.

### `trafficPlane.base`

base is the DEPLOYED configuration: what the environment says, after normalize(). Every apply rebuilds from here rather than from the last published snapshot, which is what makes a reset in the console mean "go back to the deployment" instead of "keep whatever was set last".

### `trafficPlane.limiter`

The two limiters hold state that cannot live in an immutable snapshot — a bucket map and a pair of in-flight counters — so the plane pokes their mutable knobs on each apply instead.

### `trafficPlane.apply`

apply replaces the published snapshot with the deployed baseline plus the delivered overrides.

It is a TOTAL replacement rather than a merge with what was published last. An override that disappears from the delivered set has been reset in the console, and reset has to mean the gateway goes back to its own environment; merging would make a reset unobservable until the process restarted, which is the redeploy this whole path exists to avoid.

A value that will not parse is dropped on its own, loudly, and the rest of the snapshot still applies. One bad row must not cost the operator every other change they made in the same edit — and must not cost them the baseline either, which is why a rejected key keeps the deployed value rather than zeroing the field.

## transport.go

### `newUpstreamTransport`

newUpstreamTransport builds a pooled transport with a first-byte ceiling.

ResponseHeaderTimeout is the right knob for this service and a context deadline is the wrong one: it bounds time-to-first-byte only, so a generation that streams for ten minutes is fine while a connected-but- silent upstream still fails. A context deadline would bound the whole exchange and cut SSE streams mid-flight.

### `classAwareTransport`

classAwareTransport routes each request to the transport whose first-byte ceiling suits its traffic class.

One global 5-minute ceiling was sized for the worst case — a large non-streaming generation — and then applied to everything. A control-plane read against a hung core therefore held its connection for five minutes before the caller learned anything, which is both a bad answer and, at volume, a way to exhaust the pool waiting on a service that is already gone. Splitting by class keeps the generous ceiling exactly where it is needed and gives every other route a timeout proportional to its work.

### `newClassAwareTransport`

- `classIngest: inference,`: OTLP ingest posts protobuf batches that core writes through before answering; it shares the generous ceiling rather than the control-plane one.
- `classBilling: control,`: Billing, control and public share one pool: same ceiling, same traffic shape. Three identical transports would be three connection pools competing for the same upstream.
