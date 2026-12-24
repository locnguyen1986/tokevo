# tokevo-web/src/components/admin

## application-scope.ts

### `createApplicationScope`

A mounted view's writes/results must never escape its original tenant and identity.

- `const unsubscribeOrg = useOrganizationStore.subscribe(check);`: Latch transitions, including A -> B -> A while a request is pending.

### `useApplicationScope`

- `const scope = useRef<(() => boolean) | null>(null);`: Effects own subscriptions; no side effects during render (including SSR).

## applications-settings.tsx

### `ApplicationsSettings`

Organization settings → Applications. An admin enables connected applications (example-app) and issues their directory tokens; every member decides whether an enabled application may act for them on the MCP resource. Keyed on the active organization so a switch remounts it.

- `const [revision, setRevision] = useState(0);`: An admin's enablement change decides what the member panel offers.

### `MyApplicationConsent`

Account → Connected applications: the signed-in person's own consent in the active organization. Every member reaches it from the account menu, whatever their organization permissions; enabling applications and their directory tokens stay in Organization settings for admins.

## mcp-organization-settings.tsx

### `IdentityDomains`

IdentityDomains edits the domains one directory serves. A service token asked to act for an address no member has exactly may then name the member with the same name on another of these domains — only if exactly one live member matches. Only list domains where a name is one person on every one (a Google Workspace alias domain), never a domain people merely may join from.

## organization-settings.tsx

### `OrganizationSettings`

OrganizationSettings backs the Organization > General page, which is also the application's home. It manages the active org's verified email domains and their auto-join (/v1/admin/active-org/domains) and single sign-on, both keyed on the active org so a switch remounts them with no stale state. Data capture is its sibling page (/admin/organization/data-capture), reached from the tabs under the header.

## people-model.ts

Organization settings › People

Who may act on whom. The same table core enforces in authorizeMemberMutation (tokevo-services core domain/people/organization/ member_admin.go); the UI greys rows out from it so nobody is offered a control the backend refuses.

```text
actor \ target   owner   admin                billing admin / member
owner            —       role, disable, remove role, disable, remove
admin            —       read only            role (not to admin), disable, remove
others           —       —                    — (tab hidden)
```

Nobody acts on themselves from this page.

### `ADVANCED_ROLES`

Roles most organizations never need; pickers list them under Advanced.

### `peopleActor`

The caller as the People rule sees them, from THEIR roster row (is_self). Never from the auth-store user id: on a real login that is the identity provider's subject (a Keycloak UUID), and Number(uuid) is NaN, which made every row read-only for the real owner.

### `memberLock`

Why a row is read-only for this actor, or null when it is editable.

### `assignableRoles`

The roles this actor may set on an editable row: only the owner promotes to admin.

### `activeMembersOnly`

Members who can be offered for new grants (pickers): not disabled, not suspended.

### `PeopleFilters.teamId`

Team internal id; null = any team.

### `PeopleFilters.role`

"owner" or a roster role; null = any.

### `PeopleFilters.status`

null = active + disabled (+ suspended).

### `filterPeople`

Applies the People filters. teamPaths maps a team's internal id to its path_ids (root-first, itself last): a member placed in team T matches a team filter on S when T is S, or — with sub-teams included — when S is one of T's ancestors.

### `teamPathLabel`

"Engineering / Research" → "Engineering › Research".

## sso-model.ts

Pure helpers for the single sign-on panel, unit tested without rendering.

### `draftAfterReload`

The draft after a reload: the server's values, unless the admin changed the draft since the last load. A changed draft is kept, without the domains that are no longer verified.

### `validateDraft`

validateDraft returns the first problem an admin must fix, or null. The server checks the same things; this keeps obvious mistakes off the wire.

## sso-section.tsx

### `SSOSection`

SSOSection connects the organization's own identity provider (OIDC or SAML) for its verified domains. People on those domains choose "Continue with single sign-on" at sign-in; with "Require single sign-on" on, every other way in is refused for them. The provider may only vouch for addresses on the chosen domains — any other address it asserts is refused.

- `const [reloads, setReloads] = useState(0);`: The parent keys this panel on the active organization, so switching organizations remounts it. It reloads when the verified domains change in the panel above or after a removal; a response that lands after unmount or a newer reload is ignored.
- `const loadedDraft = useRef<SSODraft | null>(null);`: The server's values the draft started from, to tell an edited draft.

## usage-reports-access.ts

### `useReportsAccess`

Who may use the Reports tab of the active organization. Fails closed: nothing is shown until the permission snapshot is in. Whether the organization's `usage_reports` feature is on comes from the report listing itself, and the gateway re-authorizes every call (org.admin).

## usage-reports-page.tsx

Organization settings → Reports (/admin/organization/reports), for the organization's owners and administrators (org.admin). An admin picks a month and generates its usage report; the list keeps every report, polls while one is being generated, and downloads each as an HTML document (which prints to PDF from the browser) or a zip of CSV files. The platform operator switches the `usage_reports` feature on in the console. Contract: GET/POST /v1/admin/active-org/usage-reports, …/:reportId/report.{html,zip}, GET/PUT /v1/admin/active-org/usage-report-settings.

### `UsageReportsPage`

- `const [patch, setPatch] = useState<{ base: UsageReportsOverview; settings: UsageReportSettings } | null>(nu...`: A settings write answers the new settings; patched in place, keyed by the load it patched so a reload (or an organization switch) supersedes it.

### `ReportActions`

- `const tab = kind === "open" ? window.open("", "_blank") : null;`: Open the tab inside the click so a popup blocker allows it; it is pointed at the document once the download arrives.

## verified-domains-model.ts

Pure helpers for the verified-domains panel, kept apart so they are unit tested without rendering.

### `domainBadge`

domainBadge says what an admin needs to know at a glance: verified and auto-joining, verified but idle, verified with a record that has started failing re-checks, or still waiting on DNS.

## verified-domains-section.tsx

### `VerifiedDomainsSection`

VerifiedDomainsSection is the organization's email-domain auto-join, gated on proof of control: an admin adds a domain, publishes the TXT record shown, verifies it, and only then may switch auto-join on. Verified domains are re-checked; a record removed for longer than the grace period returns the domain to pending and auto-join stops. Members already enrolled stay.

- `const [reloads, setReloads] = useState(0);`: The parent keys this panel on the active organization, so switching organizations remounts it. reloads re-reads the list after an action; a response that lands after unmount or a newer reload is ignored.
