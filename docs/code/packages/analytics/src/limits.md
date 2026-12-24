# packages/analytics/src/limits

## effective-limits-preview.tsx

Renders the merged (min-wins) limits that already apply to a prospective policy target, with the scope each binding limit comes from. The form shows these values as inherited ceilings before the server enforces them.

### `EffectiveLimitsPreviewProps.scopeLabels`

What this application calls each scope.

## format.ts

### `formatWindow`

Humanizes a rolling-window length: 18000 -> "5h", 90 -> "90s".

- `if (kind === "calendar_month") return "calendar month";`: No zone suffix: callers such as the effective-limits preview know the kind but not the budget's time zone, so naming one would be a guess.

## types.ts

### `UsageLimitScopeKind`

"agent": one of the organization's agents; scope_id is the agent's backing principal, as `principal_user_id` on the agent list.

### `UsageLimitAllocation`

"per_tag": agent budgets only, one allowance per value of `tag_key`.

### `UsageLimitWindowKind`

Budget period kinds. Calendar kinds and rolling buckets follow the policy's time_zone; fixed windows and date ranges are absolute.

### `UsageLimitPolicy.time_zone`

IANA zone; UTC for every budget written before that schema change.

### `UsageLimitPolicy.model_ids`

Catalog public ids; with model_patterns, replaces the legacy model filter.

### `UsageLimitPolicy.model_patterns`

Prefixes with a trailing "\*", e.g. "anthropic/claude-opus-\*".

### `UsageLimitPolicy.alert_thresholds`

Percentages at which settlement raises an alert.

### `UsageLimitPolicy.exclude_org_key`

Leave requests the organization's own provider keys served out (BYOK).

### `UsageLimitPolicy.tag_match`

Agent budgets: the request must carry every one of these X-Tokevo-Tag labels.

### `UsageLimitPolicy.tag_key`

Agent budgets with allocation per_tag: the key before ":" ("user").

### `UsageLimitWindow.extra_cost_usd`

USD an administrator added to this window only; absent when none.

### `UsageLimitDimension`

Hierarchy (top-down enforcement) types

### `UsageLimitWriteResult`

Policy create/update responses keep the policy fields at the top level and add optional hierarchy warnings (e.g. descendants a tightened parent caps).

### `EffectiveLimitGroup.tag_match`

Agent budgets: the request tags this group's limits require.

## use-effective-limits.ts

Resolves the merged (min-wins) limits that already apply to a prospective policy target. This is what makes the hierarchy visible while editing.

### `matchEffectiveGroup`

Picks the effective group that best matches the form's traffic filters: exact filter match first, then the unfiltered group, then the first.
