# tokevo-web/src/routes/admin/organization

## applications.tsx

### `ApplicationsRoute`

Organization settings → Applications: connected applications that sign people in with their Tokevo account. Open to every member: an admin enables applications and issues directory tokens, and each member decides whether an enabled application may act for them.

## data-capture.tsx

### `Route`

Organization settings → Data capture: what the organization records, where it goes and for how long (org.admin). A sibling of /admin/organization/settings, joined to it by the General | Data capture tabs.

## guardrails.tsx

### `GuardrailsSearch`

Organization settings → Guardrails: the organization's content policies, their matches, the sandbox, per-key policies and settings (org.admin, behind the platform-switched `guardrails` feature). A sibling of /admin/organization/settings, joined to it by the settings tabs. The section rides `?tab=` and the sandbox's policy `?policy=`, so each is a link.

## guardrails_.$policyId.tsx

### `EditorSearch`

/admin/organization/guardrails/$policyId — one guardrail policy's editor (org.admin). `new` starts a policy, from `?preset=` when given. The trailing underscore keeps it a sibling of the guardrails page rather than a child rendered inside it.

## limits.tsx

### `OrgLimitsRoute`

Budgets & limits — spend POLICY, the delegated-administrator target of the rail's Organization › Budgets & limits entry, while spend REPORTING lives under Analytics.

## limits_.$policyId.tsx

### `Route`

/admin/organization/limits/$policyId — one budget: its current period, spend by member and model, and its alert log. The trailing underscore keeps it a sibling of the budgets list rather than a child rendered inside it.

- `beforeLoad: ({ location }) => requireOrgPermissionBeforeLoad(PlatformPermissions.OrgUsageLimits, location),`: The same permission as the budgets list: this page shows per-member spend.

## mcp.tsx

### `McpSettingsRoute`

Organization settings → MCP: the organization's MCP switch (org.admin), a member's own connections, organization tokens and activity. Open to every member — each connects their own client and the page shows them only what their permissions allow. The consent screen is the standalone /mcp/authorize; an old consent link to this tab forwards there.

## providers.tsx

### `ProvidersRoute`

Providers — the organization's own provider keys (bring your own key), a destination of the rail's Organization group when the `byok` feature is on. Every member may open it: without org.providers.manage it is the read-only list of models the organization's keys serve. The tab rides the URL so a section is a link (/admin/organization/providers?tab=prices).

## reports.tsx

### `Route`

Organization settings → Reports: the organization's monthly usage reports (org.admin). A sibling of /admin/organization/settings, joined to it by the General | Data capture | Reports tabs.

## settings.tsx

### `OrganizationSettingsRoute`

Organization settings — the organization's own configuration, the Settings destination of the rail's Organization group.
