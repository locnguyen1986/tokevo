# tokevo-services/services/core/internal/domain/catalog/catalogadmin: tests

## fakes_test.go

### `store`

store is an in-memory catalog. The fake unit of work snapshots it before fn and restores the snapshot when fn fails, so a test sees exactly what a rolled-back transaction leaves.

### `store.failMirror`

failMirror makes SetPricingMirror fail, to test a rollback.

### `store.deleted`

deleted holds "providerID/key" of soft-deleted offerings.

### `store.locks`

locks counts LockForUpdate calls per model.

### `store.keyLocks`

keyLocks records the model keys LockByModelKey was called with.

### `store.viewReads`

viewReads records, per ListView call, whether it ran in a transaction and how many model locks were held then.

### `store.afterViewRead`

afterViewRead, when set, runs once after the first ListView call made outside a transaction: a concurrent write between a read and a decision.

### `store.afterOfferingRead`

afterOfferingRead, when set, runs after every offering read by id; it gets the read's number, from 1, to act as a write another writer commits between the service's last read and its update.

### `store.afterLock`

afterLock, when set, runs once after the first LockForUpdate: a write another writer commits while the service takes its locks.

### `catalogRepo.Update`

Update writes non-zero fields only, as the repository's struct update does: a cleared string, nil pointer or false flag is dropped.

### `catalogRepo.SetPublicID`

SetPublicID writes the public id alone, as the repository does.

### `catalogRepo.UpdateEditableColumns`

UpdateEditableColumns copies only the named columns, zero values included, as the repository's column-scoped write does.

### `offeringRepo.FindByFilter`

- `if f.ModelPublicIDs != nil && len(*f.ModelPublicIDs) > 0 && !slices.Contains(*f.ModelPublicIDs, pm.ModelPub...`: As the repository: an empty list does not filter.

### `discoveryRepo.ListView`

ListView implements the "price changed" view the way the SQL does; the other views are empty.

## golive_test.go

### `readyInput`

readyInput is a draft model that passes every check, under legacy admission: one active offering on an active provider with a legacy price, a default sell price, and a cost the sell prices.

### `TestGoLiveBlockingRules`

- `"per_request legacy price only": {func(in *GoLiveInput) {`: Text admission refuses a catalog with no completion-token rate, so a per_request or prompt-only legacy price is no billing price.

### `TestGoLiveIgnoresIneligibleOfferingCosts`

An ineligible offering's cost is not checked: it serves nothing.

### `TestGoLiveLegacyBillingPrice`

Under legacy admission one billable eligible offering is enough; another eligible one with no legacy price only warns, since its requests go unbilled. After cutover admission reads the versioned price, so neither applies.

### `TestGoLiveBillabilityMessageNamesTheDialectUnits`

A billability refusal names the units the offering's own dialect needs, not the text units.

### `TestGoLiveBlocksWhenRoutingSelectsAnUnbillableOffering`

Under legacy admission go-live is decided by the offering routing selects for each model key (domainmodel.RoutedOffering), not by whether some eligible offering is billable: a cheaper prompt-only sibling is selected (lowest legacy line) and admission refuses its text requests without trying the complete offering, so it blocks, naming that offering, its key and its dialect's units. Priced above the complete one it is not selected and only warns.

### `TestGoLiveBlocksTheUnbillableKeyAmongSeveral`

Go-live checks every model key the eligible offerings serve, not only the first: with acme/m routed to a complete offering and acme/m-mini routed to a prompt-only one, it blocks naming acme/m-mini, its routed offering and the units it lacks, and nothing about acme/m.

### `TestGoLiveJudgesTheRoutedOfferingAtTheModelKeyRate`

Under legacy admission an eligible offering with no legacy price is admitted at the model-wide rate of its key (domainmodel.ModelKeyRate), read over every active row serving the key, here one on a disabled provider of another model. Complete, that rate bills the routed unpriced offering: no block and no warning. Prompt-only, it blocks and warns.

- `disabled.Pricing = lines(domainmodel.Per1KPromptTokens, 300, domainmodel.Per1KCompletionTokens, 500)`: An inactive row prices nothing for admission.

### `TestGoLiveChecksEveryCatalogServingTheKey`

Going live judges the offering inference would select among every row serving each key the model publishes, not only the model's own: here the model's billable 9-rate offering competes with another listed catalog's prompt-only 5-rate offering of the same key, which routing selects and admission refuses for text, so the go-live is blocked. A draft catalog's offering is no candidate.

- `competitor.ModelCatalogID = nil`: An unlinked row is routed too.
- `competitor.ModelCatalogID = &other`: A draft catalog's offering is hidden from inference: no block.

### `TestGoLiveChecksAnAlternateKeyAgainstOtherCatalogs`

A second key the model's offerings carry is checked against its own candidate set too.

## offerings_guard_test.go

PRICE_SOURCE=offerings: routable ⇒ priced, kept in every write

After the cutover admission prices every routable offering from its own versions. The boot preflight establishes "every routable offering has a model, a sell version that bills its dialect and a cost version"; these tests pin that every catalog admin write keeps it inside its own transaction: a write that would break it answers 409 and is rolled back.

### `pricedCutover`

pricedCutover is newHarness after the cutover with the model default sold at prompt(100) and a manual cost on the two active offerings, 10 and 11: both routable offerings pass the preflight. 12 is inactive, with no cost.

### `TestOfferingsRevertingTheOnlyCostConflictsAndKeepsIt`

TestOfferingsRevertingTheOnlyCostConflictsAndKeepsIt: closing the manual cost of a routable offering that has no other cost version is refused, and the version stays open. With a synced cost beside it the revert goes through.

### `TestOfferingsASellPriceThatDoesNotBillTheDialectConflicts`

TestOfferingsASellPriceThatDoesNotBillTheDialectConflicts: a default sell price missing a unit text admission requires would leave both routable offerings unbillable.

- `for _, id := range []uint{10, 11, 12} {`: The guard judges every key of the model, not only those whose legacy mirror the write changed: here the mirror already holds that price, so it changes nothing, and the write is still refused.

### `TestOfferingsPausingIgnoresTheLegacyColumn`

TestOfferingsPausingIgnoresTheLegacyColumn pins that once prices come from offerings a pause or deactivation is judged without provider_models.pricing. The remaining offering's legacy price is empty and, with 10 deactivated, no active row of the key gives it a model-wide rate, which the legacy rule refuses; under offerings only "the key keeps an offering" counts, and pausing the last one is refused.

### `TestOfferingsPausingOntoAnUnpricedSiblingConflicts`

TestOfferingsPausingOntoAnUnpricedSiblingConflicts, the pause case: 11 is eligible but its only cost version was closed, so inference would not route to it (D-6a1). Pausing or deactivating 10, the key's only priced offering, is refused and rolled back; an unpriced sibling does not count.

### `TestOfferingsGoLiveNeedsACostVersion`

TestOfferingsGoLiveNeedsACostVersion: under offerings going live makes the model's offerings routable, so each needs a cost version too.

### `TestOfferingsDefaultSellProjectsOntoEveryInheritor`

TestOfferingsDefaultSellProjectsOntoEveryInheritor: after the cutover provider_models.pricing is the rollback projection, so a default sell write projects onto EVERY inheritor, including one priced only by its versions (no legacy price), and the preview names the same set the write reprices.

### `TestOfferingsGoLiveProjectsAVersionOnlyRowBeforeItIsRoutable`

TestOfferingsGoLiveProjectsAVersionOnlyRowBeforeItIsRoutable: a draft model whose offering has sell and cost versions but no legacy price goes live with its projection written in the same transaction, so a rollback to legacy finds it priced.

### `TestOfferingsKeepTheLegacyMirrorForRollback`

TestOfferingsKeepTheLegacyMirrorForRollback is the rollback guarantee: after the cutover a sell price still writes provider_models.pricing (the compatibility projection), so switching PRICE_SOURCE back to legacy charges the latest sell price, not a stale one.

- `h.cutover = false`: Rolled back to legacy, the guards judge that column again and pass.

## peer_replica_test.go

Another core replica prices from what this one wrote

Two core replicas share one database, and a price write runs its invalidation hook only on the replica that wrote it. The peer below is a second replica's inference price source: warmed before the write and never told about it. Since the resolver keeps no cache, its next request is priced at the versions open in the database.

### `peerSource`

peerSource is a second replica's PRICE_SOURCE=offerings price source over the harness's store.

### `peerServes`

peerServes is the offering the peer routes a request for offering id to, as inference selects it among that one candidate.

### `TestPeerReplicaChargesANewlyPublishedSell`

TestPeerReplicaChargesANewlyPublishedSell: the writer publishes a new sell version; the peer, warmed on the old one, charges the new one on its next request.

### `TestPeerReplicaSeesTheCostDecideCostClosed`

TestPeerReplicaSeesTheCostDecideCostClosed: DecideCost (accept) closes the manual cost the peer was warmed on; the peer's next request records the synced cost now in force, never the closed version.

### `TestPeerReplicaStopsRoutingToAnOfferingWhoseOnlyCostClosed`

TestPeerReplicaStopsRoutingToAnOfferingWhoseOnlyCostClosed: the only cost version of the peer's warm offering is closed by another replica (here straight in the store, as no guarded admin write may close it); the peer no longer treats it as priced and routes to its priced sibling (D-6a1).

### `TestOfferingsSellPublishMovesTheProjectionRealtimeCharges`

TestOfferingsSellPublishMovesTheProjectionRealtimeCharges is decision D-6a2: realtime stays on legacy pricing under PRICE_SOURCE=offerings, selecting by provider_models.pricing as legacy does (routingcost.Select with no request decision is LegacySelect). Each sell publish (a model default, then an override) moves that column, the projection, to the offering's current sell price, so the offering the legacy selection picks is charged exactly the sell version offerings would charge for it.

- `check("an override on the picked offering", 11, 250)`: 10 is now dearer than 11, which inherits 250: legacy selection moves.

## preview_test.go

### `TestPreviewPriceExcludesAmbiguousFallbackRows`

One provider serves the model through two offerings at different prices. Previewing an override on either one leaves the provider's decision-less rows out and counts them, because no one price applies to them.

- `sibling.ProviderID = 70`: offerings 10 and 11 now share provider 70
- `{ChosenOfferingID: uptr(11), PromptTokens: 1000, Settled: true, RecordedUSD: decimal.RequireFromString("0.0...`: Chosen by offering 11 through a routing decision.
- `{ProviderID: uptr(70), ModelKey: "acme/m", PromptTokens: 1000, Settled: true, RecordedUSD: decimal.RequireF...`: No decision, provider 70: offering 10 or 11, at 2000 or 7000.
- `for name, pair := range map[string][2]decimal.Decimal{`: Only the decision row: 1000 tokens at $0.007/1K now, $0.009/1K proposed.
- `usage.rows = usage.rows[1:]`: The default preview covers offering 10, the sibling with no override: the same rows are just as ambiguous.

### `TestPreviewPriceKeepsFallbackRowsAtOnePrice`

Two offerings of one provider at the same price leave its decision-less rows unambiguous: they are re-rated as before.

### `TestPreviewPricePassesEachOfferingsKey`

Each affected offering's own routing key reaches the usage reader with its provider, so fallback rows recorded under a key other than the model's public id are read.

### `TestPreviewPriceAffectsWhatTheWriteMirrors`

The preview's affected offerings are the ones the write reprices: a default skips an inheritor with no legacy price, as its mirror does, and an override names its offering even when it has none.

### `TestPreviewPriceBaselineIsWhatAdmissionCharges`

Before cutover admission charges provider_models.pricing, so the preview's current price is that legacy rate, not the resolved sell price: an override equal to a legacy rate with no sell version shows no change. After cutover the resolved sell price is the baseline.

- `h.s.sells = append(h.s.sells, domainmodel.SellPriceVersion{ID: 900, ModelCatalogID: h.modelID, ProviderMode...`: With a sell version different from the legacy rate, the legacy rate is still the baseline before cutover.

### `TestPreviewPriceUnpricedRowUsesModelWideRate`

Before cutover admission prices a serving row with no legacy price at the model-wide rate of its key: the highest amount per unit across the active rows. Its traffic is re-rated at that rate before and after the write, so raising a cheaper offering below the dearest one shows no change for it, and raising the dearest moves it.

- `set(11, domainmodel.Pricing{}, true)`: serves at the model-wide rate
- `res, ids, err := h.svc.PreviewPrice(ctx(), h.modelID, uptr(10), prompt(2000))`: 10 goes from 1000 to 2000; the dearest active row still prices 3000.
- `res, ids, err = h.svc.PreviewPrice(ctx(), h.modelID, uptr(12), prompt(5000))`: 12, the dearest, goes to 5000: the rate 11 is charged moves with it.
- `if res, _, err = h.svc.PreviewPrice(ctx(), h.modelID, uptr(12), prompt(500)); err != nil {`: 12 drops below 10: the model-wide rate falls to 10's 1000.

### `TestPreviewPriceReratesUnpricedRowsOutsideTheModel`

The bot's scenario for N4: raising the rates of the dearest offering, on a disabled provider, moves the model-wide rate of acme/m, which admission charges every unpriced row serving the key, also one of another model and one of no model. Their traffic is re-rated at the old and the new rate; offering ids still lists only the priced offering. A write that leaves the rate alone does not read their usage.

- `if _, _, err := h.svc.PreviewPrice(ctx(), h.modelID, uptr(10), prompt(2000)); err != nil {`: 10 goes from 1000 to 2000; 11 still prices 3000: the rate is unmoved.

## service_test.go

### `prompt`

prompt is a text price charging amount per 1K prompt and per 1K completion tokens: both are units text admission requires (domainmodel.PricesRequiredUnits).

### `newHarness`

newHarness is a live model "acme/m" (id 1) with three offerings on active providers: 10 and 11 active, 12 inactive. No sell or cost versions yet; each offering has a legacy price of 1, as a backfilled key that was billable before has.

### `harness.assertMirror`

assertMirror checks that every offering's pricing equals its resolved sell price (empty when not priced) and is marked manual.

- `continue`: left alone: see TestMirrorLeavesUnpricedSiblingsAlone

### `TestMirrorFollowsEverySellPriceWrite`

- `if _, err := h.svc.AppendSellPrice(ctx(), "5", 1, nil, prompt(100), "launch"); err != nil {`: A default reaches every inheriting offering.
- `if _, err := h.svc.AppendSellPrice(ctx(), "5", 1, uptr(11), prompt(300), "premium"); err != nil {`: An override reaches its offering only.
- `if _, err := h.svc.AppendSellPrice(ctx(), "5", 1, nil, prompt(150), "reprice"); err != nil {`: A new default changes the inheriting offerings, not the overridden one.
- `if _, err := h.svc.CloseSellOverride(ctx(), "5", 11, "back to default"); err != nil {`: Closing the override returns the offering to the default.
- `if _, err := h.svc.UpdateOffering(ctx(), "5", 12, OfferingChange{Active: ptrBool(true)}, "enable"); err != ...`: Activating an offering mirrors too.

### `TestAppendSellPriceChecksTheExpectedOpenVersion`

expected_open_version_id guards each target separately: 0 means none open, a stale id is a conflict that writes nothing, nil skips the check.

- `_, err = h.svc.AppendSellPriceIfOpen(ctx(), "5", 1, uptr(11), uptr(def.ID), nil, prompt(300), "wrong target")`: The override target has no open version yet, whatever the default is.
- `_, err = h.svc.AppendSellPriceIfOpen(ctx(), "5", 1, nil, uptr(def.ID), nil, prompt(120), "automated")`: An automated write that inspected the first default loses to the reprice.

### `TestCloseSellOverrideChecksTheExpectedOpenVersion`

Closing an override takes the same expected-version check as an append: a confirmation opened on override A does not close override B, published after it, and the offering keeps B's price; one opened on B closes it. A close of an already closed override is stale too, and nil skips the check.

### `TestSellPriceBeforeCutoverAppendsLegacyCosts`

- `before := len(h.s.costs)`: An unchanged sell price appends no second legacy version.
- `h.cutover = true`: After cutover a sell price leaves costs alone.

### `TestLastEligibleOfferingCannotBePausedOrDeactivated`

- `pm, err := h.svc.UpdateOffering(ctx(), "5", 10, OfferingChange{Paused: ptrBool(true)}, "maintenance")`: 10 and 11 are eligible: pausing one is fine.
- `_, err = h.svc.UpdateOffering(ctx(), "5", 11, OfferingChange{Paused: ptrBool(true)}, "maintenance")`: 11 is now the last eligible offering.
- `if _, err := h.svc.UpdateOffering(ctx(), "5", 10, OfferingChange{Paused: ptrBool(false)}, "done"); err != n...`: Resuming 10 makes 11 pausable again.
- `m := h.s.models[1]`: A model that is not live has no floor.

### `TestLastEligibleOfferingOfEachModelKeyCannotBePaused`

The floor is per model key: inference resolves by key, so an eligible offering under another key of the same model does not let the key's only eligible offering be paused or deactivated.

- `_, err := h.svc.UpdateOffering(ctx(), "5", 11, OfferingChange{Paused: ptrBool(true)}, "maintenance")`: 10 and 11 are both eligible but serve different keys.
- `twelve := h.s.offerings[12]`: An eligible same-key offering is a replacement.

### `TestPublicIDLockedAfterDraft`

- `m = h.s.models[1]`: The same id is a no-op, not a conflict, even after draft.

### `TestMapDiscoveredPlacesTheOfferingLast`

- `requireType(t, err, platformerrors.ErrorTypeNotFound)`: provider 99 does not exist

### `TestMapDiscoveredBoundsTheListingText`

A discovered row whose listing text does not fit the offering's columns still maps: the display name is cut on a rune boundary and NUL bytes are dropped, as sync bounds an exact match.

### `TestRemapDiscoveredReplacesTheUpstreamID`

A provider renamed the model: the replacement upstream id cannot become a new offering, because offering 10 holds the provider's slot for the key, but mapping it onto offering 10 replaces the id 10 forwards and keeps its public route, prices, order and state.

### `TestAdminPauseTakesOverASyncPause`

An explicit pause of an offering sync already paused becomes an admin pause, so the next listing that includes it does not resume it.

### `TestMirrorLeavesUnpricedSiblingsAlone`

An offering with a legacy price and no sell version keeps its price and price source when a sibling's price is written: the mirror only writes offerings it can price.

### `TestCloseOnlyOverrideOfLiveActiveOfferingConflicts`

Closing the only override of an active offering on a live model with no default would leave it unpriced: refused, like go-live.

- `m := h.s.models[1]`: With the model retired the floor does not apply.

### `TestActivateUnpricedOfferingOnLiveModelConflicts`

Activating an offering that would be unpriced on a live model is refused.

### `TestWritesTakeTheModelLock`

Every write locks the model row first.

### `TestAdminResumeResetsMissedSyncs`

An admin resume restarts the missed-sync count, so the next sync does not pause the offering straight back.

### `harness.priceChanged`

priceChanged maps discovered row 60 to offering 10 and gives the offering a synced cost, a manual cost over it and then a newer synced cost, so the row is in the "price changed" view. It returns the manual and newer synced versions.

### `harness.requireLockedReread`

requireLockedReread checks that DecideCost locked the offering's model and re-read the row in the transaction after taking the lock.

### `TestDecideCostRefusesWhenPricesChangedSinceTheRead`

A write that lands between the read and the decision makes the decision stale: nothing is closed or acknowledged and the caller gets a 409.

### `TestDecideCostLocksAModelLessOfferingByItsModelKey`

An offering with no model is locked by its model key, as inbox sync locks it, after the row locks of the models serving that key (here the harness model's other offerings carry acme/m), taken first in ascending id (domainmodel.LockKeyModels), so it serializes with writes to those models that change the key's routing.

### `TestDecideCostChecksTheSeenVersions`

The versions the admin saw bind the decision: a stale seen synced or effective id is a 409 that writes nothing; matching ids decide.

### `TestPriceChangedShowsSyncedCostsOverALegacyCost`

An offering with only a legacy cost shows each new synced cost as a price change against the legacy one until it is acknowledged.

### `TestSellEditMirrorsOnlyTheOfferingsItAffects`

A sell edit mirrors only the offerings it affects: an override its own offering, a default the inheriting offerings that already have a legacy price. A legacy-unpriced offering is priced only by an edit naming it.

- `if _, err := h.svc.AppendSellPrice(ctx(), "5", 1, nil, prompt(100), "launch"); err != nil {`: A default edit skips the legacy-unpriced inheritor.
- `drifted := h.s.offerings[12]`: An override of offering 10 writes 10 only, even where 12's legacy price has drifted from the default it inherits.
- `if _, err := h.svc.CloseSellOverride(ctx(), "5", 10, "back"); err != nil {`: Closing 10's override mirrors 10 only.
- `if _, err := h.svc.AppendSellPrice(ctx(), "5", 1, uptr(11), prompt(200), "price 11"); err != nil {`: An override naming the legacy-unpriced offering prices it.

### `TestUpdateOfferingNeverWritesBackAStalePrice`

UpdateOffering writes only the columns it changes: a price native sync commits after the admin read survives an activation and a token-limit edit.

- `raceOn := func(id uint) func(*store, int) {`: lockOffering reads the offering, locks, and reads it again; the price lands after that second read, just before the write.
- `h.s.afterOfferingRead, h.s.offeringReads = raceOn(10), 0`: Deactivating 10 (11 stays a priced replacement) leaves the price too.

### `TestLastEligibleNeedsABillableReplacement`

A replacement must be billable at the price admission charges it: an eligible same-key sibling with no legacy price is admitted at the model-wide rate of the key (domainmodel.ModelKeyRate), the maximum over the key's active rows. Deactivating the only priced offering takes its price out of that rate and is refused; pausing it leaves the row active, its price still in the rate, and is allowed.

- `if _, err := h.svc.UpdateOffering(ctx(), "5", 11, OfferingChange{Paused: ptrBool(true)}, "maintenance"); er...`: The unpriced offering itself can go: 10 still serves the key billably.

### `TestLastEligibleNeedsEveryRequiredUnitPriced`

A sibling priced per request only is no replacement for a text model: text admission requires a completion-token rate.

### `TestGoLiveNeedsAnOfferingAdmissionCanPrice`

A draft whose first offering was mapped active before the model had a default has no legacy price: the default does not write one (it targets the model), so go-live refuses until an override, equal to the default as a seed writes it, prices that offering.

- `if _, err := h.svc.AppendSellPrice(ctx(), "5", m.ID, &pm.ID, prompt(100), "seed"); err != nil {`: An override on the offering, at the default's price, prices it.

### `TestUpdateModelPersistsClears`

A PATCH that clears an attribute writes the clear: an empty family and a false capability reach the store, and the attributes not sent are kept.

### `TestPublicIDThatRoutesToAnotherModelIsReserved`

A public id that is already an offering's model key on another model (or on none) is refused for create, rename, map and go-live.

- `h.s.offerings[22] = domainmodel.ProviderModel{ID: 22, ProviderID: 72, ModelCatalogID: &other, ModelPublicID...`: Legacy sync keys an unrelated offering by the draft's public id after the draft was created: mapping and go-live refuse.

### `TestSellPriceWriteKeepsTheLastBillableOffering`

A sell price write that would leave a live model's key with no eligible offering pricing every unit admission requires is refused and rolled back, override or default; one that keeps such an offering is accepted.

- `if _, err := h.svc.UpdateOffering(ctx(), "5", 11, OfferingChange{Paused: ptrBool(true)}, "maintenance"); er...`: 11 is paused: 10 is the key's only eligible, billable offering.
- `if _, err := h.svc.AppendSellPrice(ctx(), "5", 1, uptr(10), prompt(7), "reprice"); err != nil {`: A complete price is accepted.
- `h = newHarness(t)`: With 11 eligible and billable, 10 may lose a unit.

### `TestSellPriceWriteKeepsTheRoutedOfferingBillable`

Legacy routing selects one offering per key, the lowest priced line (routingcost.LegacySelect), and admission refuses a request on it unless it is billable, whatever its siblings price. A sell price write or override close that makes the selected offering unbillable is refused even though a billable sibling remains.

- `h := newHarness(t)`: The cheaper offering 10 loses its completion rate at a lower prompt rate: it stays selected, 11 is a complete but unused backup.
- `h = newHarness(t)`: A sibling made cheaper but unbillable takes the selection.
- `if _, err := h.svc.AppendSellPrice(ctx(), "5", 1, uptr(11), promptOnly(50), "dearer, prompt only"); err != ...`: Priced above the billable offering it is not selected: accepted.
- `h = newHarness(t)`: Closing an override makes 10 inherit a prompt-only default that ties with 11, and the tie goes to the lower id, 10.

### `TestPauseKeepsTheRoutedOfferingBillable`

Pausing or deactivating an offering is refused when routing would then select an unbillable sibling for the key, even though a billable one is still eligible.

- `_, err := h.svc.UpdateOffering(ctx(), "5", 10, OfferingChange{Paused: ptrBool(true)}, "maintenance")`: 10 (1) is selected; without it 11 (5) would be, ahead of 12 (9).
- `if _, err := h.svc.UpdateOffering(ctx(), "5", 11, OfferingChange{Paused: ptrBool(true)}, "maintenance"); er...`: Pausing the unbillable 11 leaves 10 selected; then 10 may go to 12.

### `store.setPricing`

setPricing sets an offering's legacy price, the price routing ranks it by.

### `TestResumeKeepsTheRoutedOfferingBillable`

Resuming a paused offering that is cheaper but priced for prompts only would make it what routing selects for the key, and admission refuses its text requests without trying the complete siblings: refused with 409, nothing written. On a key with no billable offering before, the resume is allowed.

- `h.s.setPricing(12, promptOnly(9))`: Priced above the complete offerings it is not selected: allowed.
- `h = newHarness(t)`: No billable offering served the key before: the resume goes through.

### `TestActivateKeepsTheRoutedOfferingBillable`

Activating an offering whose override is cheaper but prompt-only is refused the same way, after the activation's mirror.

- `if _, err := h.svc.AppendSellPrice(ctx(), "5", 1, uptr(12), promptOnly(1), "cheap"); err != nil {`: 12 is inactive, so its override changes no routing.
- `h = newHarness(t)`: No billable offering served the key before: allowed.

### `TestMapAsActiveKeepsTheRoutedOfferingBillable`

Mapping a discovered row as an active offering that inherits a cheaper, prompt-only default is refused: no offering is created and the row stays unmapped. Mapped inactive it serves nothing and is allowed.

### `TestRemapKeepsTheRoutedOfferingBillable`

The upstream id selects the dialect an offering is billed for, so remapping the selected offering to a transcription model leaves it with no rate its requests need: refused, the old upstream id kept.

### `routedUnbillable`

routedUnbillable sets acme/m so that routing already selects an unbillable offering although a billable one is eligible: 10 (prompt-only,

3. is selected ahead of 11 (complete, 5).

### `whileNotServed`

whileNotServed runs fn with the model a draft and inactive: its offerings are then no routing candidates, so the key has no billable route for the routed-offering guard to keep and the setup's own writes pass.

### `TestRoutedGuardAllowsWritesOnAKeyAlreadyRoutedUnbillable`

A write on a key whose routed offering was already unbillable leaves its routing no worse, so the guard lets it through even when a sibling is billable and the write keeps an unbillable offering selected: resume, activation, map as active, remap and pause.

- `h := newHarness(t)`: Resume of a cheaper prompt-only offering.
- `h = newHarness(t)`: Activation of an offering with a cheaper prompt-only override.
- `h = newHarness(t)`: Map as active of a row inheriting a cheaper prompt-only default.
- `h = newHarness(t)`: Remap of the selected, already unbillable offering.
- `h = newHarness(t)`: Pause of the selected offering when the next one is unbillable too.

### `lockedProviders`

lockedProviders answers the locked read (ActiveForShare) from locked, which can differ from what GetByIDs, an unlocked read, returns: a provider disabled by a commit the unlocked read missed. It records whether each locked read ran in the transaction.

### `TestRoutedGuardReadsProviderStateLocked`

The guard reads its providers' state with the locked read, inside the transaction: with provider 71 disabled there, pausing 10 would leave acme/m with no eligible offering (12 is inactive) and is refused, although the unlocked read still shows 71 active.

### `TestRoutedGuardChecksOnlyTheKeysTheWriteAffects`

The guard checks only the keys a write affects: a resume or a price override of an offering under acme/other is not refused because acme/m, a key of the same model the write does not touch, is routed to an unbillable offering while a sibling is billable.

- `_, err := h.svc.AppendSellPrice(ctx(), "5", 1, uptr(12), promptOnly(2), "reprice")`: The affected key is still checked: pricing 12 prompt-only, so the selected offering of acme/other becomes unbillable, is refused.

### `commitBetweenReads`

commitBetweenReads runs commit once, on the guard's first locked provider read: readRouting has already read the before snapshot's offerings, so the commit is seen only by the after snapshot. It stands for a write committed meanwhile on an offering the guarded write does not touch.

### `TestRoutedGuardIgnoresAnUnaffectedKeyChangedMeanwhile`

A key the write does not affect is not checked even when its routed offering was billable before and is unbillable after, changed by a commit in between: a resume (explicit keys) and an override price (the keys the mirror repriced) of offering 12 under acme/other succeed while acme/m goes prompt-only.

### `fallbackOnly`

fallbackOnly is the bot's B1 scenario: acme/m is a live text model whose only routable offering, 10, has no legacy price, so admission prices its requests at the model-wide rate of the key (domainmodel.ModelKeyRate). That rate comes from 11, an active offering on the disabled provider 71: routing never selects it, but its price is still read. 12 is inactive and counts for neither.

### `TestRoutedGuardJudgesTheModelKeyFallbackRate`

A prompt-only override on the disabled-provider offering passes a guard that judges only offerings' own prices, then every text request on acme/m is refused by admission: the model-wide rate it falls back to has lost its completion rate. The guard judges the routed offering at that rate before and after the write and refuses it with 409, nothing written. An override that keeps the rate complete is allowed.

- `if _, err := h.svc.AppendSellPrice(ctx(), "5", 1, uptr(11), prompt(5), "reprice"); err != nil {`: Kept complete, the rate still prices every unit text admission requires.
- `_, err = h.svc.UpdateOffering(ctx(), "5", 11, OfferingChange{Active: ptrBool(false)}, "off")`: Deactivating 11 takes its price out of the rate, leaving 10 unbillable: refused before the write.
- `if _, err := h.svc.UpdateOffering(ctx(), "5", 11, OfferingChange{Paused: ptrBool(true)}, "maintenance"); er...`: Pausing it leaves the row active and its price in the rate.

### `TestRoutedGuardFallbackIgnoresAnotherModelsCommitMeanwhile`

The model-wide rate before the write reads other models' rows as the after snapshot does: a row of another model serving the key, repriced prompt-only by a commit between the two reads, is not this write's doing, and a write on a key it does not move is not refused for it.

- `if _, err := h.svc.UpdateOffering(ctx(), "5", 12, OfferingChange{Paused: ptrBool(false)}, "back"); err != n...`: Resuming the unpriced 12 keeps 10 routed; the rate drops only by 40's commit, which the guard reads on both sides.

### `TestChangeLifecycleJudgesGoLiveAtTheModelKeyRate`

Go-live reads each key's model-wide rate the way the routed guard does (rowsServingKeys): with the routed offering unpriced, the complete active row of the model on a disabled provider bills it, so the draft goes live; made prompt-only, the same draft is blocked.

### `sharedKeyHarness`

sharedKeyHarness is newHarness plus a second live model "acme/m-alt" (id 2) whose offering 20, on provider 80, serves the same key "acme/m" with a prompt-only legacy price of 5: legacy sync attaches one normalized upstream key to two models when providers report different canonical slugs. Model 1's offering 10 costs 1 per unit (the cheapest), 11 costs 9 (the expensive billable sibling).

### `TestRoutedGuardChecksEveryModelServingASharedKey`

The bot's scenario: pausing model 1's cheapest offering leaves inference choosing between 11 (9 per unit) and model 2's offering 20 (5, prompt only) for the shared key, and it picks 20, which admission refuses for a text request. The guard evaluates the key's whole candidate set, every listed model's offerings of the key, so the pause is refused; before, it saw only model 1's offerings and let 11 stand in.

- `m2 := h.s.models[2]`: A draft (inactive) model's offering of the key is no candidate: inference hides it, so the pause routes to 11 and is allowed.

### `TestRoutedGuardAfterWriteSeesOtherModelsOfTheKey`

The same candidate set judges a write checked after it: activating model 2's cheap prompt-only offering, through model 2, would route the shared key away from model 1's billable 10.

### `TestKeyModelLocksRefuseAModelThatJoinedTheKeyMeanwhile`

The models serving the keys are read before their locks are taken, so they are read again under the locks: a model that started serving the key in between holds a lock the write did not take, and the write is refused as a conflict to retry instead of locking it out of ascending order.

### `TestRoutedGuardProtectsAnOfferingWithNoModel`

An active offering with no catalog link is routed like a listed model's (domainmodel.RoutingCandidates). Unlinked 20, complete and free, is the key's only billable route while model 1's offerings are paused: pausing or deactivating it would leave the key with no route, so both are refused. Once model 1's 11 (9 per unit) serves again, pausing 20 is allowed.

- `twenty := h.s.offerings[20]`: 20 becomes the key's one billable route: complete and cheapest; the model's own offerings are paused.
- `eleven := h.s.offerings[11]`: With 11 serving again (billable at 9), pausing 20 routes to 11: allowed.

### `TestSetUnlinkedOfferingPriceIsGuardedLikeASellPrice`

An offering with no model (a routing name too long for a model id stays unlinked) is still routed and charged its legacy price, so it is priced through SetUnlinkedOfferingPrice, guarded as a sell-price write: a price other than the one the editor read is the stale-version 409; a prompt-only price on the key's only billable route is refused by the routed guard; a complete one is written (manual, with a legacy cost before cutover) under the lock of the model serving the key. An offering of a model is refused: its price is the model's.

### `TestRoutedGuardRefusesResumingAnUnlinkedOfferingThatTakesTheKey`

Resuming an unlinked prompt-only offering that would take the key from a billable one is refused, as for a linked one.

### `retiredFallback`

retiredFallback is sharedKeyHarness with model 2 retired: its offering 20 is no routing candidate, but active and complete at 5 it is the only row pricing the key, so it sets the model-wide rate admission charges model 1's unpriced offerings 10 and 11, routing's choice.

### `TestRoutedGuardProtectsAFallbackRateFromANonLiveModel`

A write to a retired model's offering that feeds a live key's model-wide rate is guarded like a live model's: deactivating it, or a prompt-only override the mirror writes onto it, would leave the routed offering 10 unbillable, so both are refused and nothing is written; a pause keeps the row in the rate and a complete override keeps the rate complete.

- `h.s.setPricing(11, prompt(9))`: With model 1's 11 priced, the rate no longer matters to routing (11 is selected on its own price), so the deactivation goes through.

### `TestRetiringChecksTheRoutesThatSurviveOnOtherCatalogs`

Retiring model 1 takes its offerings out of routing; model 2's prompt-only offering 20 then serves the shared key alone and admission refuses it for text, so the retirement is refused naming it. With 20 inactive the key is left with no offering at all: withdrawn with the model, allowed.

- `h.s.setPricing(20, prompt(5))`: Complete at 5, 20 is billable: the surviving route is fine.

### `TestRenamingADraftKeepsTheRoutesOfItsOldKeyBillable`

A draft's active priced offering 20 supplies the model-wide rate of the key "acme/m" that admission charges model 1's unpriced routed offering

10. Renaming the draft moves 20 to the new id and out of that rate, so

the rename is refused naming 10 and nothing is written; with 10's sibling 11 priced on its own the rate no longer matters and the rename goes through.

### `TestRenamingADraftRefusesTwoOfferingsOfOneProvider`

Legacy sync linked two upstream ids of one provider, keyed differently, to one model. Renaming the draft would give both the new id under that provider, which ux_provider_model_public_id refuses, so the rename is a conflict naming both offerings and nothing is re-keyed.

### `TestALegacyRefreshKeepsARenamedDraftsID`

The rename writes the public id alone (SetPublicID), and legacy sync's refresh (Update) of a struct read before the rename never writes it, so the stored id stays the new one its offerings carry.

### `TestRoutedGuardRefusesAReplacementPricedWithAnUnknownUnit`

Legacy discovery stored offering 11's price with both text rates and a unit this build cannot price, which the billing ceiling refuses whole. Pausing the cheaper offering 10 would route the key to 11, so the pause is refused naming it and nothing is written.

- `h.s.setPricing(11, prompt(9))`: Priced on known units only, 11 is a replacement and the pause goes through.

### `TestWritesConditionalOnTheUpstreamIDRefuseARemappedOffering`

A price or token limits derived from one upstream model must not land on an offering remapped to another after the caller read it. Each write that names the upstream id it read (expected upstream) checks it under the locks the remap takes too: a remap committed while the write takes its locks (afterLock) makes the write a 409 that writes nothing, on an override, a token-limit edit and an unlinked offering's price alike; the same write with the current upstream id goes through.

## views_test.go

### `TestModelDetailShowsAPriceVersionAnotherReplicaPublished`

Two core replicas share one database but each keeps its own offering price resolver, and a price write invalidates only the writer's. The admin model detail is what a stale price editor reloads, so it must show the version the writer just published, not the one the reader cached.

- `readerCache := offeringprice.NewResolver(reposOf(h.s).Prices)`: The reader replica's inference-path resolver: warmed below and never invalidated, as another replica's cache is after a write here.
- `if r, _ := readerCache.Resolve(ctx(), &pm); r.SellVersionID == nil || *r.SellVersionID != next.ID {`: The reader replica's inference resolver keeps no cache either: it resolves the version just published.
