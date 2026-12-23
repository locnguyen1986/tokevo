# tokevo-services/services/core/internal/domain/catalog/pricesource

## preflight.go

### `ProblemNoModel`

Preflight problems, one per offering that cannot be served at an offering price.

### `Violation`

Violation is one routable offering PRICE_SOURCE=offerings cannot price.

### `Report`

Report is what Preflight found.

### `Report.Checked`

Checked counts the routable offerings examined.

### `Report.Ready`

Ready reports that every routable offering can be priced from its versions.

### `Report.Summary`

Summary lists the violations, for a boot error or a log line.

### `EligibleRows`

EligibleRows lists the rows inference can route to, provider state aside (model.ProviderModelService.FindInferenceEligible).

### `ActiveProviders`

ActiveProviders lists the providers that serve.

### `Preflight`

Preflight checks that PRICE_SOURCE=offerings can price every routable offering (eligible, on an active provider): it has a model, an open sell version (its override or the model default), an open cost version, and a sell price that carries every unit its dialect requires (domainmodel.AdmissionBillable on the sell price alone, never another row's). Boot refuses PRICE_SOURCE=offerings unless the report is Ready, so the cutover never charges a routable offering from a price it does not have; the offerings backfill (cmd/backfill_model_offerings) is what gives every priced row its versions.

It reads the versions with no cache (offeringprice.Load), at READ COMMITTED like every boot read: an offering priced or activated while it runs is judged by what it read, and an offering activated later goes through the catalog admin's go-live and activation checks, which require a sell price.

### `Problems`

Problems is why PRICE_SOURCE=offerings cannot price pm from its resolved versions r (nil when it can): the one rule the boot preflight, the catalog admin's in-transaction guards and inbox sync's resume apply to an offering that is or becomes routable.

### `judge`

judge is Preflight's verdict on one routable offering.

## source.go

Package pricesource decides where inference reads a price from: provider_models.pricing (legacy), both with the offering versions compared only (shadow), or the offering versions (offerings).

PRICE_SOURCE is read once at startup; boot installs the one Source every request reads (Install, Current).

### `Mode`

Mode is where inference reads a price from.

### `Legacy`

Legacy reads provider_models.pricing for routing, the hold, the charge and the cost to serve: the behaviour before offerings existed. The default.

### `Shadow`

Shadow reads provider_models.pricing, and beside it resolves the offering versions and counts every difference (tokevo_price_source_shadow_total). Nothing it resolves is used.

### `Offerings`

Offerings routes by the admins' order, holds the highest sell price over the offerings the router may pick, charges the serving offering's sell price and records its cost version as the cost to serve.

### `ParseMode`

ParseMode reads the setting trimmed and case-insensitively. Empty is Legacy. An unknown value is Legacy with ok false, so the caller logs it: money never moves to a source nobody chose.

### `Resolver`

Resolver resolves offerings' prices; \*offeringprice.Resolver (uncached) is the production one.

### `Source`

Source is one process's price source.

### `New`

New returns a source in mode reading prices through resolver. A nil resolver can only serve Legacy.

### `Source.Mode`

Mode reports the source's mode; a nil source is Legacy.

### `Source.Authoritative`

Authoritative reports PRICE_SOURCE=offerings.

### `Install`

Install makes s the process's source. Boot calls it once; nil restores Legacy (tests).

### `Current`

Current is the installed source, nil (Legacy) before Install.

### `Source.Annotate`

Annotate returns copies of candidates carrying their offering prices (ProviderModel.Offering). In Offerings mode each copy's Pricing is replaced with its sell price, empty when the offering has none, so every reader of the row downstream reads the offering price. In Legacy mode it returns candidates unchanged. The originals, which the resolution cache shares across requests, are never written.

### `Source.resolve`

resolve is Annotate with the read it made: one resolver call (one statement) for every candidate.

### `Fresh`

Fresh replaces the routing identity of annotated rows, copies a process may have cached, with what the request's own price read returned of them in the same statement as their prices (offeringprice.Resolved.Identity): the upstream id the request is forwarded to, the route position, active and paused. A row whose offering is gone, no longer eligible, on an inactive provider, or linked to another model or key than the cached row says (it is no longer this key's candidate) is dropped. A row read with no identity (a repository that reads none: test fakes) is kept as it is. The rows are the caller's copies (Overlay's) and are written in place.

### `servesKey`

servesKey reports whether id, an offering as a fresh read found it, is still an eligible offering of pm's model and key on an active provider.

### `sameProducer`

sameProducer reports whether id, an offering as a fresh read found it, is still what pm, the cached row a request is forwarded from, produces: found, the same upstream, the same model and key binding.

### `Overlay`

Overlay is Annotate's pure half: copies of rows carrying resolved, and, when authoritative, priced at their sell price.

### `Source.Select`

Select picks the offering a request is routed to among candidates (a key's servable rows) and returns a copy carrying its offering prices.

- Legacy: routingcost.Select, unchanged.
- Shadow: routingcost.Select over the legacy prices; the route order's pick is counted against it (stage route).
- Offerings: the admins' route order (domainmodel.RouteOrderSelect) over the offering prices, each candidate's routing identity (upstream id, route position, eligibility) replaced by what the same read returned (Fresh), so the row forwarded is the row priced. A price read failure is returned: the request cannot be priced.

Under offerings an offering is a routing CANDIDATE only if it is priced from its versions (Candidate: an open sell version that bills its dialect and an open cost version), read at request time like "paused" (decision D-6a1). An unpriced offering is skipped and counted (tokevo_price_source_unpriced_candidates_total); its priced siblings serve. A key with no priced offering is served as an unpriced model is: the route order's pick with no sell price, which admission refuses for a charged request and serves uncharged otherwise.

Shadow and offerings decide the prospective route with the one function (routeOrder) over the same annotated rows with the same fresh identity (Fresh; shadow on copies), so shadow's route count and hold candidates predict exactly what offerings would serve.

The winner's Holds lists every candidate the router may pick, itself included, each with its own sell price and token limits.

- `annotated, resolved, err := s.resolve(ctx, candidates)`: One read gives the candidates' prices and their identity; both selection and the forwarded upstream id come from it (Fresh).
- `ordered, priced := routeOrder(s.mode, Fresh(clones(annotated), resolved))`: The prospective route and its hold candidates from the same fresh identity offerings forwards from, over copies: the served legacy rows keep their cached identity.
- `if ordered == nil || ordered.ID != best.ID || len(priced) == 0 ||`: The route matches only when offerings would forward to the same offering AND the same upstream: the served row forwards to its cached upstream, ordered to the fresh one.
- `var route *domainmodel.OfferingHold`: The hold is compared at the offering offerings would serve, read before best's own side may be cleared below.
- `unpricedOffering(best.Offering)`: Offerings would not route to it: its own offering side, which the usage comparisons rate, is unpriced.
- `if id := resolved[best.ID].Identity; id != nil && !sameProducer(best, id) {`: The usage comparisons rate best's versions only when the fresh read is the producer legacy forwards to: same upstream, same binding.

### `clones`

clones are shallow copies of rows, for Fresh to write without touching the rows a caller serves.

### `Source.selectOfferings`

selectOfferings is PRICE_SOURCE=offerings' selection over annotated rows whose identity is the request's read (Fresh).

- `_ = routingcost.Select(ctx, annotated)`: routingcost.Select still records the request's quotes (now at the sell prices); the route order decides.

### `Source.SelectEach`

SelectEach is Select for several keys at once, each group one key's candidates, with ONE price read for every group (GET /v1/models lists every key from one query). The result has one entry per group, nil when the group serves nothing. Only PRICE_SOURCE=offerings reads once; another mode selects each group as Select does.

### `Candidate`

Candidate reports whether PRICE_SOURCE=offerings may route to pm, an annotated row: it has an open sell version that prices every unit its dialect requires and an open cost version (decision D-6a1, the boot preflight's rule read at request time).

### `Priced`

Priced is Candidate for a row and the versions a caller already resolved for it (a write's guard, inside its transaction): an open sell version that prices every unit pm's dialect requires and an open cost version.

### `routeOrder`

routeOrder is the prospective route shadow and offerings share: the route order over the priced candidates (Candidate), or, when none is priced, over every row (the caller serves that pick unpriced). Unpriced rows are counted and logged, by mode.

### `unpriced`

unpriced makes pm, a row offerings serves with no priced candidate, an unpriced model: no sell price, no hold.

### `holdsOf`

holdsOf is every candidate's own sell price and token limits.
