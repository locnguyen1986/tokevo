# tokevo-web/src/components/admin/usage-limits

## budget-detail.tsx

One budget: current-period stats, spend by member and by model, and the alert log with every delivery attempt.

### `BudgetDetailPage`

- `service.getAdjustments(policyId).catch(() => []),`: The log is an addition: an older server without it still shows the page.
- `const memberName = (key: string) => subjectLabel(key, labels);`: Targets list every current member; someone who has since left the organization still has a period row, labelled by id.

## budget-math.ts

Period arithmetic shared by the budget table, detail page, member cards and team panel.

### `canExtend`

Whether this budget's windows accept an administrator extension: a USD limit on any period but rolling (server: usagelimits.CanExtend).

### `periodLimitUSD`

The period's USD limit: the budget's, plus any administrator extension on this window (extend applies to one window only).

### `periodRemainingUSD`

USD left in the period after settled spend and in-flight reservations.

### `periodRatio`

used / limit in the budget's furthest-along dimension, 0..∞.

## budget-table.tsx

Settings › Budgets as one table grouped by owner: period, limit, used this period, remaining, models, what happens at the limit. The period figures come from the workspace's server-summed `periods`, so a rolling budget shows its whole trailing range, not today's bucket.

## budget-time-zone.tsx

### `BudgetTimeZoneControl`

The organization's default zone for new budgets. Changing it never moves an existing budget: each budget keeps the zone it was written with.

- `setValue(zone);`: Start from the zone as it is now, not as it was on first render.

## member-allowances.tsx

Per-member view of one budget for its administrators: every member of the organization with what they have used, what is left, when their window opened and when it resets, and the two ways to help someone who ran out — extend this window by an amount, or reset it. Both are logged below.

### `Row.agent`

An organization agent metered under this per-member budget.

### `MemberAllowances`

- `` const keys = new Set<string>(targets.filter((t) => t.scope_kind === "user").map((t) => `user:${t.id}`)); ``: Every current member, plus anyone who has since left but still holds a window this period.

### `WindowActionDialog`

Confirms an extend or reset of one window, with an optional note.

### `AdjustmentLog`

Newest-first log of extends and resets on one budget.

## model-patterns.ts

Model-set pattern helpers for the budget model picker.

### `patternsFor`

Model-line and vendor patterns a catalog id belongs to, narrowest first: anthropic/claude-opus-5-5 → anthropic/claude-opus-\*, anthropic/claude-\*, anthropic/\*. A line is a proper prefix of whole name segments that does not end in a version segment, so "claude-opus-5-\*" is never offered.

## model-set-picker.tsx

Catalog-validated model set for a budget: exact model ids and prefix patterns ("anthropic/claude-opus-\*", "openai/\*"). Suggestions come from /v1/models; the server validates again on save and answers 422 unknown_model, whose entries arrive here as `rejected`.

### `ModelSetPicker`

- `const [active, setActive] = useState(0);`: The suggestion Enter adds, moved by the arrow keys, hover and focus, so aria-selected names the option that will actually be added.

## org-usage-limits.tsx

### `OrganizationBudgets`

- `const list = await agentService.list();`: Agents have no membership row in core, so the workspace only names the ones already budgeted; the full list comes from auth. A budget targets the agent's backing principal.

## policy-form-schema.ts

Form schema for the usage-limit policy form. Field values stay strings (inputs are free-text); toPayload() in shared.ts does the numeric conversion on submit.

### `policyFormSchema`

- `tag_match: z.string(),`: Agent budgets only: comma-separated required tags, and the key whose every value gets its own allowance (allocation per_tag).
- `window_seconds: z.string(),`: Checked in superRefine, and only for a fixed duration: the input is unmounted for every other kind, so a failing rule here would block the save with no visible error.
- `else if (form.ends_on < form.starts_on)`: The last day is inclusive, so a one-day range is starts_on == ends_on.

### `applyClampViolations`

Maps 422 limit_exceeds_parent violations onto the offending limit fields so the form shows them inline.

## policy-form.tsx

### `Props.defaultTimeZone`

The organization's default zone for a new budget.

### `ADVANCED_FIELDS`

Fields only the advanced editor shows.

### `PolicyForm`

- `ends_on: lastDayOf(initialPolicy.ends_at, initialPolicy.time_zone || "UTC"),`: ends_at is the exclusive midnight after the last day.
- `window_kind: "calendar_month" as const,`: A calendar month in the organization's zone.
- `const [errorFocus, setErrorFocus] = useState<{`: The field to focus once it is on screen; a new object focuses it again.

### `submit`

- `if (data.model_ids.length || data.model_patterns.length) payload.model = null;`: The UI shows the legacy free-text model only in the advanced editor; a model set replaces it. Applied after the edit branch, which would otherwise send the stored legacy model back beside the new set.

### `changeScope`

- `if (kind === "agent" ? values.allocation === "per_user" : values.allocation === "per_tag")`: per_user means nothing for an agent (one principal) and per_tag means nothing anywhere else.

### `showInvalidField`

The advanced fields are unmounted in the standard editor: open them when one is what stops the budget, so its message can be read.

- `if (Object.keys(invalid).every((name) => (ADVANCED_FIELDS as readonly string[]).includes(name)))`: A visible field with an error keeps the focus the form gives it.

## shared.ts

Shared helpers for the budget pages: labels, form values and payloads.

### `targetLabels`

Labels for every subject key a budget workspace can show. Agents are targets as `agent:<id>`, but a per-member budget meters an agent's spend on its principal as `user:<id>`; without the second key those windows read as a former member. A real member's label always wins.

### `agentSubjectKeys`

Per-member subject keys that belong to agents, not people.

### `TAG_SHAPE`

The request-tag shape core accepts (usagemeta.NormalizeTag).

### `TAG_KEY_SHAPE`

The part of a tag before ":" that a per-tag agent budget keys on.

### `tagRuleLabel`

"Agent · tier:guest · each user:" style summary of an agent budget's tag rule.

### `subjectLabel`

A budget period row's subject: "shared", "user:\<id>" or, for an agent's per-tag budget, "tag:\<key>:\<value>".

### `formatInZone`

A period boundary in the budget's own zone, e.g. "29 Sep, 00:00 (Asia/Ho_Chi_Minh)": a reset is a local midnight there, whatever the reader's browser zone is.

### `formatPeriod`

A budget's period in words, with its zone: "rolling 7 days (Asia/Ho_Chi_Minh)", "calendar month (UTC)", "1 Oct 2026 – 31 Dec 2026". A date range names its first and last day in the budget's zone; ends_at is the exclusive midnight after the last day.

### `modelSetLabel`

The models a budget counts, for tables and summaries.

### `PolicyFormValuesShape`

Mirror of the zod form values; declared here to avoid a cycle with policy-form-schema.ts.

### `PolicyFormValuesShape.starts_on`

yyyy-mm-dd; the range covers whole days in the budget's zone.

### `tagFields`

Tag fields exist only on agent budgets; every other scope sends none.

- `...(perTag ? { alert_thresholds: [] } : {}),`: A per-tag allowance never alerts (core skips it); do not store thresholds that would read as if it did.

### `zonedMidnight`

Midnight of a yyyy-mm-dd day in an IANA zone, as an RFC 3339 instant.

- `const offset = (at: number) => {`: The zone's offset at that instant, then corrected once for a DST change between the guess and the real local midnight.

### `nextDay`

The calendar day after a yyyy-mm-dd day ("" for anything else).

### `zonedDay`

yyyy-mm-dd of an instant in an IANA zone.

### `lastDayOf`

The last day of a date range, in its zone: ends_at is the exclusive midnight after that day ("" when ends_at is missing or unparsable).

### `MAX_WINDOW_SECONDS`

MaxWindowSeconds on the server: one year of 366 days.

### `windowSecondsFor`

The window_seconds to send. The server checks it on every kind (positive, at most a year), but only a fixed duration uses it, and only then is the input shown and validated. For any other kind a leftover or cleared value is replaced by the default, so a hidden field can never fail the save.

### `periodFields`

The period fields that belong to the chosen kind; the server refuses any other kind's field, so the rest are sent as null.

- `ends_at:`: The range is half-open on the server, so the last day is included by sending the midnight that ends it, not the one that starts it.

### `commonTimeZones`

Common IANA zones for the budget form; the organization's own default and the browser's zone are added when missing.

## usage-limits-workspace.tsx

### `UsageLimitsWorkspace`

- `const byok = useByokAccess();`: Bring your own key: how much of each shared budget's usage the organization's own keys served. Only for an organization's budgets.
- `.catch(() => undefined);`: the split is an annotation; the budget still shows
