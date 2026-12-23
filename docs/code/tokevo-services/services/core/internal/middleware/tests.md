# tokevo-services/services/core/internal/middleware: tests

## admission_clock_test.go

### `TestAdmissionClockScopesAndOnce`

Only generation requests carry the clock; the stage helpers record nothing for any other route, and identity and total are observed once per request.

- `ObserveAdmissionDispatch(c)`: a fallback's second dispatch does not count
- `ObserveAdmissionStage(nil, inferencemetrics.AdmissionUserLoad, inferencemetrics.OutcomeOK, time.Now())`: Nil-safe for handler unit tests that build no gin context.

### `TestAdmissionRouteKindLabelsResolutionAndTotal`

A request handed to the tokevo/auto router records its model_resolution and total under route_kind=auto; a direct request under direct; stages that do not split by route are unaffected by the mark.

### `BenchmarkObserveAdmissionStage`

One stage observation as the handlers make it: time.Now at the seam plus the helper, on an inference request and on a request without the clock.

### `BenchmarkInferenceAdmissionClock`

The clock middleware itself, on a generation route and on any other.

### `BenchmarkInferenceAdmissionClockBaseline`

Baseline for BenchmarkInferenceAdmissionClock: the same engine without the two admission middlewares.

## audit_user_ref_test.go

### `ctxWithPrincipal`

ctxWithPrincipal builds a gin context carrying the given principal, mirroring what the auth middleware stores under principalContextKey.

### `TestPrincipalUUIDRef`

- `ref := PrincipalUUIDRef(domain.Principal{ID: "9001", Subject: sampleUUID})`: Regression: an API-key principal carries the numeric tokevo user id in ID. It must NOT be returned (writing it into a uuid column 500s); the Keycloak subject UUID is used instead.

## auth_apikeyid_test.go

### `TestDelegatedPrincipalCarriesAPIKeyID`

TestDelegatedPrincipalCarriesAPIKeyID pins the A5 seam: the canonical key id from the delegation JWT's tokevo.principal.api_key_id claim must surface through APIKeyIDFromContext on the gateway-fronted path, where core never sees the raw key.

- `session := principalFromAuthorizedRequest(contract.AuthorizedRequest{`: A session principal (no key claim) must resolve nil, not empty string.

## auth_identity_headers_test.go

### `TestSetPrincipal_IdentityStaysOnTheRequest`

TestSetPrincipal_IdentityStaysOnTheRequest pins the direction of the identity headers. The resolved principal is stamped onto the REQUEST so core's own handlers can read who is calling; it must never be stamped onto the RESPONSE, which is what the client receives. A version of this middleware mirrored every header onto c.Writer, so each /v1/models and inference call handed the caller back their own email, numeric id and scope list — and, through the gateway proxy, anyone holding that response.

- `for h, want := range map[string]string{`: Handlers downstream still see the caller.
- `if n := len(c.Writer.Header()); n != 0 {`: The client sees none of it.

## gateway_principal_test.go

### `TestRequireGatewayPrincipalIgnoresCredentialsSentToCore`

Core takes the caller from the gateway's signed token and from nowhere else: a credential sent straight to core opens nothing.

### `TestOTLPAPIKeyFollowsAuth`

Auth alone decides about an exporter's key. A key it refuses is a 401; a check it cannot make is a 503, which an exporter retries.

## internal_email_agent_test.go

### `TestRequireInternalOrInvited_AdmitsAgentKeys`

An organization's agent has no email and no invitation; the gateway-signed service account claim on its api_key principal admits it through the early-access gate, and nothing else does.

- `if code := runGate(t, RequireInternalEmail(), agent); code != http.StatusForbidden {`: Internal-only surfaces stay closed to agents.

### `TestRequireInternalOrInvited_AdmitsMCPServiceTokensOnMCPOnly`

An agent's MCP service token has no email either. Its service grant admits it through the early-access gate on the MCP resource only.

- `"service token for a member": {insightsaccess.Endpoint, func() *contract.AuthorizedRequest {`: Acting for a member, the token reads as that member, who passes the gate on their own email or invitation, not the agent's.
- `if code := runGateAt(t, RequireInternalEmail(), insightsaccess.Endpoint, service(7, 7, "sa_0123456789abcdef...`: Internal-only surfaces stay closed to service tokens.

### `TestRequireInternalOrInvited_AdmitsOrganizationMCPTokensOnMCPOnly`

An organization's service token acts as the organization's MCP principal: no email either, and admitted the same way.

### `TestRequireInternalOrInvited_AdmitsTheGatewaysOwnCalls`

The gateway's own calls carry an address of no configured domain. They pass on /v1/internal/ only, and only with the exact identity the gateway signs.

## internal_email_signup_test.go

### `TestAnAddressAdmitsOnlyWhenVerified`

An internal domain or an invitation admits the person who proved the address, in a session or with their own API key. The address alone admits nobody.

## rate_limit_test.go

### `TestRateLimiterConsumesAndBlocks`

take consumes the burst and blocks once drained, then recovers as tokens refill.

- `if wait := rl.take("k", now); wait != time.Second {`: 60 a minute: the next one is allowed after a second, not after a minute.
- `if rl.take("k", now.Add(time.Second)) > 0 {`: ~1 token refills after a second.

### `TestRateLimiterSweepEvictsIdleFullBuckets`

sweep drops buckets that are idle and fully refilled, keeps recently-used ones.

- `rl.take("idle", now.Add(-10*time.Minute))`: touched 10m ago -> fully refilled by now

### `TestRateLimiterSweepKeepsIdleDrainedBucket`

sweep must not evict an idle bucket that is still drained (would reset its debt).

- `for i := 0; i < 600; i++ {`: Drain the bucket completely at t=base.
- `rl.sweep(base.Add(10*time.Second), 5*time.Second)`: 10s later it has only refilled ~100/600 tokens: idle but NOT full.

### `TestRateLimiterConcurrentAllowAndSweep`

\-race guard: concurrent allow() and sweep() must not race on the shared map.

## raw_body_test.go

### `TestCaptureRawBody_LeavesBindingWorking`

TestCaptureRawBody_LeavesBindingWorking is the critical property: capturing must not consume the body. If it did, every endpoint would start failing to parse its own request.

### `TestCaptureRawBody_PreservesFieldsBindingWouldDrop`

TestCaptureRawBody_PreservesFieldsBindingWouldDrop shows why byte capture is required at all: re-marshalling a struct that does not declare a field loses it, while the captured bytes keep it.

### `TestRawBody_NotCapturedWithoutMiddleware`

TestRawBody_NotCapturedWithoutMiddleware keeps the contract explicit: a route that forgets CaptureRawBody must report false, not an empty body that would be forwarded as a zero-length request.

### `TestCaptureRawBody_OversizeBodyIsNotCaptured`

TestCaptureRawBody_OversizeBodyIsNotCaptured proves the cap fails closed: too large means "no passthrough", never a truncated forward.

### `TestCaptureRawBody_EmptyBody`

TestCaptureRawBody_EmptyBody covers GET-shaped calls.

## rbac_apikey_snapshot_test.go

### `fakeAccess`

fakeAccess answers PermissionSnapshot with one owner map, or an error.

### `TestAttachSnapshot_BoundAPIKeyCarriesItsOrganization`

TestAttachSnapshot_BoundAPIKeyCarriesItsOrganization is the /v1/me/permissions half of the dev finding: a key bound to organization 1 whose owner may view billing there must say so, because the API already lets it.

## rbac_orgid_test.go

### `TestAPIKeyOrganizationID_ReadsBothSourcesInOrder`

apiKeyOrganizationID has two sources on purpose: the gateway's verified principal on the delegated path, and the value core's own auth middleware stamps (setPrincipal → c.Set("organization_id")) when it validated the API key itself. The second is what binds a directly-validated key to its organization; this pins both and their precedence.

## rbac_test.go

Team scope/permission/role gating tests (RequireTeamRole and friends) were retired with the team tier: the scope hierarchy is now platform -> org -> user.

The supported scope kinds (platform/org) are covered by the role-specific tests above and the integration suite.

### `runWithSnap`

runWithSnap mounts mw behind a stage that seeds the request's RBAC snapshot, mirroring what LoadAccessIntoContext does in production.

### `TestRequirePermission_OrgPrefixUsesOrgGate`

RequirePermission routes org.\* through the org gate and rejects every other prefix outright — the team.\* family it used to understand went away with the team tier.

### `TestSnapshotResolveSanity`

Sanity-check that test helpers stay aligned with the engine's expectations — the snapshot Resolve we exercise above must agree.

## strip_authz_headers_test.go

### `TestStripAuthzHeaders_RemovesEveryListedHeader`

TestStripAuthzHeaders_RemovesEveryListedHeader verifies the middleware strips every entry in the three lists owned by internal/contract: AllAuthzHeaders, ForwardedIdentityHeaders, and LegacyIdentityHeaders. The test enumerates each list explicitly.

Application headers in the bare X-Tokevo-\* namespace (Dispatch-Source, Event, TaskId) MUST NOT be stripped — they are part of the application contract.

Plan §5.3 / §11 Phase 3 step 21.

- `for _, h := range contract.AllAuthzHeaders() {`: Spoof every header from each of the three lists.
- `const (`: Application headers (bare X-Tokevo-\* namespace) MUST survive.
- `mustBeGone := func(name string) {`: Every authz / forwarded / legacy header must be gone.
- `mustSurvive := func(name, want string) {`: Application headers must survive.

### `TestStripAuthzHeaders_NoListedHeaderOverlapsAppNamespace`

TestStripAuthzHeaders_NoListedHeaderOverlapsAppNamespace guards against accidental drift: no header in any of the three deny-lists may be in the bare X-Tokevo-\* application namespace (X-Tokevo-\* but NOT X-Tokevo-Authz-\*). If someone adds an entry like "X-Tokevo-Dispatch-Source" to LegacyIdentityHeaders by mistake, this catches it.

### `canonicalHeaderName`

canonicalHeaderName mirrors net/http/textproto's canonicalization: "X-Tokevo-Authz-Principal-Id" stays as-is; "X-USER-ID" becomes "X-User-Id". gin's c.Request.Header keys use canonical form.

- `parts := strings.Split(strings.ToLower(s), "-")`: http.Header.Get/Set already canonicalize; for the map-iteration path we go through textproto.MIMEHeader.Set semantics — which gin uses internally — we capitalize the first letter of each hyphen-separated segment.
