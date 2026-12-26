# tokevo-web/src/services

## admin-service.ts

The platform-wide usage service was removed with the cross-org /usage pages. Those answered across every organization — the Platform side of the wall — and the same surface ships in the tokevo-admin console. This application reads usage only through the org-scoped services in usage-limits-service.ts.

Organization Admin — active-org member & settings management.

Targets /v1/admin/active-org/\* (org.admin at org scope), which operates on the caller's ACTIVE organization. This is the ONLY member/settings surface: the platform-scoped singleton /v1/admin/organization/\* that used to sit beside it was retired with the Platform -> Organization wall, because it let a platform grant read and write one org's internals. A platform operator reaches an org's members by impersonating its owner.

### `userManagementService`

- `` return fetchJsonWithAuthShared<UserProfile>(`${TOKEVO_API_BASE_URL}auth/me`); ``: Shared: several components ask at boot; one request answers them.

### `apiKeyService`

- `listApiKeys: async (`: Without ids: the caller's inventory (system keys only when asked). With ids: just the named keys, system keys included — so a page that needs a few key NAMES never downloads the whole inventory (a production account can hold thousands of expired CLI keys). At most 200 ids per request.
- `bindApiKey: async (`: POST /auth/api-keys/{id}/bind — the A2b migration path for a key that has no payer.

  The organization is OPTIONAL here and required by the backend only when it cannot resolve one: omitting it binds to the caller's active org, which is the binding the service would resolve for them anyway. It refuses to guess when that is ambiguous (400 `organization_required`) rather than picking one, because the binding is permanent and decides who pays.
- `` `${TOKEVO_API_BASE_URL}auth/api-keys/${encodeURIComponent(keyId)}/bind`, ``: ESCAPED, not interpolated. A key id is server-issued, but building a URL by concatenation makes that an assumption rather than a property — and this one names an endpoint that changes who pays for a key.
- `setAgent: async (`: PUT /auth/api-keys/{id}/agent — the classification-only edit (auth the schema). Owner-only on the server; it changes nothing but the agent columns, and the new assignment applies to requests admitted after the write. The server compares expected_revision and answers 409 agent_revision_stale when another client changed it first.
- `listAgentAssignments: async (`: GET /auth/api-keys/agents — the sanitized key→agent projection the Agents page joins to usage. scope=me is the caller's own keys; scope=org needs organization usage authority and names foreign keys/owners only when the caller holds org.admin (can_view_identities). No secrets travel.

  The default answer lists each group's ACTIVE keys (capped); pass includeInactive to also receive the expired, disabled and revoked keys the caller may see (capped separately). Counts are complete either way.

### `AgentAssignmentKey`

AgentAssignments is the wire shape of GET /auth/api-keys/agents.

### `AgentAssignmentGroup.agent_id`

Empty for the Unassigned group.

### `AgentAssignmentGroup.linked_keys`

Current facts, distinct from historical usage attribution. linked_keys counts ACTIVE keys (able to call); expired, disabled and revoked keys are counted separately, so the four sum to the whole assignment.

### `AgentAssignmentGroup.linked_owners`

Distinct owners of the active keys.

### `AgentAssignmentGroup.keys`

The keys the caller may see: active first (at most 100, by name), then — only when requested with includeInactive — inactive ones (at most 100, most recently revoked / disabled / expired first).

### `AgentAssignmentGroup.keys_omitted`

Active visible keys the cap left out.

### `AgentAssignmentGroup.inactive_keys_omitted`

Inactive visible keys not in `keys`: all of them unless includeInactive.

### `AgentAssignments.historical`

Identities that were assigned in the organization at some point but have no current key: a retired agent whose usage rows still exist.

### `usageService`

- `listMyRequests: async (query: RequestsQuery): Promise<GenerationPage> => {`: Recent generations, cursor-paginated (newest first).
- `getMyKeyUsage: async (`: Per-key aggregates for the caller's traffic.

### `OrgInvite`

OrgInvite is an outstanding or consumed invitation into the active org.

### `OrgInvite.role`

Org invite vocabulary, closed by auth's invite_requests CHECK: admin | billing_admin | member. manager was retired there.

### `OrgInvite.invite_token`

Manual sharing fallback, present only on creation. Listings omit it.

### `OrgTeam`

Teams — an organization's grouping of its own members. Backed by /v1/admin/active-org/teams; gated on org.admin at org scope like the rest of this surface.

### `OrgTeam.parent_id`

Structure. parent_id null is a top-level team; depth is the number of ancestors; path_\* run from the root to this team inclusive. descendant_member_count is distinct people on this team or beneath it.

### `OrgTeam.children`

Present only on the tree view.

### `OrgTeamKind`

A table-driven team label. System kinds have no organization_id and cannot be edited; an organization adds its own.

### `OrgTeamDeleteImpact.children`

Archived sub-teams are listed too: they block a delete like live ones.

### `OrgTeamMember.role`

TEAM roster, closed by core's team_members CHECK. No billing_admin: spend delegation is an ORGANIZATION concern, and the team CHECK does not admit it.

### `organizationTeamsService`

- `move: async (teamId: number, parentId: number | null): Promise<OrgTeam> =>`: Re-parent a team and its whole subtree; null makes it top-level.
- `listMembers: async (teamId: number, opts: { includeDescendants?: boolean } = {}): Promise<{ data: OrgTeamMe...`: include_descendants lists the rosters of the team AND every team beneath it; each row's team_id says which team the person came through.
- `upsertMember: async (`: Owner is not assignable here — the backend refuses it. Ownership moves through transferOwnership so core's owner_id and auth's owner assignment change together.

### `MemberWriteResult`

A People write's outcome: applied, or committed but not yet applied by auth.

### `memberWriteResult`

Normalizes a People write's body: 202 {"state":"pending", member?} or the row (or nothing, 204).

### `organizationActiveService`

- `listMembers: async (opts: { includeTeams?: boolean } = {}): Promise<{ data: OrganizationMember[] }> =>`: The owner and admins also get the members disabled in this organization (disabled_at set); pickers that offer people for new grants drop them with activeMembersOnly. includeTeams adds each member's team places.
- `listSuspendedMembers: async (): Promise<{ data: OrganizationMember[] }> =>`: Members whose ACCOUNT the platform suspended (every organization). The roster leaves them out; administrators see them read-only (org.admin).
- `disableMember: async (userId: string | number): Promise<MemberWriteResult> =>`: People settings writes. Core decides who may act on whom (owner_required, self_member_mutation) and answers 200/204 once auth applied the change, 202 {"state":"pending"} when auth did not acknowledge it in time (committed; delivered later — the roster marks the row sync_state "pending"), 409 with auth's code (last_team_owner) when auth refused it.
- `listInvites: async (): Promise<{ data: OrgInvite[] }> =>`: Invitations The org's front door. Gated on org.admin at org scope like the rest of this surface, so a platform admin with no standing here is refused.
- `listDomains: async (): Promise<OrganizationDomain[]> => {`: Verified domains (/v1/admin/active-org/domains): proof by DNS TXT record before email auto-join trusts a domain.
- `` getSSO: async (): Promise<SSOState> => fetchJsonWithAuth<SSOState>(`${ADMIN_ACTIVE_ORG}/sso`), ``: Enterprise single sign-on (/v1/admin/active-org/sso): the organization's own OIDC or SAML provider, limited to its verified domains.

### `SSOServiceProvider`

What the organization registers at its identity provider.

### `SSOInput`

The client secret is write-only: blank on an edit keeps the stored one.

### `OrganizationDomain`

One email domain an organization claims. `pending` until a DNS TXT record named record_name with value record_value proves control; only a `verified` domain with auto_join on enrolls people who sign in with it.

## agent-service.ts

Agents on service accounts.

An agent is a service account the ACTIVE organization owns, optionally inside one team. Every call acts in the server-asserted active organization. Reads need org.members.view (every member). Writes follow the agent's owner: an organization agent needs org owner/admin (org.agents.manage); a team's agent needs that or the team's owner/admin (team.admin at that team). The server says what the caller may do (can_manage, can_manage_org_agents, manageable_team_ids); the UI follows it. Secrets come back exactly once, from the two create calls.

### `AgentCaptureMode`

An agent's own data-capture ceiling. It can only lower what the organization's data capture records for this agent's keys: the server enforces it on every request, so no client header or tag raises it.

### `ManagedAgent.principal_user_id`

token_usage.user_id for this agent's requests; usage and the clients seen on its keys filter on it.

### `ManagedAgent.can_manage`

The caller may change this agent, its keys and its lifecycle.

### `ManagedAgent.capture_mode`

Data-capture ceiling; absent from an older server means inherit.

### `ListAgentsResponse.can_manage`

The caller may create an agent somewhere in the organization.

### `ListAgentsResponse.can_manage_org_agents`

The caller may create organization-owned agents and manage every agent (org owner/admin).

### `ListAgentsResponse.manageable_team_ids`

Below org standing: the teams whose agents the caller creates and manages (their team.admin teams).

## analytics-service.ts

The customer app mounts three scope levels of the usage analytics API. The platform level is deliberately absent: it answers across every organization, which is the Platform side of the wall, and lives in the admin console (tokevo-admin) instead.

```text
me    /v1/usage/me/analytics                 the caller, every credential
team  /v1/usage/teams/:teamId/analytics      a team the caller is on (member view)
      /v1/admin/active-org/usage/analytics   pinned to team_id (org-admin view)
org   /v1/admin/active-org/usage/analytics   org admins (org.usage_limits.manage)
      /v1/usage/active-org/analytics         members of an org whose member_usage_transparency resolves on (default; per-org opt-out)
```

### `VALUE_DOCS`

Where the analytics Value tab sends a reader who has no outcomes yet.

### `fetchBlobWithAuth`

The FOCUS export is a file, not JSON: fetch it with the app's credentials and hand the body back as a blob for the browser to save.

### `KeyLabeler`

Resolves an API key id to its name; undefined when the caller cannot name it.

### `AnalyticsIdentity`

Identity the cache is partitioned by. Every source key carries it, so an answer fetched as one principal (or inside one organization) is never shown to another after a sign-in, an org switch or an impersonation — the cache lives for the SPA's lifetime, not the session's.

### `pinCacheKey`

Pinned filters are part of the cache identity: sorted so insertion order cannot fork the cache, and prefixed with ":" only when something is pinned, so an empty pin set shares the unpinned source's entries instead of becoming a second identity for the same data.

### `pinnedOrgAnalyticsSource`

The active organization's surface narrowed to an entity the caller may not remove: a team's member, one member, one agent. The pins ride as hidden filters so the page is the scope rather than a removable chip, and the cache key carries them so two pins never share an answer.

### `pinnedTeamAnalyticsSource`

One team's member surface narrowed to an entity inside it, e.g. one of the team's agents for that team's owner or admin. The server gates the surface on team membership and keeps every filter inside the team; the pins ride as hidden filters and are part of the cache identity, as in pinnedOrgAnalyticsSource.

### `teamAnalyticsSource`

One team of the active organization. Org admins read it through the org surface pinned to the team (they need not be on the roster); everyone else reads the member surface, which the server gates on membership.

- `const extraParams = opts.includeDescendants ? { include_descendants: "true" } : undefined;`: Widening to the subtree is part of the cache identity: the same team's direct figures and its rolled-up figures are different answers.

### `orgAnalyticsSource`

The active organization: admins get the full surface, members the aggregate view.

### `MyTeam.parent_id`

Structure, so a picker can show where the team sits.

### `teamPathLabel`

"Engineering / Platform / Field Tools" — the name alone when the team is top-level.

### `analyticsTeamsService`

The teams the caller is on. Defaults to the active organization (the member analytics picker); pass organizationId to ask about another organization the caller belongs to, which is what the key-creation form needs — a key's payer can be an organization the browser has not switched to, and its team has to come from the payer. The server refuses an organization the caller is not a member of with 403 rather than answering an empty list.

### `orgMemberAnalyticsAvailable`

Probes the member-facing organization surface. It answers only for the platform default org (403 elsewhere), so the page hides the Organization scope from members of other orgs rather than showing a wall of errors.

## applications-service.ts

### `OrganizationApplication`

Connected applications: an application such as example-app signs people in through the realm with its own client and asks auth whether they may enter it in an organization. An organization admin enables it and issues it directory tokens; each member decides whether it may act for them on the MCP resource (a delegation).

### `applicationsErrorMessage`

applicationsErrorMessage turns an auth refusal into a sentence.

### `orEmpty`

A deployment with no applications answers 404: an empty list, not an error.

## billing-service.ts

The gateway-facing billing surface: the wallet read and the deposit flow. Everything here goes through the gateway, which routes `/v1/billing/*` to the billing service and gates it on `org.billing.view` (reads) / `org.billing.manage` (writes).

### `BillingUnavailableError`

BillingUnavailableError: this deployment ships no billing service (Tokevo Lite advertises `billing_enabled: false`), so no request was sent. It is a deployment fact, not a customer credit refusal and not an outage.

### `assertBillingAvailable`

Every billing request passes here first; the gateway would 404 anyway.

### `BillingRefusalError`

BillingRefusalError carries the billing service's or core's refusal envelope intact.

The shared `fetchJsonWithAuth` reads `{code, error, message}` and throws an `ApiError` with the message — which is right for every other surface and wrong for this one. A billing refusal's actionable half lives in `billing.code` and `billing.top_up_url`, and the billing service's own errors nest the code under `error.code`. Both shapes are flattened here so a caller gets ONE thing to switch on.

The verbatim `message` is preserved rather than replaced with UI copy: C1 writes distinct, deliberately-worded text per refusal code, and rewriting it here would mean two places disagreeing about what a customer is told.

### `ACTING_ORGANIZATION_HEADER`

ACTING_ORGANIZATION_HEADER is the gateway's assertion of WHOSE billing this response is about (`contract.ActingOrganizationHeader`).

It carries the NUMERIC organization id the gateway resolved and minted into the delegation token — the same value, read after the platform-scope zeroing and after the decision binding was verified, so it cannot disagree with the token or with what Auth decided. The gateway strips it from the inbound request and from every upstream response, so it is an assertion the gateway is the only possible writer of.

### `BillingScopeError`

BillingScopeError: this response cannot be shown to the customer, because this client cannot establish whose money it is about.

The acting organization is server-side session state. This client asks for "my billing" and the gateway decides whose — and another tab, or another device, can change that answer between the moment this client decides to ask and the moment the gateway answers. Before the header existed nothing on the wire named the tenant a response belonged to, so this app could only narrow that window (refuse to issue during a switch, re-confirm before a purchase) and never close it.

`status` and `bodyParsed` travel because a caller that MUTATES — the purchase POST — has to tell three cases apart, and they are not the same at all:

- a definitive refusal (4xx), which proves nothing was created;
- a 2xx whose body was unreadable, where a purchase was created for a tenant nobody here can name and this client does not even have its id;
- a 5xx or a scope error over an indeterminate answer, which proves nothing either way.

Only the first is safe to report and walk away from. Deciding that from the error alone is impossible without these fields, and guessing it wrong means either a wedged browser or an unattributed purchase nobody chases.

### `BillingScopeError.expectedOrgId`

The organization the caller BELIEVED it was acting as.

### `BillingScopeError.status`

The HTTP status the answer carried.

### `BillingScopeError.bodyParsed`

False when the body could not be read as JSON at all.

### `BillingScopeError.body`

The parsed body, kept so a caller can still name what the wrong tenant's answer was ABOUT — a deposit created for an organization the customer did not choose is one the customer still has to be told the id of.

### `BillingScopeMismatchError`

BillingScopeMismatchError: the gateway named a tenant, and it is not ours.

Both ids travel because the useful sentence is "you are looking at 7 and this answer is about 12", not "something is wrong".

### `BillingScopeMismatchError.assertedOrgId`

The organization the gateway says it actually scoped the request to.

### `BillingScopeUnreadableError`

BillingScopeUnreadableError: the gateway named a tenant in a way this client cannot read.

IT IS NOT THE SAME AS SILENCE, and that distinction is the whole reason this class exists. An ABSENT header means nobody told us — an older gateway, or a deployment that does not expose it cross-origin — and this app has always worked without being told. A header that is PRESENT and malformed means the one channel that is supposed to carry this fact is malfunctioning, and "malfunctioning" is not evidence that the answer is ours. Reading it as silence would let the exact cross-tenant body the assertion exists to catch through, on the strength of a value being unparseable.

### `BillingScopeUnreadableError.rawValue`

The value that arrived, verbatim, so an operator can see what to fix.

### `BillingScopeAssertion`

BillingScopeAssertion is what the gateway said about the tenant, if anything.

`attributed` is the fact worth having: this response is PROVABLY about the organization the caller named. It is not merely the absence of a mismatch — see the fail-soft rule on `assertActingOrganization`.

### `BillingScopeAssertion.assertedOrgId`

The organization the gateway named, when it named one.

### `assertActingOrganization`

assertActingOrganization checks the gateway's tenant assertion. It is deliberately asymmetric, and the axis is PRESENCE rather than validity:

```text
ABSENT      → "unverified", and the call goes through.
PRESENT     → it must parse and it must be ours, or nothing is returned.
```

ON ABSENCE IT FAILS SOFT. That is what every gateway predating D2 sends, and what a deployment sends whose CORS configuration does not expose the header to this origin. Failing closed there would take the billing screen out for every such deployment — including the org trying to find out why its requests are being refused — in exchange for protection against a race the existing narrowing (refuse during a switch, re-confirm before a purchase) already covers as well as it ever did. An absent header leaves this app exactly where D1 left it: with a NARROWED window, not a closed one, and no tenant guarantee.

ON ANYTHING PRESENT IT FAILS CLOSED, disagreement and gibberish alike. A response about another tenant is not a degraded answer to our question, it is a confident answer to a different one — a balance, a purchase history or a deposit belonging to org B painted onto a screen labelled org A is actionable and wrong. And an unreadable value is not silence: silence means nobody told us, where a malformed value means the channel that is supposed to tell us is broken. Treating the second as the first would let the very cross-tenant body this check exists to catch through, on the strength of the assertion being corrupt — which is the one circumstance in which it is least trustworthy.

- `const raw = response.headers?.get?.(ACTING_ORGANIZATION_HEADER);`: `headers` is optional-chained because a test double and a synthetic Response are both legitimate callers, and neither is a lie about a tenant: a `Headers` that exists returns null for a header it does not carry, so "no headers object at all" and "header not set" are the same answer.
- `if (!Number.isSafeInteger(asserted)) {`: An id past 2^53 cannot be compared for equality after `Number`, so it is unreadable rather than merely large — refusing is the only answer that does not risk two different organizations comparing equal.

### `request`

request performs one billing call, verifies whose tenant it was about, and normalizes both refusal envelopes.

TWO SHAPES ARRIVE ON THIS SURFACE and neither is the shape `fetchJsonWithAuth` parses:

```text
core (C1):    {"error": "<code>", "message": "...", "billing": {...}}
billing (B*): {"error": {"code": "...", "message": "...", ...}}
```

Reading only one of them would degrade every differentiated 402/403/422 into an opaque failure with no code to act on — which is the same accuracy failure core's own client had to fix when it learned to read both.

THE TENANT IS CHECKED BEFORE THE REFUSAL IS RAISED, on every response and not only on the successful ones. A 402 answered for another organization is still an answer to a question this client did not ask, and rendering it would tell a funded customer they have no credit.

- `let body: unknown = null;`: The body is read ONCE, before any decision, because a stream can only be consumed once and both the refusal path and the scope path need it.
- `let parseFailed = false;`: A BOOLEAN, not a truthiness test on the caught value. A promise may reject with `undefined`, and `if (parseError)` would then quietly treat an unreadable body as a readable one.
- `parseFailed = true;`: A non-JSON body (a proxy error page, a truncated response) leaves the status as the only fact, which is still worth reporting accurately.
- `if (parseFailed) throw parseError;`: A 2xx whose body is unreadable is a failure, not an empty answer: returning null here would let a caller treat "the response was garbage" as "the wallet has no figures".

### `refusalFrom`

refusalFrom flattens whichever envelope arrived into one error.

- `if (raw.error && typeof raw.error === "object") {`: The billing service's nested form.
- `retryable:`: THE SERVICE'S OWN WORD FIRST. A retry-after is the service saying "this may succeed later", so it implies retryable — but an explicit `retryable` is a statement rather than an inference, and wins.
- `balance_url: nested.balance_url,`: THE REMEDY TRAVELS WITH THE REFUSAL. Dropping these because the envelope happened to nest them meant a 402 reached the customer carrying the reason and not the one link that fixes it.
- `const code =`: Core's flat form, where `error` IS the code.

### `billingService`

EVERY METHOD TAKES THE ORGANIZATION THE CALLER BELIEVES IT IS ACTING AS.

It is not sent — there is no request parameter that could carry a payer, and there must not be (PB-5: a caller-selectable payer is a spoof). It is the CLAIM the gateway's answer is checked against. Making it a required parameter rather than an option is the point: a billing call issued by code that cannot say whose money it is about is a call nobody can verify.

- `getCredits: async (orgId: number): Promise<BillingCredits> =>`: GET /v1/billing/credits — the wallet, as of `as_of`.
- `getDepositQuote: async (orgId: number, amount: string, currency: string, clientOperationKey?: string): Prom...`: POST /v1/billing/deposits — start a purchase.

  The client operation key is minted by the CALLER and is mandatory. A purchase endpoint without one cannot distinguish a retry from a second purchase, so a network blip becomes a double charge; the backend refuses the call rather than guessing, and this signature makes that unmissable.

  `onScope` is how the ATTRIBUTION reaches the caller. It is an observer rather than a return value because the deposit response is the billing service's own DTO and stays that: merging a client-side fact into it would put a field on an object every other line of this app treats as "what the backend said". The store needs it for one decision — whether a purchase it could not otherwise place is nonetheless provably this organization's — and a caller that does not pass it is simply left where D1 was.
- `headers: { "Idempotency-Key": payload.client_operation_key },`: The key also travels as the header every Stripe-shaped SDK expects, so an intermediary that retries on our behalf carries it too.
- `getReceipt: async (orgId: number, depositId: string): Promise<Blob> => {`: Authenticated, scoped HTML receipt; never send credentials to a supplied URL.
- `getDeposit: async (orgId: number, depositId: string): Promise<BillingDeposit> =>`: GET /v1/billing/deposits/:id — the support-grade view of one purchase.
- `listDeposits: async (`: GET /v1/billing/deposits — the ACCOUNT's purchase history, one page of it.

  This is the endpoint that makes a history a history. Until D2 the billing service published a create and a by-id read and no list, so this screen could only render the purchases THAT BROWSER had started, out of a local record, and had to say so. A purchase made on a phone, by a colleague, or before a cache clear was simply absent — and absent is what a customer hunting a missing payment reads as "you never took my money".

  THE CURSOR IS WHOLE OR REFUSED — never quietly dropped. The service answers 422 to half a keyset rather than interpreting it as "start again from the newest", and this refuses it before the request for the same reason. An earlier version silently omitted BOTH halves when only one arrived, which produced exactly the silently-restarted page the contract exists to prevent: the caller believes it is reading page four and is handed page one, so rows repeat, and a repeated row in a payment history is indistinguishable from the double charge somebody opened this screen to check for.

D2: card entry, saved cards, auto top-up

Every call below still takes the organization the caller believes it is acting as, for the same reason the reads above do: a saved card or an auto top-up rule painted onto the wrong tenant's screen is actionable and wrong. The config read is the one exception in spirit — it is deployment-wide — but it travels through the same `request` so the tenant check is applied uniformly and a gateway that asserts a tenant on it is still believed.

- `getConfig: async (orgId: number): Promise<BillingConfig> =>`: GET /v1/billing/config — how this deployment takes a card.
- `listPaymentMethods: async (orgId: number): Promise<BillingPaymentMethod[]> =>`: GET /v1/billing/payment-methods — the saved cards.
- `createSetupIntent: async (`: POST /v1/billing/payment-methods/setup-intents — start saving a card.

  The operation key is minted by the CALLER, exactly as for a purchase: a retried "Add a card" must replay the same setup intent rather than leave two open.
- `setDefaultPaymentMethod: async (`: PUT /v1/billing/payment-methods/:id/default
- `removePaymentMethod: async (`: DELETE /v1/billing/payment-methods/:id

  Answers 409 when auto top-up is on and this is the last card — the rule is the service's, and the refusal travels back whole so the screen can say which of the two to change.
- `getAutoTopup: async (orgId: number): Promise<BillingAutoTopup> =>`: GET /v1/billing/auto-topup
- `putAutoTopup: async (`: PUT /v1/billing/auto-topup

  Answers 422 when enabling without a default card. The amounts are decimal strings on the wire, like every other amount here.

### `parseConfig`

parseConfig refuses a config it cannot act on.

`card_entry` decides which purchase flow this screen runs, and defaulting an unrecognised value to either would run a flow the deployment did not ask for — Checkout against a service that will answer with a client secret, or the Payment Element against one that will answer with a URL. Both fail late, at the payment step. Refusing here fails early, with a banner.

- `const providers: Record<string, Record<string, unknown>> = {};`: The providers map (MP-11). A service that predates it published only the Stripe key, so the map is synthesised from that; a service that publishes it is believed as-is, including an empty map for a deployment selling nothing.
- `if (Object.keys(providers).length > 0) {`: A service that publishes the map also names its default (MP-5); one that names none — or one absent from the map — is refused rather than guessed.
- `defaultProvider = "stripe";`: A service that predates the providers map has exactly one provider.
- `if (providers.airwallex && !(providers.airwallex.env === "demo" || providers.airwallex.env === "prod")) {`: A published Airwallex needs a usable environment whatever the card-entry mode: its hosted checkout is launched by its SDK, which cannot start without one, so this fails early rather than at the purchase.
- `if (raw.card_entry === "elements" && defaultProvider !== "") {`: Elements mode needs the DEFAULT provider's browser half: Stripe's publishable key, or an Airwallex environment. Refusing here fails early, with a banner, rather than at the payment step with a form that cannot mount.
- `...(publishesProviders ? { takes_payments: Object.keys(providers).length > 0 } : {}),`: Only a service that PUBLISHES the map can say it sells nothing: it does so with an empty map, exactly when it mounted no deposit surface. A service that predates the map says nothing either way.

### `parsePaymentMethods`

parsePaymentMethods refuses a list it cannot read, for the same reason `parseDepositPage` does: an unreadable answer rendered as "no cards" invites the customer to add one they already have.

### `parseAutoTopup`

parseAutoTopup refuses a rule whose amounts arrived as numbers.

A JSON number is a double, so a threshold that arrived as one may already have lost digits; stringifying it here would reconstruct plausible-looking ones. The contract is decimal strings and a response that broke it does not get to look as though it kept it.

### `parseDepositPage`

parseDepositPage refuses a page it cannot trust instead of degrading it.

THE EMPTY LIST IS THE DANGEROUS VALUE ON THIS SURFACE. Everything downstream rests on being able to tell "this account has no purchases" from "nobody could read them", and a shape-tolerant reader destroys that distinction silently: a 2xx carrying `null`, `{}` or `{"deposits": null}` would become zero rows, and zero rows presented as the account's own answer is the screen telling a customer hunting a missing payment that it never happened.

So a malformed page THROWS, which routes it to the same place a 503 goes — the store's list-error state, the honest banner, and this browser's local record as an explicitly-labelled fallback.

The cursor is checked as a WHOLE for the same reason it is sent as one: a `next` with one half missing would be carried into the following request and refused there, or worse, dropped and turned into a repeat of page one.

- `if (typeof id !== "string" || id === "") throw malformed("a row has no id");`: A row with no id cannot be keyed, ordered against a newer snapshot, or rendered — and skipping it would silently shorten the history.
- `if (!Number.isInteger(raw.page_size) || (raw.page_size as number) <= 0) {`: `page_size` is required by the contract, and a page missing it is not a page — inventing a value here (an earlier draft defaulted to 0) let a bare `{"deposits": []}` from something that was not the billing service at all pass as an authoritative empty history.
- `if (`: TRIMMED non-emptiness, because `listDeposits` trims before deciding "both or neither": a whitespace-only half accepted here would be judged absent there, and the follow-up request would silently restart from the newest page — the exact repeat this validation exists to prevent.

### `DEFAULT_CHECKOUT_ORIGINS_BY_PROVIDER`

DEFAULT_CHECKOUT_ORIGINS are the hosted-page origins of the payment providers this deployment may sell credit through, PER PROVIDER. Stripe's hosted checkout lives on exactly one origin. Airwallex mints no URL — its hosted page is launched by its own SDK from the intent id and client secret — so it has no origin to allow here; the origins its hosted page may return from are plan §10 Q3 and are deliberately EMPTY until answered (fail closed).

`TOKEVO_CHECKOUT_ORIGINS` overrides the union — a comma-separated list — so a deployment that changes provider or region changes CONFIGURATION rather than bypassing the check.

### `configuredCheckoutOrigins`

configuredCheckoutOrigins is the operator's allow-list, EXACTLY as configured — and separately from the default, because the two are not interchangeable for the `http:` rule below: a loopback origin has to be named explicitly to be accepted, and the default names nothing.

An entry is `origin` or `provider=origin`. A PREFIXED entry applies to that provider only, so a dual-provider deployment can name both hosted origins without letting a URL produced by one provider open on the other's origin (MP-4). A bare entry applies to every provider EXCEPT Airwallex, whose hosted-page origins are not built in: they are admitted only when an operator names them for Airwallex explicitly (`airwallex=https://…`). When the caller does not know the producing provider (legacy call sites), every entry applies.

### `allowedCheckoutOrigins`

- `return provider ? [...DEFAULT_CHECKOUT_ORIGINS_BY_PROVIDER[provider]] : DEFAULT_CHECKOUT_ORIGINS;`: Scoped to the provider that produced the URL when the caller knows it: an Airwallex hand-back must not be admitted by Stripe's default origin.

### `buildCheckoutOrigins`

The build's own allow-list, as `TOKEVO_CHECKOUT_ORIGINS` set it.

### `isLoopbackHost`

isLoopbackHost is the ONLY hostname family `http:` is ever accepted for.

It is a literal list rather than a "private network" heuristic: `localhost` and the IPv4/IPv6 loopback addresses cannot leave the machine, so a payment session sent to one is not in plaintext on any wire. A LAN address is, and a DNS name that happens to resolve to loopback is a claim this app cannot check.

### `checkoutRedirectTarget`

checkoutRedirectTarget validates a checkout URL before the browser is sent to it, and returns null when it must not be.

This is a TOP-LEVEL NAVIGATION away from an authenticated origin, and "the backend sent it" is a provenance argument rather than an invariant. Two separate hazards:

- THE SCHEME. A `javascript:` URL would execute in this page; a `data:` URL would render attacker markup under a URL bar the customer has been taught to trust; `http:` would carry a payment session in plaintext.
- THE ORIGIN. An unrestricted https target is still an OPEN REDIRECT: a compromised or misconfigured response could send a customer straight from the billing screen to a phishing payment page, wearing the credibility of the click that got them there.

An earlier version checked only the scheme, on the reasoning that pinning the host would turn a provider change into an outage. That has the trade backwards: a provider change is a configuration edit somebody makes deliberately, and an open redirect is one nobody notices. So the origin is checked against configuration with the deployment's actual provider as the default.

THE ONE `http:` EXCEPTION IS LOOPBACK, AND ONLY WHEN NAMED. A dev or CI stack runs the fake payment provider on `http://localhost:12111`, and refusing it outright would leave the whole browser leg of the purchase flow untestable. The exception is narrow on purpose: the host must be loopback (so the session never crosses a wire), AND the origin must appear verbatim in `TOKEVO_CHECKOUT_ORIGINS` (so nothing is admitted by default — a production build, whose list is empty or names the real provider, still refuses every `http:` target exactly as before). A non-loopback `http:` origin is refused even when allow-listed: an operator can widen the list, but cannot use it to send a payment session in plaintext.

`configured` is a parameter so a test can exercise the rule under each allow-list; callers leave it to default to the build's own.

- `if (!configuredCheckoutOrigins(configured, provider).includes(parsed.origin)) return null;`: EXPLICITLY present — the default list is not consulted for `http:`.

### `canonicalAmount`

canonicalAmount is the ONE spelling of a purchase amount.

`25`, `25.0` and `25.00` are the same purchase, and treating them as different intents is how a retry through a preset button becomes a second charge: the idempotency key is keyed on the intent, so a different spelling mints a different key and the backend sees a new purchase rather than a replay.

It is string surgery, never a parse: the value goes to the wire as a decimal string precisely so nothing rounds it.

### `newClientOperationKey`

newClientOperationKey mints the idempotency key for one purchase attempt.

IT IS MINTED ONCE PER INTENT, not once per request. The caller holds it across retries — that is the entire mechanism: the same key replays the same purchase, a new key starts a second one. Minting it inside `createDeposit` would produce a fresh key on every retry and defeat the protection the mandatory field exists to provide.

`crypto.randomUUID` is available in every browser this app supports; the fallback exists for the node test environment and for an insecure origin, where `crypto.randomUUID` is undefined.

- `` return `op-${Date.now().toString(36)}-${Math.random().toString(36).slice(2, 12)}`; ``: Not cryptographically strong, and it does not need to be: the key's job is uniqueness within one org's purchase history, not unguessability. It is never a credential.

## byok-service.ts

Bring your own key (BYOK): the organization's own Anthropic / OpenAI keys, the alias-template mapping onto Tokevo catalog ids, the owner-managed internal price for the traffic those keys serve, and the usage split by credential source. Contract: tokevo-services/docs/reference/byok.md.

Secrets are WRITE-ONLY. An api_key leaves this module only in a request body; no response carries one (only `secret_hint`), and nothing here keeps a copy. Money is a decimal string end to end.

### `ByokPrice`

USD per 1M tokens, per line, as decimal strings.

### `ProviderCredential.upstream_headers`

Extra headers sent with this key upstream (canonical names); absent when none.

### `CredentialDetail.new_template_models`

Template models the catalog has and this key does not map yet; offered, never applied.

### `CredentialDetail.key_fingerprint`

Short hash of the stored secret; changes on rotation.

### `CreateCredentialInput.models`

Omitted: the template's recommended, verified set.

### `UpdateCredentialInput.upstream_headers`

Replaces the whole set; {} clears it.

### `ByokTemplate`

A provider template. The contract names only `{ templates: [Template] }`; `kind`, `version`, `endpoint` and `models` are read defensively, and a missing field falls back to the static provider copy.

### `ByokUsage.by_member`

Top members by metered cost, with how many of their requests your keys served.

- `by_member: { user_id: string; email: string; name?: string; principal_kind?: "agent"; requests: number; via...`: An organization's agent has no email: name and principal_kind ("agent") label it instead.

### `MemberProviderModel.codex_default`

The template's suggested model for Codex (`tokevo launch codex`).

### `MemberProviderModel.falls_back`

When its key cannot serve, Tokevo serves it (true) or the request fails with 503 (false).

### `ByokError`

A refused BYOK call. Error bodies are `{"code", "error": <message>}`; `code` is the server's typed code (`byok_disabled`, `byok_kind_not_allowed`, `not_found`, `invalid_request`, `key_rejected` — whose message is the provider's reason — or `byok_encryption_unconfigured`), so a caller can tell "the organization has not switched BYOK on" from "you may not do this" from an outage without matching message text.

### `errorFrom`

Reads the typed error body ({code, error, message}); never throws itself.

- `if (!message && typeof body.error === "string") message = body.error;`: `error` is a string on the admin surface; the inference envelope's object form ({type, message}) is tolerated rather than stringified.
- `}`: Not JSON: fall through to the status text below.

### `unwrapData`

The admin and /v1/me surfaces wrap a success body as `{"data": <shape>}`. A bare body is tolerated too: none of the contract's shapes has a top-level `data` field, so its presence identifies the envelope.

### `write`

A management write: on success the cached admin state is invalidated.

### `byokService`

- `listCredentials: async (): Promise<CredentialList> => {`: keys (org.providers.manage)
- `discover: (kind: ProviderKind, apiKey: string, upstreamHeaders?: Record<string, string>) =>`: Probes the pasted key and intersects its model list with the template. Writes nothing.
- `rotateCredential: (id: string, apiKey: string) =>`: Saves a new secret and re-enables the key in one step.
- `listModelPrices: async (): Promise<ModelPriceList> => {`: internal prices (org.models.manage)
- `revertModelPrice: (model: string) =>`: Back to Tokevo's list price.
- `getUsage: async (days: number): Promise<ByokUsage> => {`: usage split (org.admin or org.billing.view)

Any member of the active organization: which models its keys serve.

- `budgetUsage: async (): Promise<BudgetSplit[]> => {`: Each shared organization or team budget's current window, split by who served it.

## capture-service.ts

Data capture, organization side: the active organization's capture settings and destination, the captured records an administrator browses, session labels and training-dataset exports. Every route sits on the org-admin surface (`/v1/admin/active-org/…`, gated org.admin) and answers `{ "data": … }`; a few carry siblings next to `data` (a cursor, a summary, a verify verdict), so each call unwraps exactly what it reads. Contract: tokevo-services/docs/reference/data-capture.md.

Secrets are WRITE-ONLY: a destination's secret access key leaves this module only in a PUT body; responses carry `secret_set` and a masked key id. Opening a record is audit-logged by the server; nothing here caches bodies.

### `ME`

The caller's own captured data in their active organization (any member).

### `CaptureSettings.member_self_export`

Members may export the requests they sent themselves.

### `CaptureDestination.access_key_id`

Masked by the server (AKIA••••7QXF).

### `CaptureDestinationInput.secret_access_key`

Empty keeps the stored secret.

### `CaptureOverview.available`

The deployment runs capture at all (CAPTURE_ENABLED).

### `CaptureOverview.feature_enabled`

The platform operator switched `data_capture` on for this organization.

### `CaptureEnvelope`

The stored record as the server rehydrated it; shape varies by dialect.

### `CaptureDetail.raw_url`

Presigned and valid for 15 minutes, or, when the deployment stores captures on local disk, a served API path (see isServedLink).

### `SessionTelemetry.tool_decisions`

Tool permission decisions the client reported (no accept/reject split).

### `ExportScope`

org: an administrator's export; self: a member's export of their own requests.

### `ExportRequest.session_keys`

Exact sessions to export ("Export this session"); empty means all that match.

### `CaptureExport.skipped`

Records selected but unreadable from the bucket, left out of the dataset.

### `CaptureExport.scope`

Older servers omit it: read a missing scope as "org".

### `CaptureExport.created_by_email`

The requester's email, when known.

### `ExportPreview.upper_bound`

True when a body-level filter is set: the export may select fewer.

### `ExportPreview.metadata_only`

Steps recorded without content (metadata-only), left out of an export.

### `SelfCaptureSummary`

The member's view of data capture in their active organization.

### `SelfCaptureSummary.member_export`

The administrators allow members' own exports.

### `SelfCaptureSummary.can_export`

member_export and mode full: what "Export my data" needs.

### `buildQuery`

`?a=1&tags=x,y` from a record, dropping empty values: an unset filter is absent, never `model=` (which the server would read as "model is empty"). Lists travel comma-separated.

### `exportPreviewQuery`

The export request flattened into preview query params (filters inline).

- `session_keys: req.session_keys,`: "Export this session": without it the preview would count every match.

### `SEG`

One path segment as core's url.PathEscape writes it: unreserved and sub-delim characters or a %XX escape, never a raw "/", "?", "#" or "\".

### `SERVED_ROUTES`

The only routes core serves capture bytes from (download.go). Anything else, even another `v1/` path, is not a served capture link.

### `servedLinkKind`

Which served capture route a link is, or null. A served link is a path relative to the API base, returned when the capture store cannot presign (local disk); it needs the bearer token, so it is fetched, never opened as a plain href. A presigned bucket URL is absolute and never matches.

Checked on the raw string (exact route shape, no "." or ".." segment, no percent-encoded dot, slash or backslash the browser could normalise into traversal) and again after resolving against the API base (same origin, unchanged path), so the token is only ever sent to these routes.

### `isServedLink`

True for a link one of the served capture routes answers (see servedLinkKind).

### `downloadLinkKind`

How a capture download link may be offered. "served": one of core's served routes, fetched with the bearer token. "presigned": an absolute http(s) object-store URL, opened as a plain anchor (no token). Anything else is "unavailable": a relative or malformed link that failed the served-route check would resolve against the web app, not the API, so it gets no link.

### `downloadName`

The last path segment of a file name, for the saved file.

### `fetchServedFile`

Fetches a served link with the caller's token.

- `}`: not JSON: keep the status message

### `downloadServedFile`

Fetches a served link with the caller's token and saves it as filename.

### `unwrap`

A body that is `{data: {...}}` on one route and flat on another reads the same.

### `captureService`

- `facets: (from?: string, to?: string) =>`: Filter values present in the window (default: the last 30 days).
- `` saveDestination: (input: CaptureDestinationInput) => data<CaptureDestination>(`${ADMIN}/capture-destination... ``: Verified on save: read verified_at / last_error off the answer.
- `purge: async (from: string, to: string, userId?: string): Promise<number> => {`: userId narrows the purge to one principal: a person, or an agent's principal_user_id.
- `get: async (executionId: string): Promise<CaptureDetail> => unwrap<CaptureDetail>(await fetchJsonWithAuth<u...`: Audit-logged by the server. `records/` keeps the id clear of the `sessions` and `exports` segments.

### `selfCaptureService`

The member's own captured data (/v1/me/captures). The server pins the subject to the caller: these never send user_ids or annotations.

### `selfExportRequest`

A member's request: no person filter and no annotations (the server refuses both).

## cli-auth-service.ts

### `CliLoginSessionInfo.default_team_id`

Team the CLI pre-declared with `--team`, if any. 0 means none.

### `lookupCliLoginSession`

Resolve the pending CLI login session behind a human approval code. Settled or expired codes surface as a 404 ApiError.

### `decideCliLoginSession`

Approve or deny a pending CLI login request as the signed-in user. Approval lets the CLI's next poll mint an API key for this account.

## generation-evidence-service.ts

### `parseEvidenceJson`

Preserve numeric JSON lexemes, including exact generation money, as strings. Validate the original JSON first; quoted strings (including escaped quotes) are consumed whole, so numbers inside names/IDs cannot be rewritten.

### `record`

- `const result: GenerationEvidence = {`: Copy only scalar fields used by this view. No raw request/response content.

### `get`

- `const assertedOrg = response.headers.get("X-Tokevo-Organization-Id");`: The gateway asserts the acting organization. Another tab/device can change server-side context without updating this tab's local store.

## guardrail-service.ts

Guardrails, organization side: the active organization's content policies (flag, mask, cloak or block PII and secrets), which API keys carry their own policy, the matches feed, the sandbox and the organization's settings. Every route sits on the org-admin surface (`/v1/admin/active-org/guardrails*` and `…/guardrail-settings*`, gated org.admin) and answers `{ "data": … }`; the events list carries `next_cursor` next to it and the settings read carries `cloak_available`. Mutating routes answer 403 `feature_disabled` while the platform operator has the `guardrails` feature off, 400 `invalid_guardrail` with the reason for a policy the engine refuses, and 409 `version_conflict` when the policy changed since it was read.

Matched values only ever travel in the sandbox answer and, when the organization turned on content logging, an event's redacted `sample`.

### `GuardrailPolicy.allow_unscreened_voice`

Realtime and file transcription, whose audio cannot be screened, are served to the keys this policy applies to only when true. Absent from servers older than the field: treated as false.

### `GuardrailStats.per_policy`

Matches per policy public id.

### `GuardrailOverview.feature_enabled`

The platform operator switched `guardrails` on for this organization.

### `GuardrailPolicyUpdate.version`

The version the edit started from; a stale one answers 409 version_conflict.

### `GuardrailTestResult.refusal`

The refusal body (JSON text) a blocked request answers.

### `GuardrailEventQuery.before`

The cursor a previous page answered.

### `eventQuery`

`?days=7&action=block`, dropping unset and empty values.

### `downloadName`

"guardrail-matches-20261002.csv" from Content-Disposition, else the fallback.

### `isVersionConflict`

True for the 409 a stale policy edit answers.

### `isFeatureDisabled`

True for the 403 every write answers while the platform operator has the feature off.

### `guardrailService`

- `const full = q.limit === undefined || events.length >= q.limit;`: A short page is the last one, whatever cursor came with it.
- `exportEvents: async (q: Omit<GuardrailEventQuery, "before" | "limit">): Promise<{ blob: Blob; filename: str...`: The CSV export of the filtered matches, as a file.
- `}`: keep the status message

## insights-service.ts

Insights (formerly Insights) is an ORGANISATION-ADMINISTRATOR view. The server mounts it on the organization-admin analytics surface only (gateway gate org.usage_limits.manage) plus, aggregates only, the platform level, and the organisation has to switch the `insights` feature on (off by default, toggled from the platform console; the routes answer 403 `insights_disabled` otherwise). The organization, team and member scopes are the admin surface narrowed by a pinned filter; the caller's own sessions use the member-facing mount, where the server pins the scope to the caller:

```text
org     /v1/admin/active-org/usage/analytics/{activity/*,sessions*}
team    same surface pinned to team_id
member  same surface pinned to user_id (a roster member's numeric id)
mine    /v1/usage/me/analytics/{activity/*,sessions*} (no user_id sent)
```

Never pin user_id from the signed-in identity: `useAuth().user.id` is the OIDC subject (a UUID), and core's user_id filter is the numeric user id, so such a pin answers 400 "user_id must be a numeric user id".

### `myInsightsSource`

The caller's OWN sessions through the member-facing mount (`/v1/usage/me/analytics/{activity/*,sessions*}`, core's MeInsightsSurface). No permission beyond sign-in: the server pins the scope to the caller inside their active organization, whose `insights` switch still applies. Home and the Insights page's "My sessions" scope read it. Members, series and regenerate are not mounted there, so this source omits them.

- `return { ...mounted, digest: digest ? (query, tzOffset, _regenerate, signal) => digest(query, tzOffset, fal...`: The member mount has no /activity/digest/regenerate; a regenerate flag would 404, so it is dropped here rather than sent.

### `teamInsightsSource`

One team, through the admin surface pinned to it. The `admin` option is kept for call-site symmetry; there is no member variant.

### `memberInsightsSource`

One member of the active organisation, through the admin surface pinned to them.

## invite-service.ts

Redeeming an organization invitation.

Both endpoints are authenticated but NOT org-scoped: the recipient is by definition not yet a member of the organization they are joining, so an org-scoped gate would refuse exactly the people this exists for. The single-use token plus the recipient's own address is the authorization.

### `inviteService`

- `preview: async (token: string): Promise<InvitePreview> => {`: preview resolves what the invitation offers without consuming it, so the page can name the organization before the recipient commits.

## mcp-service.ts

### `McpConfiguration.registration_endpoint`

RFC 7591 dynamic client registration; absent on an older auth.

### `McpClientInfo`

What the consent page shows about the client asking for access. Verified clients are Tokevo's own CLI and operator-configured ones; a client that registered itself (RFC 7591) is never verified. The name is self-declared: render it as text only.

### `McpOrganizationSettings.identity_domains`

Email domains one directory serves: x@ on each is the same person.

### `McpOrganizationSettings.legacy_email_actor`

Whether a service token may still act for a member named by email (X-Tokevo-User-Email). Off, it acts for a member only under that member's delegation (X-Tokevo-Act-For).

### `identityDomainsDraft`

identityDomainsDraft reads typed domains the way auth stores them: lowercased, without a leading "@", deduplicated and sorted. Auth validates the result; this only keeps the editor's chips honest.

### `OrganizationMcpScope`

Scopes an MCP service token may hold. Generated summaries are never issuable.

### `OrganizationMcpToken`

An organization's read-only credential for the insights MCP (organization-owned). It belongs to the organization, not to a person or an agent; every token of one organization acts as the organization's MCP principal (principal_user_id).

### `OrganizationMcpToken.application_id`

The connected application the token was issued to, if any.

### `McpAuthorization.organization_id`

The organization the client asked for. Standard MCP clients send none: the member chooses one on the consent page.

### `serviceTokens`

The organization's MCP service tokens; organization admins only.

### `client`

The client asking for access, for the consent page.

### `decide`

Approves or denies an authorization for the organization the member chose. Approval needs that organization's configuration (MCP on); a denial does not, so a member can always refuse.

- `const body = approve`: A denial needs no organization: it sends the request exactly as the client made it (a pinned organization the member cannot access included), so a member can always refuse.
- `` const keptQuery = original.search === "" || redirect.search.startsWith(`${original.search}&`); ``: The registered query comes back first and unchanged; the response parameters follow it.

### `DEFAULT_MCP_SCOPE`

What a client that names no scope asks for: auth's DefaultMCPScope.

### `validMcpState`

OAuth's state bound, in UTF-8 bytes like auth's (16 to 512).

### `MCP_RESPONSE_PARAMETERS`

Names auth adds to the callback; a registered redirect query never uses them.

### `parseMcpAuthorization`

- `const organizationId = query.has("organization_id") ? Number(values.organization_id) : null;`: Auth reads organization_id as a base-10 integer (Go's ParseInt), which admits a leading "+": accept the same spelling so a link auth passed on is never refused here.
- `const scopes = ((values.scope ?? "").trim() || DEFAULT_MCP_SCOPE).split(/\s+/);`: A standard client may name no scope; auth then grants the default.
- `if (resource.search || MCP_RESPONSE_PARAMETERS.some((name) => redirect.searchParams.has(name))) throw new E...`: A registered client's redirect URI may carry its own query (auth checks it against the registration); the resource never does.

## organization-service.ts

### `UserOrganization`

UserOrganization is one organization the signed-in user belongs to, as returned by GET /v1/me/organizations. `active` marks the org the gateway currently resolves the caller into (users.active_organization_id).

### `UserOrganization.is_personal`

True for the organization core provisions for a self-serve personal account (one per user). Every surface that talks about "your organization" says "your account" instead when the active org is one, and the switcher stays hidden while it is the caller's only org. Optional because a gateway that predates personal accounts does not send it.

### `PersonalOrgBootstrap`

PersonalOrgBootstrap is what POST /v1/me/bootstrap may say about the caller's personal organization: provisioned already, or still being set up.

### `CreatedOrganization`

CreatedOrganization is the shape POST /v1/organizations returns — the caller is granted the new org's owner role as part of creation.

### `organizationService`

- `listMine: async (signal?: AbortSignal): Promise<OrganizationList> =>`: listMine returns the organizations the caller belongs to.
- `setActive: async (`: setActive points the caller's active organization at organizationId. The backend validates membership (403 if not a member).
- `create: async (`: create lets any authenticated user create a brand-new organization (POST /v1/organizations, no admin permission required). template selects the built-in feature preset; omit for the "full_workspace" default.

## provider-setup-service.ts

Adds a model provider with its prices from the customer app's setup page. These are platform administration calls (admin.models.manage): the page shows them only to a platform administrator and the gateway authorizes each one. The sequence is the one `tokevo admin provider add --auto` runs (tokevo-cli/src/lite/admin.rs); every step can be repeated, so a failure in the middle is resolved by saving again.

### `ProviderDraft.autoName`

The page chose the name, so a taken one gets a number instead of a refusal.

### `ProviderDraft.modelIds`

Ids typed by hand, for a provider that does not list them.

### `CHECKED_AT_ONCE`

As many as the server tests at the same time, so that the page can show progress.

### `findMoreModels`

Uses each provider's saved key. The demo and the classifier have no models to add.

### `LIMIT_WAITS_MS`

The admin API allows 100 requests a minute for each person. A request over it is refused before it does anything, so it is safe to send again. The waits add up to a minute, which refills the whole allowance.

### `saveModels`

New models are tested before the provider is saved, so a key without access leaves nothing behind.

### `knownLines`

Zero for both input and output in a provider's list means "not stated" as often as "free".

### `existingFor`

The provider a draft would update instead of adding another one: Tokevo keeps one provider per named vendor, and one per address for the rest. Throws when the draft contradicts it.

### `findModels`

Asks the provider what it serves. Nothing is saved.

- `const inUse = new Map((existing ? await offerings(existing.id) : [])`: A model already in use starts from the price it has, never from a fresh suggestion: saving again must not change what people are charged.

### `saveProvider`

- `...(draft.apiKey ? { api_key: draft.apiKey } : {}),`: An empty key keeps the stored one.
- `...(draft.modelIds.length > 0 ? { metadata: { ...existing.metadata, [MANUAL_MODEL_IDS]: typed.join(",") } }...`: The whole map is replaced, so the rest of it is sent back as it was.

### `offerings`

Every offering of a provider: the list answers 20 rows unless asked for more.

### `saveModels`

Saves the provider, prices the chosen models and switches them on. Returns their public ids.

- `const after = await offerings(providerId);`: A price that did not take would be reported at an invented rate.

## rbac-service.ts

Reads the signed-in person's permissions. Roles and grants are managed in the platform console.

### `rbacService`

- `myPermissions: (): Promise<RBACSnapshot> =>`: The caller's own permissions, in every scope.

## usage-limits-service.ts

Budgets of one organization (/v1/admin/active-org/usage-limits, org.usage_limits.manage).

### `UsageLimitClampError`

Thrown when a write is rejected because a child limit exceeds a parent policy (HTTP 422 limit_exceeds_parent). Carries the per-dimension violations so forms can render inline field errors.

### `UsageLimitUnknownModelError`

Thrown when a write names models the catalog does not hold (HTTP 422 unknown_model). Carries the offending ids and patterns so the model picker can strike them through.

### `writePolicy`

- `}`: fall through to the generic error below

### `UsageLimitScopedService.allowedScopes`

Scopes this surface may create policies for.

### `UsageLimitScopedService.getEvents`

Alert log, spend breakdown, default zone.

### `UsageLimitScopedService.extendWindow`

Add USD to one open window, and the log.

### `BudgetPeriod`

A budget's current period for one subject ("shared" or "user:\<id>"), with rolling buckets already summed by the server.

### `BudgetPeriod.extra_usd`

Administrator extension on this window; the period's USD limit is limit_usd + extra_usd. Absent from older servers.

### `BudgetAdjustment`

One logged extend or reset of a budget window.

### `BudgetWorkspace.budget_time_zone`

The organization's default zone for new budgets.

### `BudgetBreakdown.principal_kind`

"agent" when the member is one of the organization's agents (name is then the agent's).

### `MyBudget`

One budget as the member it applies to sees it (GET /v1/usage/limits/mine).

### `organizationBudgetService`

Capture the expected organization once, so delayed submissions fail closed.

- `const workspace = await fetchJsonWithAuthShared<BudgetWorkspace>(`: Shared: the analytics budget strip and the limits panel ask for the same workspace when a page mounts both.

## usage-report-service.ts

Monthly usage reports for the active organization (Organization › Settings › Reports). Every route sits on the org-admin surface (`/v1/admin/active-org/ usage-reports*`, `…/usage-report-settings`; org.admin, management key class). Each call names the organization the caller expects. Where the gateway asserts the organization it answered for (X-Tokevo-Organization-Id), a response for any other organization is refused rather than shown under the wrong account; the page also discards a response that lands after an organization switch. Contract: tokevo-services/docs/reference/usage-reports.md.

### `UsageReport.partial`

Generated before the month had settled: month to date.

### `ReportScopeMismatchError`

The response was asserted for another organization than the one asked about.

### `assertReportScope`

Refuses a response asserted for another organization. A missing header is tolerated (an older core); a present one must name the expected id.

### `failure`

- `}`: keep the status message

### `downloadName`

"tokevo-usage-acme-2026-09.zip" from Content-Disposition, else a fallback.

### `usageReportService`

- `download: async (orgId: number, report: UsageReport, format: UsageReportFormat): Promise<{ blob: Blob; file...`: The report as a file: the HTML document (prints to PDF) or the CSV bundle.

### `reportMonths`

Closed months the picker offers, newest first, plus the current month so far.

### `completeReportFor`

The newest live full-month report for the month (queued, running or done), if any.
