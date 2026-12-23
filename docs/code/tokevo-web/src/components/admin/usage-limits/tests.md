# tokevo-web/src/components/admin/usage-limits: tests

## agent-budgets.test.ts

### `agent budgets by tag`

- `expect(payload.alert_thresholds).toEqual([]);`: A per-tag allowance never alerts, so it stores no thresholds.
- `expect(toPayload(agentForm({ tag_key: "user" })).tag_key).toBeNull();`: A shared agent budget clears any key the form still holds.
- `const team = toPayload({ ...defaultFormValues, scope_kind: "team", scope_id: "3", limit_usd: "5", tag_match...`: Other scopes never send tag fields: tags stay labels there.

## budgets-v2.test.ts

### `budget periods`

- `expect(formatPeriod({ ...base, window_kind: "date_range", starts_at: "2026-09-30T17:00:00Z", ends_at: "2026...`: A range ending (exclusively) at 1 Jan 00:00 in Ho Chi Minh City ends on 31 Dec there.
- `const form = { ...defaultFormValues, window_kind: "date_range" as const, starts_on: "2026-10-01", ends_on: ...`: Last day 31 Dec: the half-open range ends at the midnight after it.
- `expect(policyFormSchema.safeParse({ ...base, window_kind: "calendar_month", window_seconds: "" }).success)....`: "Custom duration" empties window_seconds; switching to a calendar period unmounts that input, so its rule must not block the save.

### `model sets`

- `expect(patternsFor("openai/gpt-6-sol")).toEqual(["openai/gpt-*", "openai/*"]);`: "6" is a version segment, so a gpt-6-\* line is not offered.

## member-allowances.test.tsx

### `agents under a per-member budget`

- `const withAgents: BudgetTarget[] = [`: Production: the org's agents (service-account principals) spend under the per-member budget as user:\<id> and showed as "Former member #\<id>".
