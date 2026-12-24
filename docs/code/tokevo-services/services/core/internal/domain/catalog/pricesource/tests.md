# tokevo-services/services/core/internal/domain/catalog/pricesource: tests

## fresh_identity_test.go

### `TestShadowPredictsTheRouteFromTheFreshIdentity`

TestShadowPredictsTheRouteFromTheFreshIdentity: shadow's prospective route and hold candidates come from the same fresh identity offerings forwards from. A replica's cached row that the read finds paused is served by legacy (shadow changes nothing), but shadow counts the route as one offerings would serve from its sibling, and the paused row is not among the holds.

- `one.Identity = &domainmodel.OfferingIdentity{Found: true, ModelCatalogID: uintp(link), ModelPublicID: "acme...`: The served row itself remapped (still a candidate), its sibling paused: shadow predicts the same offering, holds only it, and the row legacy serves still forwards to its cached upstream.

### `TestOfferingsSkipsAnOfferingDeactivatedWithoutAPause`

TestOfferingsSkipsAnOfferingDeactivatedWithoutAPause: an offering a fresh read finds active=false with paused_at NULL is not a candidate: its sibling serves, and with no sibling nothing does.

## fresh_test.go

### `TestOfferingsSkipsACachedCandidateTheFreshReadPutsElsewhere`

TestOfferingsSkipsACachedCandidateTheFreshReadPutsElsewhere: a replica's cached candidate whose offering the same read finds gone, linked to another model, or under another model key is not this key's candidate any more, so its sibling serves; the identity a row is served with is the read's.

- `one, two := sold(11, price(100, 200), 12, price(50, 60)), sold(21, price(300, 400), 22, price(70, 80))`: The control: the same identity as cached serves offering 1.

## preflight_test.go

### `fakePrices`

fakePrices serves the two reads offeringprice.Load makes.

### `TestPreflightNamesEveryRoutableOfferingItCannotPrice`

- `offering(1, 1, m1),`: priced: default sell + cost
- `offering(2, 1, m1),`: override sell, no cost
- `offering(3, 1, m2),`: no sell at all (model 200 has none), cost
- `offering(5, 1, m1),`: prompt-only override: unbillable for text
- `offering(6, 2, m2),`: provider 2 is inactive: not routable

## shadow_route_test.go

Shadow predicts the route offerings would serve

Shadow's hold comparison is quoted at the PROSPECTIVE winner (the offering offerings would serve, with its own sell price and limits) over the prospective candidates; its route outcome compares the offering id AND the upstream it would forward to; the usage comparisons (settle, cost) stay on the offering legacy actually served, at its own versions.

A remap the served row did not see

The served (legacy) row forwards to its CACHED upstream. When the fresh read finds the same offering remapped (and repriced in the same transaction), the versions it returned are the replacement upstream's, not the producer's: the hold is still quoted at the fresh route, while the usage comparisons (settle, cost) are marked unavailable.

### `shadowRows`

- `{ID: 1, ModelCatalogID: uintp(link), ModelPublicID: "acme/x", ProviderOriginalModelID: "x-one", Active: true,`: Cheaper legacy price: legacy serves it. Ordered second.
- `{ID: 2, ModelCatalogID: uintp(link), ModelPublicID: "acme/x", ProviderOriginalModelID: "x-two", Active: true,`: Ordered first: offerings serves it.

### `TestShadowCarriesTheProspectiveWinnerForTheHold`

TestShadowCarriesTheProspectiveWinnerForTheHold: legacy serves offering 1; offerings would serve offering 2. The served row keeps offering 1's own sell and cost versions (what its usage is compared at), and carries offering 2, with its own sell price and token limits, as the route the hold is quoted at. When offering 1 is no longer a candidate (no cost version), its own sell side is unpriced, yet the hold is still quoted at offering 2, which offerings would serve priced.

### `TestShadowRouteComparesTheUpstreamToo`

TestShadowRouteComparesTheUpstreamToo: the same offering wins both ways, but the fresh read finds it remapped to another upstream; offerings would forward elsewhere, so the route differs. Unchanged, it matches.

### `TestShadowSameOfferingRemapLeavesTheUsageComparisonsUnavailable`

TestShadowSameOfferingRemapLeavesTheUsageComparisonsUnavailable: one offering, remapped x-one → x-one-v2 and repriced (sell 21, cost 22) in one transaction, after this replica cached it. Legacy forwards to x-one; the hold is quoted at the fresh route (offering 1 at its new sell price); the producer's versions are unavailable. Unchanged, or with no identity read, nothing is marked. A binding to another model, or an offering gone, is a changed producer too.

- `gone.Identity = identityOf(row()[0], "x-one")`: Not found, even with the cached upstream and binding echoed back.

### `TestShadowRelinkedProducerLeavesTheUsageComparisonsUnavailable`

TestShadowRelinkedProducerLeavesTheUsageComparisonsUnavailable: the fresh read finds the served offering with the same id, the same public key and the same upstream, linked to another model catalog row (or to none). Its versions are that model's, not the producer's: the usage comparisons are unavailable. Only the model link differs, so the model-link check alone decides.

## source_test.go

D-6a1: under offerings an unpriced offering is not a routing candidate

### `TestOverlayNeverWritesTheSharedRows`

TestOverlayNeverWritesTheSharedRows: the resolution cache shares rows across requests, so the overlay works on copies.

### `TestOfferingsRoutesByTheAdminsOrderAndPricesTheWinner`

TestOfferingsRoutesByTheAdminsOrderAndPricesTheWinner is decision 3 of The admins' order, not the cheapest line, picks the offering, and the winner carries its sell price, its versions and the sell prices the hold must cover.

- `3: {},`: unpriced: no hold entry

### `TestShadowServesTheLegacyPickAndCountsTheRouteOrders`

TestShadowServesTheLegacyPickAndCountsTheRouteOrders: shadow changes nothing a request is served or charged at.

### `TestTiedOrMissingPositionsKeepTheLegacyWinner`

TestTiedOrMissingPositionsKeepTheLegacyWinner: where the admins' order does not decide (equal positions, or none), the offering legacy routing picks keeps serving, judged at the LEGACY prices even though PRICE_SOURCE=offerings has repriced every row at its sell price, and whatever order the candidates come in. The versioned prices here rank the rows the other way round, so a tie broken at them would move the traffic.

- `1: sold(11, price(500, 500), 21, price(400, 400)),`: Legacy: 1 is dearer than 2. Versioned: 1 is cheaper than 2.

### `TestShadowAndOfferingsPredictTheSameRoute`

TestShadowAndOfferingsPredictTheSameRoute: for every position layout, shadow counts a route change exactly when offerings serves a different offering than legacy (the same prospective selector).

### `TestOfferingsSkipsAnUnpricedOfferingAndItsPricedSiblingServes`

TestOfferingsSkipsAnUnpricedOfferingAndItsPricedSiblingServes: the offering the admins ordered first has no cost version (or a sell price that does not bill its dialect), so it is skipped, counted, and the next priced offering serves at its own price; the hold covers only priced candidates.

### `TestOfferingsWithNoPricedOfferingServesTheKeyUnpriced`

TestOfferingsWithNoPricedOfferingServesTheKeyUnpriced: a key none of whose offerings is priced is served as an unpriced model is: the route order's pick with no sell price and no hold, which admission refuses for a charged request (the standard unpriced refusal).

### `TestShadowPredictsTheSkip`

TestShadowPredictsTheSkip: shadow serves the legacy pick but counts the route change offerings would make around an unpriced offering, and marks the legacy winner's offering side unpriced when offerings would not route to it.
