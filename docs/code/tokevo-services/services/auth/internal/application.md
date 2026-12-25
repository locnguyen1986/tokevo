# tokevo-services/services/auth/internal/application

## api_key_agent.go

### `ErrAgentUnsupported`

ErrAgentUnsupported is returned when the configured repository cannot persist agent classification (a store predating the schema or a fake without the capability). Availability, not a client mistake.

### `AgentRepository`

AgentRepository is the optional store capability behind the agent classification edit. Asserted at runtime like IsDefaultTeamMember so the core APIKeyRepository interface — and every fake of it — stays untouched.

### `SetAgentInput`

SetAgentInput is the classification-only edit. ExpectedRevision is the agent_revision the caller read; the write is refused when it has moved.

### `normalizeAgent`

normalizeAgent validates a caller-supplied (type, label) pair into the stored triple. Every refusal is wrapped in ErrInvalidRequest so the HTTP layer answers 400 with the precise reason and never a 500.

### `APIKeyService.SetAgent`

SetAgent changes ONLY the agent classification of one of the caller's own keys (contract: PUT /auth/api-keys/{id}/agent).

Eligibility, each tested:

- another user's key → ErrNotFound (never probeable);
- revoked → ErrRevoked (terminal; the row is excluded from the write too);
- legacy unbound → ErrBindingRequired, the documented rule that an unbound key's other properties cannot change until it is bound;
- management class → ErrAgentNotApplicable, it can never produce inference;
- disabled or expired keys MAY be classified: the edit is metadata and enables nothing;
- system keys MAY be classified: they carry real inference traffic.

A stale ExpectedRevision is ErrAgentRevisionStale; a row that vanished or was revoked between the read and the write is classified by re-reading.

- `current, err := s.findOwnedKey(ctx, user, key.ID)`: The row stopped matching between the read and the write: deleted, revoked, or its revision moved. Re-read rather than guess.

## api_key_allowed_ips.go

### `APIKeyService.SetAllowedIPs`

A system key answers not found: Tokevo made it for itself, and a list on it would break the app for its owner.

## api_key_binding.go

Mandatory principal → org binding, personal-org provisioning and the legacy migration window. Contract ee/docs/billing-subject-contract.md §2 (PP-\*) and §3 (PB-\*).

### `OrgBindingRepository`

OrgBindingRepository is the org-side of the key store the binding rules need. Kept as its own interface (embedded into APIKeyRepository) so the binding logic can be unit-tested with a fake that implements four methods instead of the whole key store.

### `OrgBindingRepository.IsOrgMember`

IsOrgMember reports an ACTIVE membership in a non-archived org.

### `OrgBindingRepository.ListUserOrganizations`

ListUserOrganizations returns the caller's active, non-archived orgs.

### `OrgBindingRepository.ResolveOrgBinding`

ResolveOrgBinding turns a numeric org id into its billing subject, or errors when the mirror has no public_id for it yet.

### `OrgBindingRepository.EnsureLiveProvisioningIntent`

EnsureLiveProvisioningIntent returns the caller's single live intent, creating one when none exists (PP-4).

### `OrgBindingRepository.CreateAPIKeyVerifyingOwnerView`

CreateAPIKeyVerifyingOwnerView mints a key bound to an already-provisioned personal org, re-proving PP-3's four facts (admissible mirror, matching public_id, active owner membership, org/owner grant) in the SAME transaction as the INSERT, with those rows locked until it commits.

It is a separate method rather than a flag on CreateAPIKey because the guarantee is a transactional one: verifying and inserting through two calls — however close together — leaves a window in which the facts stop being true while the INSERT is in flight, and the binding it writes is immutable (PB-2), so such a key can never be repaired.

### `OrgBindingRepository.BindAPIKey`

BindAPIKey writes the binding on a currently-unbound key; ok=false means no unbound live key matched.

### `binding`

binding is the resolved answer to "what does this new key bind to". Exactly one of Subject or IntentID is set: a key is either bound or waiting on provisioning, never both and never neither. That exclusivity is PB-12's bound / pending_org / legacy_unbound trichotomy minus the legacy case, which no new key can be in.

### `binding.VerifyOwnerView`

VerifyOwnerView marks a binding resolved from an ALREADY-ACTIVE provisioning intent rather than from a membership check. Such a target was proved usable at activation time and only then, so the INSERT that writes it must re-prove PP-3's four facts in its own transaction — see CreateAPIKeyVerifyingOwnerView.

It is carried on the binding rather than acted on here because the verification cannot be separated from the write: a check performed in resolveBinding, however immediately, is a check that has already expired by the time the row lands.

### `APIKeyService.resolveBinding`

resolveBinding implements PB-1/PB-4 for a mint: every new inference-capable principal gets exactly one resolvable target org, or the mint is refused.

Resolution order, and why it is this order:

1. An EXPLICIT org, validated against membership. Named first because a caller who says which org they mean must never be silently overridden by their active org — that would mint a key charging a different payer than the one requested.
2. The caller's ACTIVE org, re-validated against membership. The re-validation is not paranoia: active_organization_id survives the org being archived and the caller being removed from it (the column is a plain FK), so binding to it unchecked would pin a key to an org the caller no longer belongs to.
3. Their SOLE org, when they have exactly one and no active one. This is the "sole-org defaults" case, and it is safe precisely because there is nothing to choose between.
4. AMBIGUOUS (several orgs, none active) → refuse with ErrOrganizationRequired. Guessing a payer is the one thing this function must not do; PB-5 rejects caller-selected payers, and picking one on the caller's behalf is worse — it is a payer nobody selected.
5. ZERO orgs → a personal-org provisioning intent (§2). The key is created but cannot serve inference until the intent reaches ACTIVE (PP-2).

PB-5 is satisfied throughout: the explicit org in step 1 is not a caller-selected PAYER, it is a caller-selected SCOPE that must pass a server-side membership check. What the caller cannot do is point a key at an org they do not belong to, or move a key after the fact (PB-2).

- `return binding{}, ErrOrgBindingUnsupported`: A repository that cannot answer org questions cannot mint a bound key, and minting an unbound one would silently create a new member of the grandfathered population that PB-1a declares closed. Refuse.
- `}`: Stale active org: fall through to the membership list rather than failing, so a user whose active org was archived can still mint.

### `APIKeyService.requestPersonalOrg`

- `if !s.provisioningEnabled {`: THE DEPLOY GATE. Auth can create an intent, but only core's driver (core/internal/domain/people/orgprovisioning, gated by the same-named ORG_PROVISIONING_ENABLED on core) can advance it. Without this gate, shipping auth with the flag on and core with it off turns a zero-org user's first key into a guaranteed failure: the mint succeeds, every request answers 503, and 15 minutes later the reaper revokes the credential. The user is handed something that was never going to work.

  Refusing BEFORE the mint is the honest alternative — one clear 503 instead of a doomed key plus a delayed revocation. It defaults to OFF so the two halves are switched on together. The web-bootstrap entry point (org_provisioning_bootstrap.go) sits behind the same flag.
- `if billingcontract.ProvisioningUsableForInference(intent.State) {`: An ALREADY-ACTIVE intent means the personal org exists and is usable, so bind to it instead of parking a key behind a finished intent.

  Normally this branch is unreachable: PP-3 gates ACTIVE on the membership existing, so resolveBinding's sole-org path catches such a user long before here. It is reachable when the membership is briefly invisible — outbox lag on the membership row, or a stale active-org fall-through — and in exactly that window the old code parked a key on an intent nobody would ever drive again. That key 503s until the reaper revokes it, for a user whose org was provisioned successfully.

  Deliberately does NOT set IntentID: a key may not be inserted with both an intent and a binding (the schema rejects the shape), and this key is bound outright rather than awaiting activation.
- `return binding{}, fmt.Errorf("%w: intent %s is ACTIVE with no resolved organization",`: Unreachable while ck_auth_org_prov_active_is_resolved holds. Refuse rather than mint an unbillable key on a broken row.
- `return binding{OrganizationID: intent.OrganizationID, Subject: subject, VerifyOwnerView: true}, nil`: The INSERT must REVALIDATE PP-3's four facts, in its own transaction, with the rows it read locked until it commits. Activation proved them once, but "once" is not "still": between activation and this mint the org may have been archived, the owner's membership removed, or their owner grant revoked. The binding this mint writes is IMMUTABLE (PB-2), so a key created against a stale fact can never be repaired — the user would own a permanently unusable credential bound to an org they no longer belong to.

  Checking HERE and inserting later is what this flag replaces. It looked equivalent and was not: the check passed, the invalidation committed, and the INSERT still wrote the permanent binding. On failure nothing is written — the transaction rolls back — so the caller sees a retryable refusal rather than a broken key.
- `return binding{IntentID: intent.ID, Intent: &intent}, nil`: Otherwise the key is PARKED — even when the intent has already reached PROVISIONED_CORE or PROVISIONED_BOTH and its org and subject are known. Binding early would look like an optimisation and would defeat the point of the state machine: PP-3 gates usability on a positive read-back of BOTH views plus the billing projection, and until that read-back happens the org may exist in core while the auth mirror, the membership or the RBAC grant do not.

### `ErrOrgBindingUnsupported`

ErrOrgBindingUnsupported is returned when the wired repository cannot resolve orgs. It is an availability condition (503), not a client error: the alternative — minting an unbound key — would quietly add a row to the closed grandfathered population.

### `ErrOrgProvisioningNotWired`

ErrOrgProvisioningNotWired is returned when a zero-org user tries to mint a key while personal-org provisioning is disabled (the default). It is an availability condition (503), not a client error: the caller did nothing wrong, the platform simply cannot give them an organization yet.

### `APIKeyService.Bind`

Bind attaches an unbound key to an organization. It is the ONLY way a key's binding is written after creation, and therefore the single seam the migration window turns on: an unbound legacy key must pass through here before any of its other properties can be changed (apikey.RequireBoundForMutation).

It is NOT a "move" operation. An already-bound key is refused with ErrBindingImmutable (PB-2) — including when the requested org is the one it is already bound to, because succeeding there would make Bind look idempotent and invite callers to use it as a setter.

- `if key.BindingState() == billingcontract.BindingPendingOrg {`: A pending_org key's binding belongs to the provisioning path, which writes it under the intent's transaction. Letting the owner bind it by hand would race that write and could attach the key to a different org than the one being provisioned for them.
- `current, ferr := s.findOwnedKey(ctx, user, key.ID)`: The conditional write requires the key to still be unbound. Re-read to say WHY it no longer is, rather than guessing: a concurrent bind (immutable), a revoke, or a delete are all possible and answer with different status codes.

### `APIKeyService.BindingDeadline`

BindingDeadline returns the configured API_KEY_BINDING_DEADLINE, or nil when none is set.

Absent means "no deadline is advertised and nothing is enforced on one", which is the shipped default: the deadline is an operational decision, and hard-coding a date would make it unchangeable without a release. Note what the deadline does NOT do — it does not refuse unbound keys at validation time. That gate is the billing admission path's (plan C1). Here it is surfaced on the key so a UI or a client can warn, and referenced in the refusal message when an unbound key's properties are edited.

## api_key_service.go

### `APIKeyRepository.ListAPIKeysByIDs`

ListAPIKeysByIDs returns the subset of the user's keys named by ids, system keys included. Ids the user does not own are absent, never an error: the predicate is user_id AND id.

### `APIKeyRepository.SetAPIKeyDisabled`

SetAPIKeyDisabled flips the reversible disabled state. ok=false means no LIVE key matched — missing id, or the key is revoked (terminal).

### `APIKeyConfig.ProvisioningDeadline`

ProvisioningDeadline bounds a personal-org provisioning intent (contract PP-5, default 15 minutes). Past it the reaper fails the intent and revokes its keys, so a stuck first-key creation degrades to a revoked key rather than a permanently-503 one.

### `APIKeyConfig.ProvisioningEnabled`

ProvisioningEnabled gates the personal-org path (ORG_PROVISIONING_ENABLED). Default FALSE, because auth can create a provisioning intent but only core's provisioning driver job can advance one: with it on and that job not running, a zero-org user's first key is minted, answers 503 on every request, and is revoked by the reaper 15 minutes later. Off, the mint is refused up front instead.

### `APIKeyConfig.BindingDeadline`

BindingDeadline is the optional API_KEY_BINDING_DEADLINE: the instant after which grandfathered unbound keys are expected to have been bound. nil means no deadline is advertised and nothing is enforced on one — deliberately, so no cutoff date is baked into the binary.

### `CreatedAPIKey.Intent`

Intent is the personal-org provisioning intent this key is waiting on, or nil. Non-nil means the key EXISTS but cannot serve inference yet (PP-2), and the caller must say so — returning a secret with no such signal would hand a user a credential that answers 503 with no explanation.

### `CreateAPIKeyInput`

CreateAPIKeyInput carries everything Create needs. A struct rather than a positional argument list because the mint now also takes the key CLASS (Kind) — seven positional parameters is where a silent argument swap becomes a security bug (source vs kind are both strings).

### `CreateAPIKeyInput.Kind`

Kind is the key class. The zero value means "inference" — the class of every key minted before the schema, so an omitted Kind can never accidentally produce a management key.

### `CreateAPIKeyInput.OrganizationID`

OrganizationID, when > 0, is the org the caller explicitly asked to bind to. Membership is verified here, in the service, not by the caller: the check IS the authorization for the binding, and leaving it to each call site is how one of them eventually forgets.

When 0, the binding is resolved from the caller's active org, their sole org, or a personal-org provisioning intent — see resolveBinding.

### `CreateAPIKeyInput.AgentType`

AgentType / AgentLabel are the optional manual agent classification (contract/agentattr). Empty means unassigned — the behaviour every client that predates the field gets. Validated here, never by the caller, so the mint and the edit endpoint apply one rule.

### `APIKeyService.IsDefaultTeamMember`

IsDefaultTeamMember reports whether userID may attribute a key in orgID to teamID: an active same-organization membership carrying team.view, which is the same predicate ValidateAPIKey re-applies on every authentication.

It is a method rather than the inline assertion it replaces because two callers now need the answer and they must not drift: Create checks it at mint time, and the CLI device-code approval checks it while the approver is still on the page — the mint happens later, in Claim, when nobody is left to be told that the team was refused.

A repository that cannot answer is NOT a pass. The capability is optional only because the interface is, and a store without it cannot establish the membership a team attribution rests on.

### `APIKeyService.Create`

Create mints a key. Every new key is BOUND to exactly one billing subject or parked on a personal-org provisioning intent (contract PB-1/PB-4); there is no code path here that produces a new unbound key, because the grandfathered unbound population is closed (PB-1a) and may only shrink.

- `agentType, agentLabel, agentKey, err := normalizeAgent(in.AgentType, in.AgentLabel)`: The agent classification is optional and validated by the same rule the edit endpoint applies. A management key can never produce inference, so a label on one is refused rather than stored as a permanently empty agent group.
- `bound, err := s.resolveBinding(ctx, in)`: The binding is resolved BEFORE the secret is generated so a refusal (ambiguous org, non-member, unresolvable subject) leaves no key row and no wasted credential behind.

### `APIKeyService.insertKey`

insertKey writes the resolved key row through the path its binding requires.

A binding resolved from an ALREADY-ACTIVE provisioning intent (PP-4b) is the one case where the INSERT itself carries an obligation: the four facts that make its org a legal payer were proved at activation and must be re-proved, under lock, in the transaction that writes the row. Every other binding was resolved from a membership check the caller performed in this same request, and takes the ordinary INSERT.

Splitting on the binding rather than on the repository type keeps the choice where the reason for it is: `bound` is the only value that knows which resolution produced it.

- `return apikey.Key{}, ErrOrgBindingUnsupported`: Unreachable: resolveBinding already refused a repository that cannot answer org questions. Stated anyway, because falling back to the plain INSERT here would silently drop the revalidation.

### `APIKeyService.GetOrCreateSystem`

- `return s.Create(ctx, CreateAPIKeyInput{`: System keys are inference-class: they are the credential core/CLI tooling calls the LLM dialects with. Being inference-capable, PB-1 applies to them exactly as it does to any other key — they bind. This is deliberate: the handlers must not zero the active org to keep system keys "floating" (following the owner's live active org at request time). A floating payer is precisely what PB-2 forbids, and PB-6's exemption covers service_tokens, which are not inference-capable — not system API keys, which are.

### `APIKeyService.ListByIDs`

ListByIDs returns the caller's keys named by ids, system keys included. The caller names the keys, so nothing is enumerated; it exists so a page that needs a handful of key NAMES (the analytics API-key dimension) does not download the caller's whole inventory to find them — a production account can hold thousands of expired CLI keys.

### `APIKeyService.Get`

Get returns one of the caller's own keys. Ownership is enforced with the same shape Revoke/Delete use — a key belonging to somebody else is reported as ErrNotFound so the endpoint cannot be used to probe for the existence of other principals' key ids.

### `APIKeyService.SetDisabled`

SetDisabled flips a key's reversible disabled state and returns the updated key.

Semantics:

- disabling is idempotent — disabling an already-disabled key succeeds and preserves the original disabled_at instant;
- enabling clears disabled_at, and enabling an enabled key is a no-op success;
- a REVOKED key can never be re-enabled (nor disabled): revocation is terminal, so both directions return ErrRevoked.

Authorization mirrors Revoke/Delete: the key owner only. Org-admin-initiated disable is not wired here. Every NEW key has a stable org, so "admin of the key's org" is now a well-defined subject for those — but the grandfathered unbound population (PB-1a) has no org at all, so an org-admin surface would silently cover part of the key estate and not the rest. It lands once that population reaches zero, or with an explicit unbound-keys-excluded contract.

An UNBOUND key may always be DISABLED, and must be bound before it can be RE-ENABLED. The asymmetry is deliberate: turning a credential off reduces what it can do and must never require first attaching it to a payer (the invariant apikey.RequireBoundForMutation states), while turning it back on restores capability and is therefore a fair place to ask for the binding the migration window wants. See apikey.RequireBoundForEnable.

- `if !disabled {`: Only the re-enable direction is gated. Disabling an unbound key is always allowed — see the doc comment above and apikey.RequireBoundForEnable.
- `return apikey.Key{}, s.classifyLostKey(ctx, user, key.ID)`: The row stopped matching "live" between the read and the write. The store cannot tell us WHY — its WHERE covers both "revoked" and "no such row" — and the row can genuinely vanish (a concurrent permanent delete, or the owner being deleted and the FK cascading). Re-read rather than asserting revocation, so a deleted key reports 404 instead of a misleading 409.

### `APIKeyService.classifyLostKey`

classifyLostKey resolves why a key that was live a moment ago no longer matches. It always returns a non-nil error: this is only reached after a conditional write found no row.

- `return err`: Includes ErrNotFound for a concurrently deleted key.
- `return apikey.ErrConflict`: Live, owned, not revoked — so the write should have matched. Report a retryable conflict rather than inventing a terminal state.

### `APIKeyService.findOwnedKey`

findOwnedKey resolves a key id to a key the caller owns, collapsing "missing" and "someone else's" into ErrNotFound.

## app_access_service.go

### `AppAccessStore`

AppAccessStore is the persistence AppAccessService needs (repository postgres).

### `TokenValidator`

TokenValidator validates a realm token without an audience rule; the service applies the strict application audience itself.

### `AppAccessConfig.EligibilityTTL`

EligibilityTTL bounds an allow.

### `AppAccessConfig.EventRetention`

EventRetention is how long the change feed keeps events (TOKEVO_AUTH_IDENTITY_EVENT_RETENTION).

### `AppAccessService`

AppAccessService serves connected applications (domain/appaccess).

### `ErrAppToken`

ErrAppToken is a credential the eligibility endpoint cannot accept: invalid, expired, or not issued to exactly one registered application.

### `ErrAppUnavailable`

ErrAppUnavailable is a dependency failure: the answer is unknown.

### `AppAccessService.Registry`

Registry is the registered applications.

### `EligibilityAccount`

EligibilityAccount is the person an eligibility answer is about.

### `EligibilityOrganization`

EligibilityOrganization is one organization's answer.

### `Eligibility`

Eligibility is the whole answer.

### `Eligibility.Decision`

Decision is the account-wide answer: deny when the account itself is not usable, otherwise allow (each organization has its own).

### `AppAccessService.Eligibility`

Eligibility answers whether the person a realm token names may enter the application the token was issued to: in orgPublicID, or in each of their organizations when it is empty. The token must carry the application's client as its audience AND authorized party; one does not stand in for the other. The account goes through the same resolution as a Tokevo session (suspension, re-keying, sign-in rules).

- `out.Decision = deny(appaccess.ReasonAccountSuspended)`: Keep the existing unusable-account denial reason; Status distinguishes suspension from deletion. Neither may expose organization grants.
- `entry := EligibilityOrganization{Decision: deny(appaccess.ReasonNotMember)}`: Not a member, or no such organization: the same answer either way.

### `requireOrgAdmin`

requireOrgAdmin checks org.admin at the organization.

### `OrganizationApplication`

OrganizationApplication is one registered application as an organization admin sees it.

### `AppAccessService.OrganizationApplications`

OrganizationApplications lists the registered applications with the organization's enablement and its directory tokens.

### `AppAccessService.CreateDirectoryToken`

CreateDirectoryToken issues a directory token and returns its secret once.

### `AppAccessService.CreateDelegation`

CreateDelegation records the caller's consent for one organization.

### `DirectoryCaller`

DirectoryCaller is a resolved directory token.

### `MembersPage`

MembersPage is one page of a member snapshot. Watermark is the feed position taken when the snapshot started: read invalidations from it and refresh authoritative state, never replay notifications as permission deltas.

### `EventsPage`

EventsPage is one page of the change feed.

### `AppAccessService.PruneEvents`

PruneEvents drops events past the retention window.

### `AvailableApplication`

AvailableApplication is an application the person may delegate to: it is enabled in an organization they are an active member of.

## cli_credentials.go

### `APIKeyService.ResolveCLIOrganization`

ResolveCLIOrganization deliberately ignores the browser's active org when there are several memberships. The approval must name the payer explicitly.

## cli_login_service.go

### `CLISessionRepository`

CLISessionRepository is the persistence surface for browser-approval CLI login sessions.

### `CLIUserResolver`

CLIUserResolver resolves the approving user when a claim mints the key.

### `CLILoginConfig.TTL`

TTL bounds a session from creation to claim. Zero means 10 minutes.

### `CLILoginConfig.PollInterval`

PollInterval is the seconds the CLI should wait between polls. Zero means 5.

### `CLILoginClaim`

CLILoginClaim is one poll outcome. Key and User are set only when Status is clisession.StatusApproved — the single time the minted key is revealed.

### `ErrCLILoginExpired`

ErrCLILoginExpired covers missing, expired, and already-claimed sessions alike so a poll cannot distinguish them.

### `userCodeAlphabet`

userCodeAlphabet is Crockford base32: no I, L, O, U, so codes survive being read aloud or retyped.

### `codeChallengePattern`

codeChallengePattern matches a PKCE S256 challenge: base64url, no padding. SHA-256 output is always 43 chars, but accept the RFC 7636 verifier range to stay permissive about client implementations.

### `ValidCodeChallenge`

ValidCodeChallenge reports whether raw looks like a PKCE S256 challenge.

### `CLILoginService.Create`

Create opens a pending session for the given PKCE challenge and returns it with a fresh human approval code. Expired rows are swept opportunistically so the table stays small without a dedicated job.

### `CLILoginService.Lookup`

Lookup returns the session behind a human code for the approve page. Only live pending sessions resolve — settled or expired codes read as absent.

### `CLILoginService.Decide`

Decide settles a pending session as approved or denied on behalf of the authenticated browser user.

- `if sess.DefaultTeamID > 0 && selected.DefaultTeamID > 0 && sess.DefaultTeamID != selected.DefaultTeamID {`: The CLI may have pre-declared a team (`tokevo auth --team`); the approver may override it. A disagreement is refused rather than silently resolved, exactly as the payer above is.
- `if selected.DefaultTeamID < 0 {`: Refuse a team here, while the approver is present to be told, rather than at mint time when the browser is gone and the CLI would see only a failed poll. Create re-checks it at mint anyway: membership can lapse between approval and claim, and the key's team is immutable once written.

### `CLILoginService.Claim`

Claim is the CLI's poll. On an approved session with a matching PKCE verifier it atomically burns the session, mints an organization-bound API key for the approving user, and returns it — exactly once.

- `if !clisession.VerifierMatches(sess.CodeChallenge, codeVerifier) {`: Verify the PKCE binding before revealing ANY session state: a caller who knows only the session id must not be able to distinguish a pending login from an approved-and-claimed one.
- `user.ActiveOrganizationID = 0`: Approval freezes the payer; later browser organization changes cannot redirect billing. Membership is checked again at mint time.
- `created, err := s.apiKeys.Create(ctx, CreateAPIKeyInput{`: CLI keys are inference-class: `tokevo` talks to the LLM dialects.

## email_login_service.go

### `EmailChallengeRepository`

EmailChallengeRepository stores one-time email sign-in challenges.

### `EmailCodeMailer`

EmailCodeMailer sends the sign-in email (code and link together).

### `SessionIssuer`

SessionIssuer mints a Tokevo session for a user this service has proven.

### `UserUpserter`

UserUpserter records the identity a proven address resolves to.

### `EmailLoginConfig`

EmailLoginConfig turns email code sign-in on and sets its limits.

### `EmailLoginConfig.Issuer`

Issuer is the identity provider's issuer, so a code sign-in resolves to the SAME tokevo_auth.users row a Google, Microsoft or password sign-in of that account would.

### `EmailLoginService`

EmailLoginService signs people in with a one-time code or link sent to their address. The identity provider stays the directory of accounts; this service proves the address and issues a Tokevo session for it.

### `EmailLoginService.SetSwitches`

SetSwitches makes the service consult a live policy instead of the static Enabled / SignupEnabled in its config, so a platform admin can switch code sign-in and sign-up on or off without a restart.

### `EmailLoginService.Enabled`

Enabled reports whether this replica serves email code sign-in right now.

### `StartResult`

StartResult is what the caller learns from a request: an id to send back with the code, and how long the code lasts. It is the same shape whether or not the address may sign in.

### `EmailLoginService.Start`

Start sends a sign-in code to an address that may sign in: an enabled account, or any address when self-service sign-up is on. Every other address gets a decoy id and no email, so the answer never reveals who has an account.

- `log.Warn().Err(err).Msg("email sign-in: sending the code failed")`: Not swallowed: unlike the account emails, the person is waiting for this one and can do nothing without it.

### `EmailLoginService.Verify`

Verify redeems a code or link and returns a session. The challenge is consumed before the account is resolved, so a code works exactly once.

### `EmailLoginService.resolveAccount`

resolveAccount finds the directory account for a just-proven address, creating it when self-service sign-up allows, and records that the address is verified.

- `return s.resolveExisting(ctx, email)`: Created concurrently by another sign-in; use that one.
- `if len(user.PendingActions()) > 0 {`: An account with a second factor, or a step the directory still wants completed, is one whose own sign-in asks for more than an inbox. A code would skip that, so it is refused and the person is sent to the directory's sign-in, which does ask. This runs before anything is changed.
- `if err := s.dir.ClearPassword(ctx, user.ID); err != nil {`: This account was created, unverified, by whoever registered the address, and may hold a password THEY chose. Proving the inbox is not proving that person, so the password goes before the address is trusted: the owner is signed in with no password on the account and can set their own through "Forgot password". Nothing is verified if the password cannot be removed.

## idp_sync_service.go

### `IdPDirectory`

IdPDirectory reads one account's lifecycle state from the identity provider. subject is the OIDC subject Tokevo stored for the user, which for Keycloak is the account id.

An error wrapping idpsync.ErrDirectoryUnavailable means the directory, not the account, failed; the run stops and changes nothing. Any other error is about this one account and skips it.

### `IdPSyncStore`

IdPSyncStore is the persistence the sync needs.

### `IdPSyncStore.AcquireIdPSyncLock`

AcquireIdPSyncLock takes the cluster-wide sweep lock without waiting. acquired=false means another replica is sweeping.

### `IdPSyncStore.ListIdPSyncCandidates`

ListIdPSyncCandidates pages, by ascending user id after afterUserID, through live humans issued by issuer that are either active or suspended by an earlier sync.

### `IdPSyncStore.ApplyIdPSyncChange`

ApplyIdPSyncChange applies one change conditionally (a suspension only lands on a still-active user, a restoration only lifts a still-sync suspension) and audits it in the same transaction. applied=false means the row moved under the run and nothing was written.

### `IdPSyncConfig`

IdPSyncConfig tunes one deployment's sync.

### `IdPSyncConfig.Issuer`

Issuer selects the users this directory issued; everyone else is outside the sync's reach.

### `IdPSyncConfig.BatchSize`

BatchSize is the candidate page size (default 100).

### `IdPSyncConfig.RequestsPerSecond`

RequestsPerSecond caps directory reads; 0 means unthrottled.

### `IdPSyncConfig.MaxSuspensionsPerRun`

MaxSuspensionsPerRun refuses a run planning more suspensions than this (0 turns the absolute cap off).

### `IdPSyncConfig.MaxSuspensionPercent`

MaxSuspensionPercent refuses a run planning more than this percentage of the checked users, once it plans more than one (0 turns it off).

### `IdPSyncService`

IdPSyncService reconciles Tokevo suspensions with the directory.

The safety rules, in order of importance:

1. An outage is not evidence. Any directory-wide failure stops the run before a single write.
2. The sync only lifts what it set. A suspension is restored only when its recorded source is the sync; an operator's suspension is never a candidate.
3. A mass suspension needs a human. Past the configured guard the run applies no suspension at all and says so loudly; an operator can re-run it with the override once they have looked.

### `NewIdPSyncService`

NewIdPSyncService wires the service. It returns nil when any collaborator is missing, so the caller can wire unconditionally.

### `IdPSyncService.Config`

Config returns the effective settings (for the status surface).

### `IdPSyncService.SetObserver`

SetObserver registers a callback for every finished run (metrics).

### `pacer`

pacer spaces directory reads evenly. A ticker would burst after a slow call; a fixed gap per call is simpler to reason about.

### `IdPSyncService.Run`

Run performs one reconciliation pass. allowMassSuspension bypasses the guard for this run only. The returned error is non-nil only when the run could not take place or record itself; outcomes such as an outage or a tripped guard are reported, not returned.

- `recordCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)`: Record with a fresh context: a run cut short by shutdown must still say so rather than stay "running" forever.

### `IdPSyncService.plan`

plan reads the directory for every candidate and decides. A non-empty outcome means the run is over and nothing is to be applied.

### `decide`

decide maps one candidate and the directory's answer to a change.

### `IdPSyncService.guardTripped`

guardTripped reports whether planned suspensions exceed either cap.

### `IdPSyncService.logReport`

- `ev = log.Error()`: Error, not warn: suspensions the directory asked for are being withheld until a human decides, and someone has to be paged.

## invited_account.go

The account an invitation creates on an install with local passwords (ADR-0026). It is wired only for the local directory, so `invitation` is off everywhere else.

## invite_service.go

Package application — invite-request orchestration.

Organization invitations

Distinct lifecycle from a platform access request: an org admin ISSUES this one, so it is born approved and carries its token immediately. The recipient accepts it rather than an admin approving it.

### `InviteRepository`

InviteRepository is the storage contract InviteService needs. Auth's Postgres store satisfies it.

### `InviteRepository.EnsureApprovedInvite`

EnsureApprovedInvite upserts an approved invite for email (idempotent: an existing approved/used invite is left as-is, a pending/rejected one is flipped to approved, otherwise a fresh approved row is inserted under id). Used by the pre-assignment / bulk-invite flow so a pre-added external user passes the internal/invited access gate without the request→approve dance.

### `InviteService`

InviteService implements the Auth-side invite lifecycle.

### `NewInviteService`

NewInviteService wires a service. now defaults to time.Now when nil.

### `InviteService.CreateRequest`

CreateRequest validates input and persists a new pending request.

### `InviteService.ValidateToken`

ValidateToken returns the row for a publicly-presented invite token.

### `InviteService.Approve`

Approve stamps the invite as approved and mints a fresh token.

### `InviteService.EnsureApproved`

EnsureApproved makes sure an approved invite exists for email so the internal/invited access gate admits the address. Idempotent — safe to call repeatedly and for already-approved emails. Used when an admin pre-assigns or bulk-invites people by email; reviewerID is the acting admin (0 = system).

### `InviteService.Reject`

Reject marks the invite as rejected.

### `InviteService.List`

List returns invites optionally filtered by status.

### `InviteService.GetByID`

GetByID returns one invite by primary key.

### `InviteService.Delete`

Delete soft-deletes the invite.

### `InviteService.CountPending`

CountPending returns the number of pending invites.

### `InviteService.HasApprovedInvite`

HasApprovedInvite reports whether email has an active approved (or already-consumed) invite. It backs the internal service-to-service endpoint that Core's internal/invited access gate consults — auth owns the canonical invite table, so this is the authoritative answer.

### `InviteService.MarkUsed`

MarkUsed flips the row to "used" status when the recipient completes the invite-acceptance flow.

### `OrgInviteRepository`

OrgInviteRepository is the organization half of the invite store. Kept as a separate interface so the existing InviteRepository contract — and every fake implementing it — is untouched.

### `InviteService.orgRepo`

orgRepo narrows the service's repo to the organization surface. Returns nil when the wired repository predates it, so callers answer 503 rather than panicking.

### `InviteService.CreateOrgInvite`

CreateOrgInvite issues an invitation into an organization.

- `token, err := idgen.GenerateSecureID("invtok", 32)`: The token is the bearer credential for acceptance, so it gets its own entropy rather than reusing the row id — the id is returned to admins in listings, the token must not be.
- `created.DeliveryStatus = "pending"`: Creation already committed. Do not make the organizer create another invitation when only delivery/reporting failed.

### `InviteService.DeliverOrgInvite`

- `recordCtx, recordCancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)`: Persist even if the browser disconnected while SMTP was in progress.

### `InviteService.ListOrgInvites`

ListOrgInvites returns one organization's invitations.

### `InviteService.RevokeOrgInvite`

RevokeOrgInvite withdraws an invitation, scoped to the issuing organization.

### `InviteService.InspectOrgInviteToken`

Inspect includes consumed invitations for recipient-bound recovery. It never grants anything: Accept checks both email and the recorded accepting user.

### `InviteService.AcceptOrgInvite`

AcceptOrgInvite validates a token against the accepting account and consumes it, returning the invitation so the caller can grant the membership it describes.

The email check is the reason acceptance is not simply "bearer of the token joins": a link forwarded to the wrong person, or pasted into a shared channel, must not enrol whoever opens it. The invitation names an address and only that address may redeem it.

Consumption precedes membership writes and binds recovery to this user ID. Core records completion only after its grants; completed links never grant again.

## local_password_service.go

### `LocalCredentialStore`

LocalCredentialStore is the persistence a Tokevo-verified password needs (TOKEVO_AUTH_PASSWORD_DIRECTORY=local, config key PASSWORD_DIRECTORY). The postgres Store satisfies it.

### `LocalCredentialStore.RecordLocalLoginFailure`

RecordLocalLoginFailure charges a wrong password to the credential it was checked against (same hash, no active lock); counted is false for a stale attempt, which charges nothing.

### `LocalCredentialStore.FinalizeLocalLogin`

FinalizeLocalLogin atomically requires the credential to still carry verifiedHash and to be under no active lock, then resets the counter.

### `LocalCredentialStore.LocalCredentialStillCurrent`

LocalCredentialStillCurrent rechecks the hash after the session is stored, serialized against a concurrent password replacement.

### `localPasswordMaxConcurrent`

Bounds on argon2id work. Each verification allocates about 19 MiB, and unknown or locked accounts cost the same as real ones, so per-account lockout cannot bound it: the process admits at most localPasswordMaxConcurrent verifications at once and refuses (503, never a wrong-password answer) a request that cannot get a slot within localPasswordSlotWait.

### `localPasswordAccountingTimeout`

localPasswordAccountingTimeout bounds the writes that record an attempt. They run detached from the request, so a client that disconnects after verification started still has the attempt counted.

### `localPasswordSlots`

localPasswordSlots is shared by every verifier in the process.

### `LocalPasswordVerifier`

LocalPasswordVerifier signs people in against passwords Tokevo stores itself, and mints a Tokevo session for them, the same kind the emailed code issues. It replaces the Keycloak password grant on a deployment with no identity provider (Tokevo Lite).

Every refusal (unknown address, wrong password, locked or disabled account) is the same ErrInvalidCredentials and costs one argon2id verification, so the answer reveals nothing about the account.

### `LocalPasswordVerifier.accountingTimeout`

accountingTimeout bounds each detached accounting write.

### `NewLocalPasswordVerifier`

NewLocalPasswordVerifier builds the verifier; both dependencies are required.

### `LocalPasswordVerifier.acquireSlot`

acquireSlot takes one unit of the process-wide argon2 budget, waiting at most slotWait and never past the request's own deadline.

### `LocalPasswordVerifier.accountingContext`

accountingContext detaches from the request's cancellation with its own short bound, for writes that must happen once verification has started.

### `LocalPasswordVerifier.Login`

Login checks email (already normalized) and password and returns a session, or a `secondfactor.Pending` error when the account has an authenticator or must set one up.

- `if err := v.holdForSecondFactor(ctx, cred, email); err != nil {`: Before finalize, so a correct password alone does not reset the count of failed attempts. Otherwise someone who knows the password could try codes without end.

### `LocalPasswordVerifier.finalize`

Finalize atomically: the hash must still be the one verified and no lock may be active NOW (a concurrent wrong password may have locked the account since it was read). Success clears only an expired lock.

### `LocalPasswordVerifier.issue`

- `if err := v.confirmStillCurrent(ctx, cred, resp); err != nil {`: An operator may have replaced the password after finalization. Its revocation covers a session stored before it; this recheck, which waits for the replacement to commit, covers one stored after.

### `LocalPasswordVerifier.verify`

verify does the argon2 part of a sign-in under the process-wide budget and returns the credential whose hash matched. Every refusal costs one verification and returns ErrInvalidCredentials; an exhausted budget or an unreadable store is ErrProviderUnavailable.

- `localpassword.BurnTime(password)`: An address several people share identifies no one: refuse it like a wrong password, at the same cost, and issue nothing.

### `LocalPasswordVerifier.confirmStillCurrent`

confirmStillCurrent refuses the sign-in, revoking the session just issued, when the verified credential was replaced meanwhile.

- `rctx, rcancel := v.accountingContext(ctx)`: A fresh bounded context, detached from the request AND independent of the recheck's: a recheck that exhausted its own deadline (the likely reason it failed) must not leave the revocation unable to run.

### `tokenSetFromSession`

tokenSetFromSession reshapes a Tokevo session into the password flow's response, which the clients already store and refresh. EmailVerified is the account's own state, which operator provisioning of the local password sets (see SetLocalPassword).

## mcp_clients.go

### `RegisteredClientPrefix`

RegisteredClientPrefix starts every dynamically registered MCP client id.

### `MCPRegistrationRequest`

MCPRegistrationRequest is the RFC 7591 client metadata Tokevo reads. Unknown metadata is ignored, as the RFC asks.

### `MCPRegistrationRequest.TokenEndpointAuthMethod`

TokenEndpointAuthMethod stays raw so an explicit null or a non-string is told apart from omission: only omission or "none" is accepted.

### `MCPRegistration`

MCPRegistration is the RFC 7591 registration response.

### `MCPClientInfo`

MCPClientInfo is what the consent page shows about a client. Verified clients are Tokevo's own CLI and the operator-configured ones; a self-registered client is never verified.

### `ValidRegisteredClientID`

ValidRegisteredClientID reports whether id has the shape Register issues.

### `issuedGrantTypes`

issuedGrantTypes is what every registered client gets: a code exchange always issues a refresh token, so registration says so (RFC 7591 §3.2.1 lets the server replace the requested values).

### `MCPService.Register`

Register stores a public MCP client (RFC 7591). It accepts no secret (token_endpoint_auth_method none), only the code and refresh grants, and redirect URIs on https or http loopback. A client must ask for the code grant: it is the only way in, and refresh follows from it.

### `MCPService.Client`

Client describes a client for the consent page. Unknown clients are ErrNotFound.

### `CleanClientName`

CleanClientName trims a self-declared client name, drops control and formatting characters (bidi overrides included), and keeps at most 100 characters. The consent page renders it as text only.

### `registrationValues`

registrationValues checks a metadata list against the allowed values, defaulting when the client sent none, and drops duplicates.

### `loopbackHost`

loopbackHost reports an http loopback host (RFC 8252 §7.3).

### `mcpResponseParameters`

mcpResponseParameters are the names Tokevo adds to a redirect URI's query (RFC 6749 §4.1.2, RFC 9207). A registered query may not use them, so the callback can never carry two values for one of them.

### `registeredHostPattern`

registeredHostPattern is an ASCII DNS name or IPv4 address: what a browser's URL parser keeps as written, so the consent page reads the same host auth registered. Internationalized names register in punycode.

### `validRedirectHost`

validRedirectHost admits a host the consent page's browser URL parser accepts unchanged: an ASCII name, or a bracketed IPv6 literal with no zone.

### `validRegisteredRedirect`

validRegisteredRedirect admits https with a host, or http on a loopback host; no userinfo or fragment, no custom scheme. A query is kept as registered and must parse and avoid the response parameter names.

### `loopbackRedirectMatches`

loopbackRedirectMatches lets a native client's loopback redirect use any port (RFC 8252 §7.3): scheme, host, path and query must equal the registered URI.

## mcp_service.go

### `MCPService.applications`

applications reports a registered application id (appaccess); nil when none are registered.

### `MCPService.SetApplications`

SetApplications installs the registered-application check service tokens are issued against.

### `MCPService.ValidateAuthorization`

ValidateAuthorization checks an authorization request. organization_id is optional here: a standard MCP client never sends one, and the member picks the organization on the consent page. Approval (Authorize) requires it.

### `MCPService.registeredClient`

registeredClient reports whether clientID names a dynamically registered client: neither Tokevo's CLI nor an operator-configured client, and in the shape Register issues. Validation, approval and exchange classify a client through it alone, so a configured id in that shape stays a configured client everywhere.

### `MCPService.validRedirect`

- `return slices.Contains(client.RedirectURIs, raw), nil`: Configured redirect URIs carry no query (NewMCPService).
- `return false, mcpgrant.ErrInvalidClient`: A registration that expired (or never existed): invalid_client, so the MCP client knows to register again rather than retry.

### `MCPCallback`

MCPCallback appends OAuth response parameters to a validated redirect URI. A registered query is kept byte for byte (RFC 6749 §3.1.2); registration refuses one that names a response parameter, so nothing collides.

### `DefaultMCPScope`

DefaultMCPScope is what a client that names no scope asks for: usage and insights, never generated summaries, which a client must request itself.

### `MCPRequestedScope`

MCPRequestedScope applies DefaultMCPScope to an absent or blank scope. A scope that is present is kept as sent and validated as such.

### `MCPService.Authorize`

- `grant := mcpgrant.Grant{RegisteredClient: s.registeredClient(req.ClientID), ID: uuid.NewString(), UserID: u...`: A registered client's use is recorded in the grant's transaction (CreateMCPGrant): only an approval that creates a grant extends the registration's retention, and a client cleaned up since validation gets no grant.

### `MCPService.Exchange`

- `_, _ = s.store.TouchMCPClient(ctx, grant.ClientID, now)`: Best effort: a use keeps the registration from cleanup. The grant itself is already issued; a failure here must not undo it.

### `MCPService.SetLegacyEmailActor`

SetLegacyEmailActor turns the legacy email actor path on or off. It takes org.admin at that organization.

### `MCPService.SetIdentityDomains`

SetIdentityDomains replaces the organization's identity domains. Like the MCP switch, it takes org.admin at that organization: the list decides which addresses a service token may treat as one person there.

## mcp_service_tokens.go

### `MCPServiceTokenInput`

MCPServiceTokenInput is a token request after HTTP decoding. Permissions are the caller's permissions at the organization among the ones a token may convey.

### `MCPServiceTokenInput.ApplicationID`

ApplicationID issues the token to a registered application, which may then act for members who delegated to it.

### `MCPService.CreateServiceToken`

CreateServiceToken issues an MCP service token and returns its one-time secret. A token never conveys more than its issuer holds at issue time.

### `MCPService.ListServiceTokens`

ListServiceTokens lists an organization's tokens.

### `MCPService.RevokeServiceToken`

RevokeServiceToken revokes one of an organization's tokens. Revocation stays available while MCP is off or the deployment has no MCP endpoint.

### `MCPService.ResolveService`

ResolveService answers a live service token presented on the MCP resource.

### `MCPService.ResolveServiceMember`

ResolveServiceMember answers the member a live service token was asked to act for, by the email its trusted caller sent, in the token's organization.

### `IsServiceToken`

IsServiceToken reports whether a bearer has the service-token shape.

### `MCPService.LegacyEmailActor`

LegacyEmailActor reports whether the organization still accepts a member named by email.

### `MCPService.ResolveDelegatedMember`

ResolveDelegatedMember answers the member an application's token acts for by account id, under that member's live delegation.

## org_provisioning_service.go

The auth side of the personal-org provisioning handshake (ee/docs/billing-subject-contract.md §2).

WHAT LIVES HERE: the intent record, its state machine, and the key-side effects of each transition (bind on activation, revoke on close).

WHAT DOES NOT: creating the organization. Core owns organizations and mints the immutable public_id (PP-1); auth must never do either. This service exposes the two endpoints core drives — list actionable intents, apply one transition — and nothing that would let auth take that ownership.

### `OrgProvisioningRepository`

OrgProvisioningRepository is the store port for intents.

### `OrgProvisioningService`

OrgProvisioningService applies transitions requested by core.

### `OrgProvisioningService.provisioningEnabled`

provisioningEnabled gates the web-bootstrap entry point (org_provisioning_bootstrap.go); see SetProvisioningEnabled.

### `ErrProvisioningUnavailable`

ErrProvisioningUnavailable is returned when the service is not wired.

### `OrgProvisioningService.Get`

Get reads one intent.

### `OrgProvisioningService.List`

List returns intents in one state, oldest deadline first. This is how core finds work: intents in REQUESTED need an org created, intents in PROVISIONED_CORE need their auth mirror confirmed, and so on.

### `OrgProvisioningService.Transition`

Transition validates and applies one state change.

Idempotency has two layers, and both are needed because they answer different failure modes:

- the OPTIMISTIC VERSION check (Transition.ExpectedVersion) catches a redelivered command whose effect already landed, and reports it as a conflict the caller resolves by re-reading;
- the SAME-STATE short circuit below catches a redelivery that carries no version, or one where the caller re-read first and is re-asserting a state already reached. The state machine has no self-loops, so without this the second delivery of "set ACTIVE" would be refused as an illegal transition — turning at-least-once delivery into a permanent error for an operation that in fact succeeded.

The short circuit is safe precisely because the key-side effects are idempotent: activation binds only unbound keys, closure revokes only live ones.

- `if req.ExpectedVersion > 0 && req.ExpectedVersion != current.StateVersion {`: A redelivery of a state already reached. Before calling it a no-op, check everything that could make it NOT one — the version the caller expected, and whether the payload agrees with what is recorded:

  - a stale ExpectedVersion means the caller is acting on a view of the intent that has since moved, so it must re-read rather than be told "already done";
  - a DIFFERENT org or subject is not a duplicate, it is PP-3's public_id divergence and a hard stop;
  - a different failure REASON on a FAILED redelivery (e.g. auth_permanent arriving over an existing timeout) is a genuinely different fact, and silently keeping the first one would lose the operator-actionable half of PP-5's table.

  Note that a same-state delivery does NOT replay the key-side effect. It does not need to under normal operation — state change and effect commit in one transaction — but it also cannot HEAL a row left inconsistent by a prior version, a manual repair, or corruption. Repair is a separate, deliberate operation, not a side effect of a retry.
- `retryDeadline := time.Time{}`: A revival (back to REQUESTED, PP-6) must get a fresh deadline, or the reaper closes it again on its next sweep.
- `return orgprovisioning.Intent{}, orgprovisioning.ErrVersionConflict`: The conditional write missed: someone else advanced the intent between the read and the write. Report a conflict rather than retrying, so the caller re-reads and decides against fresh state.

### `OrgProvisioningService.SweepExpired`

SweepExpired drives every intent past its deadline to FAILED(timeout) and revokes the keys waiting on it (PP-5). Returns the intents it closed.

## password_auth_service.go

### `CredentialDirectory`

CredentialDirectory is the identity provider that owns password credentials (Keycloak in every deployment today). Tokevo never stores or hashes a password itself; it asks the directory.

### `CredentialDirectory.PasswordGrant`

PasswordGrant signs a user in. It returns ErrInvalidCredentials for a wrong email/password (and for disabled or locked accounts, which must look the same), ErrAccountSetupRequired when the credentials were right but the account has a pending step, and ErrProviderUnavailable when the directory could not answer.

### `CredentialDirectory.EndSession`

EndSession ends the directory session a refresh token belongs to.

### `CredentialDirectory.CreateUser`

CreateUser returns ErrUserExists when the email is taken and a \*WeakPasswordError when the realm policy refuses the password.

### `CredentialDirectory.ClearPassword`

ClearPassword removes every password credential from the account and leaves the rest alone.

### `CredentialDirectory.HasSecondFactor`

HasSecondFactor reports whether the account has an authenticator-app, security-key or passkey credential.

### `SessionRevoker`

SessionRevoker ends the Tokevo-issued sessions of an identity-provider account: the ones emailed-code sign-in mints, which the provider cannot revoke.

### `AccountMailer`

AccountMailer sends the account emails. Links are built by the mailer from its configured app URL; the service hands it only the signed token.

### `PasswordAuthConfig`

PasswordAuthConfig turns the flow's parts on and sets link lifetimes.

### `PasswordAuthConfig.Issuer`

Issuer is the identity provider's issuer, which keys a Tokevo user to its provider account when sessions are revoked.

### `PasswordAuthService`

PasswordAuthService runs Tokevo's own email-and-password flow against a CredentialDirectory. The session it returns is the directory's own OIDC token pair, so it is validated, provisioned and refreshed exactly like a session from the redirect flow.

### `PasswordAuthService.local`

local, when set, replaces the directory's password grant with a password Tokevo verifies itself (TOKEVO_AUTH_PASSWORD_DIRECTORY=local). The email flows (sign-up, verification, reset) are then unavailable.

### `PasswordAuthService.SetSwitches`

SetSwitches makes the service consult a live policy instead of the static LoginEnabled / SignupEnabled in its config, so a platform admin can switch password sign-in and sign-up on or off without a restart.

### `PasswordAuthService.SetSessionRevoker`

SetSessionRevoker lets a password reset end Tokevo-issued sessions too.

### `NewLocalPasswordAuthService`

NewLocalPasswordAuthService builds the flow over Tokevo-verified passwords (Tokevo Lite): sign-in only, with sessions Tokevo issues. Accounts and passwords are set by an operator, never by self-service.

### `PasswordAuthCapabilities`

Capabilities reports which parts of the flow this replica can serve.

### `PasswordAuthService.Login`

Login exchanges an email and password for a session.

- `return passwordauth.TokenSet{}, s.classifySetupRequired(ctx, email)`: The directory has accepted the password at this point, so naming the pending step tells the caller nothing they could not already learn by signing in.
- `s.endSessionQuietly(ctx, tokens.RefreshToken)`: Defence in depth behind the realm's verify-email requirement: an unverified address must never reach email-keyed provisioning (invites, domain enrolment, account linking).

### `PasswordAuthService.Register`

Register creates an unverified account and emails a confirmation link. It answers the same way whether or not the address already has an account, so it cannot be used to discover who is registered; an existing owner gets a "you already have an account" email instead.

- `if mailErr := s.mailer.SendAccountExists(ctx, email, name); mailErr != nil {`: The existing password is left untouched: a sign-up must never change the credential of an account someone else may own.

### `PasswordAuthService.ResendVerification`

ResendVerification emails a fresh confirmation link to an unverified account. It answers identically for unknown and already-verified addresses.

### `PasswordAuthService.VerifyEmail`

VerifyEmail confirms an address and signs the person in.

The link alone is not enough: the caller must also know the account's password. Otherwise anyone could register someone else's address, wait for the owner to click the unsolicited confirmation email, and then sign in to a verified account carrying the owner's address, which invitations and domain enrolment trust.

- `proof, err := s.dir.PasswordGrant(ctx, claims.Email, password, clientIP)`: Prove the password before changing anything. "Setup required" is the expected answer here: the directory checked the password and then stopped at the pending verification.

### `PasswordAuthService.ForgotPassword`

ForgotPassword emails a reset link. It answers identically whether or not the address has an account. An account created through Google or Microsoft may use it to add a password; the link proves the address either way.

### `ResetResult`

ResetResult is what a successful reset returns.

### `ResetResult.Tokens`

Tokens is the new session, or nil when the password changed but the account has a pending step the hosted sign-in must complete.

### `ResetResult.SessionsEnded`

SessionsEnded reports whether every other session was ended: the identity provider's AND the Tokevo-issued ones. False means the password changed but at least one kind could not be ended, which the caller must say rather than claim otherwise.

### `PasswordAuthService.ResetPassword`

ResetPassword sets a new password from a reset link, marks the address verified (the link proved it), ends every other session, and signs the person in.

- `return ResetResult{}, passwordauth.ErrInvalidLink`: The password changed since the link was issued: it was used, or superseded. Either way it is spent.
- `if s.revoker != nil {`: Sessions emailed-code sign-in minted are Tokevo's own, so the provider cannot end them: revoke their refresh tokens here.

### `PasswordAuthService.linkedUser`

linkedUser loads the account a link names and checks it still carries the address the link was sent to and is enabled.

## provider_apikey_service.go

### `ProviderAPIKeyService.StoreProviderAPIKey`

StoreProviderAPIKey stores or upserts a provider API key for the given org + provider. The API key is stored encrypted at rest via the auth service's DB encryption.

### `ProviderAPIKeyService.GetProviderAPIKey`

GetProviderAPIKey retrieves a provider API key. Returns ErrNotFound if not set.

### `ProviderAPIKeyService.DeleteProviderAPIKey`

DeleteProviderAPIKey soft-deletes a provider API key.

## service_account_service.go

### `ServiceAccountRepository`

ServiceAccountRepository is what the agent service needs from the store.

### `ServiceAccountService`

ServiceAccountService runs the agent lifecycle. Key material comes from the API key service so an agent key has exactly the shape, prefix and TTL ceiling of every other key.

Every write, and the manager-only reads (keys, activity), takes the caller's serviceaccount.Authority and refuses an agent whose owner it does not reach: organization agents need org owner/admin, a team's agents need that team's owner/admin or org owner/admin. Listing and reading one agent stay open to every member; the HTTP layer gates those on org.members.view.

### `CreateServiceAccountInput`

CreateServiceAccountInput is the create request after HTTP decoding.

### `CreateServiceAccountInput.Authority`

Authority is the actor's standing in OrganizationID; it must reach TeamID (0 = an organization-owned agent).

### `CreateServiceAccountInput.CaptureMode`

CaptureMode is the agent's data-capture ceiling; empty is inherit.

### `CreateServiceAccountInput.FirstKeyName`

FirstKeyName empty means no first key.

### `UpdateServiceAccountInput`

UpdateServiceAccountInput is a partial edit. Nil fields stay as they are.

### `CreatedServiceAccount`

CreatedServiceAccount carries the one-time secret of the first key.

### `ServiceAccountService.Authority`

Authority resolves what a caller may do with orgID's agents from their permission standing: orgManage is org.agents.manage at orgID, teamAdminIDs the teams where they hold team.admin (any organization; ids outside orgID are dropped here).

### `ServiceAccountService.managed`

managed loads one live agent of orgID and refuses it when authority does not reach its owner.

### `ServiceAccountService.CreateKey`

CreateKey mints one more key for a live agent and returns its secret once.

### `ServiceAccountService.KeyTTL`

KeyTTL clamps a requested lifetime to the key service's ceiling; zero asks for the default.

### `ServiceAccountService.newKey`

newKey builds an unsaved inference key. It carries no agent classification: the agent is the identity, and the client that calls with the key is observed per request, never declared.

## service_token_service.go

Package application — service-token orchestration.

Issuance generates a fresh opaque token, hashes it, and persists the hashed row. The plaintext is returned exactly once and never stored or logged. Validation re-hashes a presented token and looks up the row.

### `ServiceTokenRepository`

ServiceTokenRepository is the storage contract the application service needs. Auth's Postgres store satisfies it.

### `ServiceTokenService`

ServiceTokenService implements the Auth-side service-token lifecycle.

### `NewServiceTokenService`

NewServiceTokenService wires a service. now defaults to time.Now when nil.

### `IssuedToken`

IssuedToken bundles the persisted row with the plaintext secret. The secret is returned exactly once at issuance.

### `ServiceTokenService.Issue`

Issue creates a new service token. The plaintext lives only in the returned IssuedToken; subsequent reads of the token row will not include the secret.

### `ServiceTokenService.List`

List returns service tokens, optionally filtered by name and audience.

### `ServiceTokenService.Revoke`

Revoke marks the token as revoked. Returns servicetoken.ErrNotFound when no matching row exists or the row was already revoked.

### `ServiceTokenService.Validate`

Validate looks up a presented plaintext token, returning the canonical row when it is active.

## second_factor_service.go

The authenticator part of `LocalPasswordVerifier` ([ADR-0030](../../../../../adr/0030-authenticator-codes.md)).

### `LocalPasswordVerifier.SetSecondFactors`

A nil signer (no encryption secret) means nobody can enrol. An account that already has an authenticator is refused, never let through on the password alone.

### `LocalPasswordVerifier.holdForSecondFactor`

A store or setting that cannot be read refuses the sign-in as an outage. It never lets the password alone through.

### `LocalPasswordVerifier.PendingAccount`

The address a challenge belongs to, for the rate limit. An invalid challenge gives an empty address and is limited by the caller's address alone.

### `LocalPasswordVerifier.CompleteSecondFactor`

A wrong code is charged to the same counter as a wrong password, so both share one lock. The account is checked again here: it may have been disabled or locked after the challenge was issued.

### `LocalPasswordVerifier.CompleteRequiredSetup`

It can return recovery codes together with an error: the authenticator is on, but no session could be issued. The codes must reach the person anyway, because they are never shown again.

### `LocalPasswordVerifier.DisableSecondFactor`

Refused while the deployment requires an authenticator of this account. The next sign-in would only ask for a new one.

### `PasswordAuthService.SecondFactors`

Nil when another directory checks the passwords. Every method of a nil verifier answers `ErrNotSupported`, so the handlers need no check of their own.

## signin_policy.go

### `SignInSwitches`

SignInSwitches is one value per Tokevo-served sign-in switch. `admin_second_factor` is a requirement and not a way in; it is stored and resolved like the others.

### `SignInSwitches.Get`

Get reads a switch by its stored name.

### `SignInOverrideSource`

SignInOverrideSource lists the platform-admin overrides.

### `SignInSwitchReader`

SignInSwitchReader answers "is this method on right now". Both sign-in services consult it on every request, so a console change takes effect without a restart.

### `SignInPolicy`

SignInPolicy combines three inputs into what is live:

```text
capable   what this deployment CAN serve: Keycloak, SMTP and signing
          secrets are configured. Env-owned, fixed at boot. A method that
          is not capable can never be switched on from the console.
defaults  the env switches (PASSWORD_LOGIN_ENABLED and friends).
overrides what a platform admin set in the console; absent means "use the
          default", so removing an override is a reset to env.
```

```text
effective = capable AND (override, else default)
```

Overrides are read through a short cache. A database error serves the last known overrides instead of flipping methods on or off, and a policy that has never read them uses the env defaults.

### `NewSignInPolicy`

NewSignInPolicy builds the policy. ttl \<= 0 means 5 seconds.

### `SignInPolicy.SetReasons`

SetReasons records, for each switch that is not capable, what the deployment is missing. The console shows it next to the disabled toggle.

### `SignInState`

SignInState is the full picture the console shows.

### `SignInState.NotConfigured`

NotConfigured explains each switch that cannot be turned on here.

### `SignInPolicy.State`

State returns the live state, with the current overrides.

### `SignInPolicy.Capable`

Capable reports what the deployment can serve at all.

### `SignInPolicy.Invalidate`

Invalidate drops the cache so the next read sees a write immediately.

### `SignInPolicy.currentOverrides`

- `return copyOverrides(p.overrides)`: Keep serving what was last known; retry on the next call.

## sso_service.go

### `SSOProvider`

SSOProvider is the Keycloak admin surface a connection needs.

### `MetadataFetcher`

MetadataFetcher reads a provider document from a tenant-supplied URL and vets the URLs the provider will have Keycloak call (infrastructure/ssofetch).

### `backchannelKeys`

backchannelKeys are provider config entries Keycloak itself calls during a login (as opposed to URLs it only sends the browser to). They come from a tenant's document, so they get the same destination check as the document. Back-channel logout and SAML artifact resolution, the other two server-side calls a provider can ask for, are switched off in Save.

### `SSOService`

SSOService manages organization identity providers (domain/sso). Core calls it after checking the caller is the organization's admin and every domain is DNS-verified for that organization; auth trusts those two facts and owns everything Keycloak-side.

### `NewSSOService`

NewSSOService wires the service. realmIssuer is the realm's public issuer (http://host/realms/\<realm>); broker endpoints hang off it. provider may be nil when Keycloak is not configured: reads and checks still work, writes answer ErrProvider.

### `SSOInput`

SSOInput is a connection as an organization admin submits it.

### `ServiceProviderInfo`

ServiceProviderInfo is what the organization registers at its IdP.

### `SSOService.ServiceProvider`

ServiceProvider returns the broker endpoints for an organization.

### `SSOService.Get`

Get returns the organization's connection, or (nil, nil).

### `SSOService.Save`

Save creates or replaces the organization's connection: it checks no other connection serves the domains, has Keycloak import the provider metadata, writes the brokered provider and its mappers, and records the policy.

- `delete(config, "metadataDescriptorUrl")`: Keycloak must not call the tenant's servers on its own beyond the checked back-channel URLs: no metadata re-fetch, no back-channel logout (logoutUrl stays a browser redirect), no SAML artifact binding.
- `config["clientSecret"] = current.Config["clientSecret"]`: Keycloak returns the stored secret masked and keeps it when the mask is written back.
- `config["loginHint"] = "true"`: The address typed at Tokevo's sign-in is passed on, so the person is not asked for it again.
- `TrustEmail: true, HideOnLogin: true, FirstBrokerLoginFlowAlias: "first broker login", Config: config,`: Emails are trusted because auth binds every login through this alias to the connection's DNS-verified domains (sso.CheckLogin).
- `if err := s.store.RecordSSOAliasDomains(ctx, alias, in.Domains); err != nil {`: History first: from here on a provider may exist in Keycloak, and an account it creates must meet the provenance check (which is skipped while history is empty) even if this request dies before the policy is written.
- `if err := s.provider.DeleteIdentityProvider(ctx, alias); err != nil {`: Keycloak cannot change a provider's type in place. Replacing it drops the links of people who signed in through the old protocol; their next sign-in links again through first-broker login.
- `if err := s.provider.EnsureIdentityProviderMapper(ctx, keycloakdir.IdentityProviderMapper{`: Stamp every account this provider creates with its alias, once (IMPORT), so the account stays bound to the connection's domains after the connection is deleted or replaced or the link removed.
- `_ = s.provider.DeleteIdentityProvider(context.WithoutCancel(ctx), alias)`: Do not leave a provider behind that no policy covers.

### `SSOService.Delete`

Delete removes the provider from Keycloak and the policy from auth. Accounts created through it keep their Tokevo and Keycloak records.

### `SSOService.RemoveDomain`

RemoveDomain drops a domain core no longer considers verified for the organization. A connection left with none is disabled, in Keycloak too.

### `SSOService.Discover`

Discover returns the enabled connection serving email's domain, or nil.

### `SSOService.CheckLogin`

CheckLogin applies the connection rules to a sign-in (sso.CheckLogin).

### `SSOService.checkProvenanceAttribute`

checkProvenanceAttribute refuses a save unless the realm user profile declares sso.ProvenanceAttribute and only administrators may edit it. Keycloak drops an undeclared attribute without an error, and one its owner can edit proves nothing.

### `SSOService.CheckAccountProvenance`

CheckAccountProvenance holds a realm account (Keycloak user id = token subject) to the domains of every organization provider that created it or that it is linked to (sso.CheckAccountProvenance). It costs Keycloak calls, so the store runs it only when a subject is new to Tokevo or its email changed, and it is skipped while no connection has ever existed. When Keycloak cannot answer, the login is refused rather than trusted.

## token_service.go

### `TokenConfig.Audience`

Audience is the aud claim of issued access tokens; empty omits it.

### `TokenService.IssueSession`

IssueSession mints a Tokevo session for an existing user. It is for sign-in methods this service verifies itself, including local credentials and direct Google sign-in. The pair refreshes through /auth/refresh-token and revokes through /auth/logout like any other self-issued session.

### `TokenService.issuePair`

- `if sessionID == "" {`: A new sign-in, or a refresh of a session that began before sessions had an id. A refresh keeps the id otherwise.

### `TokenService.rolesForUser`

- `if _, ok := s.adminEmails[strings.ToLower(user.Email)]; ok && user.Email != "" && user.EmailVerified {`: Only a verified address can match the allowlist.
