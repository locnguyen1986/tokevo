# tokevo-services/services/auth/internal/http: tests

## active_org_default_test.go

### `TestWithDefaultActiveOrg`

TestWithDefaultActiveOrg pins the data-isolation fix: a caller with no explicit active organization (active_organization_id NULL → org 0) must default to their first active membership, so core's org-scoped repositories apply a real organization_id filter instead of falling open to a cross-org read. A caller who already has an org resolved is left untouched.

## admin_identity_test.go

### `TestPopulateAdminFlags_FromEmailAllowlist`

TestPopulateAdminFlags_FromEmailAllowlist pins the SYSTEM_ADMIN_EMAIL path: any email in the configured allowlist (case-insensitive, whitespace-trimmed) gets is_admin=true regardless of RBAC state. Frontend's /admin/\* route guard depends on this field.

- `ID:    "0",`: no DB lookup will be performed (store is nil)
- `if got.HasInternalAccess != tc.want {`: For these emails internal-access aligns with admin status: the admin cases are internal domains and the false cases are non-internal. Internal-but-not-admin is covered separately in internal_email_test.go.

### `TestAllowlistNeedsAVerifiedAddress`

An allowlisted address nobody verified proves nothing about its holder.

### `TestIsAdminEmail`

TestIsAdminEmail pins the helper the authorize permission gate uses to bypass the RBAC snapshot for SYSTEM_ADMIN_EMAIL operators. It must apply the same normalization as populateAdminFlags (lowercase, trim) and fail closed on empty input — a regression here either locks allowlisted admins out of every /admin API or, worse, lets non-admins through.

### `TestIsAdminEmail_EmptyAllowlist`

TestIsAdminEmail_EmptyAllowlist confirms the gate is inert when no SYSTEM_ADMIN_EMAIL is configured.

### `TestPopulateAdminFlags_NoStoreNoEmailMatch_ReturnsFalse`

TestPopulateAdminFlags_NoStoreNoEmailMatch_ReturnsFalse confirms the fail-closed default: with neither an email match nor a store-backed RBAC lookup, is_admin stays false.

### `TestPopulateAdminFlags_IdentityFieldsPreserved`

TestPopulateAdminFlags_IdentityFieldsPreserved verifies the populator only sets the two admin booleans and doesn't clobber unrelated fields.

## api_key_agent_handlers_test.go

### `newTestAPIKeyServiceForDispatch`

newTestAPIKeyServiceForDispatch is a non-nil service with no store: every api-key route first resolves the caller, so an unauthenticated request is answered 401 before the service is consulted.

### `TestSplitAPIKeyActionAcceptsAgent`

TestSplitAPIKeyActionAcceptsAgent extends the closed sub-action set with the classification edit, and only that shape.

### `TestAgentRoutesAreClaimedBeforeTheIDShapes`

TestAgentRoutesAreClaimedBeforeTheIDShapes: the collection route /api-keys/agents must not be read as key id "agents", and PUT .../agent is claimed by the dispatcher (401 without a credential, never a 404).

- `{http.MethodDelete, "/auth/api-keys/agents", 0},`: wrong method on the collection: declined

### `TestProjectAgentAssignmentsGroupsCountsAndRedacts`

- `{ID: "k7", Name: "Laptop key", Kind: "inference", OwnerUserID: 8, AgentType: "claude_code", AgentKey: "clau...`: An EXPIRED key still carrying the agent: counted, never an active link.
- `{ID: "k8", Name: "Paused key", Kind: "inference", OwnerUserID: 7, DisabledAt: &disabledAt, ExpiresAt: now.A...`: A DISABLED unassigned key owned by the caller.
- `redacted := projectAgentAssignments("org", 42, 7, false, false, keys, historical, now)`: A billing administrator: usage authority, no org.admin → counts only, plus their own keys by name.
- `if redacted.Unassigned.LinkedKeys != 2 || redacted.Unassigned.DisabledKeys != 1 || redacted.Unassigned.Link...`: Unassigned: two active keys (k5, k6) across two owners; the caller's disabled k8 is counted, visible to them, but deferred until asked for.
- `full := projectAgentAssignments("org", 42, 7, true, false, keys, historical, now)`: An organization administrator sees every ACTIVE key and owner by default, ordered by name; the inactive ones are counted and deferred.
- `withInactive := projectAgentAssignments("org", 42, 7, true, true, keys, historical, now)`: include_inactive appends the dead keys after the active ones, most recently INACTIVATED first — k3 was revoked an hour ago (its expiry is still in the future and must not count), k7 expired a day ago — and nothing is left omitted.
- `longAgo := now.Add(-30 * 24 * time.Hour)`: A key revoked long ago with an expiry far in the future orders BEHIND a key that expired yesterday: the status change is what is recent, not the expiry it never reached.
- `yesterday := now.Add(-24 * time.Hour)`: A key that EXPIRED two weeks ago and was revoked yesterday stopped working at its expiry: it is classed revoked but ordered by the earlier event, behind the day-old expiry (k7) and ahead of the month-old revocation (k9).

### `TestProjectAgentAssignmentsCapsEachKeyClass`

TestProjectAgentAssignmentsCapsEachKeyClass: a production organization can hold thousands of expired CLI keys under Unassigned. The projection lists at most maxProjectedKeysPerClass active keys (by name) and, only on request, at most that many inactive ones (most recently expired first); the counts stay complete and the omitted remainder is reported.

- `keys = append(keys, authpostgres.AgentKeyView{ID: fmt.Sprintf("e%03d", i), Name: fmt.Sprintf("expired-%03d"...`: Expired between 1 and 120 days ago; e000 is the most recent.

## api_key_binding_handlers_test.go

### `TestSplitAPIKeyActionAcceptsBind`

TestSplitAPIKeyActionAcceptsBind extends the dispatch table with the new sub-action. Kept separate from TestSplitAPIKeyAction so the A2a table stays readable as the A2a contract.

- `{"abc/BIND", "", "", false},`: Still declines everything outside the closed action set, so an unknown trailing segment 404s rather than reporting a bad id.

### `TestSplitOrgAction`

TestSplitOrgAction pins the org-scoped internal dispatch. The SHAPE verdict is what lets this dispatcher decline `/{id}/members` — a path owned by handleOrgSyncRoutes — instead of answering it as a bad revoke-keys request.

### `TestProvisioningIntentRouteShapes`

TestProvisioningIntentRouteShapes drives the dispatcher's shape decisions without a service, asserting only whether it CLAIMS the request. Anything unrecognized must decline (return false) so the dispatcher 404s, rather than answering a plausible-looking error for a route that does not exist.

- `{http.MethodPost, base, true},`: Declines: wrong method, unknown sub-action, and — the case this guards — a deeper path that would otherwise be read as a single intent whose id contains slashes. POST "" is the D1 ensure-intent endpoint core's bootstrap calls.
- `if got := handleProvisioningIntentRoutes(c, nil, nil); got != tc.claim {`: A nil service-token service refuses every credential, so a CLAIMED route answers 401 and an unclaimed one returns false untouched — which is exactly the signal this test wants.

### `TestAPIKeyResponseSurfacesBinding`

TestAPIKeyResponseSurfacesBinding is the deliverable "key list/get surfaces unbound: true", asserted on the wire shape rather than on the Go struct — the field names ARE the contract with the web app and the CLI.

- `if _, present := body["binding_required_after"]; present {`: Advertising a binding deadline on an already-bound key would read as "this will stop working", which is the opposite of true.
- `if body["binding_state"] != string(billingcontract.BindingPendingOrg) {`: PB-12: reported as pending_org, NOT as legacy_unbound. A client that saw legacy_unbound would tell the user their key works on free models, when in fact it works nowhere yet (PP-2).

### `TestWriteAPIKeyErrorMapsBindingErrors`

TestWriteAPIKeyErrorMapsBindingErrors pins the status/code pairs clients branch on. The provisioning pair is the important one: 503 + Retry-After says "not yet", 403 says "never", and collapsing either into a 401 or a 400 would send the caller off to replace a credential that is fine.

- `if body["error"] != tc.err.Error() {`: The message must be the sentinel's own text, never a wrapped repository error — that would leak driver/DSN/constraint detail.

### `TestWriteProvisioningRefusalDistinguishesNotYetFromNever`

TestWriteProvisioningRefusalDistinguishesNotYetFromNever guards the identity-path refusal helper. Every other credential failure on that path becomes a 401, so this is the only thing standing between a pending key and "your credential is invalid".

## api_key_class_escalation_test.go

### `TestInferenceKeyCannotMintManagementKey`

TestInferenceKeyCannotMintManagementKey pins the boundary a deep scan of staging found open: the gateway refuses an inference key on management routes ("use a management-class key or a session"), but POST /auth/api-keys is an account route the gateway does not class-gate. Without a check here an inference key could mint a MANAGEMENT key and walk straight through that wall. A human session may mint either class; a management key may mint one (rotation); only an inference key is refused a management mint.

- `code, body := mint(ownerSession, "owner-inference", "inference")`: The owner's human session mints an inference key (the default class) and a management key — both allowed.
- `code, body = mint(inferenceKey, "escalation", "management")`: The escalation: the inference key tries to mint a management key. Refused.
- `if code, body := mint(inferenceKey, "inference-sibling", "inference"); code != http.StatusCreated || body["...`: The guard is narrow, not a blanket ban on API-key mints:

  - an inference key may still mint an inference key (no privilege gain)
  - a management key may mint a management key (rotation)

## api_key_handlers_test.go

### `TestSplitAPIKeyAction`

TestSplitAPIKeyAction pins the hand-rolled dispatch for the api-key sub-actions. The third return is the SHAPE verdict, and it is what makes an unknown trailing segment DECLINE (so the dispatcher falls through to its

404. instead of being answered as a bad id on a route that does not exist.

A bare `/api-keys/` still counts as our shape, preserving its pre-existing 400 "api key id required".

- `{"", "", "", true},`: Bare collection path: our shape, empty id -> 400, as before.
- `{"abc/DISABLE", "", "", false},`: Not our shapes -> decline so the dispatcher 404s.

## api_key_list_ids_handler_test.go

### `listKeysFakeRepo`

listKeysFakeRepo holds keys for several users so the ownership scoping of GET /auth/api-keys can be observed end to end through the handler body.

### `_`

Interface guard: the fake must keep up with the repository contract.

### `TestListAPIKeysForScopesIDsToTheCaller`

TestListAPIKeysForScopesIDsToTheCaller drives the handler body: ?ids= returns only the caller's keys among the named ones (system keys included, another user's key and an unknown id silently absent), takes precedence over include_system, and a malformed list is refused before the store is asked.

- `if rec, ids := call(""); rec.Code != http.StatusOK || len(ids) != 1 || ids[0] != "k2" {`: Inventory: system keys only when asked.
- `rec, ids := call("?ids=k1,k3,k9,k2&include_system=false")`: ids: the caller's named keys only, system included, precedence over include_system=false, another user's key and an unknown id absent.
- `if rec, _ := call("?ids=k1,not%20an%20id"); rec.Code != http.StatusBadRequest {`: A malformed id never reaches the store.

## api_key_list_ids_test.go

### `TestParseKeyIDsQuery`

TestParseKeyIDsQuery: ?ids= is trimmed, deduplicated and bounded; a value that is not a key id, or a list over the cap, is answered 400 by the parser itself so the handler never reaches the store.

## app_access_handlers_test.go

### `TestApplicationAccessHTTP`

TestApplicationAccessHTTP drives connected applications end to end over auth's router, a real schema and RS256 realm tokens: strict application audience, eligibility per organization, admin enablement, directory tokens, the change feed, suspension, and MCP acting by delegation.

- `people := map[string]string{"alice": "alice@acme.test", "bob": "bob@acme.test", "mallory": "mallory@else.te...`: Sign everyone in once, as the web app would, then place them.
- `for name, token := range map[string]string{`: A01: only a token issued to a registered application, with it as both audience and authorized party, is accepted.
- `apps := "/auth/apps/organization"`: Enabling is org.admin's: a member cannot.
- `` one := decode(call("POST", eligibility, aliceApp, nil, `{"organization_id":"org_beta"}`), 200) ``: One organization only; an organization the caller is not in looks the same as one that does not exist.
- `` decode(call("POST", "/auth/apps/directory-tokens", session("bob", people["bob"]), nil, `{"organization_id":... ``: Directory tokens: org.admin issues one; it reads that organization.
- `var feed map[string]any`: Another test's open transaction can hold these events back for a moment.
- `` if _, err := db.Exec(`DELETE FROM memberships WHERE organization_id = 911 AND user_id = $1`, bob); err != n... ``: A04: bob leaves acme; beta is untouched.
- `removedOnce := func(events []any) bool {`: The feed serves a change only once every older transaction in the database has finished, so another test package's open transaction on the same server delays it (never reorders it): wait for the removal. An earlier change held back when the cursor was read (the token's credential.issued, or the membership of an account deleted above) may arrive with it, never after it.
- `if _, err := store.SetUserDisabled(ctx, bob, true); err != nil {`: A05: a suspended account is denied everywhere, and the feed says so.
- `` decode(call("PUT", "/auth/mcp/organization-settings", session("alice", people["alice"]), nil, `{"organizati... ``: A10/A16: MCP. A token issued to the application acts for a member only under that member's live delegation; never by a named email.
- `` decode(call("POST", delegations, session("alice", people["alice"]), nil, `{"organization_id":"org_acme","ap... ``: Re-establish live consent: disable, not prior consent revocation, must invalidate the application token and cannot resurrect it on re-enable.
- `` decode(call("PUT", apps, session("alice", people["alice"]), nil, `{"organization_id":911,"application_id":"... ``: Turning the application off revokes directory and app-bound MCP tokens.
- `first := decode(call("GET", "/auth/directory/v1/members?limit=1&application_id=example-app", secret, nil, "...`: A caller-supplied label must never replace the token's actual app.
- `reportsToken := sign("alice", people["alice"], jwt.MapClaims{"azp": "reports-client", "aud": "reports-clien...`: The realm client id intentionally differs from the registry app id.

## cli_login_handlers_test.go

### `httpFakeCLIRepo`

httpFakeCLIRepo is an in-memory CLISessionRepository for handler tests.

### `httpFakeOrgID`

A2b: every mint resolves an org binding, so the fake also has to answer the org questions. It reports the approving user as a member of one org with a mirrored public_id — the "sole org defaults" path — because that is what the CLI flow this file exercises will hit in practice.

### `httpFakeKeyRepo.EnsureLiveProvisioningIntent`

- `return orgprovisioning.Intent{}, errors.New("unexpected provisioning intent in the CLI login fake")`: Unreachable for this fake (the user always has an org) and deliberately an error rather than a plausible-looking intent: if a change ever routes the CLI flow down the zero-org path, the test should fail loudly instead of quietly asserting on a pending key.

### `httpFakeKeyRepo.CreateAPIKeyVerifyingOwnerView`

The verifying mint is reached only through the ACTIVE-intent shortcut, which this flow never takes (the user always has an org, so resolveBinding answers from the membership list). An error rather than a plausible key for the same reason EnsureLiveProvisioningIntent returns one: if a change ever routes the CLI flow through here, the test must fail loudly rather than quietly assert on a key minted by a path it was not meant to exercise.

### `cliDispatchCtx`

- `req.RemoteAddr = fmt.Sprintf("10.0.%d.%d:1234", time.Now().UnixNano()%250, time.Now().UnixNano()/250%250)`: Distinct RemoteAddr per test run keeps the package-level create rate limiter from tripping across cases.

### `TestCreateThenClaimOverHTTP`

- `sess := repo.sessions[created.SessionID]`: Approve directly via the repo (the approve handler needs a store-backed identity; its auth rejection is covered below).
- `c, rec = cliDispatchCtx(http.MethodPost, "/auth/cli/sessions/token", pollBody)`: Burned after one claim.

### `TestLookupAndApproveRequireAuth`

- `authz := newAuthorizer("", false, nil)`: No store behind the authorizer: currentUser always declines, which is exactly the unauthenticated-browser case.

## dispatch_test.go

### `TestHandleSelfIdentityRoutes_Dispatch`

TestHandleSelfIdentityRoutes_Dispatch covers every caller-self route branch: each known method+path is reported handled, and an unknown path is not.

- `authz := newAuthorizer("", false, nil)`: no core, no store
- `if got := handleSelfIdentityRoutes(c, authz, nil); got != tc.wantHandled {`: proxy == nil: identity / validate-api-key terminate with 401 here rather than falling through, so every known route is "handled".

### `TestHandleSelfIdentityRoutes_IdentityFallsThroughToProxy`

TestHandleSelfIdentityRoutes_IdentityFallsThroughToProxy: when a core-compat proxy is configured and the local identity lookup declines, the identity and validate-api-key routes return false so the caller forwards to the proxy.

### `TestNewAuthProxy_DispatchAndFallthrough`

TestNewAuthProxy_DispatchAndFallthrough drives the assembled proxy handler: a self-route is served, and an unknown path falls through every handle\*Routes helper to the terminal 404 (proxy is nil).

## email_code_handlers_test.go

### `knownDirectory`

knownDirectory has exactly one enabled, verified account.

## hardwall_test.go

### `TestAdminEmailAllowsScope`

The SYSTEM_ADMIN_EMAIL allowlist short-circuits the permission gate so an operator whose RBAC rows aren't seeded yet isn't locked out of the platform. It must not carry them into an organization: org surfaces answer to org admins, and a platform operator enters an org by impersonating its owner.

- `contract.ScopeKind(""): false,`: An unset kind cannot reach the authorize handler (the gateway always resolves at least ScopeNone), so it is refused rather than treated as "no scope" — a kind added later defaults to denied and has to be considered deliberately.

## identity_crossrepo_review_test.go

### `TestIdentityCrossrepoReviewProducer`

TestIdentityCrossrepoReviewProducer is an opt-in loopback-only contract peer. Synthetic realm only: this is not a Keycloak/browser/Slack production proof.

- `var realmSign func(string, string, jwt.MapClaims) string`: The only simulated peer is the realm. Both repositories validate its real RS256 signatures; authorization and directory responses are never mocked.
- `people := map[string]string{"alice": "alice@acme.test", "bob": "bob@acme.test", "mallory": "mallory@else.te...`: Sign everyone in once, as the web app would, then place them.
- `var tx *sql.Tx`: Earlier xid mutates LAST: producer feed must be suspended, restored, whereas its current authoritative member remains suspended.

## identity_outage_test.go

### `TestIdentityOutageIsNotARefusal`

401 means the credential is bad: the gateway counts it against the caller's address and the web apps sign the person out. A database outage is neither.

### `TestPublicRoleAssignmentsStayAtPlatformScope`

A platform role gives no access inside an organization: the public route must not let its holder write org or team roles, their own included.

- `for _, path := range []string{"/api/auth/rbac/assignments?scope_id=x", "/api/auth/rbac/roles?organization_i...`: A filter that does not parse would otherwise widen the list.

## idp_sync_test.go

### `TestIdPSyncRoutesNeedAServiceTokenAndAreDispatched`

- `if w := do(proxy, http.MethodGet, path, "", "st_good"); w.Code != http.StatusServiceUnavailable {`: Authorized, but this replica has no database.
- `if w := do(proxy, http.MethodGet, "/api/auth/internal/idp-sync/run", "", "st_good"); w.Code != http.StatusN...`: Wrong methods are not claimed and fall through to the 404.

## internal_email_test.go

### `TestPopulateAdminFlags_InternalEmailGrantsAccessWithoutAdmin`

TestPopulateAdminFlags_InternalEmailGrantsAccessWithoutAdmin is the regression guard for the leaderboard lockout: a non-admin caller with an internal-domain email must get has_internal_access=true (is_admin stays false). Previously HasInternalAccess was assigned = isAdmin, so internal non-admins were wrongly denied /v1/usage (the usage leaderboard).

- `a := newAuthorizer("", false, nil)`: empty admin allowlist, no store
- `ID:    "0",`: no DB lookup (store is nil)

### `TestPopulateAdminFlags_UnverifiedInternalEmailGrantsNothing`

Anyone can type an address of an internal domain, so one nobody verified opens nothing.

### `TestEmailInDomains`

- `{"a@sub.corp.test", false},`: suffix is "@corp.test", not "corp.test" anywhere

### `TestInternalEmailDomainsDefault`

TestInternalEmailDomainsDefault confirms there is no built-in internal domain: with INTERNAL_EMAIL unset nobody is internal.

### `TestInternalEmailDomainsEnvOverride`

TestInternalEmailDomainsEnvOverride confirms INTERNAL_EMAIL overrides the default list so ops can adjust the allowed domains for both auth and core.

## mcp_handlers_test.go

### `TestMCPHTTPGrantLifecycle`

- `if email != "" {`: An empty email means no header: a present blank one is an assertion (see TestMCPStandardClientConnectsToPersonalOrganization).
- `decode(testContext, call("GET", "/api/auth/mcp/identity", access, "", "", ""), 200)`: A standard MCP client sends no email: the grant names the account.

## mcp_register_test.go

### `TestMCPStandardClientConnectsToPersonalOrganization`

AC1: a standard MCP client registers itself, starts an authorization with no organization_id, the member approves it for their personal organization (no MCP settings row: on by default), the client exchanges the code, and the resource resolves the grant without any email header.

- `redirectURI := "http://localhost:61234/callback"`: The client's listener came up on another port than it registered.
- `decodeMCP(testContext, fixture.call("POST", "/auth/mcp/authorize", login, "", "application/json", string(bo...`: Approval needs the organization the member chose.
- `for _, blank := range []string{"", "   "} {`: A supplied blank email is an assertion, and a wrong one: only an absent header means "the grant's account".

### `TestMCPRegisterHTTPRefusals`

AC2 over HTTP: refused metadata, bodies and rates.

### `TestMCPRegisterRateLimit`

- `{"192.0.2.1:1", http.StatusServiceUnavailable},`: admitted; the unconfigured service answers

### `TestMCPAuthorizeScopeDefaultAndRegisteredQuery`

A standard client may omit scope: the consent page receives the default (usage and insights, never summaries), and a present invalid scope is still refused. A registered https callback with a query keeps it through approval and denial.

- `for _, malformed := range []string{"&scope=%zz", "&scope=&scope=%zz", "&scope=%E0%A4%A"} {`: A supplied scope that does not decode is not an absent one: url.Values would drop the pair and hand out the default scope.

## mcp_service_token_handlers_test.go

### `TestMCPServiceTokenHTTP`

TestMCPServiceTokenHTTP drives the organization token surface and the gateway's identity call end to end over auth's router and a real schema.

- `if _, err := store.UpsertUser(ctx, identity.ExternalIdentity{EmailVerified: true, Provider: "local", Issuer...`: Neither may be acted for: one is in no organization, the other has never verified the email it would be named by.
- `decode(call("POST", tokens, owner, "", request), 409)`: MCP is still off for the organization
- `for _, role := range []string{"billing_admin", "member"} {`: Tokens belong to the organization: only its administrators manage them.
- `var principalKind, principalEmail string`: The organization's MCP principal is no person and no agent: no email, no membership, and nowhere in the agent list.
- `if refused := decode(call("GET", "/api/auth/mcp/identity", secret, "owner@example.test", ""), 403); refused...`: A new organization accepts a member only by delegation: the legacy email actor is off until an org.admin turns it on.
- `for email, want := range map[string]struct {`: Acting for a member: their identity, their own permissions capped by the token's — which here conveys both.
- `settings := "/auth/mcp/organization-settings"`: Identity domains: only org.admin sets them; an alias then names the member, and the grant says which address was asked for.
- `` decode(call("PUT", settings, owner, "", `{"organization_id":901,"enabled":true}`), 200) ``: Turning MCP off and on keeps the domains.
- `` agent := decode(call("POST", "/auth/service-accounts", owner, "", `{"name":"slack-jan"}`), 201)["agent"].(m... ``: Deleting an agent no longer touches the organization's tokens.
- `if gone := call("GET", "/auth/service-accounts/"+agent+"/mcp-tokens", owner, "", ""); gone.Code != 404 {`: The agent token routes are gone.

## membership_round4_handlers_test.go

### `TestMembershipSyncAndTeamTransferCarryCoresOrganization`

The two fields core now sends reach the store. A state fact's team_ids fill a team grant's missing organization id; a team transfer's organization_id locks the recipient's membership there, so a recipient disabled in that organization is refused 409 member_disabled. Real Postgres (TOKEVO_AUTH_TEST_DB_DSN).

- `c.Writer.WriteHeaderNow()`: a bare c.Status is not flushed to the recorder
- `rec := post("/api/auth/internal/organizations/4686/members", map[string]any{"user_id": member, "disabled": ...`: A disable state fact with core's team ids: the team grants get the org.
- `rec = post("/api/auth/internal/rbac/transfer-ownership", map[string]any{"scope_kind": "team", "scope_id": t...`: A team transfer to that disabled member, naming the organization.

## membership_sync_errors_test.go

### `TestMembershipSyncErrorMapsLastTeamOwnerTo409`

A disable refused because it would leave a team without a healthy owner is a 409 with the stable code core relays to the People page — not a 500 the outbox would retry forever.

## org_binding_handlers_test.go

### `rejectingServiceTokenRepo`

rejectingServiceTokenRepo is the smallest ServiceTokenRepository that lets requireServiceToken run for real: every credential is unknown unless the test names one, and the one it names carries the audience the test chose.

### `TestEnsureProvisioningIntentRequiresAServiceToken`

TestEnsureProvisioningIntentRequiresAServiceToken: POST "" on the intents route is the one shape a caller can drive with nothing but a user id in the body, and the intent it creates is what mints that user a personal org. The service-token gate is therefore the whole of its authentication, and this pins that the gate sits in front of the handler — a well-formed body with a missing, unknown or wrong-audience credential must be refused before the body is read.

The provisioning service is passed as nil on purpose: a request that gets past the gate answers 503 "unavailable" rather than 401/403, so any status other than the refusal is proof the gate was bypassed.

- `c, rec := ensureIntentRequestWith(t, "Bearer st_good")`: And the control: the accepted credential reaches the handler, which is what turns the nil service into 503 — proving the refusals above came from the gate and not from the missing service.

### `TestEnsureProvisioningIntentRejectsAMissingOwner`

TestEnsureProvisioningIntentRejectsAMissingOwner pins the one validation the handler itself performs on the body. Behind a service token there is no caller identity to match owner_user_id against — only core holds the token — so the handler's own check is the shape (a positive id) and the rest is the service's zero-org rule and the intents table's FK to users.

- `handleEnsureProvisioningIntent(c, &application.OrgProvisioningService{})`: The body is validated before the service is consulted, so a zero service is never reached on these inputs.

## org_lifecycle_handlers_test.go

### `fakeLifecycleStore`

fakeLifecycleStore records the calls the receiver makes and lets a test script the mirror's state (absent, tombstoned, already archived).

### `fakeLifecycleStore.mirrorPublicID`

mirrorPublicID is the subject the mirror row carries. Empty means "the mirror has no public_id yet", which the real store treats as not-a-mismatch rather than a refusal.

### `fakeLifecycleStore.archiveCalls`

- `archiveCalls []bool`: the `archived` argument of each call, in order

### `fakeLifecycleStore.TerminalizeOrganizationMirror`

TerminalizeOrganizationMirror models the real store's single transaction: the revocation and the tombstone succeed or fail together, so the fake has no way to express "revoked but not tombstoned".

### `TestOrgLifecycleSwitchIsTotal`

TestOrgLifecycleSwitchIsTotal proves applyOrgLifecycleFact handles every kind orgLifecycleKinds() declares. A kind added to core's authsync without a branch here would otherwise be answered 400 and the fact dropped.

### `TestOrgLifecycleReplayIsANoOp`

TestOrgLifecycleReplayIsANoOp: at-least-once delivery makes redelivery a certainty. The second archive changes nothing, is reported as not-applied, and is still recorded.

### `TestReversibleTransitionOnATombstonedOrgIsRefused`

TestReversibleTransitionOnATombstonedOrgIsRefused pins BS-11c: DELETED is terminal. A reordered or redelivered org.unarchived must not resurrect a tombstoned org, and the refusal must be RECORDED, not silently ignored.

### `TestOrgDeletedTombstonesAndRevokesInOneCall`

TestOrgDeletedTombstonesAndRevokesInOneCall: the tombstone and the key revocation are ONE transaction in the store, so the receiver makes one call and cannot observe a half-applied terminalization.

The two-statement version (revoke, then tombstone) left a window in which a key bound between them stayed LIVE on an org the caller had just been told was terminal — the PB-3 downgrade hazard, and unfixable by reordering.

### `TestOrgDeletedRetriesWhenTerminalizationFails`

TestOrgDeletedRetriesWhenTerminalizationFails: a failed transaction leaves nothing applied and must answer 5xx so core retries.

### `TestAppliedFactThatCannotBeRecordedIsRetried`

TestAppliedFactThatCannotBeRecordedIsRetried. The audit row is the only durable record on the auth side that a financial fact arrived. Answering 200 with it missing makes core mark the outbox row dispatched and never re-send — the silently-dropped event BS-11 forbids. So a record failure is a 5xx, and the retry is safe because the materializing writes are idempotent.

### `TestSubjectMismatchIsRefusedAndRecorded`

TestSubjectMismatchIsRefusedAndRecorded: the numeric org id and the canonical subject in one fact name DIFFERENT organizations. Applying either reading would revoke or tombstone the wrong org while the audit trail claimed the other — the corruption BS-3 exists to prevent. Fail closed.

### `TestMalformedSubjectIsRefused`

TestMalformedSubjectIsRefused: a non-empty check is not enough. Without the shape check any string — whitespace, a numeric id, another tenant's id — is accepted as the subject a tombstone and a key revocation get attributed to.

- `"prefix-org_0123456789abcdef",`: not anchored at the start
- `"org_0123456789abcdef-suffix",`: not anchored at the end

### `TestMissingSubjectVersionIsRefused`

TestMissingSubjectVersionIsRefused: subject_version is the order-carrier of BS-11a. A fact without one cannot be ordered against any other, so accepting it would put an unorderable row in the ledger of what auth saw.

### `TestMalformedOccurredAtIsRefused`

TestMalformedOccurredAtIsRefused: substituting now() for an unparseable timestamp silently rewrites the fact, and that timestamp is stamped into the tombstone and the audit row — a permanent financial record.

### `TestOrgMergedTombstonesTheAbsorbedSide`

TestOrgMergedTombstonesTheAbsorbedSide: the absorbed org is the subject under transition, and the survivor must be carried through to the audit record because auth has no alias table to resolve it in.

### `TestLifecycleFactWithoutABillingSubjectIsRefused`

TestLifecycleFactWithoutABillingSubjectIsRefused: BS-1 makes public_id the only org identifier a financial row may carry, so a fact without one cannot be replayed to billing later and is refused rather than half-applied.

### `TestLifecycleFactForAnUnmirroredOrgIsRecorded`

TestLifecycleFactForAnUnmirroredOrgIsRecorded is BS-11b's delete-before- create ordering seen from auth: the fact arrives for an org auth has never mirrored. Nothing to materialize, but the arrival is still durable.

### `TestOrgLifecycleDispatch`

TestOrgLifecycleDispatch covers the route matcher: the two live mount prefixes are accepted, an unknown kind under the mount is still claimed (so it cannot fall through to the core-compat proxy), and anything else declines.

### `TestOrgLifecycleRoutesRequireAServiceToken`

TestOrgLifecycleRoutesRequireAServiceToken: the receiver mutates tenancy and revokes credentials, so an unauthenticated call must never reach the store.

### `TestParseOrgLifecycleTime`

TestParseOrgLifecycleTime pins the asymmetry: an ABSENT timestamp falls back to receipt time (the fact still happened), a PRESENT-BUT-MALFORMED one is refused (substituting now() would silently rewrite a fact that is about to be stamped into a tombstone and an audit row).

- `if _, err := parseOrgLifecycleTime("2026-08-23T09:30:00.123456789Z"); err != nil {`: Go marshals time.Time with nanosecond precision, so the RFC3339 layout must accept a fractional second — core's payloads carry one.

## organizations_personal_test.go

### `TestListOrganizations_CarriesIsPersonal`

TestListOrganizations_CarriesIsPersonal: the switcher payload flags the D2 personal org from the mirrored column (mirrored from core), and the field is ALWAYS present so the web app reads a boolean, never an absence.

### `TestSyncOrganizationIsPersonalFallsBackToSlugShape`

TestSyncOrganizationIsPersonalFallsBackToSlugShape: a core older than the schema sends no is_personal at all, and only then is the slug shape consulted. An explicit value from a newer core is believed as-is — even when it disagrees with the slug — and the shape is the exact `personal-<32 hex>` PersonalOrgSlug mints, not the bare prefix a customer's org named "Personal" would also carry.

## organizations_test.go

### `orgRouter`

orgRouter builds a gin engine wired to the org handlers. orgs may be nil to exercise the "store unavailable" path. The authorizer resolves the caller's identity via the core fallback (store is nil), so callers pass a fake core.

### `TestListOrganizations_StoreUnavailable`

- `rec := orgRequest(t, orgRouter(t, "http://core.invalid", nil), http.MethodGet, "/v1/me/organizations", "", ...`: orgs == nil → 503 regardless of credential.

### `TestListOrganizations_RejectedCredentialIsUnauthorized`

A credential the store rejects (expired signature, malformed JWT, unknown subject) must answer 401 like every other authenticated surface — not the StatusBadGateway default. Verified live before the fix: an expired token got 502 from GET /v1/me/organizations and 401 from GET /v1/me/identity, so the SPA treated its own stale session as a backend outage instead of refreshing.

- `gin.SetMode(gin.TestMode)`: core-compat off and store nil → a.identity() returns ErrInvalidCredential, which is exactly what an expired/garbage bearer produces in production.

### `TestSetActiveOrganization_RejectedCredentialIsUnauthorized`

Same contract on the sibling handler — it shares callerUserID.

### `TestListOrganizations_MarksAnActiveOrgWhenNoneIsPersisted`

A caller who has never switched organizations has users.active_organization_id NULL, so the store reports active=false on every row. GET /v1/me/identity resolves one anyway (withDefaultActiveOrg), so the switcher showed no organization selected while every request acted inside one. Both now apply the same rule.

- `` if !strings.Contains(body, `"id":9,"public_id":"org_har","name":"Harbor","role":"member","active":true`) { ``: The store orders by name, and withDefaultActiveOrg takes the first — so the first row the store returned is the one that must be flagged.

### `TestListOrganizations_RespectsAPersistedActiveOrg`

An org the user HAS switched to stays the active one.

## password_handlers_test.go

### `stubDirectory`

stubDirectory answers the password grant by password value and treats every account lookup as "not found", which is all the handler mapping needs.

### `TestPasswordLoginPerAccountLimit`

- `` if w := postJSON(r, "/auth/password/login", `{"email":"other@example.com","password":"wrong password"}`); w... ``: Another account from the same address is still served.

### `resetDirectory`

A reset reports whether the other sessions were really ended, so the page never has to claim it.

## rbac_handlers_test.go

### `TestRBACErrorResponseMapsBothOwnerFloorsTo409`

Both owner floors must answer 409 on the PUBLIC route, not just the internal one. ErrScopeOwnerFloor fell through to the default and came back 500, which tells the caller "auth broke, retry" about a request that was understood and deliberately refused.

## service_account_capture_test.go

### `TestAgentCaptureModeOverHTTP`

TestAgentCaptureModeOverHTTP covers an agent's data-capture ceiling (auth the schema) through the real router and store: it is set at creation or by whoever manages the agent, refused to anyone else, validated, audited, and read live by the agent key's identity, which is what the gateway mints.

- `` code, inherit := call(asOwner, http.MethodPost, "/auth/service-accounts", `{"name":"pr-reviewer","first_key... ``: The default is inherit, and the agent key's identity says so.
- `code, created := call(asLead, http.MethodPost, "/auth/service-accounts",`: An agent can be created with capture off, so not one request is recorded before somebody remembers to change it.
- `` if code, body := patch(asMember, `"capture_mode":"inherit"`); code != 403 || body["code"] != "permission_de... ``: A member cannot change it; an unknown value is refused; the team's admin, who manages the agent, can. The key's identity follows at once.
- `` stale := fmt.Sprintf(`{"expected_revision":%d,"capture_mode":"off"}`, revision()-1) ``: The revision CAS covers it like any edit.
- `` if code, body := patch(asLead, `"description":"Reconciles payroll exports."`); code != 200 || agentOf(body)... ``: Editing the purpose leaves the ceiling alone.
- `_, activity := call(asOwner, http.MethodGet, "/auth/service-accounts/"+agentID+"/activity", "")`: Every change is its own audit event naming both values; an edit that does not touch the ceiling records none.

## service_account_integration_test.go

### `TestAgentsOverHTTP`

TestAgentsOverHTTP walks the whole agent lifecycle through the real router and store: who may create, what an agent key may reach, and that the agent survives its creator leaving.

- `lead := person("lead", "member", orgID)`: lead is an org MEMBER who is an admin of team 77, and also of team 99, which belongs to the other organization. otherLead admins team 88.
- `teamRole(owner, "owner", teamID, orgID)`: A team exists in an org when it has a team-scope assignment there: that is how auth knows a team (core owns the team itself).
- `if code, body := call(asMember, http.MethodGet, "/auth/service-accounts", ""); code != 200 || body["can_man...`: A member sees the list but cannot create, not even in a team.
- `if code, body := call(asOwner, http.MethodGet, "/auth/service-accounts", ""); code != 200 || body["can_mana...`: Authority follows the owner. The org owner reaches the organization and every team; the lead of team 77 reaches team 77 only.
- `` for _, req := range []string{`{"name":"lead-org-bot"}`, `{"name":"lead-other-team","team_id":88}`, `{"name"... ``: The lead is refused an organization agent, another team of the org, and a team they lead in a DIFFERENT organization (team ids are global).
- `` create := `{"name":"Release-Bot","description":"Cuts release notes.","team_id":77,"first_key":{"name":"ci",... ``: The team lead creates an agent in their own team, with its first key.
- `` code, orgBot := call(asOwner, http.MethodPost, "/auth/service-accounts", `{"name":"org-bot","first_key":{"n... ``: Only org owners and admins create organization agents.
- `_, leadList := call(asLead, http.MethodGet, "/auth/service-accounts", "")`: Each agent tells the caller whether they may manage it.
- `if code, _ := call(asLead, http.MethodGet, "/auth/service-accounts/"+agentID+"/keys", ""); code != 200 {`: The lead manages their team's agent...
- `_, orgGot := call(asLead, http.MethodGet, "/auth/service-accounts/"+orgBotID, "")`: ...but nothing on the organization agent, and another team's lead nothing on team 77's agent. Reading one agent stays open to members.
- `asAgent := cred{apiKey: secret}`: The agent key authenticates as the agent, in its team, with no personal-key classification: the client is observed per request.
- `for _, probe := range [][2]string{`: ...and reaches nothing else in auth.
- `if code, _ := call(asOutsider, http.MethodGet, "/auth/service-accounts/"+agentID, ""); code != 404 {`: Another organization's admin cannot see it.
- `` mustExec(`DELETE FROM rbac_assignments WHERE principal_id=$1`, fmt.Sprint(lead)) ``: The creator leaves the organization: the agent keeps working.
- `if code, body := call(asOwner, http.MethodPost, "/auth/service-accounts/"+agentID+"/disable", ""); code != ...`: Disable refuses the key at once; enable restores it.
- `_, got := call(asOwner, http.MethodGet, "/auth/service-accounts/"+agentID, "")`: Edit under the revision CAS.
- `` code, minted := call(asOwner, http.MethodPost, "/auth/service-accounts/"+agentID+"/keys", `{"name":"rotatio... ``: Keys: mint, list, revoke; members cannot list them.
- `rotation := cred{apiKey: minted["secret"].(string)}`: Delete revokes everything and frees the name.
- `var memberships, assignments int`: The backing principal is never a person: no membership, no role.

## signin_settings_handlers_test.go

### `signInRouter`

- `r.Any("/*path", func(c *gin.Context) {`: A zero Store is enough: every branch tested here answers before the store is touched (the writes themselves are covered against Postgres).

### `TestResettingSignInSettingsSeparatesBadKeysFromFailures`

A bad key is the caller's mistake; a store failure is not.

## token_handlers_test.go

### `TestRefreshKeepsTheAccountTheClientNamed`

Two apps share the API host in one browser: the cookie is the other account's, and each app sends its own token.

### `TestCookieOriginDenialPrecedesAllSessionEffects`

- `svc, repo, _ := cookieTestService(t)`: A present empty cookie cannot select an origin-less JSON client path.

### `TestSessionCookiesAndExpirations`

- `r := gin.New()`: Host and forwarded scheme never control cookie policy.

### `TestRefreshOutageIsNotARefusal`

An outage says nothing about the credential: 401 would sign the person out.

## user_admin_handlers_test.go

### `TestInternalUserActionFromPath`

- `{"/api/auth/internal/users/42/system-key", 42, "system-key", true},`: The shared /internal/users/{id}/ prefix also carries system-key; the parser returns it so the dispatcher can decline and let the api-key route claim it.

## user_directory_handlers_test.go

### `TestInternalUserPathSegmentsKeepsDeeperVerbs`

- `id, segments, ok := internalUserPathSegments("/api/auth/internal/users/7/sessions/revoke")`: The revoke verb is two segments deep; the sibling parser in user_admin_handlers.go fixes the count at two and would reject it.

### `TestDirectoryDispatcherDeclinesItsSiblingsRoutes`

The directory dispatcher shares its prefix with two siblings. It must decline everything it does not own, or the suspend verbs and the system-key mint stop working.

- `{http.MethodGet, "/api/auth/internal/users/1/sessions/revoke"},`: Right shape, wrong verb: a GET on the revoke path is not a read.
- `{http.MethodPost, "/api/auth/internal/users/1/api-keys"},`: Right verb, wrong shape.

### `TestDirectoryRoutesRefuseAnUnauthenticatedCaller`

Every route it does own must demand a service token before it touches the store — the whole surface reads other people's accounts.

- `if rec.Code == http.StatusOK {`: nil service-token service answers 503; what matters is that it never fell through to the store with no credential checked.

## user_directory_platform_roles_test.go

### `TestPlatformRoleRoutesRequireServiceToken`

The platform-role reads answer about other people's standing, so they sit behind the same service token as the rest of the directory.
