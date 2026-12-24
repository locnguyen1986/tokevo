# tokevo-admin/src/components/admin/models

## catalog-access.tsx

### `CatalogAccessGate`

The Models area needs admin.models.manage, decided as useModelsAccess says. The backend checks the same permission on every call; this gate only spares the operator a page of refusals.

## catalog-model.ts

Pure logic behind the Models area: exact price display and entry, the go-live checklist preview, lifecycle transitions and offering order.

Money is never a float here. A price line's amount is an integer of micro-USD: per 1K for the per_1k_\* units, per occurrence for the flat ones. The pages show per-1K units as USD per 1M (amount / 1000) and flat units as USD per occurrence (amount / 1,000,000), so both conversions are a decimal shift done on digit strings.

### `UnitInfo.scale`

Decimal places between micro-USD and the displayed USD figure.

### `UnitInfo.basis`

Text after the amount, e.g. " / 1M".

### `PRICE_UNITS`

Every unit the editor offers, in display order.

### `unitBasis`

The text after an amount input, e.g. "USD / 1M tokens".

### `microToDisplay`

micro-USD → the displayed USD figure, exact, with at least two decimals.

### `displayToMicro`

The displayed USD figure → micro-USD, or null when the text is not a non-negative decimal the unit can hold exactly.

### `summarisePrice`

One line of text for a price, or "Not priced".

### `unitAmounts`

Each unit's amount, taking the maximum of a repeated unit as the rater does.

### `PriceDraftRow.amount`

The displayed USD figure as typed.

### `emptyPriceDraft`

The token units a new price starts with.

### `goLiveState`

A preview of the server's go-live check, from what the page already shows. The server runs the same rules (plus the alias check) on the change itself and its answer is the one that counts.

### `moveOffering`

Swaps the offering at index with its neighbour; out of bounds is a no-op.

### `firstServing`

The offering that serves first in an order: the first eligible one.

### `OrderDifference.priceChanged`

The first offering's sell price differs, so callers pay a different price.

### `orderDifference`

What a reorder changes, with offerings in their current route order.

### `unratedUnitsNote`

Warning for a price preview that could not rate some priced units, or null when every unit was rated.

### `previewExclusionNotes`

The requests a price preview left out of its totals besides the ambiguous ones, one note per kind, in a fixed order: voice turns (their tokens are not split by class), rows the rater refused, rows without reported usage (which settlement charges nothing) and rows whose billing dialect is unknown. Empty when none was left out.

### `previewRatedAny`

Whether a price preview re-rated any request. With none, its totals are zero because nothing was rated, not because nothing would be charged.

### `signedUsd`

A USD decimal string with its sign, every digit kept: "+$1.80", "−$0.25", "$0".

### `attributesFromDraft`

Validates a draft. Without `original` it is a create: every field is sent. With it, a field is sent only when the operator's raw input differs from the raw value the editor opened with: one check for every field, made before any trimming, so whitespace or an old value nobody touched is never sent, and only the fields being sent are validated.

- `for (const key of ["display_name", "family", "description"] as const) {`: A create omits a blank field. An edit sends a changed field as typed (whitespace in a description can matter) and a cleared one as "".

### `attributesConflicts`

The fields of a PATCH (from attributesFromDraft against `opened`, the model as the editor opened it) that `live` has changed since: another administrator saved them meanwhile, so sending them would overwrite that save.

### `errorText`

An error's message for the operator, or the fallback.

### `seenCostVersions`

The cost versions an inbox row shows, sent with a cost decision so the server can refuse it when either has changed since. A version the row does not show is null.

### `isConflictError`

Whether a failed request was the server's 409 conflict.

### `STALE_SELL_VERSION_CODE`

The error code of the 409 a sell-price write gets when the target's open version is no longer the expected_open_version_id it sent: another administrator saved a price after this editor was opened. Other 409s of the same write (a price that would leave routing unbillable) are not stale-version refusals and keep their own message.

### `PRICE_VERSION_CONFLICT_CODES`

The error codes of the price repository's 409 (ErrPriceVersionConflict): a concurrent writer of the same key inserted or closed a sell version first, so the version this write would close is no longer the open one. Writes to a key's versions are serialized and close the open version by id, so this is the same "the price changed meanwhile, reload" case as STALE_SELL_VERSION_CODE, reached past the optimistic check.

- `"b5233f11-55d8-4384-b14c-95fde5165a0a",`: inserting the sell version
- `"05a32215-c7d6-4779-bd9e-7cc835296a71",`: closing the open version
- `"2349ba10-6013-43b0-9813-25970005928f",`: the open version was closed concurrently

### `STALE_UPSTREAM_CODE`

The catalog admin's 409 when an offering-specific write pinned the upstream id the offering forwarded to (expected_upstream_model_id) and the offering was remapped to another one meanwhile (ErrStaleUpstreamCode): the draft was made for a different upstream model, so it is the same "reload" case.

### `isStaleSellVersionError`

Whether a failed sell-price write was refused as written over a newer version.

### `overrideOpenVersionId`

The open sell version an override editor opens on: the offering's own override, or 0 when it has none (it sells at the default, or not at all). A default version is never the override target's open version.

### `SellPriceTarget`

What a sell-price editor opens on: the price its draft starts from and the id of that same version (0: none open). It is taken once, when the editor opens, so a history refresh that lands while it is open moves neither: the save stays conditional on the version the draft was built from.

### `SellPriceTarget.upstreamModelId`

An override's offering: the upstream id it forwarded to when the editor opened. The save sends it as expected_upstream_model_id, so a draft made for one upstream model is refused once the offering is remapped.

### `defaultPriceTarget`

The target of the model-default editor, from the loaded sell-price history.

### `overridePriceTarget`

The target of an offering's override editor.

### `SellPriceReload`

What a stale sell-price editor's reload found for its own scope, read directly rather than through the page's store: the model default's open version from the sell-price history, or the offering's own override and upstream id from the model. "gone": the model was not found (404) or no longer has the edited offering.

### `readSellPriceTarget`

Reads a sell-price editor's current target; rejects on any other failure.

### `STALE_OVERRIDE_NOTE`

What the remove-override dialog says when its close was refused as stale.

### `closeOverrideIfOpen`

Removes an offering's override only if it is still the one the dialog was opened on: expected_open_version_id is that override's id, so a newer override published meanwhile is not closed. A stale refusal is rethrown as STALE_OVERRIDE_NOTE, marked stale.

### `isStaleUpstreamError`

Whether a failed write was refused because the offering was remapped meanwhile.

### `STALE_OFFERING_NOTE`

What an offering confirmation says when the offering was remapped after it opened.

### `updateOfferingIfUpstream`

Pauses, resumes, activates or deactivates an offering only while it still forwards to the upstream id it had when the confirmation opened (expected_upstream_model_id): a confirmation made for one upstream model is refused once the offering was remapped. That refusal is rethrown as STALE_OFFERING_NOTE, marked stale.

### `isStaleOverrideClose`

Whether closeOverrideIfOpen or updateOfferingIfUpstream failed as stale.

### `SellPriceSaveOutcome`

What saving a sell-price draft came to. A stale outcome with upstream set was refused because the offering was remapped (STALE_UPSTREAM_CODE), not because a newer price was saved.

### `STALE_UPSTREAM_PRICE_NOTE`

What a price editor says when its offering was remapped after it opened.

### `saveSellPrice`

Writes a sell-price draft only over the version the editor opened on: expected_open_version_id is that version's id (0: none was open), so a draft based on an older tariff is refused instead of silently superseding one another administrator published meanwhile.

### `upstreamModelId`

With offering_id only: the upstream id pinned when the editor opened.

### `saveUnlinkedOfferingPrice`

Writes the price of an offering with no model only over the price the editor opened on: expected_price is that price, so one another administrator saved meanwhile is refused as stale instead of overwritten. Such an offering has no sell versions; inference still routes it and charges this price.

- `draft: { opened: CatalogPricing; upstreamModelId: string; price: CatalogPricing; reason: string },`: upstreamModelId: the upstream id the offering forwarded to when the editor opened; a remap meanwhile is refused as stale too.

### `isUnlinkedOffering`

Whether the row is an offering no model is linked to, priced on the Model Pricing page: it has no sell versions (a routing name too long for a model id stays unlinked), yet inference routes it and charges its price.

### `STALE_SELL_PRICE_NOTE`

What the editor says when its save was refused as stale.

### `LatestRequest`

Lets only the newest request of a kind write its result. begin() starts a request and supersedes the one before; invalidate() supersedes the pending one without starting another (the input it was made for has changed).

### `providerLabel`

The provider's name when the page knows it, else its numeric id.

### `COST_EDITS_DISABLED_REASON`

Separate cost edits (a manual cost, going back to the synced one, accepting a synced cost change) need prices that come from offerings (PRICE_SOURCE=offerings, see usePriceSource). In any other mode the server refuses them with 409, so the pages show them disabled for this reason.

## client-details-model.ts

The editable part of a model's catalog entry that the model form does not carry: architecture, accepted parameters, tags and notes.

### `clientDetailsPatch`

Only what the draft changes: a field left alone is not sent.

## client-details.tsx

### `ClientDetailsCard`

What a client reads about a model beyond its name and capabilities: kinds of input and output, accepted parameters, tags. Nothing here changes whether the model is served or what it costs.

## cost-history.tsx

### `CostHistoryDialog`

What an offering costs us, version by version, newest first. Costs come from the provider's sync (synced), from before versioning (legacy) or from an admin (manual); a manual cost wins over a synced one, which wins over a legacy one. Manual costs can only be written when the platform prices from offerings; otherwise the controls are disabled with the reason (the server would refuse them with 409).

Initial fetch; state changes happen after the await.

## discovery-inbox.tsx

### `costSourceLabel`

costSourceLabel names a cost in effect by where it came from.

### `DiscoveryInbox`

What providers' syncs have listed. In inbox sync mode sync only discovers, and this is where an admin maps a new upstream model to a model, creates a model for it or ignores it; in the default (legacy) sync mode sync still adds served provider models itself. Either way the admin decides on reported cost changes here.

### `DiscoveryInboxBody`

- `const loadGeneration = useRef(0);`: Only the newest load may write: a refresh or a tab change supersedes the one before it, and an unmounted page takes nothing.

State changes in load() happen after its await.

- `const columns = view === "price_changed" ? 5 : 4;`: Provider, the view's one or two figures, last seen, actions.
- `toast.error(errorText(err));`: The prices changed under the admin: say so, and show the current row so the decision is made on what is there now.

### `replace`

- `setRows((prev) => (prev ?? []).filter((r) => r.id !== row.id));`: A handled row leaves this view.

### `ChooseModelDialog`

Picks the model a discovered row becomes an offering of; the mapping itself happens on that model's page, with a reason.

## map-offering-dialog.tsx

### `MapOfferingDialog`

Maps a discovered upstream model onto this model: as a new offering, placed last in the order, or onto an existing offering of the model on the same provider, whose upstream id it replaces (a provider renamed the model; the offering keeps its position, prices and state). In inbox sync mode this is how an upstream model becomes an offering; in the default (legacy) sync mode sync still adds offerings itself.

- `const [target, setTarget] = useState<"new" | { id: number; upstream: string; gone?: true }>("new");`: "new", or the existing offering chosen for the remap, as it was when chosen. The choice is kept as made: once a refresh drops that offering or changes its upstream id, it is marked gone and stays so (even if the offering comes back) until the operator chooses again; it never turns into a create.
- `const remapTargets = selectedRow ? offerings.filter((o) => o.provider_id === selectedRow.provider_id) : [];`: An existing offering can take the row's upstream id only on its provider.
- `if (target !== "new" && !target.gone && !targetListed) setTarget({ ...target, gone: true });`: Marked during render, so the mark is kept on the next refresh too.

### `offerings`

The model's offerings: the remap targets on the selected row's provider.

## model-detail.tsx

### `Pending`

- `| { kind: "default-price"; target: SellPriceTarget }`: A price editor's target is pinned when it opens.

### `ModelDetail`

One model: its lifecycle and go-live checklist, its default sell price, its offerings in route order with what each sells at and costs, and the sell-price history.

### `ModelDetailBody`

- `const [historyState, setHistoryState] = useState<{`: The sell-price history and its last read's error, for the model they were read for: another model's are not this one's.
- `const mountedModel = useRef<number | null>(modelId);`: The model this page shows now (null once unmounted). A refresh asked for by a write that finished after the operator moved to another model does nothing: it would load that other model's data into this page.
- `const historyRequest = useRef(createLatestRequest());`: Only the newest sell-price history read writes its result, and only for the model it was sent for.
- `historyRequest.current.invalidate();`: A history read for the previous model no longer writes.
- `void refresh(modelId);`: Initial fetch; state changes happen after the awaits.
- `<Button`: The editor saves only over the default version it opened on, known

  ```text
  once the history has loaded; not on a history whose last read
  failed.
  ```
- `{o.paused_at && o.paused_reason !== "admin" && (`: Sync paused it (gone upstream): an explicit pause takes

  ```text
  it over, so a later sighting no longer resumes it.
  ```

### `refresh`

Reloads the model and its history, for the model still on the page. A price editor never decides anything from these reads: its reload reads its own scope.

### `updateOffering`

o is the offering as the confirmation opened on it: the write is made for its upstream id then, and refused once the offering was remapped. That refusal reloads the page and keeps the dialog open with its note.

### `closeOverride`

Closes only the override the dialog was opened on (o is the offering as it was then). A stale refusal reloads the page and keeps the dialog open with its note.

### `EditAttributesDialog`

- `const [opened, setOpened] = useState<CatalogModel>(model);`: The model as the editor opened it: the PATCH carries only the fields the operator changed from it, so a refresh arriving meanwhile never turns another administrator's save into a field this editor sends back.
- `const conflicts = attributesConflicts(value, opened, model);`: Fields the operator edited that another administrator also changed since the editor opened: saving would overwrite theirs, so it waits for a reload.

## models-list.tsx

### `ModelsList`

The Models area's front page: every model, its lifecycle, its default sell price, what its offerings cost, and how many can serve.

### `ModelsListBody`

- `useEffect(() => {`: Search as the operator types, a beat after they stop.

## new-model.tsx

### `ModelAttributesFields`

The fields of a model, shared by the create page and the edit dialog.

### `NewModel`

Creates a draft model. Started from the discovery inbox it carries the discovered row, whose attributes prefill what is left empty here; it does not map the row; that is done on the model's page.

### `create`

- `if (discoveredId) {`: From a discovered row, an unticked capability means "take the discovered value", not "no".

## offering-order-dialog.tsx

### `OfferingOrderDialog`

Sets the admin's order of a model's offerings: first preferred. Where prices come from offerings, the first eligible offering serves and its sell price is what callers pay, so the dialog shows that price before and after the change and asks for a reason.

### `offerings`

In current route order.

## price-editor.tsx

### `draftRowsFrom`

The draft rows an editor opened on price starts from.

### `PriceEditor`

Edits a price line by line. Amounts are typed in USD (per 1M for the per-1K units, per occurrence for the flat ones) and converted to micro-USD exactly, never through a float.

### `PreviewResult`

The outcome of a price preview. A preview that re-rated no request says so instead of showing $0 totals, and every request left out of the totals is counted below them.

### `SellPriceDialogProps.offering`

Absent: the model default. Present: that offering's override.

### `SellPriceDialogProps.target`

The price the draft starts from and the id of that open sell version (0: none open). The dialog keeps the target it was opened with, so a refresh of the parent's data while it is open moves neither; the save is conditional on that version: if another administrator has published a newer one meanwhile, it is refused, not superseded. Only the editor's own reload replaces it.

### `SellPriceDialog`

Sets a model's default sell price or one offering's override. The preview re-rates the affected offerings' last 30 days of usage at the proposed price before anything is written. The write is conditional on the version the editor opened on, or last reloaded.

- `const [{ current, openVersionId, upstreamModelId }, setTarget] = useState(openedTarget);`: Pinned on open: the draft and the expected version come from one read. A stale save's reload replaces both from one read of the editor's own scope; the page's store never does.
- `const [gone, setGone] = useState(false);`: The edited scope no longer exists: only closing is left.
- `const [stale, setStale] = useState<false | "price" | "upstream">(false);`: Set when the save was refused because a newer version was published after the editor opened: saving again is blocked until it is reloaded.
- `const previewRequest = useRef(createLatestRequest());`: A preview answers for the draft it was asked about. Editing the draft supersedes a pending one, so its late response is dropped rather than shown (and saved against) under a different price.
- `<Button`: A preview while stale would re-rate a change to a tariff that is

  ```text
  no longer open.
  ```

### `save`

- `previewRequest.current.invalidate();`: The preview was of a change to a tariff that is no longer open.

### `reload`

After a stale save: reads the current version of this editor's own scope and refills the draft in place, so the operator previews and saves again. It never closes the editor.

### `StaleSellPriceNotice`

Shown when a sell-price save was refused because another administrator published a newer version after the editor opened: nothing was saved, and the operator reloads and re-previews before saving again.

### `UnlinkedPriceDialogProps.offeringId`

The offering's numeric id and its price as the list read it.

### `UnlinkedPriceDialogProps.upstreamModelId`

The upstream id the offering forwarded to when the list was read.

### `UnlinkedPriceDialogProps.onReload`

As SellPriceDialog's: rejects unless this offering's current price was fetched.

### `UnlinkedPriceDialog`

Sets the price of an offering no model is linked to, such as a routing name too long for a model id, which inference still routes and charges. It has no sell versions: the save is conditional on the price the dialog opened on, and refused, not applied, when another administrator changed it meanwhile.

- `const [opened] = useState<CatalogPricing>(() => ({ lines: price.lines ?? [] }));`: Pinned on open, like SellPriceDialog's target: the price and the upstream id the draft was made for.

## reason-dialog.tsx

### `ReasonDialogProps.onConfirm`

Throws to keep the dialog open; the message is shown in it.

### `ReasonDialog`

Every catalog write carries a reason, recorded with the version it writes and in the audit log. This dialog asks for it and runs the write.

## use-models-access.ts

### `useModelsAccess`

Whether this operator may use the Models area. The server is the authority: the gateway checks admin.models.manage on every manage call. The permission projection answers first; when it lacks the permission, the manage API's own read (GET /v1/admin/models/manage/models) decides: 200 shows the area (an operator the server admits, such as an allowlisted administrator whose projection has no grant yet), 403 the permission screen.

## use-price-source.ts

### `PriceSource`

Where this deployment reads prices (core's PRICE_SOURCE). "legacy" covers shadow, which only compares offering prices. "unknown" is an operator who may manage models but not read platform settings, or a failed read: the server still refuses what the mode does not allow.
