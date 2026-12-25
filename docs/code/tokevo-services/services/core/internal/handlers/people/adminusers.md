# tokevo-services/services/core/internal/handlers/people/adminusers

## domain_mapping_handler.go

### `DomainMappingService`

DomainMappingService defines the domain operations required by this handler.

### `Handler`

Handler handles HTTP requests for domain mapping management.

### `NewHandler`

NewHandler constructs a new domain mapping handler.

## impersonate.go

### `ImpersonateHandler`

ImpersonateHandler handles admin user impersonation.

### `NewImpersonateHandler`

NewImpersonateHandler creates a new impersonation handler.

The contract.ImpersonationTokenIssuer dependency keeps the handler off the gateway/auth + infra/auth imports (depguard fence); wire binds the adapter at the composition root.

### `impersonateResponse.OrganizationID`

OrganizationID is the organization this session was opened to act on.

Impersonation mints a session for the target USER, and that user's active organization is whichever one they last used — not necessarily the org the operator entered. Without this field the caller had no way to tell the difference: entering org A through impersonate-owner handed back a session sitting in org B, so an operator who came to fix org A edited org B's roster and settings while the audit row said org A.

Set only on the organization-owner path; email impersonation names a user, not an org, and omits it.

### `ImpersonateHandler.Impersonate`

Impersonate opens a session as the target user, allowing the admin to act as that user. Gated by ADMIN_IMPERSONATION_ENABLED config.

- `targetUser, err := h.userService.FindByEmail(c.Request.Context(), targetEmail)`: Look up target user by email
- `h.issueImpersonation(c, principal, targetUser, gin.H{`: Email impersonation names a user, not an organization — no org entered.

### `ImpersonateHandler.ImpersonateOrganizationOwner`

ImpersonateOrganizationOwner mints an impersonation session for the OWNER of the given organization — the one sanctioned way for a platform operator to reach an org's internals once the Platform -> Organization wall is in force.

Everything about it is deliberate: the target is resolved from the org's recorded owner rather than named by the caller (so the audit trail says which org was entered, not merely which user), it is gated by the same ADMIN_IMPERSONATION_ENABLED flag as email impersonation, and an org with no owner answers 400 no_owner instead of silently picking someone — an org nobody owns is a state to fix, not to work around.

POST /v1/admin/organizations/:id/impersonate-owner

- `if principalID, ok := parsePrincipalUserID(principal.ID); ok && principalID == targetUser.ID {`: Self-impersonation guard, compared as ids rather than formatted strings: a principal id that isn't a plain integer would otherwise never match and silently defeat the check.
- `enteredOrg := orgID`: Hand the entered org back with the session. The audit row already records it; the caller needs it too, or it cannot tell that the owner's own active organization is a different one.

### `ImpersonateHandler.lookupFailed`

lookupFailed answers a lookup that failed for a reason other than "no such row": saying "not found" would send the operator to fix data that is fine.

### `ImpersonateHandler.impersonationEnabled`

impersonationEnabled writes the 403 and returns false when impersonation is switched off for this deployment.

### `ImpersonateHandler.requirePrincipal`

requirePrincipal writes the 401 and returns false when no caller identity reached the handler.

### `parsePrincipalUserID`

parsePrincipalUserID parses a principal id into the core user id space. Reports false for a non-numeric id (service principals), which cannot match a user row.

### `ImpersonateHandler.issueImpersonation`

issueImpersonation mints the access token for targetUser, audits the act, and writes the session response. There is no refresh token: the session ends when the access token does. Shared by both doors (email-targeted and organization-owner) so they cannot drift in what they issue or what they record. enteredOrgID is the organization the session was opened to act on, or nil for email impersonation which targets a user rather than an org.

- `var roles []string`: Determine roles for the target user from RBAC (platform-scope admin).

### `toContractAppUser`

toContractAppUser is a field-for-field copy from the domain user to the contract boundary type. Used at the impersonation handler's edges so the contract.ImpersonationTokenIssuer interface stays free of domain imports.

## invite_handler.go

### `InviteHandler`

InviteHandler handles invite-related HTTP requests

### `NewInviteHandler`

NewInviteHandler creates a new invite handler

### `InviteHandler.CreateRequest`

CreateRequest handles public invite request submission POST /auth/invite-request

### `InviteHandler.ValidateToken`

ValidateToken validates an invite token GET /auth/invite/:token

### `InviteHandler.ListInvites`

ListInvites lists invite requests (admin only) GET /admin/invites

- `if statusStr := c.Query("status"); statusStr != "" {`: Parse status if provided

### `InviteHandler.GetInvite`

GetInvite retrieves a single invite (admin only) GET /admin/invites/:id

### `InviteHandler.ApproveInvite`

ApproveInvite approves an invite request (admin only) POST /admin/invites/:id/approve

- `if err := c.ShouldBindJSON(&req); err != nil && !errors.Is(err, io.EOF) {`: The body is optional; one that cannot be read is refused, so a decision is never recorded without what the caller sent with it.

### `InviteHandler.RejectInvite`

RejectInvite rejects an invite request (admin only) POST /admin/invites/:id/reject

- `if err := c.ShouldBindJSON(&req); err != nil && !errors.Is(err, io.EOF) {`: The body is optional; one that cannot be read is refused, so a decision is never recorded without what the caller sent with it.

### `InviteHandler.DeleteInvite`

DeleteInvite deletes an invite request (admin only) DELETE /admin/invites/:id

### `InviteHandler.CountPending`

CountPending returns the count of pending invites (admin only) GET /admin/invites/pending-count

## org_invite.go

### `OrgInviteHandler`

OrgInviteHandler is an organization's front door.

It is how an org's own admins bring somebody in. The platform invite flow is an ACCESS request — "may this address use Tokevo at all" — with no organization on it, and PUT /v1/admin/active-org/members/:user_id changes only people who already belong.

The invitation record lives in auth; joining is performed here. That split is forced by where the writes are: a membership means core's roster row AND auth's membership + RBAC rows, and the one proven path that writes all three is organization.Service's member upsert with its outbox mirror.

### `orgInviteDTO.InviteToken`

The create response includes a manual-share fallback; listings omit the credential.

### `orgInviteDTO.AcceptURL`

AcceptURL is the ready-made link, saved from every caller having to reassemble it and get the path wrong.

### `OrgInviteHandler.ListOrgInvites`

ListOrgInvites returns the active organization's invitations. GET /v1/admin/active-org/invites

### `OrgInviteHandler.CreateOrgInvite`

CreateOrgInvite invites an address into the active organization. POST /v1/admin/active-org/invites

### `OrgInviteHandler.RevokeOrgInvite`

RevokeOrgInvite withdraws an outstanding invitation. DELETE /v1/admin/active-org/invites/:invite_id

### `OrgInviteHandler.PreviewInvite`

PreviewInvite renders what an invitation offers without consuming it, so the acceptance page can name the organization before the recipient commits. GET /v1/invites/:token

### `OrgInviteHandler.AcceptInvite`

AcceptInvite grants or resumes the authenticated recipient's invitation.

### `OrgInviteHandler.requireActiveOrg`

requireActiveOrg resolves the org the caller administers. The gateway has already bound org.admin to it, so a zero here means an unscoped call rather than a permission problem.

### `OrgInviteHandler.callerEmail`

callerEmail prefers the address on the forwarded principal and falls back to the stored account, so an invitation matches whichever the IdP surfaced.

### `OrgInviteHandler.writeInviteError`

writeInviteError translates auth's stable error codes into core's response shape, so the frontend never has to match on a message string.

- `case "invalid_email":`: Phrase these for the person filling in the form. coded.Error() carries the transport wrapper ("auth returned 400 (invalid_role): ..."), which is a log line, not something to show an admin.

### `callerUserID`

callerUserID reads the authenticated user id off the forwarded principal.

### `OrgInviteHandler.UpdateOrgInviteTeams`

UpdateOrgInviteTeams changes only an outstanding invitation's org-validated teams.

### `OrgInviteHandler.DeliverOrgInvite`

DeliverOrgInvite retries delivery of the same persisted, unexpired invitation.

## organization.go

Active-organization variants (Organization Admin surface).

These operate on the caller's ACTIVE organization (contract.Principal.OrgID via activeOrgID) rather than the singleton/default org, and are mounted on the org-scoped admin group gated by org.admin at org scope. An org admin can therefore maintain & control the members of THEIR org only — the gateway binds org.admin to the active org and rejects cross-org admins.

### `activeOrgID`

activeOrgID returns the caller's active organization id as forwarded by the gateway (contract.Principal.OrgID). Returns 0 when none is pinned, in which case the organization service falls back to the default org.

### `SuspendedAccounts`

SuspendedAccounts is the consumer-side port for auth's suspension flag. Auth is the single source of truth for it (tokevo_auth.users.disabled_at); core's users table has no such column, so a suspended member is indistinguishable from an active one without asking. The production implementation is internal/infra/auth.RBACAdminClient, bound by Wire.

It asks for the whole suspended set rather than the roster's intersection with it: the set is small (a suspension is a deliberate operator action) and the request stays one fixed-size call, where an id list in the query string grows with the roster until a proxy's URL limit refuses it.

### `NewAdminOrganizationHandler`

NewAdminOrganizationHandler wires the handler. auditLogger and captureSvc may be nil; with them a feature toggle is audit-logged and data capture drops its cached decision for the organization at once.

### `AdminOrganizationHandler.enrichMemberDTOs`

enrichMemberDTOs fills email/display-name from the user service so the org Members page can show people by name without requiring platform user-read.

Profiles are fetched in ONE batched read (user.ListParams.IDs), not one lookup per row: a 300-member roster used to cost 300 round trips per page load. A failed batch is not fatal either — the roster still renders, only without names, exactly as it did when a single lookup failed.

- `var ownerID uint`: Resolve the org's owner once so each row can be marked. A failure here is not fatal: the roster still renders, just without the owner marker.

### `AdminOrganizationHandler.memberProfiles`

memberProfiles loads the profile of every distinct user on the roster in one query, keyed by user id. Soft-deleted users are absent from the result (the user repository scopes them out), so a stale roster row still renders as a placeholder rather than resurrecting a dead account's name.

- `log.Warn().Err(err).Int("members", len(ids)).Msg("member directory: profile batch failed; rendering the ros...`: Degrade, but say so: a roster of bare rows caused by a failing profile read must not look like "no user service configured".

### `AdminOrganizationHandler.ListActiveOrgMembers`

- `administers := h.callerAdministersRoster(ctx, c, members)`: Disabled members are shown to the owner and admins (who re-enable them) and hidden from everyone else, the same treatment suspended accounts get.

### `AdminOrganizationHandler.ListActiveOrgSuspendedMembers`

ListActiveOrgSuspendedMembers lists the members the default roster leaves out because auth has suspended their account, each flagged "suspended", so an org admin can still remove one or change its role. It is a path of its own rather than a flag on the roster: the roster is readable with org.members.view, which ordinary members hold, while who is suspended is an administrator's business, and the gateway authorizes by path — this one falls under the /v1/admin/active-org org.admin rule.

Unlike the roster it does not degrade: an auth that cannot answer would make an empty list read as "nobody is suspended", so that is an error.

### `AdminOrganizationHandler.suspendedMembers`

suspendedMembers returns which roster members auth has suspended. Every reader of this roster — the People directory and its member count, the team member picker, the usage-limit pickers — wants the accounts that can act; a suspended one cannot sign in or use a key, so the roster leaves it out. The rows themselves stay: re-activating the account brings the member back with their role intact, and ListActiveOrgSuspendedMembers lists them for admins.

Suspension is a refinement of the roster, not its source, so an auth that cannot answer yields an empty set (logged) and the full roster is listed rather than the page failing.

### `withoutSuspended`

withoutSuspended drops the members in the suspended set.

## organization_members_admin.go

People settings: disable / re-enable, the include=teams roster shape, and the refusal mapping shared by every member mutation.

### `actingUserID`

actingUserID is the authenticated principal's user id (0 when absent). A platform operator impersonating the owner carries the owner's id here, which is what lets impersonation keep working through authorizeMemberMutation.

### `respondMemberMutationError`

respondMemberMutationError writes a MemberMutationDenied as 403 with its typed code ("owner_required", "self_member_mutation") and everything else through the ordinary domain-error mapping.

- `c.AbortWithStatusJSON(http.StatusConflict, responses.ErrorResponse{`: Auth refused the change (e.g. last_team_owner: disabling would leave a team without a healthy owner). Core undid a refused disable, so the roster is as it was.

### `respondMemberChange`

respondMemberChange answers a People action: 200 with the row when auth applied the change, 202 {"state":"pending", "member": row} when it did not acknowledge within the bound (the change is committed and will still be delivered; the roster shows the row as pending until it is).

### `AdminOrganizationHandler.attachSyncStates`

attachSyncStates marks rows whose latest membership change auth has not applied. A failing read leaves the rows unmarked (logged): the roster still renders.

### `AdminOrganizationHandler.callerAdministersRoster`

callerAdministersRoster reports whether the caller is the org's owner or an enabled admin on this roster. It only decides whether disabled rows are listed; it authorizes nothing (writes go through authorizeMemberMutation).

### `withoutDisabled`

withoutDisabled drops members disabled in this organization.

### `includesTeams`

includesTeams parses ?include=teams (comma-separated include list).

### `attachMemberTeams`

attachMemberTeams sets every row's teams, [] for a member with none.

## organizations_admin.go

### `lifecycleCtx`

lifecycleCtx tags the request context with the acting principal so the organization service can attribute the A0 BS-16 lifecycle facts it emits.

It is a helper rather than four inline calls so a new lifecycle endpoint gets attribution by copying one line, and so "which principal" is answered in one place. An unattributable caller leaves the context untagged and the event records organization.ActorUnknown — visible in billing's audit trail rather than silently blank.

### `organizationDTO`

organizationDTO is the platform-admin view of an organization.

### `organizationDTO.OwnerID`

OwnerID is the org's owner. Absent means the org is orphaned — the platform can reassign one with POST /v1/admin/organizations/:id/owner, and impersonate-owner has no target until it does.

### `AdminOrganizationHandler.ListOrganizations`

ListOrganizations returns all organizations (archived included unless ?include_archived=false). Platform-admin only (gated at the gateway). Optional ?search= narrows by name, slug or public id (case-insensitive) and ?limit= caps the answer.

- `limit, _ := strconv.Atoi(c.Query("limit"))`: ?search= / ?limit= serve the People directory's Organization picker; without them the full list is returned exactly as before.

### `createOrganizationRequest.Template`

Template selects the built-in feature preset: "full_workspace" (default) or "api_only".

### `createOrganizationRequest.OwnerEmail`

OwnerEmail names the user who will own the new org. REQUIRED: under the wall an organization with no owner is one nobody can administer and that impersonate-owner cannot enter, so creating one without an owner creates a dead organization. (Self-serve POST /v1/organizations needs no such field — the creator becomes the owner.)

### `AdminOrganizationHandler.CreateOrganization`

- `org, err := h.organizationService.CreateOrganization(lifecycleCtx(c), req.Name, req.Template, req.OwnerEmail)`: lifecycleCtx, not the bare request context (billing Q5): it carries the ACTING PRINCIPAL, which the lifecycle fact records as the actor.

  It does NOT detach from cancellation, and an earlier comment here claimed it did. `lifecycleCtx` layers `context.WithValue` on the same request context, so a client hanging up mid-create still cancels the provisioning call. Making that claim true would need `context.WithoutCancel`, which is a separate decision — a create that outlives its caller has to answer what happens to a half-provisioned subject nobody is waiting on.

### `organizationMembershipDTO`

organizationMembershipDTO is the self-serve view of an organization: the org itself plus the caller's role in it.

### `AdminOrganizationHandler.ListOrganizationsSelfServe`

ListOrganizationsSelfServe returns the non-archived organizations the caller is a member of, along with their role in each, mounted at GET /v1/organizations (no RequireAdmin — distinct from the platform-admin ListOrganizations above, which lists every org on the platform).

### `createOrganizationSelfServeRequest.Template`

Template selects the built-in feature preset: "full_workspace" (default) or "api_only".

### `AdminOrganizationHandler.CreateOrganizationSelfServe`

CreateOrganizationSelfServe lets any authenticated user create a brand-new organization, mounted at POST /v1/organizations (no RequireAdmin — distinct from the platform-admin CreateOrganization above). The caller is granted the new org's owner role as part of creation so they land inside the org they just made instead of being locked out of it.

### `AdminOrganizationHandler.GetOrganizationFeatures`

GetOrganizationFeatures returns the resolved per-org feature map. Platform-admin only (gated at the group level).

### `AdminOrganizationHandler.UpdateOrganizationFeatures`

UpdateOrganizationFeatures partially merges the request map into the org's feature map and returns the resolved result. Platform-admin only.

### `AdminOrganizationHandler.GetOrganizationInternalModel`

GetOrganizationInternalModel returns the org's chosen internal/housekeeping model id (a ModelCatalog PublicID; empty = platform env default).

### `updateOrganizationInternalModelRequest.InternalModel`

InternalModel is a ModelCatalog PublicID; empty clears the override.

### `AdminOrganizationHandler.UpdateOrganizationInternalModel`

UpdateOrganizationInternalModel sets the org's internal/housekeeping model. Platform-admin only (gated at the group level).

### `AdminOrganizationHandler.SetOrganizationOwner`

SetOrganizationOwner assigns or transfers ownership of an org to the user with the given email. Platform-scoped (gated at the gateway): this is the recovery path for an org whose owner is gone, and the hand-over path when an org changes hands. The previous owner keeps their membership as an admin.

POST /v1/admin/organizations/:id/owner

- `var actingUserID uint`: Attribute the grant to the operator performing it, not to the incoming owner — otherwise the RBAC audit trail reads as a self-promotion.

### `AdminOrganizationHandler.memberDTOWithOwnership`

memberDTOWithOwnership renders a member and marks whether they are the org's owner. The roster row itself carries role "admin" for an owner, so a mutation response that omitted this would report is_owner=false for the very member the call just made the owner.

### `parseOrgID`

parseOrgID extracts the :id path param, writing a 400 on failure.

### `AdminOrganizationHandler.auditFeatureToggle`

auditFeatureToggle records a platform feature change: who, which org, the requested keys and their values before. Toggles used to leave no record.

## person.go

person.go — the platform console's People directory and the page it opens on one person.

Authorization: every route here is registered inside the /v1/admin group, which runs RequireAdmin, and the gateway's policy table gates the /v1/admin/users prefix on admin.users.manage. Nothing in this file lowers that bar, and nothing here is reachable org-scoped — the Platform -> Organization wall stays where it is, because these reads are ABOUT a person rather than about an organization's traffic.

Shape: core answers identity, memberships, usage, failures, logins and the activity timeline from its own tables; auth answers keys, credential leases and suspension. The two halves are merged here, and the auth half is best-effort on every read — a People page with an unknown key column beats no People page at all.

### `AuthDirectory`

AuthDirectory is the consumer-side port for the auth facts the console shows. The production implementation is the HTTP client in internal/infra/auth, which the handler tree must not import at all (plan §5.7 depguard fence) — so the shapes are declared in domain/people/persondirectory and both sides refer to them there, the same way the RBAC admin port is stated in terms of domain/people/rbac types.

### `PersonHandler`

PersonHandler serves the directory list, the person page and the audit reader.

### `personDTO`

personDTO is a SUPERSET of the DTO the old /v1/admin/users list returned. The original field names and types are kept exactly — both frontends read them and an older console must keep working against a newer core.

### `personDTO.Provider`

Added by the directory.

### `personDTO.PrimaryOrg`

PrimaryOrg is the organization the row's pill shows: a real company wins over the auto-provisioned personal org, and "individual" is the absence of any company rather than a kind of its own.

### `personDTO.PlatformRoles`

PlatformRoles are the person's direct platform-scope roles from auth; null when auth did not answer (unknown), [] when they hold none.

### `personDTO.OrgTeams`

OrgTeams is set only when the list is narrowed to one organization (org_id): the person's teams there, with their tree path.

### `personDTO.OrgDisabled`

OrgDisabled / OrgDisabledAt are set only with org_id: whether the person's membership in that organization is disabled, and since when. A disabled member is listed only with include_disabled=true.

### `PersonHandler.ListUsers`

- `emptyFilter, ok := h.applyDirectoryFilters(c, &q)`: org_id (numeric or public id), team_id, include_descendants, org_role and platform_role — person_filters.go.
- `if raw := strings.TrimSpace(c.Query("enabled")); raw != "" {`: Suspension lives in auth, so the filter needs auth's complete suspended set BEFORE the query runs — see ListQuery.Suspended. An auth that cannot answer means the filter cannot be honoured, and silently returning an unfiltered page under a filtered heading would be a wrong answer rather than a missing one, so it is reported instead. This is the one read on this page that does not degrade.
- `sort.Slice(q.SuspendedIDs, func(i, j int) bool { return q.SuspendedIDs[i] < q.SuspendedIDs[j] })`: Deterministic order keeps the generated SQL stable across requests, which matters for statement caching and for readable logs.

### `PersonHandler.listUsersByID`

listUsersByID is the by-id lookup the old handler supported: a caller asking for specific people gets exactly those, unpaged and unfiltered. It answers before any list filter is resolved, so a filter parameter that needs auth (platform_role) or names an unknown org cannot fail a lookup that ignores it anyway.

### `explicitPersonIDs`

explicitPersonIDs parses the `ids` by-id lookup parameter. It writes the 400 and returns false for a list that is not ids: dropping it would answer a lookup of specific people with the whole directory.

### `PersonHandler.mergeAuthFacts`

mergeAuthFacts folds auth's per-user roll-up into the rows and converts to the wire shape. A failing auth leaves Keys.Known false, which the console renders as "—" rather than as zero keys.

### `PersonHandler.GetUser`

GetUser serves GET /v1/admin/users/:id — the endpoint that used to answer 501 Not Implemented.

- `var authOrgs []persondirectory.AuthOrg`: Auth's mirror of the memberships, reported alongside core's own rather than instead of it: when the two disagree the operator is looking at a sync gap, and collapsing them would hide exactly the fault they came to find.

### `PersonHandler.ListUserAPIKeys`

ListUserAPIKeys serves GET /v1/admin/users/:id/api-keys.

### `PersonHandler.ListUserSessions`

ListUserSessions serves GET /v1/admin/users/:id/sessions.

- `logins, _ := h.directory.ListLoginEvents(ctx, userID, window, 100)`: Core's own login history is the durable half of this answer: auth keeps leases, core keeps the record that a session began. Returned together so the tab reads as one story.

### `PersonHandler.RevokeUserSessions`

RevokeUserSessions serves POST /v1/admin/users/:id/sessions/revoke.

The one mutation in this file. Audited, and self-targeting is refused for the same reason self-deactivation is: an operator who signed themselves out would lose the session they need to undo it.

### `PersonHandler.GetUserUsage`

GetUserUsage serves GET /v1/admin/users/:id/usage.

- `"basis": "metered",`: Every figure above is METERED — core's own token_usage, the billing authority. Client-reported Insights telemetry measures something else and is never blended in.

### `PersonHandler.GetUserActivity`

GetUserActivity serves GET /v1/admin/users/:id/activity.

### `PersonHandler.DirectoryStats`

DirectoryStats serves GET /v1/admin/directory/stats — the header strip.

Mounted under /directory rather than /users/stats on purpose: a static segment sitting beside the :id wildcard is the kind of route pair that resolves differently depending on registration order, and "stats" is a plausible user id shape to a router that gets it wrong.

- `if h.authDir != nil {`: Suspended accounts are auth's count; absent when auth cannot be reached, so the tile says "unknown" instead of "none".

### `PersonHandler.ListAudit`

ListAudit serves GET /v1/admin/audit.

The core audit_logs table has been written since the schema and read by nothing: every impersonation, suspension, role change, platform-setting edit and Claude-pool action went into a table with no reader. This is that reader.

### `maxWindowDays`

maxWindowDays is the longest period the page measures over.

### `requestWindow`

requestWindow is parseWindow for a request: it writes the 400 and returns false when a period parameter is present and cannot be read.

### `parseWindow`

parseWindow reads the period every count on the page is measured over. Accepts either explicit start_date / end_date, or a `window` shorthand ("7d", "30d", "90d"). Defaults to 30 days, and never exceeds maxWindowDays: a longer range keeps its end. A bare end_date includes that day.

### `parseTime`

parseTime accepts RFC3339 and bare dates, the two shapes the console sends.

### `toPersonDTO`

- `for _, m := range p.Memberships {`: Core's own memberships decide the pill; auth's roll-up only fills it when core has none, so a row never claims an organization core cannot corroborate.

## person_filters.go

person_filters.go — the People list's organization, team, organization-role and platform-role filters, and the two reads the console's filter pickers need: an organization's teams and the platform role catalog.

Authorization is unchanged from person.go: /v1/admin/users and /v1/admin/directory sit behind admin.users.manage at the gateway, and /v1/admin/organizations/:id/teams behind the same admin.workspace.manage row as the rest of /v1/admin/organizations. The team read returns names only — id, public id, parent, archived — never a roster or usage, so it stays on the platform side of the Platform -> Organization wall the same way the directory's organization names do.

### `PlatformRoleReader`

PlatformRoleReader is the optional half of AuthDirectory the platform-role filter needs. Declared separately so an AuthDirectory without it is still an AuthDirectory; the filter then answers 502 like any other auth that cannot say who holds which role.

### `PlatformRoleReader.PlatformRoleHolders`

PlatformRoleHolders returns EVERY user holding a direct, unexpired platform-scope assignment of one of roles (nil: of any platform role), mapped to the matching roles. A nil error promises the map is complete.

### `PlatformRoleReader.PlatformRoleNames`

PlatformRoleNames lists the platform-scope roles in auth's catalog.

### `splitCSV`

splitCSV splits a comma list, trimmed, lowercased, de-duplicated, blanks dropped.

### `validPlatformRoleValue`

validPlatformRoleValue admits a catalog role-name shape or "none".

### `PersonHandler.applyDirectoryFilters`

applyDirectoryFilters reads org_id, team_id, include_descendants, org_role and platform_role into q. It returns (empty=true) when the filter can match nobody without asking the database (an unknown organization), and ok=false once it has written an error response.

- `empty = true`: An unknown organization has no members. Answered here rather than by widening the query, which would list everybody.
- `q.IncludeDisabled = isTruthy(c.Query("include_disabled"))`: Members disabled in that organization are hidden unless asked for; meaningless without org_id.
- `reader, _ := h.authDir.(PlatformRoleReader)`: Platform roles are auth's fact. Like the enabled filter, an auth that cannot hand over the complete holder set means the filter cannot be honoured, and an unfiltered page under a filtered heading is a wrong answer — so it is refused, never degraded.
- `var ask []string`: "none" needs every holder to take the complement; otherwise only the named roles' holders are fetched, which keeps the answer small (everyone holds platform/member).
- `sort.Slice(f.IDs, func(i, j int) bool { return f.IDs[i] < f.IDs[j] })`: Stable order keeps the generated SQL identical across requests.

### `filterOrganizations`

filterOrganizations narrows the organization list for the People directory's Organization picker: a case-insensitive substring of the name, slug or public id, capped at limit (\<= 0: no cap). Personal organizations sort after companies so the picker leads with the tenants an operator usually means.

## person_second_factor.go

### `PersonHandler.ResetSecondFactor`

DELETE /v1/admin/users/:id/second-factor. The caller must be a person, because auth records who did it. An operator's own authenticator is refused: their account settings turn it off with the password and a code, and a session alone must not.

## users.go

ListUsers and GetUser moved to person.go (PersonHandler). The list is the same contract plus the directory columns; GetUser used to answer 501 and now returns the person page's payload. They are gone from this file rather than kept as thin shims so there is one implementation of each route.

### `RBACAdmin`

RBACAdmin is the narrow consumer-side port this handler needs on the auth-backed RBAC admin client (the auth service is the single RBAC store). The production implementation is the HTTP forwarding client in internal/infra/auth (RBACAdminClient), bound by Wire — the handler tree must not import internal/infra/auth directly (R12 depguard fence).

### `RBACAdmin.SetUserDisabled`

SetUserDisabled suspends/re-activates a user in the auth store — the authoritative kill switch that gates their API keys and live sessions.

### `RBACAdmin.DisabledUserIDs`

DisabledUserIDs returns which of the given ids are currently suspended, for the People-list "Enabled/Disabled" badge (best-effort display).

### `AdminUserHandler.platformSystemRole`

platformSystemRole resolves the seeded system role for (platform, name) through the auth-backed role list. Returns nil when the seed is missing.

### `writeAuthError`

writeAuthError answers an error from the auth service with the status it carries, so a refusal is not reported as an outage.

### `AdminUserHandler.ActivateUser`

ActivateUser clears a user's suspension so their credentials work again.

### `AdminUserHandler.DeactivateUser`

DeactivateUser suspends a user. Unlike disabling the account in the external IdP (which only blocks new interactive logins), this gates the account in tokevo_auth — so the user's long-lived API keys AND any live session are rejected on their next request.

### `AdminUserHandler.setUserDisabled`

setUserDisabled is the shared body for (de)activation. Auth is the single source of truth for the suspend flag; core just forwards the toggle and audit-logs it.

- `if principal, ok := middleware.PrincipalFromContext(c); ok {`: Guard against self-lockout: an admin suspending their own account would immediately lose the session they need to undo it.

### `AdminUserHandler.AssignRole`

AssignRole grants the user a platform-scope admin role via the centralized RBAC engine. Replaces the legacy users.is_admin toggle (the column no longer exists).

### `AdminUserHandler.RemoveRole`

RemoveRole revokes the user's platform-scope admin assignment via RBAC. Looks up the existing assignment by listing the user's principal-side grants and matching scope=platform + role=admin/owner. Returns 404 if no such assignment exists; surfaces 409 from the engine when the revoke would leave the platform without a healthy owner.
