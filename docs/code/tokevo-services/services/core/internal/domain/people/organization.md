# tokevo-services/services/core/internal/domain/people/organization

## actor.go

### `actorContextKey`

actorContextKey carries the acting principal for lifecycle-fact attribution.

### `WithActor`

WithActor tags a context with the principal performing an organization lifecycle change.

WHY A CONTEXT VALUE RATHER THAN A PARAMETER. A0 BS-16 lists `actor` (and `created_by`) as minimum payload fields on the lifecycle events billing consumes, so the value has to reach the domain somehow. The alternative — adding an actor parameter to CreateOrganization, UpdateOrganization, ArchiveOrganization and UnarchiveOrganization — changes four public domain signatures and every one of their callers and tests, on an admin surface this PR otherwise does not touch. That is a large, unrelated diff for one string.

The actor is genuinely ambient: it is a property of the REQUEST, identical for every write the request performs, and the domain neither branches on it nor validates it. Threading it as a parameter would state it four times to say the same thing once.

The cost is that a caller can forget it, and the mitigation is that forgetting is VISIBLE rather than silent: the emitted event carries "unattributed" (ActorUnknown) rather than an empty string, so an unattributed lifecycle change is greppable in billing's own audit trail instead of looking like a field nobody populated.

### `ActorUnknown`

ActorUnknown is what an unattributed lifecycle change records.

It is a sentinel rather than "" so the two cases stay distinguishable in billing's audit trail: a field nobody set, versus a change nobody can be held to. The second is a real state — a migration, a background repair, a system bootstrap — and pretending it is the first hides it.

### `actorFrom`

actorFrom reads the acting principal, or ActorUnknown.

## features.go

### `FeatureAnalytics`

Per-organization feature keys. Stored in organizations.enabled_features (JSONB map); a MISSING key resolves to the key's DEFAULT (featureDefault), which is ENABLED for every key, so existing orgs — including the default org — keep them without backfill. The always-on surfaces (model API, API keys, usage) are intentionally NOT keyed here.

### `FeatureMemberUsageTransparency`

FeatureMemberUsageTransparency lets EVERY member of the organization read the organization-wide usage surface — totals, breakdowns by member (e-mail and spend), export — through /v1/usage/active-org/\*, without org.usage_limits.manage.

It is ON by default: shared spend is shared information, and a team that cannot see what it is spending cannot manage it. It remains a data-exposure decision the organization owns, so an organization that wants the usage surface restricted to its admins switches it off with PATCH /v1/admin/organizations/:id/features — an explicit false is stored and always wins over this default.

### `FeatureInsights`

FeatureInsights switches the Insights views on for an organization: coding-tool sessions, the live strip and the activity heat maps, served on the organization-admin analytics surface (org.usage_limits.manage) only.

It is OFF by default. Insights shows when and how long each member's coding tool ran, which is a step past the spend figures member_usage_transparency governs, so an organization opts IN through the platform console (PATCH /v1/admin/organizations/:id/features) and can switch it off again at any time; the server refuses the routes the moment it is off.

### `FeatureInsightsPromptSummaries`

FeatureInsightsPromptSummaries lets Insights answer "what was this person working on": the launcher exports the text of each prompt, the server keeps it only until a short generated summary exists, and the views show the summary. OFF by default and independent of FeatureInsights: an organization can have session timing without prompt content. While it is off the launcher does not export prompt text and the ingest path drops the attribute even if a client sends it.

### `FeatureBYOK`

FeatureBYOK lets the organization's owners and admins route inference through the organization's own provider keys (domain/routing/orgcredential). OFF by default: a platform admin enables it per org, because it changes who the upstream bills.

### `FeatureDataCapture`

FeatureDataCapture records every inference request and its reassembled response for the organization (domain/content/capture). OFF by default and switched from the platform console only; the organization's admins then choose metadata-only or full capture, retention and the destination bucket. Members see a notice at `tokevo launch`.

### `FeatureUsageReports`

FeatureUsageReports lets the organization's owners and admins generate and download its monthly usage report (domain/usage/usagereport) from Organization › Settings › Reports, and have last month's report generated on the 1st. OFF by default while the report is new: a platform operator switches it on per organization from the console.

### `FeatureGuardrails`

FeatureGuardrails lets the organization's owners and admins screen its inference traffic with content policies — flag, mask, cloak or block PII and secrets (domain/content/guardrail). OFF by default: a platform admin enables it per org, because a mask or cloak rule changes the bytes the provider receives.

### `LegacyFeatureAliases`

LegacyFeatureAliases maps the name a feature carried before a rename to its current key. Reads answer BOTH names for one release so a launcher built before the rename still sees its decision (`tokevo launch` reads the prompt-summaries switch from GET /v1/me/org-features); writes accept either name and store the current one. The schema renamed the stored keys, so nothing here reads the old name from the row.

### `CanonicalFeatureKey`

CanonicalFeatureKey resolves a legacy alias to the current key; any other key passes through unchanged.

### `canonicalFeatures`

canonicalFeatures rewrites a partial feature map onto current keys. Naming a feature by both its old and new key with different values is refused rather than resolved by map order.

### `featureDefault`

featureDefault is what a key resolves to when the organization has never set it. Every surface key defaults to enabled and an organization narrows what it wants narrowed by storing an explicit false; Insights and its prompt summaries are the opt-ins, so a missing key resolves to off and an organization stores an explicit true to turn one on.

### `OrgTemplateFullWorkspace`

Organization creation templates: built-in presets that seed the feature map. Both write every known key explicitly so a key's default can't silently re-enable a feature for an api_only org later. full_workspace seeds every key at its default (analytics and member usage transparency on, every opt-in off); api_only seeds every key off.

### `KnownFeatures`

KnownFeatures returns the canonical ordered list of per-org feature keys.

### `IsValidFeatureKey`

IsValidFeatureKey reports whether key names a known per-org feature.

### `Organization.FeatureEnabled`

FeatureEnabled reports whether the feature is enabled for this org. A missing key (or nil map / nil org) resolves to the key's default.

### `Organization.ResolvedFeatures`

ResolvedFeatures returns the feature map with every known key filled in (missing keys resolved to their default), plus each legacy alias carrying its current key's value. The returned map is a fresh copy.

### `featuresForTemplate`

featuresForTemplate maps a creation template to its seed feature map. An empty template means full workspace.

- `features := make(map[string]bool, len(KnownFeatures()))`: Every key at its default. Written out explicitly so a later change to featureDefault cannot silently re-shape organizations that were created under this template.

### `ValidateFeatureKeys`

ValidateFeatureKeys rejects partial maps carrying unknown feature keys.

### `MergeFeatures`

MergeFeatures overlays partial onto current, validating every key, and returns a fresh merged map. Neither input is mutated. The persistence path uses Store.MergeOrganizationFeatures (atomic JSONB merge) instead — this helper backs in-memory uses (tests, fakes).

### `Service.GetOrganizationFeatures`

GetOrganizationFeatures returns the resolved feature map for the org (orgID==0 -> default org).

### `Service.UpdateOrganizationFeatures`

UpdateOrganizationFeatures merges partial into the org's stored feature map and returns the resolved result. The merge happens atomically in the store (JSONB concat) so concurrent partial updates can't overwrite each other's keys.

- `updated, err := s.requireOrg(ctx, org.ID)`: Re-read so the response reflects the post-merge truth, including any concurrent writes that interleaved with ours.

### `Service.FeatureEnabled`

FeatureEnabled reports whether the feature is enabled for the org (orgID==0 -> default org).

## internal_model.go

### `maxInternalModelLen`

maxInternalModelLen caps the stored model id length (matches the column).

### `internalModelPattern`

internalModelPattern validates a canonical vendor/model id (ModelCatalog PublicID), e.g. "minimaxai/minimax-m2.5" or "anthropic/claude-haiku-4-5". Deliberately permissive within a safe charset — the admin UI dropdown is the real constraint; this just rejects junk before it is stored.

### `Service.ResolveInternalModel`

ResolveInternalModel returns the org's chosen internal/housekeeping model id (a ModelCatalog PublicID), or "" to signal "use the platform env default". A nil/zero orgID, a missing org, or a read error all resolve to "" so callers degrade gracefully to the default. Never errors — it sits on a best-effort path (e.g. the CLI session summarizer).

### `Service.UpdateOrganizationInternalModel`

UpdateOrganizationInternalModel sets the org's internal/housekeeping model id and returns the stored value. An empty model clears the setting (revert to the env default).

Validation is shape-only (charset + length). Catalog membership is NOT enforced server-side: the value is a free-form model id and the admin UI that sets it is constrained to the org's catalog. This is deliberate — an unavailable model degrades gracefully (the summarizer's inference call fails and falls back to neutral templates), so a stricter cross-org catalog check (which would require threading the model-catalog service through this admin path) is not worth the coupling. Promote to a server-side catalog check if a non-UI caller ever needs the guarantee.

## member_admin.go

Member administration from an organization's own People settings.

The gateway admits these writes at org.admin, so the caller is the owner or an admin of the active organization (a platform operator reaches here only by impersonating the owner, and then acts AS the owner). Inside that, who may act on whom is decided by ONE function, authorizeMemberMutation, used by role change, disable, enable and remove alike:

```text
actor \ target   owner              admin                 billing admin / member
owner            refused (transfer) change, disable, ...  change, disable, ...
admin            refused            refused (owner_required) change (not to admin), disable, ...
```

and nobody acts on themselves from here (leaving is a separate action). The customer app greys out the same rows from the same table (tokevo-web people-model.ts); this is what makes it binding.

### `MemberMutationOwnerRequired`

Member mutation refusal codes. They travel as the response "code" so the UI can tell an authority refusal from a validation error.

MemberMutationOwnerRequired: the target is an admin, or the new role is admin, and the caller is not the organization's owner.

### `MemberMutationSelf`

MemberMutationSelf: the caller targeted their own membership.

### `MemberMutationAdminRequired`

MemberMutationAdminRequired: the caller is neither the owner nor an enabled admin of the organization. The gateway's org.admin gate refuses these first; this is the domain's own floor behind it.

### `MemberMutationDenied`

MemberMutationDenied is the 403 refusal authorizeMemberMutation returns.

### `MemberActor`

MemberActor is who is acting: the authenticated principal's user id, whether that user is the organization's recorded owner (organizations.owner_id), and their roster role and state.

### `MemberTarget`

MemberTarget is the membership being acted on.

### `ownerRowMessage`

ownerRowMessage keeps refuseOwnerRowMutation's wording per action.

### `authorizeMemberMutation`

authorizeMemberMutation is the single rule for role change, disable, enable and remove. newRole is the requested role for a role change and "" for the other actions. The caller has already passed the org.admin gate.

Order matters and is part of the contract:

1. the owner row is never editable here (400, refuseOwnerRowMutation's semantics: ownership moves only through transfer);
2. acting on yourself is refused (403 self_member_mutation);
3. the caller must be the owner or an enabled admin (403 org_admin_required; the gateway's org.admin gate refuses first);
4. an admin target, or promotion to admin, needs the owner (403 owner_required).

### `MemberMutationRows`

MemberMutationRows is what Store.LockMemberMutation read under its locks: the organization's recorded owner and the caller's and target's roster rows (nil when absent).

### `MemberChange`

MemberChange is the outcome of a People action. Pending is true when the change committed in core but auth did not acknowledge its fact within the delivery bound: the dispatcher still delivers it, and the caller answers 202 instead of 200.

### `FactOutcome`

FactOutcome is what MemberSync.AwaitApplied observed for one outbox fact.

### `FactOutcome.State`

State is FactApplied, FactPending or FactRejected.

### `FactOutcome.Code`

Code is auth's refusal code for a rejected fact (last_team_owner, owner_floor, unknown_principal), when auth sent one.

### `MemberSync`

MemberSync records the People actions' facts in the caller's transaction and delivers one recorded fact to auth synchronously. The live implementation is the auth-sync outbox (infra/auth.MemberFactSync).

### `MemberSync.RecordMemberRole`

RecordMemberRole / RecordMemberState / RecordMemberRemoval append the fact inside ctx's transaction and return its outbox id. A STATE fact carries no role (D2).

### `MemberSync.AwaitApplied`

AwaitApplied delivers pending facts up to and including factID and reports, within its own bound, whether auth applied or refused it, or whether it is still pending. Called after the transaction committed.

### `MemberSync.MemberSyncStates`

MemberSyncStates reports, per user, the state of the latest membership fact for the org that is not applied: FactPending or FactRejected. Users with nothing outstanding are absent.

### `MemberSync.LatestMemberStateFact`

LatestMemberStateFact returns the newest STATE fact recorded for the member with this disabled state, 0 when there is none. A disable or enable that changes nothing awaits it, so its answer reflects what auth did with the write it repeats.

### `MemberSyncRefused`

MemberSyncRefused is returned when auth refused a People action's fact. For a disable the roster change has been undone; the code travels to the UI (409).

### `Service.SetMemberSync`

SetMemberSync wires the People actions' unit of work: the transaction the lock, the roster write and the outbox fact share, and the synchronous delivery after it. Independent of billing: the billing unit of work is installed only when billing jobs are on, which left the roster write and its fact committing separately. Both or neither.

### `memberWrite`

memberWrite performs an action's roster write and records its fact inside the locked transaction. It returns the fact's outbox id, 0 when the write changed nothing (no fact).

### `Service.mutateMember`

mutateMember is the ONE membership unit of work every People action runs: in one core transaction it locks the organization row (owner_id) and the caller's and target's roster rows, applies authorizeMemberMutation to those LOCKED values, writes the roster change and inserts the outbox fact. A concurrent role change, disable or ownership transfer of the same rows waits for this commit, so the decision can never rest on a stale read. A target with no roster row is not found, whatever the action. The fact's id is returned for delivery after commit.

### `Service.awaitFact`

awaitFact delivers a committed fact and maps the outcome. 0 (no fact) is applied by definition.

### `Service.ChangeMemberRoleAs`

ChangeMemberRoleAs is the People-settings role change. Like every other People action it answers not found for a person who is not a member: an organization administrator brings someone in through an invitation, which that person accepts (UpsertMemberForOrgID).

### `Service.RemoveMemberAs`

RemoveMemberAs is the People-settings removal: team places, roster row and the removal fact in the one unit of work. Auth then drops the membership and grants, disables the person's keys bound to this org (permanently) and clears it as their active organization. They stay signed in — see auth SyncOrgMemberRemoval. Pending reports that auth has not acknowledged it yet.

- `if err := s.purgeTeamMemberships(ctx, orgID, userID); err != nil {`: Team places first: team membership is a subset of org membership.

### `Service.DisableMemberAs`

DisableMemberAs switches a membership off in this organization only. The roster row, role and team places stay; auth treats the membership as absent and disables the person's org-bound keys (reason org_membership_disabled). Idempotent: disabling a disabled member changes nothing and emits nothing.

### `Service.EnableMemberAs`

EnableMemberAs reverses DisableMemberAs. Auth re-enables only the keys the disable turned off.

### `Service.setMemberDisabledAs`

- `at := time.Now().UTC().Truncate(time.Microsecond)`: Microsecond precision, the column's: the undo below matches this exact instant to recognise its own write.
- `changed, err := s.store.SetMemberDisabled(ctx, orgID, userID, disabled, by, at)`: Conditional write; under the row lock it changes the row unless it is already in the requested state, and then emits nothing.
- `if s.memberSync == nil {`: A repeat (e.g. a retry of a 202): no new fact, but the answer is still auth's. Await the newest fact that set this state, so a pending one answers 202 again and a refused one 409; 200 only once auth applied it. None recorded (outbox not wired, or pruned) awaits nothing: applied.
- `if _, uerr := s.store.UndoMemberDisable(ctx, org.ID, userID, at); uerr != nil {`: Auth refused the disable (e.g. last_team_owner): auth's state is unchanged, so put core's back. Conditional on OUR instant, so a later enable/disable by someone else is never undone, and no fact is emitted (auth never applied ours).

### `Service.recordRole`

recordRole / recordState / recordRemoval append the fact through MemberSync when wired, else through the legacy mirror (tests and single-store setups without an outbox; no id, nothing to await).

### `Service.MemberSyncStatesForOrg`

MemberSyncStatesForOrg reports which members have a membership fact auth has not applied (pending) or refused (rejected); nil when the outbox is not wired.

### `Service.ListMemberTeamsForOrg`

ListMemberTeamsForOrg returns, per user, the non-archived teams of the org they belong to (one team_members ⋈ teams read).

### `MemberTeam`

MemberTeam is one team place on the roster: the team and its path from the root ("Engineering / Research").

## organization.go

Package organization owns the singleton Tokevo organization boundary.

### `RoleBillingAdmin`

RoleBillingAdmin may read organization usage and manage spend limits, and nothing else. The one real delegation case an org has: capping spend without handing over members, settings and model config.

### `Role.AtLeastAdmin`

AtLeastAdmin returns true for the Admin role. It replaces AtLeastManager, which existed only to bracket Admin with the retired Manager rank.

### `Role.IsAdmin`

IsAdmin returns true for the legacy Admin role.

### `Organization.EnabledFeatures`

EnabledFeatures is the per-org feature map (feature key -> enabled). A missing key means the key's default (featureDefault), which is on for most keys and off for a few — see features.go.

### `Organization.InternalModel`

InternalModel is the org's chosen model for server-side "internal" (housekeeping) model calls — e.g. the CLI session summary. It holds a ModelCatalog PublicID (the canonical vendor/model id passed to inference). Empty means "use the platform env default".

### `Organization.OwnerID`

OwnerID is the org's single owner — the principal the platform impersonates to reach this org's internals under the hard-wall, and the user who holds the RBAC org/owner assignment. Nil means the org is ORPHANED (its owner's account was deleted, or it predates migration the schema with no admin to backfill from); the platform can reassign one with SetOrganizationOwner.

### `Organization.IsPersonal`

IsPersonal marks the personal org D2 auto-provisions for a zero-org user (billing subject contract PP-8). It is the column PP-8 asked for so billing never has to pattern-match a slug; the slug's `personal-<intent id>` shape is kept only as belt-and-braces — see IsPersonalOrg. At most one personal org per owner (uq_organizations_personal_owner, PP-4).

### `Organization.IsArchived`

IsArchived reports whether the organization is soft-archived.

### `OrganizationMembershipView`

OrganizationMembershipView pairs an organization with the caller's role in it — used by the self-serve org list, which needs both in one response.

### `Member.DisabledAt`

DisabledAt is set while the membership is switched off in this organization: the row, role and team places stay, and auth treats the membership as absent. DisabledBy is who did it.

### `Store.ListOrganizations`

Platform-admin organization management.

### `Store.GetOrganizationBySlug`

GetOrganizationBySlug resolves an org by its UNIQUE slug, returning (nil, nil) when there is none. Backs the personal-org provisioning handshake, whose idempotency key IS the slug (see personal_org.go).

### `Store.GetOrganizationByPublicID`

GetOrganizationByPublicID resolves an org by the `org_<16hex>` id every listing hands clients as the stable identifier, returning (nil, nil) when none matches. Routes that take an organization in their path accept this form as well as the numeric internal id, because the public id is what a caller actually holds.

### `Store.ListAutoJoinDomains`

ListAutoJoinDomains returns the organization's verified domains with auto-join on (domain/people/orgdomain) — the only domains enrollment honours.

### `Store.SetAutoJoinDomains`

SetAutoJoinDomains turns auto-join on for exactly the listed verified domains. It changes nothing and returns the offenders when a listed domain is not verified for this organization.

### `Store.SetOrganizationInternalModel`

SetOrganizationInternalModel sets the org's internal/housekeeping model (a ModelCatalog PublicID; empty clears it back to the env default).

### `Store.SetOrganizationOwner`

SetOrganizationOwner records the org's owner. The RBAC owner grant is a separate write through auth (see OwnershipTransferrer) — this column is core's local answer to "who owns org X".

### `Store.MergeOrganizationFeatures`

MergeOrganizationFeatures overlays partial onto the org's stored feature map ATOMICALLY (single statement, no read-merge-write) so concurrent partial updates can't overwrite each other.

### `Store.ListOrganizationsForUser`

ListOrganizationsForUser returns the non-archived organizations the given user is a member of, together with their role in each — backs the self-serve org switcher list.

### `Store.SetMemberDisabled`

SetMemberDisabled switches the membership off (disabled=true, recording at/by) or back on. It is a conditional write: changed is true only when the row moved from the other state, so concurrent callers cannot both act on one transition.

### `Store.LockMemberMutation`

LockMemberMutation runs inside the People action's transaction: it sets lock_timeout / statement_timeout, locks the organization row FOR NO KEY UPDATE (its owner_id cannot change until commit) and the caller's and target's roster rows FOR UPDATE in user_id order, and returns what it read.

### `Store.UndoMemberDisable`

UndoMemberDisable re-enables the membership only if it is still disabled at exactly `at` (the instant the refused disable wrote).

### `Store.ListMemberTeams`

ListMemberTeams returns each user's non-archived team places in the org, keyed by user id, from one team_members ⋈ teams read.

### `RBACMirror`

RBACMirror reports org membership changes to the auth service — the single writer of RBAC state — which derives the org-scope assignment (replace-at-scope, owner-floor guarded). The live implementation enqueues auth-sync outbox events (infra/auth.OutboxSyncAdapter); tests pass a stub.

### `RBACMirror.MirrorOrgMemberState`

MirrorOrgMemberState reports a per-organization disable/re-enable as a STATE fact: it carries no role, and auth never replaces the role from it.

### `TeamMembershipPurger`

TeamMembershipPurger drops a departing member from every team in the org.

Team membership is a strict SUBSET of org membership — the teams handler enforces that on the way in, refusing to add anyone who is not on the org roster. Removal has to enforce the same invariant on the way out, or a user removed from the organization keeps their team roster rows and, worse, their team-scope RBAC grants: they would still hold team.admin on a team inside an org they no longer belong to.

Nil is valid (tests, environments without the teams service wired); the organization service then skips the cascade rather than failing the removal.

### `OwnershipTransferrer`

OwnershipTransferrer moves the org-scope RBAC owner role from one user to another. It exists as its own port because the owner floor (R8) forbids the obvious two-step: demoting the incumbent first orphans the scope, and promoting first through the membership outbox leaves a window with two owners that a failed second event never closes. Auth's transfer-ownership endpoint does both sides in ONE transaction, promoting before demoting, so the floor is never violated and no partial state can persist.

Optional; nil falls back to a mirror-only promotion (the new owner is granted, the incumbent keeps admin standing) so single-store test environments still work.

### `OrgSync`

OrgSync reports organization lifecycle changes (create/rename/archive) to the auth service's tenancy mirror so a new org is immediately switchable. Membership changes travel through RBACMirror — one channel per fact. Optional; nil disables sync (tests / single-store environments). The live implementation enqueues auth-sync outbox events.

### `OrgLifecycle`

OrgLifecycle reports EXPLICIT org lifecycle facts — archived, unarchived, deleted, merged — as their own events, separately from the OrgSync upsert that carries the resulting row.

Why both: OrgSync's upsert is a STATE SNAPSHOT ("here is the org row as it now stands"), and a consumer that stores money cannot derive a transition from a snapshot. It certainly cannot derive a deletion from the ABSENCE of a snapshot, nor from the scope.purge that RBAC cleanup emits — that event is an instruction to auth with no ordering guarantee relative to the org row (billing subject contract BS-18 / open question Q5).

Optional; nil disables lifecycle emission (tests, single-store setups). The live implementation enqueues auth-sync outbox events.

### `OrgLifecycle.OrgArchived`

OrgArchived / OrgUnarchived report the reversible transitions. Both are emitted AFTER the row is written and re-read, so `org` is the state the fact asserts.

### `OrgLifecycle.OrgDeleted`

OrgDeleted reports the terminal deletion fact (BS-7: the identifier is tombstoned permanently and may never be re-issued).

### `OrgLifecycle.OrgMerged`

OrgMerged reports the terminal merge fact. `from` is the absorbed (losing) org, `into` is the survivor — BS-9 forbids rekeying any financial row, so both sides travel explicitly.

### `BillingLifecycleEmitter`

BillingLifecycleEmitter reports organization lifecycle facts to the billing service's outbox (A0 BS-16).

It is a THIRD channel alongside OrgSync and RBACMirror rather than a reuse of either, and the reason is the consumer rather than tidiness. OrgSync reports to auth's tenancy mirror, whose events carry no ordering version and whose rows are prunable once delivered; a financial consumer needs the monotone per-subject version of BS-11a (without it, at-least-once redelivery of an old org.created resurrects a deleted subject) and retention that outlasts the disaster-replay window. Bolting billing's needs onto auth's channel would give every auth event a version it has no use for, or make the version nullable — and a nullable ordering key is not an ordering key.

Optional; nil disables emission (tests, and any environment that has not installed the billing outbox).

### `BillingLifecycleEmitter.OrgCreated`

OrgCreated is emitted after the org row is durable. isPersonal marks a D2 auto-provisioned personal org, whose enrolment path differs from a real organization's.

### `BillingLifecycleEmitter.OrgRenamed`

OrgRenamed carries display metadata only and never touches the key (BS-13).

### `BillingLifecycleEmitter.OrgArchived`

OrgArchived and OrgUnarchived move the subject between ARCHIVED and ACTIVE. Archived refuses new admissions while keeping balances readable.

### `UnitOfWork`

UnitOfWork runs a function in one database transaction.

The org service needs it for exactly one reason: a lifecycle fact must commit WITH the org write that caused it. Without that, a crash between the two loses the fact permanently — core keeps no other journal of org changes — so billing would never learn that an org was archived and would keep admitting its requests. Optional; nil runs the writes as before, without atomicity.

### `Service.rbacMirror`

- `rbacMirror     RBACMirror`: optional; nil disables mirroring

### `Service.orgSync`

- `orgSync        OrgSync`: optional; nil disables auth mirror sync

### `Service.orgLifecycle`

- `orgLifecycle   OrgLifecycle`: optional; nil disables auth lifecycle facts

### `Service.ownership`

- `ownership      OwnershipTransferrer`: optional; nil falls back to mirror-only promotion

### `Service.teamPurger`

- `teamPurger     TeamMembershipPurger`: optional; nil disables the team cascade

### `Service.billingEmitter`

- `billingEmitter BillingLifecycleEmitter`: optional; nil disables billing emission

### `Service.uow`

- `uow            UnitOfWork`: optional; nil disables atomic emission

### `Service.memberSync`

- `memberSync     MemberSync`: optional; People actions' outbox facts + delivery

### `Service.memberUOW`

- `memberUOW      UnitOfWork`: optional; People actions' transaction (set with memberSync)

### `Service.SetRBACMirror`

SetRBACMirror wires the centralized RBAC mirror onto an existing service. Done outside the constructor so the Wire DI graph can instantiate organization.Service before rbac.Service (otherwise rbac.Service would need to depend on organization.Service for the initial GetDefaultOrganization read, which creates a cycle).

### `Service.SetTeamMembershipPurger`

SetTeamMembershipPurger wires the team cascade. Set outside the constructor for the same reason as the RBAC mirror: team.Service is built after organization.Service in the Wire graph, and making the dependency a constructor argument would create a cycle.

### `Service.SetOrgSync`

SetOrgSync wires the auth-mirror sync client onto an existing service (outside the constructor for the same DI-ordering reason as SetRBACMirror).

### `Service.SetOrgLifecycle`

SetOrgLifecycle wires the lifecycle-fact emitter (same DI-ordering reason as SetRBACMirror).

### `Service.SetOwnershipTransferrer`

SetOwnershipTransferrer wires the atomic org-ownership transfer (auth's transfer-ownership endpoint) onto an existing service.

### `Service.SetBillingLifecycle`

SetBillingLifecycle wires the billing outbox emitter and the transaction boundary it needs. Both or neither: an emitter without a unit of work would append lifecycle facts that can commit independently of their cause, which is the exact failure the outbox pattern exists to prevent.

### `Service.withinTx`

withinTx runs fn in a transaction when one is available, and directly otherwise.

Falling back to a direct call is what keeps every environment that has not installed the billing outbox working unchanged. It is safe because the fallback only ever happens when there is no emitter either: SetBillingLifecycle refuses to install one without the other.

### `Service.emitBillingLifecycle`

emitBillingLifecycle runs fn against the emitter, or does nothing when billing emission is not installed.

### `Service.FindUserIDByEmail`

FindUserIDByEmail resolves an address to a user id. The bool is false when nobody holds that address.

Exposed so callers can answer "is this person already in the org?" with two indexed lookups instead of walking the roster and fetching each member's account — which is O(roster) sequential round trips on a path an admin hits every time they invite somebody.

### `Service.IsOrgMember`

IsOrgMember reports whether the user is on the organization's roster and not disabled there: a disabled membership is no membership, so a disabled member cannot receive a team's ownership. Satisfies team.OrgMembershipReader, which is deliberately primitive so the team package need not import this one.

### `Service.AutoEnrollIfAllowed`

AutoEnrollIfAllowed inserts a default-role member row for userID when the email's domain is in the org's allowed list. Returns (enrolled, err). Safe to call when the user is already a member — it becomes a no-op.

- `if org.IsArchived() || IsPersonalOrg(&org) {`: The store returned only organizations holding domain as a verified auto-join domain; EnrollOrganizationMember re-checks that under lock.

### `Service.GetAllowedEmailDomainsForOrg`

GetAllowedEmailDomainsForOrg returns the organization's auto-join domains: its verified domains with auto-join on (orgID==0 -> default org).

### `Service.UpdateAllowedEmailDomainsForOrg`

UpdateAllowedEmailDomainsForOrg sets which of the organization's verified domains auto-join (orgID==0 -> default org). A domain the organization has not verified is refused: claiming one goes through domain verification (/v1/admin/active-org/domains), never through this list.

### `Service.normalizeDomains`

normalizeDomains lower-cases, trims, de-duplicates, and validates a domain allow-list (rejecting entries containing '@' or spaces).

### `Service.resolveOrgOrDefault`

resolveOrgOrDefault returns the org by id, falling back to the default org when orgID is zero (no active org pinned — single-org / preview installs).

- `if org == nil {`: The store reports "no such org" as (nil, nil) — that is its contract, and callers that want the absent case handle it themselves. Every caller of THIS helper immediately dereferences the org, so a nil here panics the request goroutine (net/http recovers per-connection; the client sees the gateway's 502). Convert it to a NotFound the handlers can map to a 404.

### `Service.BackfillMembersForOrg`

BackfillMembersForOrg enrolls every existing user whose email domain matches the given organization's allow-list (orgID==0 -> default org). Returns the number of new member rows created.

- `if _, err := s.upsertMemberForOrg(ctx, org.ID, u.UserID, RoleMember, string(RoleMember)); err != nil {`: Auth has to learn of the member with the row: a later run skips existing rows, so a membership auth never heard of would stay that way.

### `Service.ListMembersForOrg`

ListMembersForOrg lists the members of the given organization (orgID==0 -> default org).

### `Service.UpsertMemberForOrgID`

UpsertMemberForOrgID upserts a membership for the given organization (orgID==0 -> default org), mirroring RBAC and syncing the auth store via upsertMemberForOrg.

- `if err := s.refuseOwnerRowMutation(ctx, org, userID, "the organization owner's role cannot be changed here;...`: The owner's row is not editable here. Demoting it would leave core's owner_id and the RBAC owner grant pointing at someone the roster calls a member — and auth's owner floor would refuse the RBAC half anyway, so the two stores would drift. Ownership moves through POST /v1/admin/organizations/:id/owner, which does both sides together. The frontend hides the control; this is what makes that non-negotiable.

### `Service.refuseOwnerRowMutation`

refuseOwnerRowMutation blocks an org-scoped membership write that targets the org's recorded owner.

### `Service.upsertMemberRoster`

upsertMemberForOrg upserts a membership for a specific org, mirrors the given RBAC role to the centralized RBAC store (rolling back the legacy write on failure so the two can't drift), and syncs the membership to the auth mirror so the gateway authorizes the member and the org appears in their switcher.

rbacRoleName may differ from the membership role: organization_members.role is constrained to admin/manager/member, but the first principal of a new org must hold the RBAC owner role to satisfy the owner-floor invariant — so AddOrganizationAdmin records membership "admin" while mirroring RBAC "owner". upsertMemberRoster writes ONLY the roster row, mirroring nothing. It exists for the ownership hand-over, where auth's transfer-ownership endpoint is the authority for the RBAC half: a membership mirror there is an asynchronous replace-at-scope that lands after the synchronous transfer and overwrites the owner grant it just made. Every other caller wants upsertMemberForOrg.

### `Service.upsertMemberForOrg`

- `prior, err := s.store.GetMembership(ctx, orgID, userID)`: The row as it was, so a failed enqueue below puts it back: this may be a role change on somebody who is already a member.
- `log.Warn().`: The mirror is an outbox enqueue — it only fails on a database problem. Put the roster back as it was so "member visible in core but never granted in auth" can't happen.

### `Service.RemoveMemberForOrg`

RemoveMemberForOrg removes a membership from the given organization (orgID==0 -> default org) and mirrors the RBAC removal.

- `if err := s.refuseOwnerRowMutation(ctx, org, userID, "the organization owner cannot be removed; transfer ow...`: Removing the owner from the roster would orphan the org in core while auth still records the owner grant. Transfer ownership first.
- `prior, err := s.store.GetMembership(ctx, org.ID, userID)`: Capture the roster row first: if the auth-sync enqueue below fails the removal is restored, so core's roster can't run ahead of auth's grants (the same compensation upsertMemberForOrg applies in the other direction).
- `if err := s.purgeTeamMemberships(ctx, org.ID, userID); err != nil {`: Team memberships go BEFORE the org roster row. Team membership is a subset of org membership, so the subset must shrink first — if this fails, the caller still holds org membership and the state is consistent and retryable. Removing the org row first and then failing here would strand team rows (and team-scope grants) belonging to somebody no longer in the organization.

### `Service.mirrorRole`

mirrorRole reports an org-role write to the auth service (via the auth-sync outbox). Returns nil when the mirror is unwired (tests / disabled environments). The enqueue is required, not best-effort: callers (upsertMemberForOrg above) roll back the roster write on error so the roster can't run ahead of auth's grants.

### `Service.purgeTeamMemberships`

purgeTeamMemberships drops the user from every team in the org. A nil purger (unwired) is a no-op, matching how the RBAC mirror degrades.

### `Service.mirrorRoleRemoval`

mirrorRoleRemoval is the removal counterpart.

### `Service.syncOrganization`

syncOrganization reports an org lifecycle change to the auth tenancy mirror. No-op when sync is unwired.

### `Service.deliverSyncNow`

deliverSyncNow asks for the recorded facts to reach auth at once instead of at the dispatcher's next tick, so a new org is switchable right after its creation. Only a latency hint: the tick still delivers. Call it after the facts are committed.

### `IsPublicID`

IsPublicID reports whether raw carries the organization public-id prefix. It is a shape test, not a validity test: a caller that passes "org_x" gets a lookup that finds nothing, which is the honest answer.

## organization_admin.go

### `slugRE`

slugRE strips characters that aren't allowed in a slug.

### `Service.ListOrganizations`

ListOrganizations returns all organizations (optionally including archived) for the platform-admin Organization Management surface.

### `Service.GetOrganizationByID`

GetOrganizationByID returns an organization by id, or a not-found error. Exposed for callers that need the org's own record — notably owner resolution for platform impersonation.

### `Service.GetOrganizationByPublicID`

GetOrganizationByPublicID resolves the `org_…` public id, or (nil, nil) when no organization carries it. Callers decide what "not found" means on their surface (the usage routes answer 404), so no error is minted here.

### `Service.CreateOrganization`

CreateOrganization creates a new organization with a generated public id and a unique slug derived from the name, then syncs it to the auth mirror so it is immediately switchable. template selects the built-in feature preset (features.go) — empty means full workspace.

ownerEmail is optional but strongly preferred from the platform surface: under the hard-wall an org with no owner has no one who can administer it and no target for impersonation, so an org created without one is born orphaned. When supplied it must resolve to an existing user, who is enrolled as the org's owner in the same call.

- `AllowedEmailDomains: []string{},`: Start with NO auto-enrollment domains. The organizations table defaults allowed_email_domains to the company domains (migration the schema), which would silently auto-enroll every matching user into each freshly created org. A new org must be isolated until an admin deliberately adds domains. (The seeded default org keeps its domains.)
- `if err := s.withinTx(ctx, func(txCtx context.Context) error {`: The org row and the billing lifecycle fact commit together (A0 BS-16): a crash between them would lose the fact permanently, and billing would then have no wallet for an org that exists.

  The AUTH sync stays outside the transaction, unchanged. It is a separate channel with its own retrying outbox, and pulling it in would make an auth enqueue failure roll back the org itself — a behaviour change this PR has no business making.
- `return e.OrgCreated(txCtx, org.PublicID, org.Name, org.Slug, time.Now().UTC(), actorFrom(txCtx), false)`: isPersonal is false here: this is the admin/self-serve creation path. D2's personal-org provisioning is a different entry point and will pass true from there.
- `if _, archiveErr := s.setArchived(ctx, org.ID, true); archiveErr != nil {`: Leaving a live org with no owner is the failure mode the hard-wall cannot recover from without platform surgery; archive it the way CreateOrganizationForUser does.

### `Service.assignOwnerByEmail`

assignOwnerByEmail resolves an existing user by email and makes them the org's owner: membership + RBAC owner grant + core's owner_id column.

### `Service.ListOrganizationsForUser`

ListOrganizationsForUser returns the non-archived organizations the given user is a member of, with their role in each, for the self-serve GET /v1/organizations switcher list.

### `Service.CreateOrganizationForUser`

CreateOrganizationForUser is the self-serve counterpart to CreateOrganization: any authenticated user may call it, and the caller is immediately granted the new org's RBAC owner role so they aren't left holding an org they can't manage. If granting ownership fails, the org is archived rather than left live with zero members (the owner-floor invariant requires every scope to have an owner, so an unreachable, member-less org would already violate it).

- `ctx = WithActor(ctx, strconv.FormatUint(uint64(userID), 10))`: The self-serve path KNOWS its actor, so it stamps it rather than relying on the handler to remember. Everything downstream — the create and the compensating archive below — inherits the attribution.
- `org, err := s.CreateOrganization(ctx, name, template, "")`: The caller is resolved from their session, not an email, so ownership is granted below rather than through CreateOrganization's ownerEmail path.

### `Service.UpdateOrganization`

UpdateOrganization renames an organization and syncs the change to auth.

- `return e.OrgRenamed(txCtx, org.PublicID, name, org.Slug)`: BS-16: display metadata only. BS-11d makes a rename legal from every subject state, including the terminal ones (a name can be corrected after deletion for audit legibility), and it still advances the version — one that did not would be indistinguishable from a replay and would be dropped.
- `updated, err := s.store.GetOrganizationByID(ctx, id)`: RE-READ before syncing, exactly as setArchived does below.

  `org` is the snapshot requireOrg took BEFORE the write, and mutating only `Name` on it leaves every other column at its pre-write value — ArchivedAt included. A rename racing a concurrent ArchiveOrganization then enqueues an `org.upsert` carrying `ArchivedAt == nil`; landing after the `org.archived` fact, it silently un-archives the auth mirror, and nothing re-emits because the row IS archived in core.

  The read is outside the transaction on purpose: the rename and its lifecycle fact commit together above, and this is the SNAPSHOT that follows them.

### `Service.ArchiveOrganization`

ArchiveOrganization soft-archives an org (reversible). The default org cannot be archived. Archived orgs are hidden from the switcher.

### `Service.UnarchiveOrganization`

UnarchiveOrganization restores an archived org.

### `Service.setArchived`

- `reread, err := s.store.GetOrganizationByID(txCtx, id)`: Re-read so ArchivedAt reflects the new state before syncing.
- `if archived == wasArchived {`: ONLY A TRANSITION IS A FACT. Re-archiving an archived org (an operator repeating a verb, a driver re-running a converged cycle) used to emit a second org.archived, which billing refuses and records as a lifecycle refusal — a false alarm about a state that is exactly right. Auth's mirror already guarded on wasArchived; this is the same guard.

  IT IS A GUARD AGAINST THE SEQUENTIAL REPEAT, NOT THE CONCURRENT ONE. wasArchived is read before this transaction opens, so two replicas archiving the same row at the same instant both read false, both commit, and both emit. That interleaving is narrowed to the width of one transaction rather than closed; closing it means a compare-and-set in the store's UPDATE (`... WHERE archived_at IS NULL RETURNING`) so the second writer learns it changed nothing, which is a port change for every store implementation and is left for its own change. Until then billing's refusal of a second org.archived for an ARCHIVED subject is the backstop, and it is recorded, not silent.
- `if err := s.emitArchivalLifecycle(ctx, updated, wasArchived); err != nil {`: The explicit lifecycle fact follows the state snapshot so a consumer reading both sees the row before the transition that produced it.

  WHAT IS ATOMIC HERE, AND WHAT IS NOT — the shapes changed when C0 added the unit of work, so the honest split is:

  ```text
  ATOMIC: the UPDATE, the re-read, and the BILLING lifecycle fact. They
  commit together (A0 BS-16) when a unit of work is installed, so a crash
  between them cannot lose the financial transition. With no unit of work
  installed they degrade to three separate writes, as before.
  ```

  ```text
  NOT ATOMIC: the org.upsert snapshot and the AUTH lifecycle fact below.
  Both are enqueues on auth's own retrying channel, deliberately outside
  the transaction — pulling them in would make an auth enqueue failure roll
  back the archive itself. A lifecycle enqueue that fails returns an error
  while the row is already archived, so the auth-side transition can be
  missing; both are writes to the same database as the UPDATE, so in
  practice they fail with it, which is a mitigation rather than a guarantee.
  ```

  Two concurrent archive/unarchive requests can still interleave between the UPDATE and the re-read; the interleaving is narrowed rather than closed, because the emitted fact is derived from the RE-READ state and never from the `archived` argument, so a request that loses the race reports what is actually true instead of what it intended. Closing it properly needs `SELECT … FOR UPDATE` on the org, alongside the per-org version counter.

### `Service.emitArchivalLifecycle`

emitArchivalLifecycle emits the transition the row ACTUALLY underwent.

It compares the state before the write with the state after it and emits nothing when they match. A no-op archive (archiving an already-archived org) would otherwise emit a fresh fact with a new version and a new occurred_at, which a consumer would record as a second, later transition that never happened.

- `if isArchived {`: Actor is unattributed: neither ArchiveOrganization nor the admin handler behind it threads the acting principal into the domain service, and inventing one here would be worse than an explicit empty string. See the Actor field comment on authsync.OrgLifecyclePayload.

### `Service.RecordOrganizationDeleted`

RecordOrganizationDeleted is THE SEAM a core org-deletion flow must call.

Core has no org deletion today: `org.delete` exists as an RBAC permission with no route behind it, organization.Store has no delete method, and nothing in core removes or tombstones an organizations row. Rather than pretend otherwise, this emits the terminal `org.deleted` fact and does nothing else — it does NOT delete the row, because there is no row-deletion path to hook into yet.

Whoever adds that path owns three things, in this order, and the order is the contract (billing subject contract §2.3, Q8):

1. archive the org, so it stops admitting requests and no new credential can bind to it;
2. call auth's POST /internal/organizations/{id}/revoke-keys until it reports remaining_live == 0 (auth's api_keys.organization_id FK is fail-closed once A2b lands, so skipping this makes the delete fail rather than silently un-bind a paying org's keys);
3. TOMBSTONE core's row — do NOT hard-delete it — and call THIS method in the same transaction, so the fact and the tombstone are atomic.

Step 3 says tombstone and means it. `organizations.public_id UNIQUE` is currently the ONLY thing preventing a public_id from being issued twice, and core has no issued-subject registry. Deleting the row releases that constraint and makes BS-5's "never reused" unenforceable — a later `NewPublicID` collision would be accepted by the database. Note also that this method calls requireOrg, so it CANNOT be called after a hard delete; that is intentional friction, not an oversight.

Calling it twice is safe in EFFECT but is not a redelivery: each call enqueues a distinct outbox row with its own (greater) version, so a consumer sees two `DELETED -> DELETED` edges. BS-11's same-state column permits that and BS-17 makes applying it a no-op, but a consumer that logs illegal edges will log the second one. Prefer calling it exactly once, inside the transaction that writes the tombstone.

### `Service.RecordOrganizationMerged`

RecordOrganizationMerged is the seam a core org-merge flow must call, with the same standing as RecordOrganizationDeleted: core has no merge path today, so this emits the fact and nothing else.

fromID is the ABSORBED org (it becomes terminal MERGED_AWAY for the consumer) and intoID is the SURVIVOR. The direction is not inferable from anything else in the payload, which is why both are required and why a self-merge is refused rather than emitted as a no-op.

Whoever adds the merge path owns moving residual value explicitly: BS-9 forbids rewriting any financial row's subject from `from` to `into`, so a merge is an alias plus audited ledger effects, never a rekey.

### `Service.AddOrganizationAdmin`

AddOrganizationAdmin resolves an existing user by email and assigns them the org admin role on the target org (membership + RBAC + auth sync). actingUserID is the platform operator making the call. They may appoint somebody else; they may not appoint THEMSELVES — see refuseSelfAppointment.

- `members, err := s.store.ListOrganizationMembers(ctx, orgID)`: Owner-floor: a scope must have an RBAC owner before non-owner roles can be assigned. A freshly created org has none, so the first admin added becomes its owner (owner ⊇ admin at org scope); subsequent admins get the admin role. The membership row is always "admin" (organization_members.role is constrained to admin/manager/member) — RBAC carries the owner distinction.

  "Has no owner" is decided on organizations.owner_id (the mirror of the RBAC owner grant) AND an empty live roster — not on the roster alone. The roster read lists live users only, so an organization whose recorded owner is a soft-deleted account would otherwise look ownerless here and hand a second owner grant to the next admin appointed; that state belongs to SetOrganizationOwner's audited transfer path.
- `if err := s.store.SetOrganizationOwner(ctx, orgID, userID); err != nil {`: Keep core's owner_id in step with the RBAC grant it just made.

### `Service.SetOrganizationOwner`

SetOrganizationOwner assigns or transfers the org's ownership to the user with the given email — the platform's owner-recovery path for an org whose owner left, and the only way to hand an org to a different owner.

Authorization is the route's business (platform scope). The transfer itself goes through auth's atomic transfer-ownership endpoint whenever there is an incumbent to demote, so the owner floor (R8) is never momentarily violated; with no incumbent the grant is a plain promotion. actingUserID is the platform operator performing the change. It is recorded as `granted_by` on the RBAC grant, so the audit trail names who acted rather than showing the new owner promoting themselves. Zero when unknown.

- `return s.upsertMemberForOrg(ctx, orgID, userID, RoleAdmin, "owner")`: Already the owner: re-assert the roster row (an owner whose membership was removed is exactly the state worth repairing) and return without touching RBAC.
- `if existing, err := s.store.GetMembership(ctx, orgID, userID); err != nil {`: A member disabled in this organization cannot be made its owner: the promotion would leave the org with an owner who has no membership, and the roster upsert / auth membership write would quietly re-enable them. Re-enable first. Auth refuses the same in its transfer transaction; this is the answer core gives up front.
- `if org.OwnerID == nil || s.ownership == nil {`: With no incumbent — a new org, or one ORPHANED by its owner's account being deleted — this is a plain promotion: grant the owner role directly, since there is nothing to transfer from.
- `if err := s.mirrorRole(ctx, orgID, *org.OwnerID, string(RoleAdmin)); err != nil {`: No transfer port wired (single-store/test environments): demote the incumbent so the org does not end up with two owners. They keep their membership.

  Demote LAST. Demoting before the owner_id write meant a failed write left the organization with no live owner in either store — the incumbent already stepped down and the successor was never recorded. In this order a failure leaves two owners, which is recoverable by re-running the endpoint; no owner is not.
- `existing, err := s.store.GetMembership(ctx, orgID, userID)`: A real hand-over. Auth's transfer owns the ENTIRE RBAC half — it promotes the target to owner and demotes the incumbent to admin inside one transaction, and needs no prior assignment for the target. So core writes the roster row and mirrors NOTHING.

  Mirroring a role here is not merely redundant, it corrupts the result: the membership mirror is an asynchronous outbox event and replace-at-scope per principal, so it lands AFTER the synchronous transfer and overwrites the owner grant the transfer just made. Observed against a live stack — the hand-over reported success and left the organization with two admins and no owner.

  An EXISTING member's roster role is written only after auth accepts: auth can refuse (a pending re-enable it has not applied, the owner floor), and the refusal must leave their role as it was. A new member's row is written first, as before, and removed on a refusal.
- `if existing == nil {`: Undo a roster row we just created, so core is never ahead of auth with a member who holds no grant. An existing membership is left exactly as it was.
- `log.Error().Err(err).Uint("org_id", orgID).Uint("new_owner", userID).Uint("previous_owner", previousOwner).`: Auth has already moved the owner role. Leaving it there while core's owner_id still names the incumbent is the same "two stores disagree" failure the pre-enrollment ordering caused: impersonate-owner and the platform UI both read owner_id, so they would enter as someone auth no longer considers the owner. Put auth back.
- `log.Error().Err(rbErr).Uint("org_id", orgID).Uint("auth_owner", userID).Uint("core_owner_id", previousOwner).`: Both halves failed. Nothing here can reconcile it, so say so as loudly as possible with everything an operator needs: auth now has the NEW owner, core still records the previous one.

### `refuseSelfAppointment`

refuseSelfAppointment blocks a platform operator from making THEMSELVES an organization's admin or owner.

These two endpoints are platform-scoped by design — an organization with no admin has nobody who could appoint one, so the platform seeds the first. But appointing yourself converts platform standing into org standing directly, which is the wall's most obvious bypass: no impersonation, no owner in the audit row, just a self-issued grant. Appointing somebody ELSE is a different act — it hands the organization to a person who can then be impersonated on the record, and it is what these endpoints are for.

A platform operator who genuinely needs to act inside an organization uses POST /v1/admin/organizations/:id/impersonate-owner.

### `Service.requireOrg`

requireOrg loads an org by id or returns a not-found error.

## personal_org.go

Personal-org provisioning: core's half of the handshake described in ee/docs/billing-subject-contract.md §2 (PP-1 … PP-8).

Core owns organizations and mints the immutable public_id (PP-1). Auth records the INTENT and drives nothing; core creates the org and reports the facts back through auth's internal transition endpoint. The driver that does the reporting lives in domain/people/orgprovisioning.

### `PersonalOrgSlugPrefix`

PersonalOrgSlugPrefix is the prefix PersonalOrgSlug mints.

It is NO LONGER the marker. PP-8 asks for `is_personal = true` on the core row so billing can apply personal-tier policy "without pattern-matching names or slugs", and the schema added exactly that column plus PP-4's `UNIQUE (owner_id) WHERE is_personal` guard. Organization.IsPersonal is the answer; IsPersonalOrg reads it first and falls back to the slug SHAPE (not the bare prefix) only for a row the schema's backfill somehow missed. Consumers outside this package should read the column.

The slug is still a SAFE secondary marker — it is derived from the intent id, carries no user input, and organizations.slug is UNIQUE — but only when matched on its full `personal-<32 hex>` shape. An earlier version of this comment claimed a user naming their org "personal-…" would slugify to something else entirely. That was wrong: CreateOrganization slugifies the name and appends 8 hex characters, so a customer's org called "Personal" gets the slug `personal-1a2b3c4d`, which shares the prefix and differs only in length. IsPersonalOrgSlug therefore matches the exact shape, and the schema backfill does the same.

### `PersonalOrgName`

PersonalOrgName is the display name every personal org gets. Names are not unique, so this carries no invariant — the slug does.

### `personalOrgTemplate`

personalOrgTemplate is the feature preset. api_only: a personal org exists to own an API key, not to be a workspace.

### `intentIDShape`

intentIDShape is the set of characters an intent id may contribute to a slug. Auth's intent id is a UUID; anything outside this set means the id is not what we think it is, and deriving a slug from it anyway would produce a key we could not reproduce on the retry.

### `intentHexShape`

intentHexShape is what the id must reduce to once its dashes are gone: the UUID's 32 hex digits, exactly. intentIDShape alone is a character-set check and admits ids that strip to 28 or 40 hex digits, and a slug built from one of those would carry the personal prefix while failing personalSlugShape — so IsPersonalOrgSlug, the schema backfill and the mint would disagree about whether the org is personal. Refusing here keeps the three in step: every slug PersonalOrgSlug can emit has exactly the shape the other two test for.

### `PersonalOrgSlug`

PersonalOrgSlug derives the deterministic slug for one provisioning intent.

DETERMINISM IS THE IDEMPOTENCY MECHANISM, and it is worth being explicit about why it has to live in the slug rather than anywhere more obvious. Core has nowhere to record "intent X → org Y": that would be a table, and a table is a migration. The intent row in AUTH holds the mapping, but only from PROVISIONED_CORE onward — and the window this has to close is exactly the one before that transition lands, where core has created an org and crashed.

organizations.slug is UNIQUE. Deriving it from the intent id therefore makes the database itself the idempotency key: the second attempt either finds the row or is refused by the constraint, and in both cases the same org is returned. No second public_id is ever minted, which is BS-4 applied to the crash path and PP-6 applied to the operator-retry path.

### `personalSlugShape`

personalSlugShape is the exact slug PersonalOrgSlug produces: the prefix and the intent UUID's 32 hex digits. A user-named org's slug — slugify(name) plus 8 hex — can share the prefix but never this length.

This regex and intentHexShape are two halves of one contract, and migration the schema's backfill (`slug ~ '^personal-[0-9a-f]{32}$'`) is the third copy. Widen one and the others must follow, or a slug the mint produces stops being recognised as personal.

### `IsPersonalOrgSlug`

IsPersonalOrgSlug reports whether a slug was minted by PersonalOrgSlug.

Belt-and-braces only: prefer IsPersonalOrg, which reads the schema column.

### `IsPersonalOrg`

IsPersonalOrg reports whether org is a personal organization.

The column is authoritative. The slug shape is consulted only when the column says false, for a row the backfill did not reach — which cannot happen on a database that ran the schema, but costs nothing to keep and makes the marker robust to a hand-edited row. It never overrides a TRUE column with a false slug answer, and a personal org always has both.

### `Service.FindOrganization`

FindOrganization reads one organization by id, returning (nil, nil) when there is none.

Distinct from the internal requireOrg, which turns a missing row into a not-found error. The provisioning read-back must tell "the org is gone" (BLOCKED — not admissible, no retry will help) from "the read failed" (transient — retry next cycle), and an error that means both is an error that forces the driver to guess.

### `Service.EnsurePersonalOrganization`

EnsurePersonalOrganization returns the personal org for one provisioning intent, creating it on first call.

Idempotent on intentID, by three layers in order of precedence:

1. the lookup below finds an org already minted for this intent;
2. failing that, the INSERT is refused by the unique slug constraint when a concurrent driver won the race, and the lookup is retried;
3. the owner grant is an upsert, so a crash between the insert and the grant is repaired by the next call rather than leaving an owner-less org.

Layer 2 matters because two core replicas can poll the same REQUESTED intent: the dispatch lock serializes outbox DRAINING, not this driver, and two orgs for one intent is unrecoverable (BS-4/BS-5 forbid retiring either public_id, so the user would permanently own two personal orgs with their spend split across both).

EVERY resolved org is confirmed personal before the owner grant, on all three paths. Layer 2 gets it by construction (the slug it looks up is the one PersonalOrgSlug derived), layer 3 filters on it, and layer 1 asserts it — see the guard below for why layer 1 refuses rather than recovering.

- `if knownOrgID != 0 {`: 1. The org the INTENT already names wins over everything else. A PP-6 operator retry carries it, and resolving a different row for such an intent would mint or adopt a second subject for a handshake that has already published one (BS-4).
- `if err := s.assertNamedOrgBelongsToThisHandshake(ctx, intentID, slug, ownerUserID, existing); err != nil {`: CONFIRM IT IS PERSONAL BEFORE GRANTING OWNERSHIP. This branch is the only one of the three that resolves an org by RAW NUMERIC ID — layer 2 is safe by construction (it looks up the intent's own derived slug) and layer 3 returns only a personal org whose owner_id already names this user — so it is the only one where a wrong id reaches reconcilePersonalOrg, which grants ownerUserID RBAC OWNER.

  The id is only as trustworthy as the auth intent row it came from. A corrupted row, a bad backfill, or a future admin-edit path over auth's intent store would each turn this into "grant an arbitrary user ownership of an arbitrary organization", silently. The whole rest of this file is defence in depth against exactly that class of mistake; this branch was the hole in it.

  REFUSED, not recovered. Falling through to the slug/owner lookups would mint or adopt a DIFFERENT org for an intent that has already published one, which is the BS-4 violation step 1 exists to prevent — a second public_id neither BS-4 nor BS-5 lets us retire. So this is a hard error, matching the sibling "intent names an org core does not have" refusal in orgprovisioning.Driver.ensureOrg.

  The driver turns it into FAILED(core_insert): the reason vocabulary is closed (PP-5) and from REQUESTED that is the only legal non-timeout terminal (`transitions[REQUESTED]` is {PROVISIONED_CORE, FAILED}, and BLOCKED is reachable only from PROVISIONED_BOTH/ACTIVE per §2.2). It does NOT revoke the user's key (RevokesKey is false for core_insert), so the intent stays operator-retryable under PP-6 once the row is corrected. Recorded as a contract gap: `core_insert` literally asserts "no core row was written", which is not true here — the row exists, it is just not ours. The log line below is what actually tells the operator what happened.
- `}`: Fall through: the caller already checks for this and reports it, but resolving by slug/owner is still the right recovery if it happens.
- `if existing, err := s.store.GetOrganizationBySlug(ctx, slug); err != nil {`: 2. Already minted for THIS intent.
- `if existing.OwnerID == nil {`: A ROW UNDER THIS INTENT'S SLUG CAN BE THE LOSER of the PP-4 owner race described at step 3: two replicas both read "no personal org" and both inserted, and this one's owner-column write was refused by uq_organizations_personal_owner. It has the owner's membership and no owner_id. Reconciling it would re-run recordPersonalOwner against the same index and lose again, every cycle, until DeadlineAt failed the intent — while the user kept two live personal orgs. The org the owner already holds is the one this intent converges on, and the loser is archived so it stops being a second personal org in the switcher (its public_id is never retired; BS-4/BS-5).
- `if !existing.IsArchived() {`: THE ARCHIVE IS PART OF THE CONVERGENCE, not a courtesy. Once the winner is reconciled the driver advances the intent past REQUESTED and this path never runs for it again — so an archive failure that was merely logged left a live duplicate personal org in the switcher with nothing scheduled to retire it. Reported as INCOMPLETE instead, which holds the intent at REQUESTED for the next cycle to retry, the same way the owner-grant failure below is held.
- `if existing, err := s.findPersonalOrgForOwner(ctx, ownerUserID); err != nil {`: 3. Already minted for this OWNER by a different intent.

  ```text
  PP-4 requires two concurrent first-key creations by the same zero-org
  user to converge on ONE personal org. They normally produce two
  DIFFERENT intent ids, so the per-intent slug of step 2 does not
  converge them — each would mint its own org, and BS-4/BS-5 forbid
  retiring either public_id, so the user would permanently own two
  personal orgs with their spend split across both.
  ```

  ```text
  The DURABLE enforcement lives in the schema:
  uq_organizations_personal_owner is PP-4's `UNIQUE (owner_id) WHERE
  is_personal`, so two replicas that both read "no personal org" and
  both insert are caught when the second one writes its owner column
  (recordPersonalOwner) — the loser reports ErrPersonalOrgIncomplete
  and is held at REQUESTED. Its next cycle does NOT reach this lookup:
  the driver never persisted an org id for it, so step 2's per-intent
  slug finds the loser's own owner-less row first. That is why step 2
  checks for exactly this shape (a row with no owner_id while the owner
  already holds a personal org), archives the loser and converges on
  the winner there. This lookup therefore closes the COMMON case
  cheaply; the index catches the race; step 2 resolves it. Auth's own
  `uq_auth_org_prov_anchor_per_user` (one intent per user may ever hold
  an org) is the third layer, on the intent side.
  ```

  ```text
  SAFE TO RECONCILE WITHOUT A FURTHER CHECK only because the lookup
  returns a personal org whose owner_id ALREADY names this user, so the
  owner grant below re-asserts a fact rather than creating one. It must
  not be widened to "a personal org this user is a member of": a user
  invited as a plain member into someone else's personal org would then
  arrive here with their own first-key intent and be made its owner.
  ```
- `AllowedEmailDomains: []string{},`: No auto-enrollment domains, same reasoning as CreateOrganization: the table's default would silently enroll every user whose email matches a company domain into somebody else's personal org.
- `IsPersonal: true,`: PP-8: the column, not the slug, is what marks this org personal.
- `if actorFrom(ctx) == ActorUnknown {`: The provisioning driver has no session, so the actor on the lifecycle fact is the owner the org is being minted for — the same attribution CreateOrganizationForUser stamps for a self-serve create.
- `if err := s.withinTx(ctx, func(txCtx context.Context) error {`: The org row and the billing lifecycle fact commit together, exactly as CreateOrganization does (A0 BS-16): a crash between them would lose the fact permanently and billing would never provision this org's wallet — which for a PERSONAL org means the intent can never reach ACTIVE, because PP-3's third read-back asks billing for exactly that wallet.

  This is the call organization_admin.go promised when it passed isPersonal=false ("D2's personal-org provisioning is a different entry point and will pass true from there"). It is the same outbox path; the only difference is the flag, which billing uses to pick the personal enrolment policy (BS-16) instead of pattern-matching the slug (PP-8).
- `if existing, lookupErr := s.store.GetOrganizationBySlug(ctx, slug); lookupErr == nil && existing != nil {`: A lost race on the unique slug: another replica inserted this intent's org between our lookup and our INSERT. Re-read rather than surface the constraint violation — the org the other driver created IS the right answer for this intent.

  The re-read is what makes this branch safe for ANY insert error, not just a uniqueness violation: it only adopts a row when one actually exists under this intent's slug. A genuine non-uniqueness failure (a bad column, a dead connection) finds nothing and falls through to the original error, so nothing is swallowed.
- `if err := s.syncOrganization(ctx, org); err != nil {`: From here the ROW EXISTS. Everything below is work AROUND it, so a failure must not be reported as a failed insert — see ErrPersonalOrgIncomplete.
- `if _, archiveErr := s.setArchived(ctx, org.ID, true); archiveErr != nil {`: Same treatment as CreateOrganizationForUser: archive rather than leave a live org with no owner, which already violates the owner-floor invariant (R8). The org row survives, so the next attempt reuses it — and per PP-7 the wallet that org.created will eventually create sits DISABLED with a zero balance, which is not an orphan and not a liability.

### `Service.recordPersonalOwner`

recordPersonalOwner keeps organizations.owner_id in step with the RBAC owner grant (R8: "every write that grants the RBAC owner role must keep that column in step"). The earlier provisioning path never wrote it, which is why that migration backfills it from the roster.

It is also where PP-4's DURABLE convergence bites: uq_organizations_personal_owner refuses a second personal org for the same owner. A refusal here means this user already owns a different personal org that the membership lookup did not see — an owner-grant failure on THAT org, most likely — and is reported as incomplete (held, retried, alerting on age) rather than as a failed insert, because the row very much exists.

### `ErrPersonalOrgIncomplete`

ErrPersonalOrgIncomplete reports that the personal org ROW EXISTS but the work around it did not finish.

The distinction is not cosmetic. A failed INSERT means no row and therefore no wallet (PP-7), and the provisioning intent should be failed as `core_insert`. A failure AFTER the insert means the row is live and the handshake should be retried — reporting it as `core_insert` would tell an operator to look for a missing organization that is in fact present, which is the PP-5a class of mislabelling defect.

### `Service.reconcilePersonalOrg`

reconcilePersonalOrg re-asserts everything the create path does besides the INSERT, for an org that already exists.

This is the resume path, and it has to do MORE than confirm the row. The create path performs three writes — the row, the org.upsert snapshot, and the owner grant — and a crash between any two leaves work that nothing else picks up. An earlier version only re-asserted the grant, so an org whose snapshot enqueue had failed stayed permanently invisible to auth: PP-3's read-back could never pass and the intent sat at PROVISIONED_CORE until its deadline.

Both writes are idempotent — the snapshot is an upsert on the auth side and upsertMemberForOrg is an upsert — so re-asserting them on every call is safe and costs one outbox row each.

- `if org.IsArchived() {`: UN-ARCHIVE A HEALED ORG, or the retry that fixed it strands the intent.

  EnsurePersonalOrganization archives an org whose owner grant failed, so a half-built personal org never appears in the switcher. When the cause is transient the very next poll re-asserts both writes above and succeeds — but the row is still archived, and `handleProvisionedCore`'s admissibility check reads `Archived == true` and permanently fails the intent through `notAdmissible`. An operator then has to unarchive by hand an org whose only problem resolved itself.

  Both writes above have just succeeded, and the caller has already proven this org belongs to this handshake (layer 1 via assertNamedOrgBelongsToThisHandshake, layers 2 and 3 by construction), so the archive is known-stale at this point rather than merely suspected.

  Ordered LAST deliberately: unarchiving before the grant is re-asserted would expose an org in the switcher that auth may still refuse.
- `updated, err := s.setArchived(ctx, org.ID, false)`: Through setArchived, not the store: billing refuses paid use for an organization whose last fact was org.archived, so the reversal has to emit org.unarchived with the write, and auth has to learn it as well.
- `live := *org`: Report the org as live: its cause is fixed, and a caller that read the stale ARCHIVED flag would fail the intent as not admissible instead of retrying what the error says is unfinished.

### `Service.assertNamedOrgBelongsToThisHandshake`

assertNamedOrgBelongsToThisHandshake is the guard on the knownOrgID fast path.

That path is the only one of the three that resolves an org by RAW NUMERIC ID. Layer 2 looks up the intent's own derived slug and layer 3 returns only a personal org whose OWNER_ID ALREADY NAMES THIS USER, so both can only ever return a row that already belongs to this handshake. Layer 1 takes whatever id the auth intent row carries and hands it to reconcilePersonalOrg, which grants ownerUserID RBAC OWNER — so a wrong id there is "silently make an arbitrary user the owner of an arbitrary organization".

TWO checks, because the obvious one is not enough. Refusing merely non-personal orgs still lets a corrupted id name SOMEBODY ELSE'S personal org: that slug does carry the prefix, so a prefix test passes and user A is granted ownership of user B's personal org. The prefix is a shape check, not a binding check.

So the org must additionally be one this handshake could legitimately have reached, which is exactly the union of what makes layers 2 and 3 safe:

- it carries THIS intent's derived slug (the org this intent minted — the crash-repair case, where the row exists but the owner grant failed, so there is no membership to find), or
- it is the personal org this user ALREADY OWNS — owner_id names them (PP-4 convergence: layer 3 adopted an org minted by one of the user's earlier intents, and the driver then reported it as this intent's organization_id).

"Owns", not "is a member of". Membership of a personal org is what an invitation grants, so a user invited into somebody else's personal org is a member of one; accepting that would let a corrupted id naming their host's org pass this guard and make them its owner. findPersonalOrgForOwner tests owner_id for exactly this reason.

Anything else is corruption, and corruption here is a privilege escalation rather than a stuck handshake, so it is refused loudly instead of repaired.

- `owned, err := s.findPersonalOrgForOwner(ctx, ownerUserID)`: Personal, but minted by a DIFFERENT intent. Legitimate only when it is this user's own personal org.
- `return err`: A failed read is not evidence of anything. Report it as itself so the driver retries, rather than converting it into a refusal that reads like corruption.

### `Service.findPersonalOrgForOwner`

findPersonalOrgForOwner returns the personal organization this user OWNS — the one whose organizations.owner_id names them — or nil.

OWNERSHIP, NOT MEMBERSHIP, is the test, because every caller hands the result to reconcilePersonalOrg, which grants ownerUserID RBAC OWNER and rewrites owner_id to them. Membership of a personal org is not proof of owning it: a personal org can invite members like any other, so a user who was merely invited into somebody else's personal org is a member of one. An earlier version of this lookup fell back to "any personal org the user is a member of" when no owned one was found, and step 3 of EnsurePersonalOrganization then reconciled onto it — so that invited user's own first-key intent silently made them the owner of their host's personal org, and assertNamedOrgBelongsToThisHandshake's "is it this user's own personal org" check accepted the same row for the same reason. Both are privilege escalations with an ordinary invitation as the trigger. A member who does not own a personal org has no personal org, as far as provisioning is concerned, and a fresh one is minted for them.

Identified by the is_personal column, with the slug shape as the fallback IsPersonalOrg documents. It reads through the user's memberships, so it does NOT see a personal org the user was never granted membership on — the exact state an owner-grant failure leaves behind. That case is covered by the per-intent slug lookup, and the durable backstop is uq_organizations_personal_owner, which refuses the second row outright.

Nor does it see a personal org the user is a member of whose owner_id is still NULL: the state a crash between the owner grant and recordPersonalOwner leaves, and the state a lost PP-4 race leaves on the loser. Neither needs the member fallback. The crashed intent's retry reaches its own row through the per-intent slug (step 2) and finishes writing owner_id there; a SECOND intent for the same user that arrives first mints a fresh org and takes owner_id, after which the first intent's retry finds its own row owner-less, sees the owner already holds a personal org, and converges on it (the step 2 loser path). The schema's backfill filled owner_id from the roster for every personal org that predates the column, so a live personal org with a roster and no owner_id is only ever one of those two transient shapes.
