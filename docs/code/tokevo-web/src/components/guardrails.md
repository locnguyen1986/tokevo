# tokevo-web/src/components/guardrails

## guardrail-data.ts

Hooks over the guardrail store's org-keyed slices. Each loads once the store is scoped to the organization the caller renders for (the gate scopes it in an effect that runs after its children's), and reloads on demand.

### `useGuardrailAccess`

The active organization's guardrail access: org.admin there, and the `guardrails` feature on.

- `const scope = useGuardrailStore((s) => s.scope);`: Every org-keyed slice follows the active organization; a switch empties it.

### `useOrgKeys`

The organization's inference keys (names and owners, never secrets), for binding and the matches feed.

## guardrail-gate.tsx

### `GuardrailGate`

Guardrail pages render only for an owner or administrator of the active organization whose `guardrails` feature the platform operator switched on; every other state says why. The gateway re-authorizes every call.

## guardrail-model.ts

Pure helpers the guardrail pages share: labels, the rule chips, the default shape of a new rule, and the sandbox's sample input. Kept free of React so they are unit-tested on their own.

### `ACTION_CLASS`

One hue per action: block red, mask amber, cloak teal, flag blue. Allow is green; it exists only on tool-call rules and never appears among recorded matches.

### `actionsFor`

Actions a rule type accepts: the catalog's answer, else the engine's own rules.

### `stagesFor`

Stages a rule type screens: the catalog's answer, else the engine's own rules.

### `nextRuleId`

A lowercase rule id no other rule of the policy uses: `pii`, `pii-2`, …

### `newRule`

A new rule of a type, starting in Flag as the tip recommends.

### `ruleDetail`

One line under the rule's name in the editor's table.

### `overrideCount`

Per-entity overrides that differ from the rule's own action.

### `ruleChips`

The chips on a policy card: one per enabled rule ("Secrets · mask"), plus one per distinct entity-action override of a PII rule ("Card, SSN · block").

### `policyInput`

What a POST or PUT sends for a policy (server-owned fields dropped).

### `cleanRule`

Drops the fields a rule type does not read, so the stored JSON stays tidy.

### `linesOf`

One value per non-empty line.

### `countByAction`

Matches per action, for the sandbox's decision badges.

### `SAMPLE_USER`

Every value here is invented; it exercises secrets, email, phone and IBAN rules.

### `sampleInput`

The sandbox's starting input in each request format.

### `prettyJson`

Pretty-prints a JSON refusal body; anything else is shown as sent.

### `formatMiB`

A scan budget in bytes as "4 MiB".

### `collectOrgKeys`

Every inference key the organization's agent-assignment projection lists, across the agent groups and the unassigned group, once each, by name. Management keys never carry inference, so they cannot carry a policy.

### `MIN_THRESHOLD`

The service reads a threshold of 0 as "not set" and uses its default, 0.5.

### `validateRule`

The local checks the engine would refuse anyway, said before a round trip.

## guardrail-ui.tsx

Presentational pieces the guardrail tabs share: the action badge (one hue per action: block red, mask amber, cloak teal, flag blue), the rule chips on a policy card, the enforcement banner and a small callout.

### `DailyBars`

A 7-day stacked bar of matches per action, from the overview's daily counts.

### `Field`

A labelled field row: label, control, optional hint.

## guardrails-page.tsx

Organization settings → Guardrails (/admin/organization/guardrails), for the organization's owners and administrators (org.admin) once the platform operator switched the `guardrails` feature on. Named policies screen what members and keys send to models: one is the default for every key, and a key may carry its own. The section rides `?tab=` so each is a link; the sandbox takes `?policy=` to preselect a policy. Contract: /v1/admin/active-org/ guardrails\* and …/guardrail-settings\* (tokevo-services core).

### `GuardrailsPageProps.policy`

The policy the sandbox opens with.

## keys-tab.tsx

Guardrails → API keys: the keys that carry a policy of their own instead of the organization's default. Setting a key's policy is audit-logged.

### `AssignDialog`

- `const options: OrgKeyOption[] = bound && !keys.some((k) => k.id === bound.api_key_id) ? [{ id: bound.api_ke...`: A key bound earlier may since have left the active list; keep it selectable.

## matches-tab.tsx

Guardrails → Matches: one row per rule match, newest first, with the window and filters, the window's counters, false-positive marks and a CSV export. Matched text is never stored unless the organization turned on content logging, so the Sample column is usually empty. Matches are never billing evidence: cost stays on usage.

### `MatchesTab`

- `const [marks, setMarks] = useState<{ key: string; byId: Record<string, boolean> }>({ key: listKey, byId: {}...`: False-positive marks made on this list, keyed by the list they belong to.
- `const s = stats.data?.days === f.days ? stats.data.value : null;`: The loader keeps the last answer: show it only for the window it counts.

## policies-tab.tsx

Guardrails → Policies: one card per named policy (rules as chips, 7-day matches, which keys it applies to), the org-wide 7-day picture and the presets to start from. Editing opens the policy's own page.

### `PresetDialog`

"New guardrail": the presets the server offers, or a blank policy.

## policy-editor.tsx

One guardrail policy (/admin/organization/guardrails/$policyId; `new` starts one, from `?preset=`). Rules run in order; each opens a drawer for its own settings. Saving sends the version the edit started from, so two admins editing at once get a clear conflict instead of overwriting each other.

### `Loader`

- `if (isNew && !overview.data && !overview.error) return <p role="status" className="text-sm text-muted-foreg...`: Whether a new policy starts as the default depends on the overview, and the form takes its first values only once.
- `const first = isNew && overview.data !== null && overview.data.policies.length === 0;`: The first policy of an organization starts as its default.

## policy-history-sheet.tsx

A policy's saved versions, newest first, with Revert: reverting saves the chosen version's rules as a new version (history is never rewritten).

## rule-sheet.tsx

The drawer that edits one rule of a policy draft. Common fields first (id, applies to, action, on), then the rule type's own: PII entities with a per-entity action and custom RE2 entities, keyword and regex lists, the size cap and the prompt-injection scope. "Apply" hands the edited rule back to the editor; nothing is saved until the policy is.

### `rule`

The rule being edited; null closes the sheet.

### `takenIds`

Ids the policy's other rules use.

## settings-tab.tsx

Guardrails → Settings: what happens when screening cannot run, what is kept and for how long, the scan budget, and the key behind cloaked stand-ins. Each change saves at once and is audit-logged by the server.

## test-tab.tsx

Guardrails → Test: paste text or a full request body and see what a saved policy would do. Nothing is sent to a provider, recorded or charged (POST …/guardrails/test has no side effect).

### `TestTab`

- `const result = answer && answer.orgId === orgId ? answer.result : null;`: An answer for another organization (a switch mid-run) is never shown.
- `if (!touched) setInput(sampleInput(next));`: Swap the sample with the format until the input was edited by hand.
