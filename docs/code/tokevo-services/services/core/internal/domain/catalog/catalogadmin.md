# tokevo-services/services/core/internal/domain/catalog/catalogadmin

## golive.go

### `GoLiveInput`

GoLiveInput is what the go-live checklist looks at.

### `GoLiveInput.HasDefaultSell`

HasDefaultSell reports an open model default sell price.

### `GoLiveInput.Offerings`

Offerings are every offering of the model.

### `GoLiveInput.ProviderActive`

ProviderActive is keyed by provider id; a provider that is missing (deleted) or false makes its offerings ineligible.

### `GoLiveInput.Resolved`

Resolved holds each offering's prices, keyed by offering id.

### `GoLiveInput.AliasTaken`

AliasTaken reports that the model's public id is already an alias of a model.

### `GoLiveInput.RouteTaken`

RouteTaken reports that the model's public id is already the model key (provider_models.model_public_id) of an offering of another model, or of one with no model. Inference resolves an exact model key across every offering that carries it, so publishing would pool the two.

### `GoLiveInput.LegacyAdmission`

LegacyAdmission reports that admission still prices a request from provider_models.pricing (before PRICE_SOURCE=offerings), so an offering with no legacy price is served unbilled.

### `GoLiveInput.KeyRows`

KeyRows holds, per model key of the offerings, every row serving it whatever its model (domainmodel.KeyRouting.Rows): their active rows set the model-wide rate admission charges an offering with no legacy price of its own (domainmodel.ModelKeyRate), and those of a listed model or of none compete with the model's own offerings for the key once it is live.

### `GoLiveInput.Listed`

Listed holds the ids of the listed models among KeyRows' (domainmodel.KeyRouting.Listed). ProviderActive covers their providers too.

### `GoLiveInput.candidates`

candidates is key's inference candidate set once the model is live: its own offerings and, of every other row serving key, those inference can route (domainmodel.RoutingCandidates: a listed model's, or one with no model). Legacy sync can attach one key to several models, so another catalog's cheaper offering can be the one routing selects.

### `EligibleOfferings`

EligibleOfferings returns the offerings that may take new traffic, model state aside: active, not paused, on an active provider.

### `CheckGoLive`

CheckGoLive runs the checklist a model must pass to go from draft to live. It is pure. A block refuses the change; a warning is returned alongside a successful one.

Blocks:

- the public id is an alias of a model, or already routes to an offering of another model;
- the model has no default sell price;
- no offering is eligible;
- an eligible offering has no sell price, or its cost prices a unit its sell price does not;
- under legacy admission, for every model key an eligible offering serves (each key the model publishes, its public id and any other key its offerings carry), the offering legacy routing selects (domainmodel.RoutedOffering) among the key's whole inference candidate set once the model is live (candidates: its own offerings and every listed model's or model-less row of the key) is not billable at the price admission charges it (domainmodel.AdmissionBillable): its legacy price (provider_models.pricing) when it has one, else the model-wide rate of its key over every active row serving the key, on a disabled provider or another model too (KeyRows, domainmodel.ModelKeyRate). Admission refuses a request on that offering without trying a sibling, so a billable sibling does not help; a model default never writes a legacy price onto an offering that has none (mirrorScope).

Warnings: an eligible offering sells a unit below what it costs; under legacy admission, an eligible offering is not billable by the same rule (AdmissionBillable), so its requests are not charged until an override or activation prices it.

- `for _, problem := range pricesource.Problems(pm, r) {`: PRICE_SOURCE=offerings: going live makes the offering routable, so it must pass the boot preflight's rule: a sell price that bills its dialect and a cost version.

### `unitAmounts`

unitAmounts maps each unit to its amount, taking the maximum when a unit is listed twice, as the rater does.

### `orderedUnits`

orderedUnits lists a price's units once each, in line order, so messages come out in a stable order.

## ports.go

Package catalogadmin is the administration of models, their provider offerings, sell prices, costs and the discovery inbox. Every write runs in one transaction and, only once it commits, clears the resolution and pricing caches and writes an audit entry.

### `Repos`

Repos are the repositories a unit of work writes through. Inside UnitOfWork.Do they act in the transaction the context carries.

### `UnitOfWork`

UnitOfWork runs fn in one transaction. fn must use the context it is given, which carries the transaction; an error from fn rolls it back.

### `Entry`

Entry is one audit record.

### `AuditSink`

AuditSink records admin actions. It is best-effort: a failed write is logged by the sink and never undoes the change.

### `Invalidate`

Invalidate clears the pricing caches (the pricing invalidation hook).

### `ProviderReader`

ProviderReader reads providers by id. A deleted provider is absent.

### `ProviderReader.ActiveForShare`

ActiveForShare reads whether each provider is active, locking the rows FOR SHARE for the caller's transaction.

### `AliasResolver`

AliasResolver reports whether a string is a model alias.

## service.go

### `maxPublicIDLength`

maxPublicIDLength is model_catalogs.public_id's column width.

### `Deps`

Deps are the service's collaborators.

### `Deps.Repos`

Repos serve reads outside a transaction.

### `Deps.CostEditsAllowed`

CostEditsAllowed reports PRICE_SOURCE=offerings. Until then a separate cost edit is refused, and every sell-price write also appends a legacy cost equal to the new sell price, so cost to serve stays equal to the price charged, as the legacy readers see it. Nil means not yet.

### `Deps.Now`

Now and NewPublicID default to time.Now and idgen.

### `Service`

Service administers models, offerings, prices and the discovery inbox.

### `NewService`

NewService builds the service.

### `ModelAttributes`

ModelAttributes are a model's editable attributes. A nil field is left unchanged (or, on create, at its default).

### `CreateModelInput`

CreateModelInput creates a draft model.

### `CreateModelInput.DiscoveredModelID`

DiscoveredModelID prefills the attributes from a discovered row; the fields set above override what it prefills.

### `CreateModelInput.DefaultPrice`

DefaultPrice, when set, is the model's first default sell price.

### `OfferingChange`

OfferingChange changes an offering. A nil field is left unchanged.

### `OfferingChange.ExpectedUpstreamModelID`

ExpectedUpstreamModelID, when set, makes the change conditional on the upstream id the offering forwards to (requireUpstream).

### `MaxCompletionTokensExtra`

MaxCompletionTokensExtra is the Extras key that holds a model's own completion-token limit; model_catalogs has no column for it.

### `ValidatePrice`

ValidatePrice refuses a price the rater could not use: no lines, a currency other than USD, a unit this build cannot price, or a negative amount.

### `Service.committed`

committed runs the after-commit steps: the resolution cache, the pricing caches, then the audit entry.

### `offeringsOf`

offeringsOf returns the model's offerings in route order.

### `SortByRoute`

SortByRoute orders offerings by route position, lowest first, with no position after every number, and ties broken by id.

### `Service.publicIDTaken`

publicIDTaken refuses a public id that is another model's, an alias, or already the model key of an offering of another model (routeTaken).

### `routeTaken`

routeTaken reports whether key is already the model key (provider_models.model_public_id) of an offering that belongs to another model than self, or to none. Legacy sync can key an offering by its upstream id while linking it to a model with another public id; inference resolves an exact key across every offering carrying it, so a model published under that key would share its traffic with an unrelated offering.

### `attributeColumns`

attributeColumns names the model_catalogs columns a carries a value for, so an update writes exactly those, a clear (an empty family or feature flag, a false capability) included. A blank display name is ignored, as applyAttributes ignores it.

### `lockModel`

lockModel takes the model's row lock, with the row locks of the other models serving a model key of its offerings (lockKeyModels), and reads the model inside the transaction. Every write to a model, its offerings or their prices takes these locks first, so two writes to one model never interleave, whatever model key their offerings carry, and neither do two writes to models whose offerings share a key, which change one inference candidate set.

### `lockKeyModels`

lockKeyModels locks (SELECT ... FOR UPDATE) the row of model id and of every other model with an offering serving a model key of id's offerings, in ascending model id order, until the transaction ends.

Legacy sync can attach one normalized upstream key to several models, and inference resolves a request on a key across all of them (FindActiveByModelKey), so the routed guard reads every model's offerings of the key (readRouting) and a write to any of those models can change what it reads. Lock order (domainmodel.LockKeyModels, shared with inbox sync): every catalog admin write and every inbox sync model group takes all its model locks in ascending id order before any other lock, so two of them sharing a key wait for each other instead of deadlocking; the model-key offering lock (LockByModelKey), the provider rows (FOR SHARE) and offering rows come after. What a lock blocks: another admin write to that model, a sync group of that model or of a model sharing a key with it, until commit.

The models serving the keys are read before the locks are taken, so they are read again under the locks (READ COMMITTED); a model that started serving one of the keys meanwhile is refused as a conflict to retry rather than locked out of order. A model deleted meanwhile is skipped; id itself must exist.

### `lockModelsOfKey`

lockModelsOfKey is lockKeyModels for an offering with no model: the locks of every model serving key, ascending, taken before the model-key lock.

### `keyModelsConflict`

keyModelsConflict maps domainmodel.ErrKeyModelsChanged to a conflict to retry.

### `keyModels`

keyModels is the ids, ascending, of the models that have an offering serving a model key of id's offerings (LockKeyModels adds id itself).

### `keysOf`

keysOf is the model keys of offerings, sorted, once each.

### `lockOffering`

lockOffering takes the lock that serializes writes to the offering and then reads the offering, so what the caller checks is what it writes. An offering with a model takes the model's row lock. One with no model takes the locks of every model serving its key, ascending (lockModelsOfKey), then the model-key lock inbox sync takes before it appends synced costs to such an offering, so the two never interleave, and a pause of it serializes with a write to another model's offering of the key, whose routing it changes. Either way, an offering that changed model between the first read and the lock is refused as a conflict.

### `mirrorScope`

mirrorScope names the offerings a sell edit affects, the only ones mirror writes. Mirroring an offering the edit did not touch would turn a sell price nobody chose for it into its billing price.

### `mirrorScope.targets`

targets are the offerings the edit names: an override written or closed, an offering mapped or activated. Each is mirrored to its resolved sell price even when it has no legacy price yet, since the administrator priced that offering.

### `mirrorScope.inheritors`

inheritors, for a model default edit, adds every offering that resolves to the default (it has no override) and already has a legacy price. One with no legacy price is left unpriced: before backfill it was unbillable, and a default edit aimed at the model does not make it billable; an override or activation of it does.

### `mirrorScope.projection`

projection is PRICE_SOURCE=offerings: provider_models.pricing is then only the rollback projection of the sell price, and EVERY inheritor gets the current default, legacy price or not, so a rollback to legacy charges what offerings charged.

### `sellEditScope`

sellEditScope is the mirror scope of a sell price write: the override's offering, or, for the model default (offeringID nil), the inheritors; projection is PRICE_SOURCE=offerings. PreviewPrice re-rates exactly the offerings this scope includes, so the preview's affected set is the set the write reprices.

### `Service.mirror`

mirror keeps the offerings in scope in step with their resolved sell price, inside the caller's transaction: provider_models.pricing is written (and marked manual) wherever it differs. An offering that resolves to no sell price is left exactly as it is, price and price source: its legacy price is all that prices it until it gets a version. Before cutover a write also appends a legacy cost equal to the sell price wherever the open legacy cost differs, so cost to serve stays equal to the price charged. Offerings outside scope are never written.

guard lists the offerings the caller just changed. Leaving one of them active but unpriced on a live model is refused, as go-live refuses it.

It returns the model keys of the offerings whose legacy price it changed: exactly the keys a sell price write or override close affects (keepRoutedBillable).

### `Service.legacyOpenCosts`

legacyOpenCosts reads the open costs of the offerings ids before cutover, when mirrorOffering also writes a legacy cost; nil after it.

### `Service.mirrorOffering`

mirrorOffering is the one write of a price to an offering's legacy price, which charging reads in this build: sell becomes pm's pricing, marked manual so native sync leaves it. Before cutover it also appends a legacy cost equal to sell wherever the open legacy cost (among openCosts, pm's open costs) differs, so cost to serve stays equal to the price charged. It reports whether pm's price changed: such a write can move what routing selects for pm's key and that key's model-wide rate (keepRoutedBillable).

### `Service.CreateModel`

CreateModel creates a draft model, optionally prefilled from a discovered row and with a first default sell price.

### `Service.UpdateModel`

UpdateModel changes a model's attributes. The public id can change only while the model is a draft; its offerings follow it.

- `before, err := s.readRouting(ctx, r, m)`: A draft's offerings are no routing candidates, but an active one counts in its key's model-wide rate, which admission charges a live offering of the key that has no legacy price of its own; moving them to the new id takes them out of the old key's rate, so the routed guard judges the old keys before and after, under the locks lockModel took. As for retiring (keepSurvivingRoutesBillable), a key nothing else serves is withdrawn with the offerings and allowed.
- `ids := make([]uint, 0, len(offerings))`: The key alone, by id: a legacy provider-model PATCH takes no model lock, so a struct written back from this read would undo token limits it committed meanwhile.
- `if err := r.Catalogs.SetPublicID(ctx, m.ID, newID); err != nil {`: The public id alone: legacy sync's refresh (Update) never writes it, so a struct it read before this rename cannot put the old id back beside offerings keyed to the new one.
- `cols := append(attributeColumns(a), domainmodel.ModelCatalogColumnStatus)`: Only the columns the request set, by name, so a clear (an empty family, a false capability) is written: a non-zero struct update would drop it.
- `if slices.Contains(cols, domainmodel.ModelCatalogColumnDisplayName) {`: Clients are shown the name stored on the offering.

### `refuseCollidingKeys`

refuseCollidingKeys refuses re-keying offerings to newID when two of them come from one provider: a provider carries one offering per model key (ux_provider_model_public_id on provider_id, model_public_id), so both would collide on newID. Legacy sync can link two upstream ids with different keys from one provider to one model, which a draft rename would collapse; the conflict names both offerings so the admin can delete one first.

### `GoLiveError`

GoLiveError refuses a lifecycle change to live: Blocks lists the failed checks.

### `Service.ChangeLifecycle`

ChangeLifecycle moves a model to live or retired. Going live runs the go-live checklist; a failed check refuses the change with a conflict whose cause is a \*GoLiveError. It returns the checklist's warnings.

- `ids := make([]uint, 0, len(in.Offerings))`: Going live makes the offerings routable: each priced one gets its current sell price as its rollback projection first, a row priced only by its versions included, so a rollback to legacy charges what offerings charges.
- `before, err := s.readRouting(ctx, r, m)`: Retiring takes the model's offerings out of every key's candidate set (domainmodel.RoutingCandidates), so a key another catalog, or a row with no model, still serves can be routed to an unbillable offering: the routed guard judges every key the model serves before and after (keepSurvivingRoutesBillable). A key nothing else serves is withdrawn with the model, which is what retiring is for.

### `Service.goLiveInput`

- `kr, err := s.readKeys(ctx, r, keysOf(offerings))`: Under the locks of every model serving the model's keys (lockModel), the key routing is read as the routed guard reads it (readKeys): every row serving each key the model publishes, whatever its model, so the checklist judges the offering inference would actually select, with the providers of all of them FOR SHARE: a provider disable committed first is seen, one that comes later waits for this transaction, so the checklist never passes on a provider that is being disabled.

### `Service.MapDiscovered`

MapDiscovered maps a discovered row to a new offering of the model, placed last in the order, active or not as asked.

- `var before *routing`: An active offering can become what routing selects for its key, the model's public id (keepRoutedBillable).
- `claimed, err := r.Discovery.SetMapped(ctx, d.ID, pm.ID)`: The model lock does not serialize two maps of one row to two models, so the row is claimed conditionally; losing the claim rolls back the new offering.

### `Service.RemapDiscovered`

RemapDiscovered maps a discovered row onto an existing offering of the model on the same provider, replacing the upstream id the offering forwards (provider_original_model_id) with the row's. It is how an administrator follows a provider that renamed a model: the offering keeps its id, public route, prices, cost history, order and state, and its missed syncs restart from zero, since they counted the old id. The rows mapped to it before, for the old id, are unmapped in the same transaction.

- `before, err := s.readRouting(ctx, r, m)`: The upstream id selects the dialect the offering is billed for (ServedDialect), so a remap can leave the offering routing selects unbillable (keepRoutedBillable). A remap keeps the offering's model key, so that one key is the key it affects.
- `if err := r.Discovery.UnmapOffering(ctx, pm.ID); err != nil {`: The rows mapped to the offering name the upstream id it no longer forwards: unmapped, they show as new or gone, and sync no longer reads their sightings or reported costs as the offering's.

### `lastPosition`

lastPosition is the position that puts a new offering last: one past the highest. When an offering has no position, a new one with none already sorts after it (ties go by id), so it gets none either.

### `Service.UpdateOffering`

UpdateOffering activates, deactivates, pauses, resumes or sets the token limits of an offering, writing only those columns (never its price). It refuses to pause or deactivate an eligible offering of a live model, or one with no model (which inference routes too), when the offering routing would then select for its model key among the key's whole candidate set (domainmodel.KeyRouting) is missing or not billable, and to resume or activate one when routing would then select an unbillable offering for a key that had a billable one (keepRoutedBillable). Either way only the offering's own model key is checked, and only when routing selected a billable offering for it before.

- `rt, err := s.offeringRouting(ctx, r, pm)`: An offering with no model is routed too (domainmodel.RoutingCandidates), so it is guarded like a live model's.
- `var deactivated uint`: keepRoutedBillable's rule, decided before the write: refused only when the key's routed offering is billable now and, with this one left out, would be missing or unbillable. Billable is judged at the price admission charges: the offering's own, or the model-wide rate of the key when it has none, which a deactivation (not a pause) can lower.
- `if rt.Routed(key, 0) != nil && rt.Routed(key, pm.ID) == nil {`: PRICE_SOURCE=offerings: the legacy column is not consulted. Inference routes only to offerings priced from their versions (pricesource.Candidate, D-6a1), so a pause or deactivation must leave the key an offering, and a priced one if it had one: an unpriced sibling does not count. The prices are the ones this transaction read under its locks (withPrices).
- `var served *domainmodel.ModelCatalog`: A resumed or activated offering can become what routing selects for its key, checked after the writes and the mirror.
- `if routedBefore, err = s.readUnlinkedRouting(ctx, r, pm.ID); err != nil {`: An offering with no model is routed too.
- `if ch.Active != nil && *ch.Active != pm.Active {`: Each attribute is written alone: a struct update would also write the price this read loaded, undoing a native-sync price committed since.
- `if err := r.Offerings.Pause(ctx, pm.ID, domainmodel.PausedReasonAdmin, *pm.PausedAt); err != nil {`: Already paused by sync: the explicit pause takes it over, so a later sighting no longer resumes it. paused_at stays when the offering stopped serving.
- `if pm.MissedSyncs != 0 {`: A resumed offering starts its missed-sync count again, so the next sync does not pause it straight back.
- `if activates && served != nil {`: An offering with no model has no sell price to mirror; it keeps its legacy price.
- `pm, err = loadOffering(ctx, r, offeringID)`: The response is the row as written, with any price committed since the read, not the struct this call loaded.

### `FirstOffering`

FirstOffering is the offering that serves first, with its sell price.

### `ReorderResult`

ReorderResult is a reorder's outcome: the offerings in their new order and the first eligible offering before and after (nil when none is eligible).

### `Service.Reorder`

Reorder sets the model's route order. offeringIDs must name every offering of the model exactly once.

### `Service.AppendSellPrice`

AppendSellPrice writes a new sell price version: the model default when offeringID is nil, otherwise that offering's override. An override mirrors that offering only; a default mirrors the offerings that inherit it and already have a legacy price (mirrorScope).

### `Service.AppendSellPriceIfOpen`

AppendSellPriceIfOpen is AppendSellPrice with an optimistic check: when expectedOpenVersionID is set, the target's open sell version (the default without offeringID, that offering's override with it) must still be that id under the model lock, 0 meaning none was open. Otherwise it is a conflict and nothing is written. expectedUpstream, with offeringID only, makes it conditional on the upstream id that offering forwards to (requireUpstream).

### `routing`

routing is what the routed guard reads for a write: the write's own rows (offerings: the model's offerings, or the one offering with no model) and the KeyRouting of their keys, every row serving each key whatever its model, its providers' active flags and its models' listing, the one inference candidate set definition shared with go-live and inbox sync (domainmodel.KeyRouting). Read under the locks of every model serving the keys (lockKeyModels, lockOffering).

### `routing.model`

model is the model read, whatever its lifecycle (readRouting); nil for an offering with no model, noModel, which inference routes like a listed model's offering (domainmodel.RoutingCandidates).

### `routing.prices`

prices are the resolved price versions of every row in Rows, read in the transaction under its locks, only with PRICE_SOURCE=offerings (offeringsMode): the guard then judges routable rows by them. Nil otherwise.

### `Service.offeringsMode`

offeringsMode reports PRICE_SOURCE=offerings, when admission prices from the offering versions and the guards judge them, not provider_models.pricing.

### `Service.withPrices`

withPrices reads, with PRICE_SOURCE=offerings, the resolved versions of every row rt's key routing holds, in the caller's transaction (one snapshot of what its locks keep still: offeringprice.Load).

### `routing.routable`

routable are the rows of key inference can route a request to in rt: routing candidates that are eligible on an active provider.

### `routing.pricedRoutable`

pricedRoutable reports whether key has a routable row, except the one given (0 for none), that PRICE_SOURCE=offerings routes to: priced from its versions (pricesource.Priced over rt.prices, read in the transaction).

### `Service.checkOfferingsPriced`

checkOfferingsPriced is the routed guard with PRICE_SOURCE=offerings: admission prices every routable offering from its own versions, whichever the route order picks, so the rule is the boot preflight's, kept by every write: a row routable after the write must have a model, a sell version that prices every unit its dialect requires and a cost version (pricesource.Problems). A row that already failed it before the write (in prior, which only a legacy-mode write could leave) is not this write's doing and is not refused. A key left with no routable row charges nobody anything wrongly: the writes that can empty one are retirement and renaming, which withdraw the key, and a pause or deactivation, which UpdateOffering refuses itself when it would. It runs under the same locks and after the same write as the legacy rule, and a refusal rolls the whole write back.

### `routing.own`

own is the ids of the model's offerings in this snapshot.

### `Service.readRouting`

readRouting reads routing's inputs for model m, whatever its lifecycle. A draft or retired model's offerings are no routing candidates (domainmodel.RoutingCandidates), but an active one still counts in the model-wide rate of its key (domainmodel.ModelKeyRate), which admission charges a live model's offering of the key that has no legacy price of its own; so a write to it (a deactivation, a price the mirror writes) can leave a live key's routed offering unbillable and is guarded the same way. Called under the locks of every model serving the model's keys (lockKeyModels), it reads the providers of every row serving them FOR SHARE (domainmodel.ReadKeyRouting), so the guard's inputs an admin write can change are fixed until the transaction ends. also are keys read beside the ones the model's offerings carry now: a rename's old keys, which they no longer carry after it (reread).

### `Service.readUnlinkedRouting`

readUnlinkedRouting reads routing's inputs for offering id, which has no model: inference routes an active offering with no catalog link like a listed model's (domainmodel.RoutingCandidates), so pausing or deactivating it can leave its key without a billable route, and resuming or activating it can make it the selected one. Called under lockOffering's locks.

### `Service.offeringRouting`

offeringRouting is the routing a write to pm reads: its live model's (readRouting; nil when the model is not served) or, for an offering with no model, its own (readUnlinkedRouting).

### `Service.reread`

reread reads rt's routing again, after the write, for the model's keys and keys, the keys the guard judges.

### `Service.readKeys`

readKeys reads the KeyRouting of keys (domainmodel.ReadKeyRouting), the providers FOR SHARE.

### `beforeView`

beforeView is the routing before the write for the guard's comparison: the model's own rows (own, the ids of its offerings before or after) as the before snapshot read them, every other row serving a key as the after snapshot read it, with the providers and model listings of both (the after read's where both read one). A row of another model is not this write's to change, so a commit on it between the two reads (a legacy write takes no model lock) moves both views alike and is not taken for this write's doing.

### `Service.keepRoutedBillable`

keepRoutedBillable is the one rule every admin write to a live model's offerings is checked against: sell price writes, override closes, resumes, activations, maps as active and remaps here, pauses and deactivations in UpdateOffering the same way before their write. Under the locks of every model serving the keys (lockKeyModels), after the write (and its mirror), for each model key the write affects it refuses when the offering routing selected for the key before the write (RoutedOffering, which reads the mirrored prices) was billable and the one it selects now is missing or not billable: admission would refuse every request routed to it, whether or not a sibling is billable. Routing selects among the key's whole inference candidate set (routing.candidates): the eligible rows of every listed model serving the key, not only this model's, since legacy sync can attach one key to several models. Billable is judged at the price admission charges (domainmodel.AdmissionBillable): the offering's own legacy price when it has one, else the model-wide rate of its key, the per-unit maximum over every active row serving the key, on an active provider or not (domainmodel.ModelKeyRate), before the write (beforeView) and after it. A key whose routed offering was not billable before, or a key the write does not touch, is not refused: the write leaves its routing no worse. keys are the affected keys: for a sell price write or an override close, the keys whose legacy price (provider_models.pricing) the mirror changed, as mirror returns them, which are also every key whose model-wide rate the mirror can move, since that rate reads only rows of the key; a write committed meanwhile by someone else is not this write's doing. change names the write in the refusal ("this price", "resuming this offering").

### `Service.keepSurvivingRoutesBillable`

keepSurvivingRoutesBillable is keepRoutedBillable for a write that withdraws the model's offerings from keys (retiring it, or renaming a draft, which moves them to the new id): a key left with no eligible offering at all is withdrawn with them and allowed; a key that another catalog's offering, or one with no model, still serves must still route to a billable one when it did before.

### `Service.checkRoutedBillable`

checkRoutedBillable is the one before/after rule of keepRoutedBillable; withdrawn allows a key that ends with no eligible offering.

- `keys = append(keys, keysOf(before.offerings)...)`: Every key of the model's offerings: a sell or cost write changes what admission charges on all of them, whatever the legacy mirror wrote.
- `priorPrices := map[uint]offeringprice.Resolved{}`: The prior prices as beforeView takes the rows: the model's own from before the write, every other row's from after it.

### `openSellVersionID`

openSellVersionID is the id of the open sell version for the target, the model default when offeringID is nil, else that offering's override; 0 when none is open.

### `requireOpenSellVersion`

requireOpenSellVersion is the stale-version rule of every sell-price write (an append, an override close): when expected is set, the target's open sell version (openSellVersionID) must still be that id, 0 meaning none was open. Called under the model lock, so no other sell write to the model commits between the check and the write. nil skips the check.

### `errStaleSellPrice`

errStaleSellPrice is the 409 of a sell-price write over a price other than the one its caller read. The console tells it apart from the write's other 409s by this error code.

### `ErrStaleUpstreamCode`

ErrStaleUpstreamCode is the error code of requireUpstream's 409.

### `requireUpstream`

requireUpstream refuses, with a 409 nothing is written under, a write conditional on the upstream id the caller read (expected, nil when the write is not) once the offering forwards to another one. A price or token limits derived from one upstream model must never land on an offering remapped to another (MapDiscovered) after the caller read it. pm is read under lockOffering's or lockModel's locks, which the remap takes too, so a remap commits before the check or waits for the write.

### `Service.CloseSellOverride`

CloseSellOverride removes an offering's override, so it inherits the model default again.

### `Service.CloseSellOverrideIfOpen`

CloseSellOverrideIfOpen is CloseSellOverride with AppendSellPriceIfOpen's optimistic check: when expectedOpenVersionID is set, the offering's open override must still be that version under the model lock, or the close is a conflict and nothing is written. A confirmation opened on an older override therefore never closes a newer one.

### `Service.SetUnlinkedOfferingPrice`

SetUnlinkedOfferingPrice writes the price of an offering no model is linked to. Inference routes such an offering like a listed model's (domainmodel.RoutingCandidates) and charges its legacy price, but it has no sell versions (model_sell_prices needs a model): the backfill leaves an offering whose routing name is longer than a model id unlinked, and the legacy provider-model PATCH no longer writes prices. This is its price write, guarded as a sell-price write is:

- expected is the price the caller read; under the locks of every model serving the offering's key (lockOffering), a price that is no longer that one is the stale-version 409 and nothing is written;
- the price is written by mirrorOffering, the write a sell price's mirror makes (manual, a legacy cost before cutover);
- keepRoutedBillable refuses a price that leaves the key's routed offering unbillable when it was billable.

An offering of a model is refused with 409: its price is that model's sell price or override.

### `priceChangedRow`

priceChangedRow returns the discovered row from the provider's "price changed" view, or nil when it is not in it.

### `openManualCostID`

openManualCostID is the id of the row's open manual cost, nil when it has none. A manual cost, when open, is always the cost in effect.

### `SeenCosts`

SeenCosts are the cost versions a price-changed row showed when the admin decided. A nil id was not sent and is not checked.

### `SeenCosts.matches`

matches reports whether every id sent is still the row's: the newest synced cost and the cost in force.

### `Service.AppendManualCost`

AppendManualCost sets an offering's cost by hand. It is refused until PRICE_SOURCE=offerings.

### `Service.RevertCostToSynced`

RevertCostToSynced closes the offering's manual cost, so the synced one applies. It is refused until PRICE_SOURCE=offerings.

- `before, err := s.offeringRouting(ctx, r, locked)`: Closing the manual cost of a routable offering whose only open cost it is would leave it routable with no cost version: refused (409) by the routed guard, and the close is rolled back with the version kept.

### `Service.IgnoreDiscovered`

IgnoreDiscovered hides a discovered row from the "new" view.

- `changed, err := r.Discovery.SetIgnored(ctx, discoveredID)`: The conditional UPDATE decides, not an earlier read: a concurrent ignore waits for this one's row lock and then changes nothing.
- `return d, nil`: A repeat ignore changes nothing, so it writes no audit entry.

### `Service.DecideCost`

DecideCost answers a "price changed" row. accept closes the manual cost so the newly synced one applies (refused until PRICE_SOURCE=offerings, like any cost edit); keeping leaves the manual cost. Both record the synced version as seen, so the row leaves the view.

Both take the offering's model lock, like every other price write, and re-read the row under it: when a manual cost was set or closed, or sync appended a newer synced cost, since the decision was read, nothing is written and the caller is told to reload. When the caller names the versions it showed (seen), they must still be the row's newest synced cost and cost in force, so a decision is never recorded against a version the admin did not see.

## views.go

### `OfferingView`

OfferingView is an offering as the admin area shows it.

### `OfferingView.Provider`

Provider is nil when the provider was deleted.

### `OfferingView.Eligible`

Eligible: active, not paused, on an active provider. The model's own lifecycle is not part of it.

### `ModelView`

ModelView is a model with its offerings in route order.

### `UnitRange`

UnitRange is the lowest and highest amount of one price unit.

### `ModelSummary`

ModelSummary is one row of the model list.

### `ModelSummary.DefaultSell`

DefaultSell is the open model default; nil when there is none.

### `ModelSummary.CostRange`

CostRange spans the costs in effect of the model's offerings, per unit.

### `ListFilter`

ListFilter narrows the model list. Zero values do not filter.

### `Service.resolve`

resolve reads the offerings' open price versions straight from the repository. The admin views never use the inference path's cached resolver: its cache is per process, and a price write invalidates only the writing replica's, so another replica could give a stale editor back the version whose write just failed.

### `Service.ListModels`

ListModels lists the models with their default sell price, cost range and offering counts.

### `Service.GetModel`

GetModel returns a model and its offerings in route order, each with its resolved prices and eligibility.

### `Service.GetOffering`

GetOffering returns one offering with its resolved prices.

### `Service.OfferingViews`

OfferingViews resolves offerings the service just returned.

### `SellHistory`

SellHistory is a model's sell-price versions: the default's and each override's, newest first.

### `Service.SellPriceHistory`

SellPriceHistory returns the model's sell-price history.

### `Service.CostHistory`

CostHistory returns an offering's cost versions, newest first.

### `Service.Discovery`

Discovery runs one inbox view, for one provider or all.

### `Service.PreviewPrice`

PreviewPrice re-rates the last 30 days of usage of the offerings a sell price write would reprice, its mirror scope (sellEditScope): the one offering for an override, or, for the default, every inheriting offering that already has a legacy price (under PRICE_SOURCE=offerings, every inheriting offering: the write projects the default onto each). Before the cutover an inheritor with no legacy price is shown unaffected, because the default write leaves it unpriced. Decision-less usage is matched by each affected offering's own routing key and provider, so an offering keyed differently from the model's public id keeps its fallback rows. The old price is what admission charges today: provider_models.pricing until PRICE_SOURCE is offerings, the resolved sell price after it. Before cutover an offering with no legacy price is charged the model-wide rate of its key (legacyModelKeyRates), so its traffic is re-rated wherever the write moves that rate, also an unpriced row of another model, or of none, serving an edited key; offering ids still lists only the offerings the write prices.

- `all := make([]offeringprice.PreviewOffering, 0, len(offerings))`: Every offering goes to the previewer, the unaffected ones at their current price, so a provider serving the model at more than one price is seen as ambiguous whichever offering is previewed.
- `legacyAdmission := !s.costEditsAllowed()`: Before cutover inference bills from the legacy price, which can differ from the sell price (an offering not yet backfilled has none), so the baseline is the rate actually charged.
- `old, next = keyOld[pm.ModelPublicID], keyNew[pm.ModelPublicID]`: Admission prices an unpriced serving row at the model-wide rate of its key, which the write can move.
- `for _, row := range outside {`: An unpriced row of another model, or of none, serving an edited key is charged the same model-wide rate, so its traffic is re-rated wherever the write moves that rate.

### `Service.legacyModelKeyRates`

legacyModelKeyRates is the model-wide rate admission falls back to before cutover for a serving row with no price of its own (pricing.DBSource.LookupCatalog): per unit, the highest amount across every active row sharing the key, whatever its model. It returns that rate, before the write and after it (the offerings in scope then priced at price), for every key the write edits (an offering in scope serves it) and every key of the model's unpriced offerings, and outside: the rows with no legacy price serving one of those keys that are not the model's offerings, of another model or of none, charged the same rate.

- `return before, after, nil, nil`: An empty ModelPublicIDs filter reads every row.

### `maxRate`

maxRate is the model-wide rate of the rows' key (domainmodel.ModelKeyRate, the rate admission falls back to), a row in override priced at price instead of its own.

## publish.go

### `Service.Publish`

The steps a person takes in the Models area, for many models in one call: a setup with 24 models would otherwise be about 200 requests, past the request limit. Each step is its own transaction with its own audit entry, so what was saved before a failure stays, and running it again continues.

### `needsCost`

A new model has no cost, and it cannot serve without one, so it takes the price. A cost that was the same as the price before a change follows it. A cost from the provider or one set by hand stays.
