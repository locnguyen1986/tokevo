# tokevo-services/services/gateway/internal/server: tests

## acting_org_header_test.go

### `TestActingOrganizationHeaderIsStrippedFromUpstreamResponses`

TestActingOrganizationHeaderIsStrippedFromUpstreamResponses.

httputil.ReverseProxy copies upstream headers onto the ResponseWriter ADDITIVELY, so an upstream that also emitted this header would produce two values and leave a client choosing between them — which is exactly the ambiguity the header exists to remove. The gateway must be its only writer.

### `TestActingOrganizationHeaderIsExposedToBrowsers`

TestActingOrganizationHeaderIsExposedToBrowsers.

The web app runs on a different origin from the gateway in dev and in every split-host deployment. An unexposed response header is invisible to fetch(), so the assertion would be made by the gateway and never received by the only client that needs it — a failure that shows up as "the check never fires" rather than as an error.

### `TestActingOrganizationHeaderIsStrippedOnIngressForEveryRoute`

TestActingOrganizationHeaderIsStrippedOnIngressForEveryRoute.

The first version of this strip lived inside forwardMinter.Mint, which is not enough: wrapServiceProxy returns early on a `Public: true` route and never calls Mint. `/v1/billing/checkout/*` and the Stripe webhook are exactly those routes — they have to be public — so a client could have sent an acting-organization header of its own choosing straight through to billing.

Nothing downstream reads it today. That is the wrong thing to rely on: the header exists so that a downstream will eventually trust it, and a strip that covers only the authenticated paths stops working on the day one does.

### `TestGatewaySetHeaderSurvivesTheProxyAndTheUpstreamDoesNot`

TestGatewaySetHeaderSurvivesTheProxyAndTheUpstreamDoesNot.

The claim under test is a property of httputil.ReverseProxy rather than of our code: it copies upstream headers onto the ResponseWriter with Add, not Set. So a header the gateway pre-set survives the proxy — which is what makes setting it before `inner(c)` work at all — and an upstream that emitted the SAME name would arrive ALONGSIDE it, leaving a client with two values and no way to tell which one the gateway meant.

Both halves are asserted here because either one alone is a broken feature: if the pre-set value did not survive, the assertion would never be delivered; if the upstream copy were not deleted, the assertion would be ambiguous, which is worse than absent.

- `w.Header().Set(contract.ActingOrganizationHeader, "999")`: An upstream that also asserts an acting organization — a misconfiguration, or a compromised peer.
- `rr.Header().Set(contract.ActingOrganizationHeader, "42")`: What assertActingOrganization does, at the point it does it: the value is on the ResponseWriter before the proxy runs.

### `TestCoreRoutesAssertTheOrganizationTheTokenCarries`

The web app refuses generation evidence that does not name its organization, and core routes do not go through forwardMinter, so each kind of core route is checked through the whole router. The client and the upstream both send 999: neither may be delivered. The header is compared with the claim in the token core received, because a header that names another organization than the one core filtered on is worse than none.

## admission_test.go

### `TestIsHealthProbe`

- `if isHealthProbe(http.MethodPost, "/healthz") {`: A write to a probe path is not a probe.

### `TestLimitConcurrency_HealthProbesBypassTheCeiling`

The loop this closes: the ceiling answers 503 before the health handler runs, the container healthcheck fails, the orchestrator kills the pod, and its load moves to replicas that then saturate sooner.

### `TestNormalizeMethod_BoundsCardinality`

gin routes an unregistered method to NoRoute, so any valid HTTP token reaches the metrics middleware. Unbounded label children grow gateway memory without limit.

## agent_attribution_test.go

### `TestIdentityResponseAgentAttribution`

agentAttribution() decides whether auth's agent classification becomes a trusted delegation claim. Every branch that drops or rewrites the value is security-relevant: the auth-method gate, the identity shape check, the positive-revision requirement, and re-deriving the type from the identity instead of trusting the wire field.

## authz_test.go

### `TestGatewayAuthenticatesPMRouteAndMintsDelegation`

- `if claims.TokevoScopeKind != string(contract.ScopeNone) || claims.TokevoScopeID != 0 {`: Nobody verified the team the path names, so it is not signed; core reads it from the path and applies its own membership check.

### `testGatewayRouterWithADS`

- `_ = adsURL`: retained for call-site compatibility; no separate service is started.

### `testGatewayRouterWithBilling`

testGatewayRouterWithBilling builds a router whose /v1/billing/\* mount points at billingURL. Passing "" leaves the billing surface unmounted, which is the production default until TOKEVO_BILLING_URL is set.

## bodylimit_test.go

### `TestLimitRequestBody_OIDCTokenRefusalIsUncacheable`

A body that lies about its length must still be bounded — this is the case an eager Content-Length check alone would miss.

### `TestLimitRequestBody_BoundsUndeclaredBody`

- `req.ContentLength = -1`: chunked: length unknown up front

### `TestLimitRequestBody_InferenceGetsItsOwnCeiling`

The inference dialects carry much larger prompts than the control plane; one global cap would either break them or over-admit everything else.

### `TestScopeFromBody_LargeBodyStreamsThroughUnbuffered`

The scope resolver must never buffer a body larger than its peek limit, and must still forward every byte the caller sent.

### `TestDirector_DoesNotBufferBody`

The director must not copy bodies into memory any more: its only reason to do so was a retry path that never applies to requests with bodies.

### `TestServiceProxy_OversizedBodyAnswers413`

The body ceiling is the gateway's, so the refusal must be the gateway's on EVERY proxy — not just the core one. An oversized chunked body to the auth or billing upstream previously answered 502, because only coreProxy had a custom error handler.

- `front := httptest.NewServer(router)`: A real server, not a ResponseRecorder: ReverseProxy needs a ResponseWriter that supports the full interface set, and chunked transfer-encoding only exists on the wire.
- `req.ContentLength = -1`: chunked: the eager Content-Length check cannot catch it

### `TestUpstreamErrorResponder_CancellationWritesNothing`

A client that hangs up has no connection left to write to, and must not be logged as an upstream fault.

### `TestScopeFromBody_PeekErrorRestoresConsumedPrefix`

If a body ceiling sits below the peek limit the peek read trips MaxBytesReader mid-way. Returning without restoring what was consumed forwards a TRUNCATED body upstream — the caller's request silently becomes a different request.

- `req.Body = http.MaxBytesReader(w, req.Body, 512)`: A ceiling well below both the payload and the peek limit.
- `forwarded, _ := io.ReadAll(req.Body)`: The prefix the peek consumed must still be at the front of the body.

### `TestNormalize_ClampsScopePeekToSmallestBodyCeiling`

Defence in depth: the peek should never be able to exceed a body ceiling in the first place.

### `TestBodyReadDeadline_PerClass`

A size ceiling bounds BYTES, not DURATION. Without a read deadline a client can drip a chunked body under the cap forever, holding a concurrency slot — slow-loris moved from the header phase to the body.

- `if got := cfg.bodyReadDeadline(classUpload); got <= cfg.bodyReadDeadline(classInference) {`: A large upload over a slow link legitimately takes longer.

### `TestBodyReadDeadline_DoesNotTouchWriteTimeout`

The deadline must bound the REQUEST only — bounding the response is what would truncate SSE, which is why the write deadline stays zero.

## caller_scope_headers_test.go

### `TestStripCallerScopeHeaders`

TestStripCallerScopeHeaders pins that caller-supplied scope attributions do not survive into a request forwarded under a delegation token.

The gateway already dropped X-API-Key and Cookie so core never sees a raw credential beside the delegation JWT, but it forwarded X-Tokevo-Team-ID and X-Tokevo-Organization-ID untouched. Nothing upstream authenticates those — the gateway never sets them — and core used to read both (handlers/usage/usage/limits.go), so a caller could nominate another tenant's usage subject and budget simply by setting a header. Core reads neither any more; the strip stays as defence in depth, because a direct cluster-internal caller bypasses the gateway and a future reader would be forgeable again the day it landed (the guard below is what catches that day).

- `if got := h.Get("Authorization"); got != "Bearer delegation-token" {`: The strip must be surgical: the delegation token and ordinary request headers are not scope attributions and must pass through.

### `TestCallerScopeHeadersCoverCoreReaders`

TestCallerScopeHeadersCoverCoreReaders reads CORE'S SOURCE and fails when it names an X-Tokevo-\*-ID header the gateway does not strip.

The first version of this test compared callerScopeHeaders against a map hand-copied into this same file. That is a self-consistency check wearing a drift guard's name: when core grows a new scope-header reader, both sides stay blind and CI stays green — the one situation the guard exists for.

So it walks core's tree instead. Gateway and core are separate Go modules, so this is a filesystem walk rather than an import, which means a wrong path would silently pass. It therefore FAILS LOUDLY when the tree is missing.

ZERO READERS IS THE EXPECTED RESULT NOW. Core's last two X-Tokevo-\*-ID reads (handlers/usage/usage/limits.go) were deleted along with this change, so "found nothing" is the healthy state rather than the rotted one — and that is exactly the state in which a guard keyed on "found at least one" would have to be weakened into silence. Instead the pattern proves ITSELF on the way in: a fixture containing each read shape this codebase has used must match, so a pattern that has stopped recognising a read fails here rather than reporting an empty, green scan.

- `pattern := regexp.MustCompile(`: Matches a READ of the header, not a write.

  The distinction matters: core's auth middleware SETS X-Tokevo-Authz-Organization-ID on the request from the authenticated principal. That is an output, not an input, and stripping every header core merely names would strip it too. A read is what makes a header caller-forgeable, so the guard looks for GetHeader(...) and Header.Get(...) — and for the helper wrapper this codebase used to read scope headers through (parseUintHeaderOrQuery), kept in the pattern so a revived helper is still seen.
- `for _, fixture := range []struct{ src, want string }{`: THE PATTERN'S OWN HEALTH CHECK. With no readers left in core, a pattern that silently stopped matching would be indistinguishable from a clean tree. So every read shape the guard claims to recognise is asserted against a fixture first; the walk below is only trusted once this passes.
- `` if pattern.MatchString(`c.Header("X-Tokevo-Authz-Organization-ID", id)`) { ``: And it must not mistake a WRITE for a read, or it would demand the gateway strip an output header core sets from the authenticated principal.
- `t.Logf("guard scanned core and found %d scope-header read(s): %v", len(found), keysOf(found))`: ZERO IS THE ANSWER THIS CHANGE EXPECTS, and it is a real zero rather than a rotted pattern because the fixtures above matched. Core no longer reads a scope header anywhere; a read that appears is either a regression or a new nomination channel, and either way the strip list below has to name it.

## capture_cap_test.go

### `TestIdentityResponseCaptureCap`

captureCap() decides which capture ceiling is minted. It rides only with the agent it belongs to, inherit is never minted, and a value the gateway cannot read fails closed to "off".

## config_test.go

### `TestNormalize_ZeroValueGetsSafeDefaults`

A Config literal must never mean "unlimited body, no timeout, no burst".

### `TestNormalize_WriteTimeoutStaysZero`

WriteTimeout is a deadline on the whole response: any non-zero default would truncate SSE streams and long generations.

### `TestLoadConfig_LegacyResponseHeaderTimeoutDrivesInference`

Splitting one global first-byte timeout into per-class ones must not turn the variable operators already tune into a no-op.

### `TestNormalize_ConcurrencyCeilingsDefault`

acquire() reads a zero ceiling as unlimited, so normalize must fill them.

### `TestNormalize_IsIdempotentAndProtectsListenerFields`

serve() reads ShutdownGrace and MaxHeaderBytes straight out of Config, so an explicit zero there disables the listener protections entirely. Run normalizes once up front; this pins that the normalized values are usable and that normalizing twice changes nothing.

### `TestNormalize_ClampsBreakerRatioAboveOne`

failures/total can never exceed 1, so a ratio above it is not stricter — it is a breaker that can never open.

### `TestStrictBool_UnrecognizedValueIsAConfigError`

The eighth instance of one defect class: a typo that reads as "false" hands the operator the opposite of their intent. For settings where false is the permissive answer, that must be an error, not a default.

### `TestBoolEnvDefault_TypoKeepsTheProtectiveValue`

A typo in a Disable\* source must keep the PROTECTION on, never turn it off.

- `t.Setenv("GATEWAY_SECURITY_HEADERS", "false")`: An explicit, well-formed "false" must still disable.

### `TestCheckedEnum_TypoIsAConfigError`

Each enum has a PERMISSIVE member as its default, so a typo used to silently select it: GATEWAY_RATELIMIT_MODE=enfore became "off".

### `TestLoadConfig_ComposeStyleLegacyTimeoutStillWins`

Splitting the global first-byte timeout must not defeat the legacy variable in the deployment that actually sets it.

### `TestNormalize_ReadTimeoutIsABackstop`

Per-class body deadlines only reach requests that get to the body middleware. CORS answers every OPTIONS first and health probes skip it, so a server-level backstop is what stops a slow drip holding a goroutine.

### `TestIntEnv_NegativeLimitFallsBackToTheDefault`

Atoi accepts a negative number happily, and every consumer of these settings treats "> 0" as enabled — the rate rules, the retry count, the in-flight ceilings. So GATEWAY_RL_ANON_IP_RPM=-60 did not produce a strange limit, it produced NO limit, on a service that started and looked configured. Zero keeps its documented "disabled" meaning; below it means nothing at all.

### `TestIntEnv_ZeroStillDisables`

Zero still means what it documents: off.

## cors_test.go

### `TestCORSMiddleware_CredentialedOrigins`

TestCORSMiddleware_CredentialedOrigins pins the fix that lets the cookie-based auth calls (preview-login / refresh-token / logout, which use fetch `credentials: "include"`) work cross-origin: a wildcard "\*" origin is rejected by browsers on credentialed requests, so for an allowed Origin the gateway must echo the Origin and set Access-Control-Allow-Credentials: true. Any other origin keeps the permissive non-credentialed wildcard.

- `wantCredentials string`: "" means header must be absent

### `TestCORSMiddleware_PreflightShortCircuits`

TestCORSMiddleware_PreflightShortCircuits ensures an OPTIONS preflight is answered 204 with the CORS headers present (so the browser proceeds to the real credentialed request).

## identity_refusal_test.go

### `TestIdentityRefusalsReachTheCallerUnchanged`

A refusal Auth expressed with a code reaches the caller unchanged on every surface, core and billing alike.

## key_class_test.go

### `identityStub`

identityStub serves /api/auth/identity with a fixed payload and counts how often the authorize gate was consulted, so a test can prove a refusal cost zero RBAC round-trips.

### `upstreamStub`

upstreamStub captures the delegated token core received and counts hits.

### `TestGatewayRefusesManagementKeyOnInferenceRoutes`

TestGatewayRefusesManagementKeyOnInferenceRoutes is the A2a acceptance gate: a management-class key must be refused on every inference route with a stable 403 shape, before the request costs an upstream hit or an authorize round-trip.

- `{http.MethodPost, "/api/core/chat/completions"},`: The /api/core prefix rewrite must not be a bypass.

### `TestGatewayAllowsInferenceKeyAndMintsAPIKeyID`

TestGatewayAllowsInferenceKeyAndMintsAPIKeyID proves the class gate does not touch the normal path, and that an API-key-authenticated request mints the canonical key id into the delegation JWT.

### `TestGatewayMintsNoAPIKeyIDForSessionCaller`

TestGatewayMintsNoAPIKeyIDForSessionCaller pins the negative half of the claim contract AND the gate's scoping: a bearer-session caller is never class-gated (a session credential has no class by construction), and it carries no key id — even when the identity payload wrongly reports one, since attributing a session request to somebody's key would misdirect future per-key spend accounting.

- `` ident := &identityStub{payload: `{"id":"23","email":"user@corp.test","auth_method":"jwt","api_key_id":"leak... ``: The payload lies on both fields: a stray api_key_id AND a stray class. Neither may affect a jwt principal.

### `TestGatewayRefusesAPIKeyWithNoClassOnInferenceRoute`

TestGatewayRefusesAPIKeyWithNoClassOnInferenceRoute is the rolling-deploy guard. An upgraded auth can never report an empty class for an API key — the schema makes the column NOT NULL and ValidateAPIKey always selects it — so an empty class on an api_key principal means the identity came from an auth instance that predates classes. Admitting it would let a management key minted by a NEW auth instance be laundered through an OLD one onto an inference route, so it must fail closed.

- `if !strings.Contains(body, keyClassUnverifiedCode) {`: A distinct code: the class was INDETERMINATE, not proven-management.
- `req, err = http.NewRequest(http.MethodGet, gateway.URL+"/v1/models", nil)`: The same unclassed key is still fine on an UNCLASSED route: the gate is per-route, so version skew degrades inference only, not the whole API.

### `TestGatewayAllowsManagementKeyOnUnclassifiedRoute`

TestGatewayAllowsManagementKeyOnUnclassifiedRoute: the gate is narrow. A route with no declared class admits every class — the billing surfaces' own class policy is a later PR and must not be pre-empted here.

### `TestEnforceKeyClassUnknownClassFailsClosed`

TestEnforceKeyClassUnknownClassFailsClosed: an unrecognized class value (a future auth emitting a third class, or a corrupted payload) must not gain inference access.

## mcp_test.go

### `TestMCPTokenProxyReplacesSpoofedClientAddresses`

- `authRouter := gin.New()`: Use auth's production Gin defaults: it trusts the private gateway hop.

### `TestMCPGatewayPinsGrantAndChecksEmailWhenSent`

A person's OAuth grant: the email header is optional (a standard MCP client sends none) but one that is sent must name the grant's account. The fake auth below never checks the email, so the gateway's own check is what refuses the spoof.

- `for _, email := range []string{"", "   ", "spoofed@example.test", "owner@example.test"} {`: "" sends no header at all; "   " sends a present blank one, an assertion that cannot match.

### `TestMCPGatewayServiceTokenActsForAnAgent`

- `if recorder := send("/v1/mcp", "owner@example.test"); recorder.Code != 502 || coreHits != 1 {`: A caller naming a member must get that member back from auth; an agent identity answered for a named member fails closed.

### `TestMCPGatewayOrganizationTokenActsForTheOrganization`

An organization's service token acts as the organization's MCP principal, or for the member its caller names; any other shape fails closed.

- `if recorder := send("/v1/mcp", "ana@example.test"); recorder.Code != 502 || coreHits != 1 {`: An organization identity answered for a named member fails closed.
- `identity = identityResponse{ID: "7", Subject: "user-ana", Email: "ana@example.test", EmailVerified: true, A...`: Acting for the member the caller names.
- `identity = identityResponse{ID: "88", Subject: "organization:42", AuthMethod: insightsaccess.AuthMethodServ...`: A malformed label is dropped, not fatal.

### `TestMCPGatewayServiceTokenAliasAndMemberRefusal`

- `refuse = true`: A person auth does not know is a refusal about them, not the token: mirrored as 403 member_not_found, never a 401 that sends an MCP client back through login.

### `TestMCPGatewayServiceTokenActsByDelegation`

TestMCPGatewayServiceTokenActsByDelegation: an application's token names a member by account id (ActForHeader); auth must answer a grant for exactly that account under a recorded delegation, and the header reaches core.

- `identity = delegatedIdentity()`: A delegated grant answering an email request, or both headers at once.

### `TestMCPGatewayMirrorsDelegationRefusals`

TestMCPGatewayMirrorsDelegationRefusals: auth's refusals about the actor of an application's token are about the request or the member's consent, not the token, so they reach the caller with their status and code.

- `request.Header.Set(insightsaccess.ActForHeader, "usr_"+strings.Repeat("a", 32))`: A public account identifier, deliberately low-entropy rather than a credential-shaped fixture.

## merge_regression_test.go

### `TestCORSExposesTrafficAndExecutionHeaders`

- `allowed := map[string]bool{}`: Matched as whole list entries: a substring check would let "X-Tokevo-Tag" stand in for its unprefixed alias.

## metrics_test.go

### `TestObserveRequests_PanicDoesNotLeakInflight`

gin's Recovery sits OUTSIDE this middleware, so a panic unwinds past it before Recovery catches it. Anything after c.Next() never runs, and the in-flight gauge — which only ever goes up — leaks permanently.

### `TestObserveRequests_ClientAbortIsNotA500`

ReverseProxy panics with http.ErrAbortHandler when a client hangs up mid-stream. Recording that as 500 would put every abandoned generation into the error rate an alert watches.

- `ctx, cancel := context.WithCancel(context.Background())`: The caller is gone: net/http cancels the request context when the peer disconnects, and that is the only evidence the panic value itself cannot carry.

### `TestObserveRequests_UpstreamTruncationIsNot499`

The same panic value also means "the UPSTREAM reset and truncated a response the client was still reading". Filing that as 499 hides a genuine server-side failure behind a code that means the opposite — the 499 mapping pointed the wrong way.

- `w := httptest.NewRecorder()`: No cancellation: the client is still on the other end of the socket.

## notfound_limit_test.go

### `TestNotFoundBudgetObservesWithoutRefusing`

Observe (the default): a key that keeps getting 404s drains its bucket and is counted as would_block, but nothing is refused, and a 2xx never charges.

- `now = now.Add(time.Minute)`: The bucket refills at the configured rate.

### `TestNotFoundBudgetEnforceRefusesWith429`

- `other := notFoundKey`: Another key is unaffected.

### `TestRequestOutcomeLabelsAreBounded`

- `gin.SetMode(gin.TestMode)`: The outcome series is observed beside the unchanged class-only series.

## otlp_ingest_path_test.go

### `TestIsOTLPIngestPath`

TestIsOTLPIngestPath pins the bypass surface: only the task-scoped and user-scoped OTLP exporter endpoints qualify, and only on POST. Everything else (different method, similar-looking paths, partial matches) must still go through the normal identity-resolution path so we don't accidentally widen the unauthenticated surface.

## ratelimit_test.go

### `TestRateLimiter_SaturatedMapFailsOpenByDefault`

The default: a full bucket map must not start refusing traffic, because a memory bound that turns into an outage is worse than the unbounded map it replaced.

### `TestRateLimiter_SaturatedMapHonorsFailClosed`

...but GATEWAY_RATELIMIT_FAIL_MODE=closed must actually bind. A setting that is documented, plumbed through Config and never read is indistinguishable from one that does not work.

### `TestRateLimitMode_ZeroValueIsInactive`

The zero value of Config must not half-enable the limiter.

### `edgeRouter`

- `r.GET("/unauthorized", func(c *gin.Context) {`: Mark it the way the real handlers do: a REJECTED credential, not a dependency failure that merely surfaced as 401.

### `TestEdgeRateLimit_AnonymousIPIsLimited`

- `if w.Header().Get("X-RateLimit-Limit") != "" {`: core owns X-RateLimit-\* for usage budgets; the edge must not collide.

### `TestEdgeRateLimit_CredentialedTrafficSkipsAnonBucket`

A credentialed caller is governed by the principal dimensions, not by the anonymous IP bucket — otherwise one tenant behind a NAT throttles another.

### `TestEdgeRateLimit_AuthFailureGate`

The brute-force gate charges a token per FAILURE, so valid traffic is never throttled by it, and a run of 401s eventually closes the door.

- `budget := authFailBurst(cfg.RLAuthFailIPRPM)`: The budget is the bucket's CAPACITY — authFailBurst, not the RPM. The two used to be the same number; separating them is what keeps a NAT's concurrency off an abuse threshold.

### `TestEdgeRateLimit_AuthProxyRejectionChargesTheGate`

The auth mounts are served by a plain proxy that resolves no identity, so nothing there calls markCredentialRejected — leaving the most direct credential-checking endpoints in the system as the ones the brute-force gate did not cover. A 401 that AUTH wrote is auth's own verdict on the credential, and safe to charge.

- `r.POST("/*path", func(c *gin.Context) { c.Status(http.StatusUnauthorized) })`: What the plain auth proxy does: relay auth's status, mark nothing.

### `TestPrincipalRules_BillingMutationOnly`

Billing mutations get their own bucket; billing READS do not, so the credential that spent the credits can still read the balance.

### `TestRateLimiter_SweepPreservesDepletedBucket`

Eviction must never hand a depleted key a fresh burst. A limiter that can be reset by going quiet for the sweep interval is not a limiter.

- `rule := rateRule{Dimension: "test", RPM: 6, Burst: 600}`: Burst far larger than the per-second refill, so idling for the sweep interval does NOT refill the bucket.

### `TestRateLimiter_SweepEvictsRefilledBucket`

A bucket that would have refilled anyway is still reclaimed — dropping it is observably identical to keeping it.

### `TestPrincipalRules_UnidentifiedAPIKeyGetsTheStrictestRule`

An API key whose id auth did not supply must not fall through to the looser SESSION limit — that inverts the privilege the key classes exist to express, handing a management key the bigger allowance.

- `id := identityResponse{AuthMethod: "api_key", ID: "principal-1", OrganizationID: 4}`: no APIKeyID, no KeyClass

### `TestPrincipalRules_SessionUnaffected`

A session principal is still a session principal.

### `TestEdgeRateLimit_PublicRouteWithJunkCredentialIsStillMetered`

The credential header is UNVERIFIED at the edge pass, so it must not buy an exemption from the IP bucket on a route whose principal pass never runs. A public billing webhook with a junk Authorization header was charged to no limiter at all.

### `TestEdgeRateLimit_CredentialedPrivateRouteStillExempt`

A caller on an authenticated route is still governed by the principal pass, so it keeps its exemption.

### `TestIngestRateLimit_RotatingKeysCannotEvadeTheLimit`

The OTLP key is unverified, so rotating it must not mint a fresh burst. A stable IP dimension has to carry the floor.

### `TestEdgeRateLimit_AuthOutageDoesNotChargeTheBruteForceBucket`

An auth OUTAGE must not burn the shared brute-force bucket. Before this, identity failures that were our problem surfaced as 401 and charged the IP, so a few minutes of auth being down kept answering 429 to an entire NAT after auth recovered.

- `r.GET("/x", func(c *gin.Context) { c.Status(http.StatusUnauthorized) })`: A 401 that is NOT a credential rejection — the shape an auth outage used to produce.

### `TestPrincipalPassCharges_DirectAuthMountsAreMetered`

Direct auth-proxy mounts never reach the principal pass, so an unverified header must not exempt them from the edge bucket.

### `TestPrincipalRateLimit_ChargedBeforeTheClassGate`

A valid but wrong-class key is rejected 403 by the class gate — which is neither a credential rejection (so the brute-force gate ignores it) nor a principal charge. Metering has to happen first, or such a key drives unlimited identity lookups against auth for free.

- `identity := identityResponse{`: A management-class key aimed at an inference route: the class gate will refuse it, but it must be charged on the way.

### `rateEventCount`

rateEventCount reads one rate-limit outcome counter.

### `TestEdgeRateLimit_ConcurrentGuessesCannotOutrunTheBucket`

Checking the brute-force bucket without charging it bounds the RATE of failed credential attempts but not their CONCURRENCY: tokens were only taken after a 401 had been written, so every request in a parallel burst read the same full bucket before any of them had been answered. An attacker could put as many guesses in flight as the global in-flight ceiling allows — 2000 by default — against a limit of 20 per minute, each one costing Auth a full identity lookup.

- `capacity := authFailBurst(cfg.RLAuthFailIPRPM)`: The gate's CAPACITY, not its rate: authFailBurstFloor keeps a NAT's legitimate concurrency from hitting an abuse threshold, so the bound a guesser meets is that floor.
- `for i := 0; i < capacity; i++ {`: Fill the bucket with guesses that reach the handler and stay there.
- `if got := call(); got != http.StatusTooManyRequests {`: One more, while they are all still in flight, must not reach Auth.

### `TestEdgeRateLimit_ValidCredentialsAreNeverChargedTheBruteForceBucket`

...and the refund keeps the property the check-only shape was written for: a caller with valid credentials is never throttled here, however much traffic it sends.

- `markCredentialAccepted(c)`: What the real handlers do the moment Auth verifies the credential.

### `TestEdgeRateLimit_IngestDoesNotReserveBruteForceCapacity`

OTLP ingest carries an X-API-Key that CORE validates, answering 200 even on a bad key so exporters do not retry-storm. It can never be a credential rejection, so reserving brute-force capacity for it would only let a burst of telemetry throttle real logins.

### `TestIngestRateLimit_ObserveModeRecordsBothDimensions`

Observe mode exists to size a limit before enforcing it, so it has to evaluate every dimension. `return !refuse(...)` on the IP breach looked equivalent and was not: refuse returns false when nothing is enforced, so the early return skipped the key check and omitted every ingest_key would_block precisely when both dimensions were breached.

### `TestEdgeRateLimit_ConcurrentValidCredentialsAreNotThrottled`

The reservation must not turn a 20-per-minute abuse threshold into a 20-request concurrency ceiling for one NAT. A customer's office, or a burst of inference keys sharing an egress IP, is one source — and its concurrency was capped below the 60-request burst the inference key rule itself grants.

- `markCredentialAccepted(c)`: Auth answers, and the gateway hands the token straight back — but the request itself runs on, as a generation does for minutes.
- `const concurrent = 40`: Comfortably above the configured rate and above the inference burst.
- `time.Sleep(50 * time.Millisecond)`: Let them pile up before any of them can finish.

### `TestEdgeRateLimit_RefusalElsewhereDoesNotDrainTheBruteForceGate`

A reservation abandoned on an early return is never given back. A credential-bearing request that met an exhausted anonymous bucket was refused 429 \*and\* kept its brute-force token — so repeating a refusal that validated no credential at all drained the gate and eventually locked out the valid traffic behind that NAT.

- `refusals := 0`: A public route on a SERVICE proxy: edge-metered, so the tiny anonymous bucket refuses everything after the first.
- `if got := call("/v1/chat/completions"); got != http.StatusOK {`: None of those refusals judged a credential, so the brute-force budget must be untouched — a private route is exempt from the anonymous bucket and governed only by the gate.

### `TestPrincipalPassCharges_MatchesWhereTheMountActuallyCharges`

coreProxy.handler does NOT return early on a public route: it resolves whatever credential the request carries and runs the principal pass. Saying otherwise charged those requests twice — once to the shared anonymous IP bucket and again to the caller's key and organization — so a client that attaches its API key globally burned inference quota polling /v1/version, and was throttled by strangers behind the same NAT while doing it.

### `TestEdgeRateLimit_CredentialedPublicCoreRouteIsNotDoubleCharged`

...and end to end: a credentialed public core request is not also charged to the anonymous bucket it shares with everyone behind its NAT.

- `anon := func() int {`: The exemption still needs a credential: anonymous callers keep the bucket.

### `TestEdgeRateLimit_CredentialRouteRefusalIsUncacheable`

- `w = request("/v1/models")`: The edge policy must not change for ordinary routes.

## realtime_test.go

### `TestLiftRealtimeToken`

- `r := httptest.NewRequest(http.MethodGet, "/v1/realtime?model=m", nil)`: A browser WebSocket: the token rides in the subprotocols and is removed from them, leaving `realtime` for core to echo.
- `r = httptest.NewRequest(http.MethodPost, "/v1/realtime/calls", nil)`: A browser WebRTC offer: the token is the bearer.
- `r = httptest.NewRequest(http.MethodGet, "/v1/realtime", nil)`: A long-lived key in a browser-visible subprotocol is refused.
- `r = httptest.NewRequest(http.MethodGet, "/v1/realtime", nil)`: An ordinary API-key request carries no token.

### `TestRealtimeTokenIdentityFeedsThePrincipalLimits`

A tkrt_ token's principal is rate-limited as the credential that minted it: an API key's token lands on that key's bucket and class rule.

## resilience_test.go

### `roundTripErr`

roundTripErr performs the round trip and closes any response body: the callers only assert on the error.

### `TestResilientTransport_NeverRetriesPost`

The rule that must never regress: a retried inference POST is a second generation, a second provider charge and a second settlement.

### `TestResilientTransport_ClientCancellationDoesNotTripBreaker`

A client hanging up is not an upstream fault; counting it would let a burst of cancellations trip the circuit for everybody else.

### `admits`

admits asks whether the breaker would admit a request and discards any probe permit. Tests that must DECIDE a half-open trial call allow directly and keep the permit — that is the point of the permit.

### `TestCircuitBreaker_OpensThenRecovers`

- `now = now.Add(5 * time.Second)`: Still inside the open window.
- `now = now.Add(6 * time.Second)`: Past the window: one probe is admitted, and a success closes it.

### `TestCircuitBreaker_SustainedFailureRatioOpens`

- `for i := 0; i < 50; i++ {`: 80% failures. Asserted explicitly so the ratio direction cannot silently flip: a breaker wired to the success rate would stay closed here and never protect anything.

### `TestUpstreamErrorStatus`

Every transport failure used to become a flat 502, which tells a client to give up on a condition that clears itself in seconds.

### `TestConcurrencyLimiter_InferenceSubPool`

Inference holds connections for minutes; its own pool is what stops a burst of generations from starving the control plane.

### `TestConcurrencyLimiter_ShedInferenceReleasesGlobalSlot`

A shed inference request must not leak a global slot.

### `TestLimitConcurrency_Returns503`

- `l := newConcurrencyLimiter(Config{MaxInflight: 1})`: MaxInflight -1 behaves as "no limit"; assert the shed path directly.

### `TestCircuitBreaker_HalfOpenAdmitsOneProbe`

Half-open means ONE trial request. Admitting every concurrent caller throws the whole backlog at an upstream that just proved it was unwell.

### `TestCircuitBreaker_FailedProbeReleasesSlot`

A failed probe re-opens and must not leave the probe slot taken, or the breaker can never retry.

- `b.record(false, permit)`: probe failed -> re-open

### `TestClassifyUpstreamError_MaxBytes`

An oversized chunked body fails when the TRANSPORT reads it, so it has to be classified as 413 — not as a generic upstream fault, which reported the same request as 502 when chunked and 413 when it declared its length.

### `TestResilientTransport_CancelledProbeReleasesTheSlot`

A cancelled probe holds the single half-open slot unless it is explicitly abandoned — and a held slot means the breaker never probes again, so every later request is refused by a circuit that can no longer recover.

- `now = now.Add(cfg.BreakerOpenFor + time.Second)`: Past the window the probe is admitted, then the client hangs up.

### `TestResilientTransport_BodyLimitDoesNotTripBreaker`

The gateway's OWN body ceiling must never move the breaker. Counting it hands any client a trivial denial of service: enough oversized bodies to meet the floor and ratio open the circuit, and every other tenant starts getting 503 — while each offending request is itself answered 413.

### `TestResilientTransport_BodyLimitProbeReleasesSlot`

...and the same failure on the half-open probe must release the slot.

### `TestCircuitBreaker_StaleVerdictCannotDecideAnotherRequestsProbe`

Half-open admits ONE trial, and only that trial may decide it.

A request admitted while the breaker was still closed — a streaming generation outlives an openFor window easily — can finish long after the circuit opened and a different request became the probe. Asking only whether the breaker is half-open NOW let that stale verdict close the circuit and release the whole backlog onto an upstream the real probe has not answered for yet, or re-open a circuit that was recovering.

- `ok, stale := b.allow()`: A long request admitted while the breaker was closed.
- `b.record(false, noProbe)`: It is still in flight when the upstream fails and the circuit opens.
- `now = now.Add(2 * time.Second)`: The open window elapses and somebody else becomes the trial.
- `b.record(true, stale)`: Now the stale request finally finishes.
- `b.record(true, permit)`: The trial's own verdict still decides it.

### `TestProxyErrorHandlers_ClientCancellationIsNotRecordedAs200`

A caller that hangs up before the upstream sends headers gets no body — there is no connection left to write to — but the status still has to be recorded. Returning silently left gin's writer at its default 200, so every abandoned generation was filed as successful traffic in the series an availability alert reads.

- `t.Run("upstream failure is unaffected", func(t *testing.T) {`: A real upstream failure keeps its own status; 499 is not a catch-all.

### `TestResilientTransport_UnhealthyStatusOpensTheBreaker`

A reachable upstream is not a healthy one. Seeing only TRANSPORT failures left a core answering 503 to everything with a permanently closed circuit — and a half-open probe that came back 503 counted as a success and released the whole backlog onto it.

- `if errors.Is(err, errBreakerOpen) {`: Once the circuit opens the breaker refuses, which is the point.
- `if resp.StatusCode != http.StatusServiceUnavailable {`: The response is never converted; the caller still sees the upstream.

### `TestResilientTransport_UnhealthyProbeDoesNotCloseTheBreaker`

A half-open probe that comes back 503 must RE-open, not close.

### `TestResilientTransport_ApplicationErrorDoesNotOpenTheBreaker`

500 is deliberately NOT a breaker failure: core returns it for application faults belonging to one endpoint or one malformed input, and a single buggy handler must not open the circuit for every other tenant — the same shape as the body-limit defect.

### `TestResilientTransport_LastFailureLeavesTheProbeFree`

A request admitted while the circuit was closed can fail long after it opened. It makes no further attempt, so it must not take the half-open trial: nobody would ever record it and the circuit would refuse every request until the gateway restarts.

- `b.record(false, noProbe)`: somebody else opens the circuit

## response_header_timeout_test.go

### `TestResponseHeaderTimeout`

Pins the core-proxy first-byte timeout: the 30s hardcode 502'd every non-streaming LLM generation longer than 30s ("timeout awaiting response headers"), cascading a canceled provider call into core mid-generation.

## route_class_test.go

### `TestClassForRequest_IngestWinsOverTableMatch`

The ingest check must precede the table lookup: those paths never reach the policy table, so a lookup would classify them by whatever prefix happened to match and hand them a control-plane body cap.

### `TestUpstreamTimeout_PerClass`

The generous first-byte ceiling exists for generations; every other class must get a timeout proportional to its work.

### `TestRoutePolicyOrdering_BillingRowsUnchanged`

Adding Class must not perturb the matcher: the /v1/billing rows tie on prefix length and are resolved by source order, so a comparator change would silently make every billing GET require org.billing.manage.

### `TestClassForRequest_MediaAndFilesAreUploads`

The 256 MiB upload ceiling is only reachable if something actually resolves to classUpload. Before these rows existed, media and files fell through to the NoRoute proxy, classified as control plane, and uploads between 10 MiB and 256 MiB were refused while the documented setting sat inert.

### `TestMediaPolicy_MirrorsCoreManifest`

- `if p.Permission != "" {`: Core registers these AuthzAuthOnly + ScopeNone; the gateway row must say the same thing and add no authorization of its own (R11).

### `TestMediaRows_DoNotShadowInference`

Adding the media rows must not make an upload body cap apply to the inference dialects or vice versa.

## route_policies_billing_class_test.go

### `TestBillingMutationsDeclareManagementKeyClass`

TestBillingMutationsDeclareManagementKeyClass pins the table: every non-read method under /v1/billing resolves to the org.billing.manage catch-all AND declares KeyClassManagement, while GET/HEAD keep org.billing.view with no class, and the two public legs stay public with no class. Prefix-matched, so routes another PR adds under /v1/billing/… need no table change — the deposits/receipt and config paths below are exactly such routes.

- `{"PURGE", "/v1/billing/credits", "org.billing.manage", contract.KeyClassManagement, false},`: An unforeseen method falls through to the STRICTER row.

### `classedAuthStub`

classedAuthStub serves /api/auth/identity with a fixed payload and answers /api/auth/authorize the way auth does for a billing route — allowed, with the org and snapshot the decision was evaluated against — while counting authorize hits so a refusal can be shown to cost zero RBAC round-trips.

### `TestGatewayRefusesInferenceKeyOnBillingMutations`

TestGatewayRefusesInferenceKeyOnBillingMutations drives the class gate end to end: an inference-class API key POSTing to /v1/billing is refused with 403 and a stable code before any RBAC or upstream call, while the same key may still GET the balance, a management key may POST, and a session caller is never class-gated.

## route_policies_byok_test.go

### `TestBYOKPoliciesRequireTheTypedPermissionAndAManagementKey`

Bring your own key: provider keys are third-party secrets, so every route that touches them needs org.providers.manage AND a management-class credential — an inference API key can never list, test, rotate or delete one. Prices use org.models.manage under the same class gate.

- `if p, ok := matchRoutePolicy("GET", "/v1/me/org-provider-models"); !ok || p.Permission != "" || p.Public {`: The member read needs no permission — only authentication.
- `if p, _ := matchRoutePolicy("PUT", "/v1/admin/organizations/7/byok"); p.Permission != "admin.workspace.mana...`: The platform console rides the platform-scoped admin rows.

## route_policies_capture_self_test.go

### `TestCaptureSelfRoutesArePinnedAndManagementOnly`

TestCaptureSelfRoutesArePinnedAndManagementOnly — a member's own captured data (/v1/me/captures/\*) needs no permission, because the subject is the caller, but the organization must be the caller's own (STATIC: a query or body organization_id never chooses it) and the key class management: an inference key never reads captured prompts. The organization-wide capture routes stay org.admin.

## route_policies_generation_test.go

### `TestGenerationReadsAreAuthedOrgScopedAndUnpermissioned`

TestGenerationReadsAreAuthedOrgScopedAndUnpermissioned pins the C3a parity surface's perimeter.

Three properties, and each is a decision somebody could plausibly "fix" the wrong way later:

1. NOT PUBLIC. These endpoints publish a customer charge. An entry that lost its identity requirement would expose one organization's money to an unauthenticated caller.
2. NO PERMISSION, DELIBERATELY. Parity means the credential that MADE a generation can look it up — a client reads `execution_id` off the response it just received — and an inference API key's delegation does not carry `org.billing.view`. Adding it here would make the endpoint unreachable from the only credential with a reason to call it. What keeps that safe is (3) plus core's WHERE clause; the charge itself was already in the `usage.cost` that same credential received (AT-30).
3. ORG SCOPE PINNED. The gateway must forward these with the caller's organization resolved, because core's repository filters on it.

The paths are EXACT rather than a prefix on purpose. A `/v1/generation` prefix entry would also match a future `/v1/generations/{id}/anything` that nobody has reviewed.

### `TestGenerationEntriesDoNotSwallowNeighbouringPaths`

TestGenerationEntriesDoNotSwallowNeighbouringPaths guards the exact-vs-prefix choice: a prefix entry would quietly cover paths nobody reviewed.

### `TestGenerationWritesAreNotCoveredByTheGenerationEntries`

TestGenerationWritesAreNotCoveredByTheGenerationEntries — the entries are GET-only, so a future POST cannot inherit their unpermissioned policy by accident.

## route_policies_guard_test.go

### `TestRoutePolicyInvariants`

TestRoutePolicyInvariants pins the structural rules a policy entry must satisfy. The table is hand-maintained; these invariants are what stop a careless addition from silently weakening the perimeter.

- `if strings.HasPrefix(name, "/v1/admin") {`: Admin surfaces must never be public and must carry an explicit permission — an empty permission would silently downgrade them to auth-only.
- `if strings.HasPrefix(name, "/v1/internal/") && (!p.PurposeBased || p.Public) {`: Internal surfaces are purpose-based (delegation JWT), never public.
- `if p.Permission != "" && p.ScopeKind == "" {`: Permission-gated routes must declare how their scope resolves.
- `if p.KeyClass != contract.KeyClassUnset && p.Public {`: A key-class gate is meaningless on a route the gateway forwards without resolving identity — there is no credential to classify.
- `switch p.KeyClass {`: Only the classes the auth CHECK constraint admits may appear.

### `TestInferenceRoutesDeclareKeyClass`

TestInferenceRoutesDeclareKeyClass pins the class gate to the billable surfaces. If a dialect prefix stops resolving to KeyClassInference — a reordered table, a renamed prefix, a dropped entry — a management key silently regains the ability to spend credits, so this fails loudly.

- `for _, tc := range []struct{ method, path string }{`: Control-plane READS stay unclassified — including the /v1/billing GET/HEAD rows, so the credential that spent the credits can read the balance. Refusing inference-class keys on admin routes is a deliberate later decision, and asserting it here would let it drift in silently.

### `TestRoutePolicyCoverage`

TestRoutePolicyCoverage pins the category every security-relevant route family resolves to, end to end through matchRoutePolicy (ordering and specificity included). A refactor that reorders or drops an entry fails here, not in production.

- `{http.MethodGet, "/v1/auth-config", true, false, ""},`: Public webhook + probe surfaces.
- `{http.MethodGet, "/v1/status", true, false, ""},`: Deployment status: the redacted summary is public, the full view carries the platform-settings capability.
- `{http.MethodPost, "/v1/auth/oidc/token", true, false, ""},`: PKCE token exchange proxy: public, and must stay public — the caller is mid-login and holds no bearer yet.
- `{http.MethodGet, "/v1/me/identity", false, false, ""},`: Caller-self reads: auth-only (no permission, not public).
- `{http.MethodGet, "/v1/internal/principals/1/access-snapshot", false, true, ""},`: Internal: purpose-based delegation.
- `{http.MethodGet, "/v1/admin/rbac/roles", false, false, "org.admin"},`: Admin: permission-gated, most-specific prefix wins.
- `{http.MethodGet, "/v1/admin/whatever-new", false, false, "admin.workspace.manage"},`: Admin fallback: anything else under /v1/admin needs workspace admin.

## route_policies_guardrails_test.go

### `TestGuardrailRoutesNeedOrgAdmin`

TestGuardrailRoutesNeedOrgAdmin — an organization's guardrails decide what screens its traffic, so they take org.admin and a management-class key: an inference key cannot loosen the policy that applies to it. The platform side (counts only and the enforcement switch) stays on admin.workspace.manage.

## route_policies_mcp_test.go

### `TestMCPRegistrationRouteIsPublic`

MCP dynamic client registration is reachable with no credential: a client registers before it holds one. The rest of /auth/mcp is unchanged.

## route_policies_people_test.go

### `TestPeopleDirectoryReadDoesNotGrantManagement`

- `{http.MethodGet, "/v1/admin/active-org/members/suspended", "org.admin"},`: Who is suspended is not a directory read: the listing core's roster hides falls through to the org.admin prefix.
- `{http.MethodPost, "/v1/admin/active-org/members/5/disable", "org.admin"},`: People settings: disable / re-enable are member writes.
- `{http.MethodGet, "/v1/admin/active-org/teams/42/delete-impact", "org.members.view"},`: Structure: reads are directory reads, writes are management.

## route_policies_platform_people_test.go

### `TestPlatformPeopleFilterReadsArePlatformScoped`

The platform console's People filters add two reads. Both are platform-scope and ride existing prefix rows on purpose:

- GET /v1/admin/organizations/:id/teams uses the /v1/admin/organizations row (admin.workspace.manage), the same gate as the rest of the :id family — team NAMES of one organization, never its roster or usage;
- GET /v1/admin/directory/platform-roles uses the /v1/admin/directory row (admin.users.manage), the gate the People list itself carries.

Neither may fall to an org-scoped row: the console reaches them with no active organization, and platform standing must not stand in for org.admin.

## route_policies_test.go

### `TestMatchRoutePolicy`

- `{"admin models is platform-scoped", http.MethodGet, "/v1/admin/models", contract.ServiceCore, "admin.models...`: Providers/provider-models/model-catalogs are platform-wide, admin-only surfaces (the schema's per-org scoping never shipped).
- `{"active-org usage-limits policies", http.MethodPost, "/v1/admin/active-org/usage-limits/policies", contrac...`: Usage-limit delegation rides the dedicated org.usage_limits.manage permission; the longer prefix must win over /v1/admin/active-org.
- `{"active-org usage analytics summary", http.MethodGet, "/v1/admin/active-org/usage/analytics/summary", cont...`: The A10 analytics family mounts under the same prefix and must resolve to the same org-scoped permission by specificity, not authorship order (entries are sorted on init). No separate gateway entry needed.
- `{"team usage limits is auth-only at gateway", http.MethodGet, "/v1/usage/teams/7/limits/policies", contract...`: Team usage routes are still AUTH-ONLY at the gateway — core's RequireTeamPermission(team.usage_limits.manage) / roster check enforces — but they are no longer UNMATCHED. The /v1/usage row covers the whole prefix with no permission and a STATIC org scope, and the difference between "no entry" and "an entry with no permission" is the point of adding it: an unmatched route keeps the REQUEST-DERIVED scope, which is read from the query string and body.
- `{"active-org members is org-scoped", http.MethodGet, "/v1/admin/active-org/members", contract.ServiceCore, ...`: Organization Admin member/settings management is org-scoped on org.admin.
- `{"platform settings list", http.MethodGet, "/v1/admin/config", contract.ServiceCore, "admin.settings.manage...`: Platform settings carry the typed admin.settings.manage permission (its enforcement site). The exact row covers the collection, the slash-terminated prefix covers children, and an unrelated sibling like /v1/admin/configuration must fall through to the /v1/admin workspace catch-all rather than be captured by a raw prefix.
- `{"singleton organization members stays platform", http.MethodGet, "/v1/admin/organization/members", contrac...`: The singleton /organization/\* (platform People page) and plural /organizations stay platform-scoped — the new /active-org prefix must not capture them.

## route_policies_usage_reports_test.go

### `TestUsageReportRoutesNeedOrgAdmin`

TestUsageReportRoutesNeedOrgAdmin — monthly usage reports name every member's spend and, with Insights on, their sessions, so they take org.admin and a management-class key. Prefix matching is raw HasPrefix: without the /usage-report row, /v1/admin/active-org/usage-reports would match the /v1/admin/active-org/usage row and admit a billing administrator, whose role carries org.usage_limits.manage but not org.admin.

- `policy, ok := matchRoutePolicy(http.MethodGet, "/v1/admin/active-org/usage/analytics/summary")`: The usage analytics family keeps its own permission.

## route_policies_usage_test.go

The caller-facing usage rows (AGENTS.md R11).

\# What was wrong

The caller-facing usage surface had NO entry in gatewayRoutePolicies. An unmatched route leaves `policy.ScopeKind` empty, and gatewayAuthorizationRequest then keeps the scope exactly as resolveRequestScope guessed it — from the query string and the body. So `?organization_id=<victim>` decided the scope the authorization check was made against and, for a caller whose identity resolved no organization of its own, became the OrganizationID minted into the delegation token, which is what core's orgscope filters trust unconditionally.

The missing entry is what left a query parameter as the only gate on `GET /v1/usage/limits/current`.

\# What the rows must and must not say

They must pin the scope STATIC, because that is the mechanism that strips the nomination. They must NOT carry a permission: these are a caller's own figures, an inference API key's delegation carries no usage permission, and the org-admin and platform levels live behind their own gates on /v1/admin/active-org/usage\* and /v1/admin/analytics. And they must not outrank those longer, permissioned prefixes.

### `callerUsagePaths`

callerUsagePaths is one path per route usage/route.go registers.

It is enumerated rather than sampled deliberately: the rows are per-subtree prefixes, not one blanket `/v1/usage`, because a PLATFORM surface (admin_route.go, AuthzInternalEmail + ScopePlatform) is interleaved at the same paths and the two cannot share a policy. That design has one cost — a NEW caller subtree needs its own row — and this list is where the cost gets paid: add the route here and the missing row fails loudly instead of silently falling back to a caller-nominated scope.

### `TestCallerUsageRoutesAreOrgScopedAndUnpermissioned`

TestCallerUsageRoutesAreOrgScopedAndUnpermissioned pins the rows' shape over every caller-facing route.

### `TestCallerUsageRoutesStripANominatedOrganization`

TestCallerUsageRoutesStripANominatedOrganization is the behavioural half, and it is the assertion that would have caught C2 at the gateway.

A scope carrying a foreign organization — which is what resolveRequestScope produces from `?organization_id=99` — must not survive into the authorization request, in ANY of its three fields. Scope.ID alone is not enough: auth's org-admin gate binds to req.OrganizationID whenever it is non-zero and only falls back to the caller's active org when it is zero.

### `TestInsightsRoutesNeedOrgAdmin`

TestUsageRowsDoNotOutrankTheAdminUsagePrefixes — the table is sorted longest-prefix-first, so /v1/admin/active-org/usage and /v1/admin/analytics keep their permission gates. A regression here would silently downgrade an org-admin surface to auth-only. Insights reads (sessions, timelines, summaries, the digest, the heat map, the members table) need org.admin; every other org analytics read keeps the usage permission, so a billing administrator still sees spend.

### `platformUsagePaths`

platformUsagePaths is one path per route admin_route.go's `usageGroup` registers — the platform aggregates that live at `/v1/usage` beside the caller surface, declared AuthzInternalEmail + ScopePlatform + ScopeStatic in core.

Enumerated for the same reason callerUsagePaths is: a new platform aggregate needs its own row (or to land under an existing prefix), and this list is where a missing one fails loudly instead of leaving the route unmatched — an unmatched route keeps whatever scope resolveRequestScope guessed from the query string, which is the C2 hole.

### `TestPlatformUsageRowsMirrorCoresManifest`

TestPlatformUsageRowsMirrorCoresManifest.

The platform aggregates (admin_route.go) live at these same `/v1/usage` paths under RequireInternalEmail and declare ScopePlatform. The rows for them must say what core says — platform scope, pinned static, and NO permission: an internal-email gate is not an RBAC permission, so a row carrying one would make the gateway refuse the callers core admits (R11 in the other direction). Before these rows existed the paths were UNMATCHED, and an unmatched route takes its authorization scope from the query string.

### `TestCallerUsageRowsDoNotReachThePlatformUsageSurface`

TestCallerUsageRowsDoNotReachThePlatformUsageSurface — the caller rows stay clear of the platform paths: every platform path resolves to a PLATFORM row, never to one of the org-scoped caller prefixes.

### `TestCallerUsageRowsDoNotSwallowNeighbouringPaths`

TestCallerUsageRowsDoNotSwallowNeighbouringPaths — the rows are prefixes so a sibling inherits the pin, but they must not reach past the subtrees they name.

## runtime_config_poller_test.go

### `TestPollerAppliesSnapshotAndSkipsUnchangedFingerprint`

- `if !strings.HasPrefix(authHeader, "Bearer ") {`: The endpoint is cluster-private and authed by a gateway-minted JWT; a poller that forgot the header would 401 forever and look like "core has no overrides", which is indistinguishable from working.
- `p.apply(map[string]string{}) // local edit the poller must not undo`: An unchanged fingerprint must not re-publish: apply() rebuilds the snapshot and pokes both limiters, so polling would otherwise churn them every interval forever.
- `p.apply(map[string]string{})`: local edit the poller must not undo
- `` body = `{"service":"gateway","fingerprint":"bbb","settings":{"TOKEVO_GATEWAY_RL_ORG_RPM":"8000"}}` ``: A moved fingerprint does apply again.

### `TestPollerKeepsCurrentSettingsOnFailure`

Every failure has to read as "no news", never as "the operator cleared every override". Applying an empty set on error would strip the gateway's limits during exactly the incident where they matter.

- `respond = func(w http.ResponseWriter) {`: And a good response after the outage still lands.

### `TestPollerSurvivesUnreachableCore`

An unreachable core is the common case during a rolling deploy, and the gateway must simply keep serving what it has.

### `TestPollerRejectsOversizedBody`

The gateway must not read an unbounded body from a service it does not control the memory of.

### `TestStartRuntimeConfigPollerDeclinesWithoutItsInputs`

startRuntimeConfigPoller must be inert without the pieces it needs, rather than logging an error every interval for the lifetime of the process.

## scope_scan_corpus_test.go

The adversarial scope corpus .

scopeFromBody used to decode the whole body into map[string]any to read up to eight top-level keys. It now scans the top-level keys in one pass. The scope keys decide the scope claims the gateway authorizes against, so the scan must keep every behaviour of the decode, including the odd ones: invalid JSON anywhere (and any number too large for a float64, anywhere) yields no scope; the last duplicate wins; a zero value falls through to the next spelling; a fractional number does not count but 1e3 and 1.0 do; a negative number passes while a negative string becomes 0; an overflowing digit string saturates. A port that "fixed" any of these would change who is authorized for what.

legacyScopeFromBody below is the pre-change implementation, copied verbatim (identifiers renamed only), and every case is run through both. Captured client bodies can be added from outside the repo (they carry client identifiers and are never committed):

```text
TOKEVO_SCOPE_CORPUS_DIR=/path/to/bodies go test -run TestScopeScanCorpus ./internal/server/
```

the pre-change implementation, verbatim

### `scopeCase.failAfter`

failAfter, when >= 0, makes the body reader fail after that many bytes.

### `adversarialScopeCorpus`

- `for _, n := range []string{"0", "1", "-1", "0.5", "1e0", "1e-0", "10e-1", "1.00000000000000001",`: Every number spelling around the int64 and float64 edges, as org id.

### `runScope`

- `req.ContentLength = -7`: a sentinel: only an in-limit read may set it

### `TestScopeScanCorpusCapturedBodies`

TestScopeScanCorpusCapturedBodies runs real client bodies (Claude Code, omp, Codex captures) through both implementations, each as captured and with scope keys spliced in at the top level and as nested decoys.

### `FuzzScopeScanMatchesTheMapDecode`

FuzzScopeScanMatchesTheMapDecode lets `go test -fuzz` hunt for a body the two implementations disagree on. The seed corpus is the adversarial list.

### `syntheticAgentBody`

syntheticAgentBody is a Claude Code-shaped body of about size bytes: a system prompt, tool definitions and a long message history. It stands in for the 50-118 KB bodies the goal measured, without committing a capture.

## scope_substitution_test.go

The gateway resolves "which scope is this request acting on" and hands the answer to Auth, which decides whether the caller may act there. Core then resolves the target independently (from the URL path, or from the caller's active org via orgscope). If the two can disagree, the permission check happens at a scope the caller controls while the write lands somewhere else.

These tests pin the two rules that keep them in agreement:

1. The URL path outranks the body, which outranks the query string.
2. ScopeStatic routes carry NO request-derived scope at all, so Auth binds to the caller's active organization.

### `TestResolveRequestScopePathBeatsQuery`

- `req := httptest.NewRequest(http.MethodGet, "/v1/admin/organizations/3/features?organization_id=42", http.No...`: `?organization_id=42` used to tie with the path on rank and win by arriving first, so Auth authorized org 42 while Core acted on org 3.

### `TestResolveRequestScopeBodyBeatsQuery`

- `req := httptest.NewRequest(http.MethodPost, "/v1/admin/rbac/assignments?organization_id=999",`: Body-carried scope must not be re-pointed by a query param: equal rank previously left the query value in place.

### `TestResolveRequestScopePathBeatsBody`

Path beats BODY, not just query — pinned directly rather than left to fall out of mergeAuthoritative's fill-only-if-zero ordering.

### `TestResolveRequestScopeStillReadsQueryWhenPathAndBodyAreSilent`

- `req := httptest.NewRequest(http.MethodGet, "/v1/usage?organization_id=12", http.NoBody)`: Routes that legitimately carry the scope in the query keep working.

### `TestResolveRequestScopePathSettlesOnMostSpecific`

- `req := httptest.NewRequest(http.MethodGet, "/v1/organization/3/teams/7", http.NoBody)`: Within a single source the highest-ranked kind still wins, and the org stays available as context. (Pure path-parsing mechanism: no such route is registered today, but scopeFromPath is route-agnostic.)

### `TestStaticScopePolicyStripsRequestSuppliedOrganization`

- `scope := resolveRequestScope(httptest.NewRequest(http.MethodPut,`: /v1/admin/active-org/\* is ScopeStatic at org scope: the target is the caller's active org, which only Auth's identity lookup knows. A request-supplied organization_id must not reach the check — with it, an admin of org B passed the gate for org A's member management.

### `TestStaticScopePolicyStripsOrganizationOnRBACAdmin`

- `scope := resolveRequestScope(httptest.NewRequest(http.MethodPost,`: Same for /v1/admin/rbac — the surface that can grant arbitrary roles.

### `TestUnmatchedRouteDropsTheCallersScope`

- `req := httptest.NewRequest(http.MethodGet, "/v1/conversations?organization_id=7", http.NoBody)`: Paths with no policy entry are forwarded authenticated-only: Auth is not asked about the scope, so it must not be signed as if it had been. The upstream still receives the query itself and applies its own checks.

### `TestStaticScopeStripSurvivesIntoTheMintedScope`

The ScopeStatic strip has to survive into the MINTED TOKEN, not just the authorization check. mintCoreToken used to re-resolve the raw request, which put the caller's chosen organization straight back — and on an auth-only route (no permission, so auth is never consulted) nothing else stood in the way of ?organization_id=\<victim> reaching Core's orgscope filter.

- `req := httptest.NewRequest(http.MethodGet, "/v1/models?organization_id=42", http.NoBody)`: GET /v1/models is org-scoped, ScopeStatic, and carries NO permission — the exact shape that skips the authorize call.
- `minted := requestScope{`: The minted scope is built from authzReq, so it inherits the strip. A caller with no identity org gets no org attribution at all.

### `TestMediaScopeUsesOnlyAuthenticatedOrganization`

Exercise extraction, auth-only admission and actual signed delegation. Merely testing mediaScope with an injected principal cannot catch scope laundering in the gateway, where orgless identities used to inherit the submitted org.

## security_test.go

### `TestClientIPResolver_IgnoresForwardedWhenNoProxyTrusted`

With no trusted proxies configured the header is ignored entirely. An unconfigured deployment must under-trust, not over-trust.

### `TestClientIPResolver_SpoofedForwardedIsIgnoredFromUntrustedPeer`

The defect this closes: gin trusts every proxy by default, so a caller choosing a fresh X-Forwarded-For gets a fresh rate-limit bucket per request.

### `TestClientIPResolver_StopsAtFirstUntrustedHop`

A caller can prepend anything it likes; the resolver must stop at the furthest hop the infrastructure actually vouches for.

### `TestIPAccessControl_AllowListIsExclusive`

An allow-list is exclusive: naming what is permitted refuses everything else, which is the only reading that makes an allow-list useful.

### `TestSecurityHeaders_HSTSOnlyOverTLS`

HSTS on a plaintext hop is a promise the origin cannot keep.

### `TestSecurityHeaders_ForwardedSchemeTrust`

- `req.Header.Set("X-Forwarded-For", "10.0.0.1")`: A caller's forwarded client address is not the trusted immediate peer.

### `TestCORSDefault_KeepsWildcardFallback`

The permissive default is preserved so enabling strict mode stays an explicit deployment decision.

### `mustReadinessCheck`

mustReadinessCheck builds the probe, failing the test on a config error.

### `TestReadinessCheck_BillingOutageDoesNotAffectReadiness`

Billing's absence must degrade one route family, never remove the whole public API from the load balancer.

### `TestReadinessCheck_ProbesReadyzNotHealthz`

/healthz is unconditional — it answers 200 whenever the process is alive. Probing it would prove only reachability, leaving the gateway "ready" while auth cannot reach its database and every request 502s.

- `var healthzHits, readyzHits atomic.Int64`: Atomic because peers are probed concurrently: both core and auth point at this one server, so its handler runs on two goroutines at once.

### `TestReadinessCheck_UnknownPeerFailsBoot`

A typo in the peer list silently disabled the whole check: the selection came out empty and /readyz answered 200 unconditionally forever.

### `TestReadinessCheck_KnownPeerWithoutURLIsSkipped`

A known peer with no URL is a legitimate deployment shape (a chart that always lists billing and clears its URL per environment), so it warns and skips rather than failing boot.

### `TestIPAccessControl_MalformedEntryFailsBoot`

A typo in the ONLY allow entry used to empty the parsed list, which ipAccessControl reads as "no restriction configured" — so the typo disabled the restriction, silently, in the direction that admits traffic.

### `TestServiceProxy_DeadUpstreamIsClassified`

Auth and billing were on the generic transport: fixed 30s header timeout, no breaker, no typed errors. A dead upstream must now produce the same classified 503 the core proxy gives, not a flat 502.

### `TestIPAccessControl_HealthProbeSurvivesAnAllowList`

An allow-list naming ingress CIDRs has no reason to mention loopback, and without an exemption the container's own `curl localhost/healthz` is refused 403 — so a healthy gateway reports unhealthy forever and gets restarted, because its prober is not a customer.

- `w = httptest.NewRecorder()`: Ordinary traffic from an unlisted source is still refused.

### `TestIPAccessControl_JWKSSurvivesAnAllowList`

Core and billing fetch the delegation JWKS straight from this gateway — their Compose files and rendered manifests both default TOKEVO_DELEGATION_JWKS_URL to it — from pod addresses no client allow-list names. A 403 there is not a degraded edge: it is every other service unable to VERIFY a gateway-minted token, so the whole API fails closed on the first cold start or key rotation after the allow-list is turned on.

- `req.RemoteAddr = "10.42.0.9:5555"`: A cluster-internal peer: exactly the shape of address an operator writing a client allow-list never thinks to include.
- `if got := call("/v1/models"); got != http.StatusForbidden {`: ...and the exemption stays narrow: it is these two endpoints, not the API.

### `TestReadinessCheck_PeersShareTheDeadlineConcurrently`

MountHealth hands the whole check one two-second context. Probing peers in sequence spent that budget cumulatively, so two peers each answering well inside their own timeout still made /readyz report 503 — the gateway taking itself out of rotation over the arithmetic of its own health check.

- `ctx, cancel := context.WithTimeout(context.Background(), time.Second)`: A shared budget that fits either peer but not both in series.

### `TestReadinessCheck_ConcurrentProbesCoalesceIntoOneFanOut`

/readyz is public and exempt from the IP gate, the concurrency ceiling and the rate limiter — all three deliberately, so a saturated gateway cannot fail its own healthcheck and get itself killed. That made it the one unauthenticated endpoint with an unbounded fan-out: every GET launched a fresh probe into core AND auth, so a flood of the cheapest public request in the system became a flood against the dependency every authenticated request needs. Load shedding routes around the health path, so the health path has to bound itself.

- `time.Sleep(100 * time.Millisecond)`: Long enough that the followers are genuinely concurrent.
- `if got := coreHits.Load(); got != 1 {`: Followers of the in-flight probe, then callers served from the cache. Either way the peers see one fan-out, not fifty.

### `TestReadinessGate_ReprobesAfterTheTTL`

...and the cache is a bound, not a freeze: past the TTL the next caller re-probes, so a peer that actually goes down is reported.

### `TestReadinessCheck_DrainingIsNotCached`

Draining is this process's own state and must never be served from the cache: a pod that has begun shutting down leaves the rotation on the very next probe, not up to a TTL later.

## server_test.go

### `TestIsPublicCorePath_OIDCTokenProxy`

The PKCE token proxy is reached by a browser that is mid-login and holds no credential yet, so it must clear the gateway's credential gate on POST — and only on POST. If this regresses, the login flow 401s before Core is reached.

## service_account_name_test.go

### `TestIdentityResponseServiceAccountName`

serviceAccountName() decides which agent name is minted. It rides only with the agent it names, and a value that is not an agent name is dropped rather than failing the request.

## service_proxy_authz_test.go

Identity/decision binding (identity resolved once, before authorize)

### `testIdentityOrg`

billingAuthStub stands in for tokevo-auth on the two endpoints the gateway calls before it forwards: GET /api/auth/identity (identity resolution) and POST /api/auth/authorize (the RBAC decision). The caller's resolved identity in every test: user 42, org 7, rbac v3. The authorize stub echoes the same org/snapshot unless a test overrides them to simulate a decision that describes a different principal.

### `billingAuthStub.allow`

allow drives the authorize verdict.

### `billingAuthStub.authorizeStatus`

authorizeStatus, when non-zero, replaces the 200 on /authorize.

### `billingAuthStub.identityStatus`

identityStatus, when non-zero, replaces the 200 on /identity. A 4xx is how Auth reports an invalid or expired credential; a 5xx is how it reports that it could not decide.

### `billingAuthStub.identityGarbage`

identityGarbage makes /identity answer 200 with a body that is not valid JSON — a broken dependency, not a bad credential.

### `billingAuthStub.respOrg`

respOrg / respSnapshot override what the decision claims it was evaluated against. Zero means "echo the identity"; use the omit\* flags below to assert a field is absent entirely.

### `billingAuthStub.omitRespOrg`

omitRespOrg / omitRespSnapshot make the decision leave the field at zero, i.e. Auth vouching for nothing. On a permission-checked route that must NOT be read as a wildcard.

### `billingAuthStub.authorizeCalls`

authorizeCalls records every check request Auth received.

### `billingAuthStub.identityCalls`

identityCalls counts identity resolutions, so a test can prove the caller is resolved exactly once per request.

### `billingUpstream`

billingUpstream records what the billing service actually receives.

### `billingGateway`

billingGateway wires auth stub + billing upstream behind a real gateway listener. A live listener (rather than httptest.ResponseRecorder) is required because httputil.ReverseProxy reaches for http.CloseNotifier on requests whose context cannot be cancelled.

### `callBilling`

callBilling issues a credentialed request through the gateway. Every credential shape the gateway knows about is attached so the header-stripping assertions have something to catch.

### `TestBillingProxy_MintsBillingScopedToken`

TestBillingProxy_MintsBillingScopedToken is the heart of the revived mintForward path: what billing sees must be a fresh delegation JWT scoped to billing, not the caller's own credential.

### `TestBillingProxy_StripsCallerCredentials`

TestBillingProxy_StripsCallerCredentials pins that the delegation JWT is the ONLY inbound credential billing sees. Forwarding the caller's raw bearer / API key / cookie would let a compromised billing service replay a user credential against the rest of the platform.

### `TestBillingProxy_403WhenAuthorizeReturnsNotAllowed`

TestBillingProxy_403WhenAuthorizeReturnsNotAllowed covers the other deny shape: HTTP 200 carrying allowed=false.

### `TestBillingProxy_PermissionPerMethod`

TestBillingProxy_PermissionPerMethod pins the read/write split: reads ask Auth for org.billing.view, mutations for org.billing.manage.

### `TestBillingProxy_OptionsShortCircuits`

TestBillingProxy_OptionsShortCircuits pins that CORS preflights never reach Auth or billing.

### `TestBillingProxy_NotMountedWithoutURL`

TestBillingProxy_NotMountedWithoutURL pins the config gate: with TOKEVO_BILLING_URL unset the gateway must not advertise a billing surface, so nothing reaches a billing upstream.

### `TestBillingProxy_InvalidCredentialIs401BeforeAuthorize`

TestBillingProxy_InvalidCredentialIs401BeforeAuthorize pins the ordering fix. A credential Auth cannot validate must fail as a clean 401 \*before\* Auth is asked to authorize anything. Previously authorization ran first and Auth answered the authorize call with 502 "identity validation failed", which the gateway surfaced as 502 "authorization unavailable" — telling a client with a bad token to retry.

### `TestBillingProxy_AuthFailureIsDependencyFailureNot401`

TestBillingProxy_AuthFailureIsDependencyFailureNot401 pins the other half of the classification: when Auth cannot render a verdict, the caller's credential may be perfectly good. Answering 401 would send a client into a pointless re-authentication loop while a dependency is down, so these are 502 "authorization unavailable" — and still never reach /authorize or billing.

### `TestBillingProxy_AuthUnreachableIsDependencyFailure`

TestBillingProxy_AuthUnreachableIsDependencyFailure covers a dead Auth (transport failure, not an HTTP status) rather than one returning 5xx.

- `listener, err := net.Listen("tcp", "127.0.0.1:0")`: Bind and immediately close so the port is almost certainly dead.

### `TestBillingProxy_RejectedCredentialShapesAre401`

TestBillingProxy_RejectedCredentialShapesAre401 keeps the credential side of the classification explicit: a 4xx from Auth is a verdict about this credential, so it stays a 401.

### `TestBillingProxy_ResolvesIdentityExactlyOnce`

TestBillingProxy_ResolvesIdentityExactlyOnce pins that the request makes a single /api/auth/identity round-trip. Two resolutions were the TOCTOU window: the authorize call and the minted token could observe different identity state.

### `TestBillingProxy_AuthorizesResolvedOrganization`

TestBillingProxy_AuthorizesResolvedOrganization pins that the check is bound to the resolved principal's organization rather than left for Auth to infer, so "authorized for org X" and "token says org X" are the same X.

### `TestBillingProxy_OrganizationMismatchFailsClosed`

TestBillingProxy_OrganizationMismatchFailsClosed is the TOCTOU guard: when Auth reports it authorized a different organization than the one the token would carry, the gateway must refuse rather than hand billing a token whose org disagrees with the permission that was granted.

### `TestBillingProxy_SnapshotMismatchFailsClosed`

TestBillingProxy_SnapshotMismatchFailsClosed covers the other half of the binding: an RBAC write landing between identity resolution and the authorize call means the decision was taken against state the token would misreport. Transient and retryable, so fail closed.

### `TestBillingProxy_NoUpstreamHitOnAnyFailure`

TestBillingProxy_NoUpstreamHitOnAnyFailure is the blanket invariant: no failure mode may leak a request to billing.

- `{"decision omits organization", &billingAuthStub{allow: true, omitRespOrg: true}, true},`: A decision that vouches for nothing must not pass the binding guard on a permission-checked route.

### `TestVerifyDecisionBinding`

TestVerifyDecisionBinding unit-tests the binding rules directly, including the cases that must NOT trip it.

- `orgScoped := contract.AuthorizationCheckRequest{`: A permission-checked request: Auth really rendered this decision, so every field it omits is a field it declined to vouch for.
- `synthesized := contract.AuthorizationCheckRequest{Scope: contract.ScopeRef{Kind: contract.ScopeOrg}}`: Auth-only / purpose-based routes: wrapServiceProxy synthesizes {Allowed: true} without calling /authorize, so there is nothing to bind against and the omissions are expected.
- `{"checked route: decision omits org", identity, orgScoped,`: Missing fields are NOT wildcards on a permission-checked route.
- `{"synthesized decision omits both", identity, synthesized,`: The exemption survives only for synthesized decisions.
- `{"platform scope ignores org", identity, platformScoped,`: Platform-scoped routes deliberately mint with no org attribution, so an echoed org must not be read as a mismatch.
- `{"identity omits snapshot", identityResponse{ID: "42", OrganizationID: 7}, orgScoped,`: Mint falls back to the decision's snapshot when the identity has none, so those agree by construction.
- `{"no org anywhere", identityResponse{ID: "42", RBACVersion: 3}, orgScoped,`: Nobody carries an org (org-less caller): nothing to disagree about.

## signed_organization_test.go

### `namedOrg`

Ids no identity in these tests belongs to. Seeing one in a signed token means the caller chose it.

### `policyTestPaths`

policyTestPaths returns request paths a policy row matches: the plain one, and for a prefix one that also names the organization in the path.

### `TestEveryPolicySignsOnlyTheAuthenticatedOrganization`

Every route the gateway signs a token for, whatever its policy row says, must carry only the organization the identity or Auth reported.

- `if p.Public || p.ExactPath == insightsaccess.Endpoint ||`: Auth's own prefixes are proxied without a token, and the MCP resource takes its identity from the grant (mcp_test.go).
- `var check contract.AuthorizationCheckRequest`: Auth echoes the caller's own organization, never the request's.

### `TestSignedScopeKeepsWhatAuthDecided`

Where Auth did decide about the organization the request names, the token carries that organization.

- `mismatched := orgCheck`: The permission was decided at organization 42; 99 came along unverified.
- `publicKey, privateKey, err := ed25519.GenerateKey(nil)`: A caller without an organization of its own still acts in the one Auth authorized.

### `TestInternalRoutesNeverCheckAnOrganizationTheCallerNames`

Auth accepts org.admin at an organization in place of any permission checked there, so an organization named on /v1/internal would let its administrators through to the gateway's own core routes.

## sse_passthrough_test.go

### `TestGatewayAnonymousRequestTo401Path`

TestGatewayAnonymousRequestTo401Path proves a non-public core route without credentials still 401s — guards against accidentally widening isPublicCorePath in future refactors.

### `TestGatewayAuthIdentityFailureReturns401`

TestGatewayAuthIdentityFailureReturns401 covers the mintForward fail-closed path: when Auth returns a non-2xx on /identity, the gateway must 401 and NOT forward to the downstream service.

- `http.Error(w, "unauthorized", http.StatusUnauthorized)`: Simulate Auth being broken / token rejected.

## stream_abort_metrics_test.go

### `TestObserveRequests_StreamAbortNamesTheCause`

tokevo_gateway_stream_abort_total names the cause that the 499/502 tests in metrics_test.go infer from the status code: the same ErrAbortHandler is client_gone when the request context was cancelled and upstream_reset when the caller was still there.

- `gone, reset = streamAbortCount(t, streamAbortClientGone), streamAbortCount(t, streamAbortUpstreamReset)`: An ordinary panic is not a stream abort at all.

### `TestStreamAbortSeriesExistBeforeTheFirstAbort`

Both causes are on the scraped registry from boot, before any abort.

## strip_upstream_cors_test.go

### `TestStripUpstreamCORSHeaders`

TestStripUpstreamCORSHeaders pins the gateway's "single CORS source of truth" invariant. Without the strip, a response proxied through Core surfaces BOTH Core's CORSMiddlewareWithConfig headers AND the gateway's own corsMiddleware headers — and the browser treats duplicate Access-Control-Allow-Origin lines as a CORS failure ("Failed to fetch"), even when both values are identical "\*". This hook is now wired into serviceProxy as its ModifyResponse callback (was previously only on coreProxy), so the assertion below covers the new wiring as well as the existing function body.

- `resp.Header.Set("Access-Control-Allow-Origin", "*")`: Headers the upstream service might legitimately set; gateway must drop all of them so its own corsMiddleware owns the response.
- `resp.Header.Set("X-Request-Id", "abc-123")`: Non-CORS headers must survive — the strip targets only the CORS family, not arbitrary upstream metadata.

### `TestStripUpstreamCORSHeaders_NilResponse`

TestStripUpstreamCORSHeaders_NilResponse documents the defensive nil-check — Go's httputil.ReverseProxy invokes ModifyResponse only for non-nil responses, but the public function should still answer safely if called directly during tests / future refactors.

### `TestStripUpstreamHeaders_DropsCallerIdentity`

TestStripUpstreamHeaders_DropsCallerIdentity pins the second half of the strip: the caller-identity family core stamps on requests for its own handlers must never come back out to the client, whichever service echoed it. Before this, every /v1/models and inference response carried the member's email, numeric id and scope list.

- `"X-Tokevo-Authz-Org-ID":           "1",`: the current contract name
- `resp.Header.Set("X-Request-Id", "abc-123")`: Headers a client is entitled to must survive: the request id, the execution id billing hands back, and plain content metadata.

## traffic_test.go

### `deployedTraffic`

deployedTraffic is a Config whose traffic half is fully populated, so a test can tell "the override did not apply" apart from "the field was zero anyway".

### `TestTrafficPlanePublishesDeployedSettingsAtBoot`

Before anything is delivered the plane must serve exactly what the deployment asked for. A plane that started empty would mean every gateway ran unlimited for one poll interval after every restart.

### `TestTrafficPlaneAppliesOverrides`

- `if got.KeyInferenceRPM != 0 {`: Zero is a legal RPM — it means "this dimension is off" — and must not be mistaken for "no value delivered".
- `if got.SessionRPM != 600 {`: Untouched keys keep the deployed value rather than zeroing.
- `if p.limiter.failOpen.Load() {`: The two limiters hold state outside the snapshot, so applying has to poke them as well; a snapshot that changed alone would be cosmetic.

### `TestTrafficPlaneResetReturnsToDeployedValue`

Clearing an override in the console removes the key from the delivered set. That has to put the gateway back on its own environment — if apply merged into the last snapshot instead, a reset would be invisible until a redeploy, which is the thing this path exists to avoid.

### `TestTrafficPlaneRejectsBadValuesIndividually`

One unparseable row must cost the operator that row and nothing else — and must leave the deployed value in force rather than zeroing the field.

- `if got.Mode != rateLimitEnforce {`: An unrecognized mode must NOT fall through to "off": silently switching enforcement off is the opposite of any edit an operator could intend.

### `TestTrafficSettingsSanitizeFloorsCeilings`

acquire() reads a zero ceiling as unbounded, so a delivered zero must be floored the same way normalize() floors an environment zero. Otherwise one console edit removes the gateway's admission control entirely.

### `TestConcurrencyReleaseSurvivesLimitChange`

A request admitted under one ceiling must release exactly one slot, whatever the ceiling did in between. The release decision is captured at acquire time for this reason: a release that re-read the limit would decline to decrement a counter its own acquire had incremented, and the pool would drift shut with no traffic to explain it.

### `TestTrafficPlaneConcurrentReadWrite`

The plane is read by every request goroutine and written by the poller, so the race detector has to see them overlap at least once.

## unmatched_policy_test.go

### `TestUnmatchedPolicy_AuthenticatedModeForwards`

The historical behaviour: a path with no policy row is forwarded as authenticated-only. It is fail-OPEN, so it stays the default and the change is opt-in.

### `TestUnmatchedPolicy_KnownRoutesAlwaysPass`

A path that IS in the table must pass every mode, including deny.

### `TestUnmatchedPolicy_ResolvesAPICoreAlias`

The /api/core alias must resolve through the same normalisation the authorization path uses, or deny mode would refuse the whole alias.

## websocket_upgrade_test.go

### `TestCoreProxy_RelaysA426WebSocketRefusal`

TestCoreProxy_RelaysA426WebSocketRefusal covers the gateway hop of B8: Codex's WebSocket upgrade on GET /v1/responses must reach core with its Upgrade header intact, and core's 426 must come back to the client as a 426, not be turned into a 502 or a switched protocol. Core answers 426 and never 101, so the proxy only has to relay an ordinary response.
