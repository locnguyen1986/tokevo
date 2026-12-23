# tokevo-admin/src/components/admin/usage-limits

## policy-form-schema.ts

Form schema for the usage-limit policy form. Field values stay strings (inputs are free-text); toPayload() in shared.ts does the numeric conversion on submit.

### `applyClampViolations`

Maps 422 limit_exceeds_parent violations onto the offending limit fields so the form shows them inline.

## policy-form.tsx

### `PolicyFormProps.initialScope`

Locks scope_kind/scope_id when a surface pre-selects its scope.

### `PolicyForm`

- `useEffect(() => {`: Debounced scope-target search, mirroring the original implementation.

## scoped-usage-dashboard.tsx

Org usage dashboard: spend + token trends, per-model breakdown and per-member breakdown for one scope, powered by the delegated analytics endpoints. Chart rendering reuses the platform-admin UsageCharts.

## shared.ts

Shared helpers for the usage-limit management page. Extracted from the original usage-limits-management.tsx so the form, table, and windows panel can be composed per surface.

Scope target options + loaders

### `loadOrganizationTargetOptions`

The server searches names, slugs and public ids; a numeric query also finds the organization with that id.

### `loadPlatformScopeTargets`

Platform administrators pick any organization or any user.

### `PolicyScopeKind`

The scopes this console creates policies for; agents belong to an organization's own budgets.

### `PolicyFormValuesShape`

Mirror of the zod form values; declared here to avoid a cycle with policy-form-schema.ts.

### `templatesForScopes`

Templates whose target scope a surface may create policies for.

## usage-limits-workspace.tsx

The usage-limit page: the service decides which API the CRUD goes through, the loader what the scope-target picker can see.

### `UsageLimitsWorkspaceProps.embedded`

Hide the page chrome when embedded inside another dashboard.

### `loadData`

- `usageLimitService.getCurrentStatus().catch(() => null),`: The caller's own live windows — matches policies that apply to the caller, used for reset buttons and the windows panel.

### `UsageLimitsWorkspace`

- `useEffect(() => {`: Resolve display labels for the policies' scope targets.

### `loadLabels`

- `}`: Keep numeric fallback labels when metadata is unavailable.
