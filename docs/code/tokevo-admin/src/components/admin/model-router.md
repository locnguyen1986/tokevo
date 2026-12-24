# tokevo-admin/src/components/admin/model-router

## model-router.tsx

### `fetchPageData`

fetchPageData reads everything the page shows. The organization and model lists only feed pickers, so their failures degrade to empty lists.

### `ModelRouter`

ModelRouter is the console page for `tokevo/auto`: the platform policy, per-organization overrides, and a preview that runs the classifier on a sample conversation.

- `const applyLoaded = useCallback((loaded: PageData) => {`: Stable (setters never change), so the mount effect can depend on them.

### `reloadPolicies`

After a save or a removal only the policies changed: re-read them and keep the organization and model pickers already loaded, rather than re-reading the whole organization list and every provider-model page.

- `key` of the suggestions: a saved policy has a new version, which loads them again, because they depend on the stored policy.

## policy-editor.tsx

### `PolicyEditorProps.modelOptions`

Catalog ids offered for tier candidates (typing any id is also allowed).

### `PolicyEditorProps.classifierOptions`

Catalog ids of `jev` models offered as classifiers.

### `PolicyEditorProps.defaultTasks`

The evaluated kinds of work, offered when routing by kind is switched on.

### `PolicyEditor`

PolicyEditor edits one routing policy: the classifier and its bar, and the ordered tiers — each a description the classifier judges the request against and the candidate models that serve it. The backend re-validates everything (catalog membership included) on save.

- `const [draft, setDraft] = useState<ModelRouterPolicyInput>(initial);`: The parent mounts the editor per edit (keyed), so the draft starts from `initial` without an effect copying it in.
- `const [confidenceText, setConfidenceText] = useState(String(initial.min_confidence ?? 0.5));`: The numeric fields keep their text so a cleared field stays empty (and blocks Save) instead of becoming 0.

### `updateTier`

- `const renamedFallback = patch.name !== undefined && previous !== undefined && d.fallback_tier === previous;`: A renamed fallback tier stays the fallback under its new name; otherwise the save names a tier that no longer exists.

### `updateTask`

- `const renamed = patch.name !== undefined ? patch.name.trim().toLowerCase() : previous;`: A renamed kind stays marked on the models that had it.

## policy-fields.ts

Field parsing for the routing-policy editor, kept apart from the dialog so it can be tested without a DOM.

### `parseModels`

parseModels splits a comma- or whitespace-separated list of catalog ids.

### `parseBounded`

parseBounded reads a numeric field. An empty, non-numeric or out-of-range value is undefined — never 0, which `Number("")` would give and which the backend accepts as a real confidence floor that switches escalation off.

### `pruneStrengths`

pruneStrengths keeps only strengths of models still in the tier and kinds of work the policy still names, and drops empty lists — the save then never carries one the backend would refuse.

### `renameTask`

renameTask carries a renamed kind of work through a tier's strengths.

### `toggleStrength`

toggleStrength adds or removes one kind of work for one model.

### `strengthHint`

strengthHint names a tier whose strengths cannot change which model serves — the "dead cell" of a routing matrix: one candidate only, or strengths on the first model alone while no API preference could move another ahead.

### `renameRuleTier`, `renameRuleTask`

A renamed tier or kind of work keeps its rules, which name it.

### `FailureFields`

The inputs keep their text, and the share is shown as a percentage. parseFailureFields answers null for off and undefined for a value the server would refuse, which blocks Save.

## policy-rules.tsx

### `PolicyRules`

PolicyRules edits the policy's rules. A new rule starts in shadow, so adding one never changes live traffic by itself. Teams are offered only in an organization's override, because a team belongs to one organization; ids the list does not know stay on the rule.

### `WordsField`

The text is kept as typed, and the parsed list goes up. Writing the list back would eat the comma being typed.

## policy-suggestions.tsx

Lists what the server suggests. **Review** opens the policy editor with the suggested policy; only saving there changes anything.

## route-preview.tsx

### `RoutePreviewProps.organizations`

Organizations with their own policy, previewed under it.

### `RoutePreview`

RoutePreview classifies a sample conversation against the saved policy that governs an organization (or the platform default) and shows the decision a real request would get. Nothing is forwarded to a model.

## routing-quality.tsx

### `RoutingQuality`

RoutingQuality is the routing report on the policy page: what the policies above did to real traffic. It reads the platform analytics surface — aggregates across organizations, or one organization's totals — so it never shows a tenant's requests (the Platform -> Organization wall); the per-request drill-down is the organization's own analytics page.

- `const window = useMemo(() => resolveWindow(range, undefined, undefined, new Date()), [range]);`: The window is fixed when the range changes, so the report key is stable between renders; Refresh on the page reloads the policies, not this.
