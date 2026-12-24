# tokevo-services/services/core/internal/domain/catalog/offeringprice

## preview.go

### `PreviewWindow`

PreviewWindow is how far back a price preview re-rates usage.

### `UsageRow`

UsageRow is one recorded request a price preview re-rates.

### `UsageRow.ChosenOfferingID`

ChosenOfferingID is the offering the routing decision chose; nil when the row has no decision and was matched by model and provider instead.

### `UsageRow.ProviderID`

ProviderID is the provider a decision-less row was matched by.

### `UsageRow.ModelKey`

ModelKey is the model a decision-less row was recorded under: the routing key of the fallback pair it matched.

### `UsageRow.AmbiguousProvider`

AmbiguousProvider marks a decision-less row whose provider display name more than one provider serving its key carries, so the provider that served it is unknown.

### `UsageRow.Source`

Source is the row's token_usage.source: what recorded it, and so the billing dialect settlement rated it under (UsageDialect).

### `UsageRow.UsageReported`

UsageReported is the row's token_usage.usage_reported: false when the upstream reported no usage (an upstream failure), which settlement does not rate; nil on a row recorded before the column.

### `UsageRow.RecordedUSD`

RecordedUSD is the row's estimated_cost_usd. It is the customer charge only when Settled; otherwise it is an analytics estimate that may never be charged (billing bypassed or not enabled, a shadow or free settlement, a settlement still pending).

### `UsageRow.Settled`

Settled reports that the settle transaction sealed the row (token_usage.settled_at), so RecordedUSD is its settled charge.

### `FallbackKey`

FallbackKey is one (provider, model key) pair whose decision-less usage rows a preview reads: the provider and the routing key of an affected offering. An offering's key can differ from its model's public id, so each offering contributes its own.

### `UsageReader`

UsageReader reads the usage a preview re-rates: rows whose routing decision chose one of the offerings, plus decision-less rows recorded under one of the fallback pairs' model keys by that pair's provider.

### `PreviewOffering`

PreviewOffering is one offering of the model. Preview takes every offering of the model, not only the affected ones, so it can tell whether a decision-less row of a provider has one price to re-rate at.

### `PreviewOffering.ModelKey`

ModelKey is the offering's routing key (provider_models.model_public_id), the model a decision-less usage row of it was recorded under.

### `PreviewOffering.Old`

Old is the sell price in effect (no lines when not priced); New the proposed one, equal to Old for an offering the change leaves alone.

### `PreviewOffering.Unaffected`

Unaffected marks an offering the proposed price does not apply to. Its usage is not re-rated; it only decides whether its provider's decision-less rows under its key are ambiguous.

### `PreviewResult`

PreviewResult compares the window's usage at the old and the new price.

### `PreviewResult.ChargedTotal`

ChargedTotal sums the settled charges of the rated rows that carry one (Settled), SettledRows of them; EstimatedTotal sums the estimated_cost_usd of the others, an analytics estimate, never a charge.

### `PreviewResult.FallbackRows`

FallbackRows were matched by model and provider, not by a routing decision; FallbackShare is their share of Rows.

### `PreviewResult.AmbiguousFallbackRows`

AmbiguousFallbackRows have no routing decision and either a provider serving their model key through several offerings, affected or not, at different old or new prices, or a provider display name that several providers serving the key share, so no one price applies. They are left out of Rows and every total.

### `PreviewResult.VoiceRows`

VoiceRows are Realtime turns and speech requests (VoiceTurnSource). Their token columns hold text, audio and image tokens summed, and the split by class is not stored, so they cannot be re-rated at either price: they are left out of Rows and every total.

### `PreviewResult.UnrateableRows`

UnrateableRows are rows the rater refuses at the old or the new price (billingceiling.RateLines fails on their stored counts, e.g. more 1h cache writes than cache writes). They are left out of Rows and every total instead of failing the preview.

### `PreviewResult.UnreportedRows`

UnreportedRows are rows recorded with usage_reported = false: the upstream reported no usage, so settlement rated nothing and their zero token counts are no measurement. They are left out of Rows and every total.

### `PreviewResult.UnknownDialectRows`

UnknownDialectRows are rows whose source names no billing dialect (UsageDialect), so which of their counts settlement rated cannot be recovered. They are left out of Rows and every total.

### `PreviewResult.UnratedUnits`

UnratedUnits are the units the affected offerings' old or new prices charge that stored usage cannot reconstruct (images, web searches, reasoning units, voice classes). Re-rating counts them as zero, so the totals leave out whatever those units cost.

### `VoiceTurnSource`

VoiceTurnSource reports whether a usage row's source is a Realtime turn ("realtime") or a speech request ("speech"), the sources the Realtime meter records. Those rows store each token column as the sum over text, audio and image, which settlement rated per class.

### `UsageDialect`

UsageDialect is the billing dialect settlement rated a usage row under, recovered from the row's source, the one column that records which endpoint served it. Each source is written by one handler:

```text
"proxy", ""                    chat, messages, responses (text dialects,
                               which rate every token count alike; ""
                               is a row from before the column default)
"passthrough"                  a byte-for-byte forward
"image"                        the Images API (handlers/inference/image)
"transcription"                an HTTP transcription (handlers/inference/audio)
"realtime_transcribe"          a realtime transcribed item
"web_search", "web_fetch"      POST /v1/web_search, /v1/web_fetch
```

Realtime turns and speech (VoiceTurnSource) are not here: their token columns cannot be re-rated at all. Any other source reports false: its dialect, and so which counts settlement charged, is unknown.

### `reconstructable`

reconstructable are the units a usage row carries enough to re-rate: its token counts and, one per row, the request itself.

### `unratedUnits`

unratedUnits lists, sorted, the units the affected offerings price that usage cannot reconstruct.

### `Previewer`

Previewer re-rates recent usage at a proposed sell price.

### `NewPreviewer`

NewPreviewer returns a previewer reading the given usage.

### `Previewer.Preview`

Preview re-rates the last PreviewWindow of usage served by the affected offerings, once at each offering's old price and once at its new one, with the rater settlement uses. Each row counts as one request; units usage cannot reconstruct are reported in UnratedUnits, Realtime and speech rows, whose tokens are not split by class, in VoiceRows, rows without reported usage in UnreportedRows, rows whose billing dialect is unknown in UnknownDialectRows, and rows the rater refuses in UnrateableRows. Each row is rated on the counts settlement rates under its dialect (RatedUsage). offerings is every offering of the model; the ones marked Unaffected only decide ambiguity.

- `first := map[FallbackKey]PreviewOffering{}`: A (provider, routing key) pair is ambiguous when two of its offerings differ in old or new price: its decision-less rows have no one price, whichever offering is being previewed. A decision-less row records the key it was requested under, so offerings of one provider under other keys do not make it ambiguous.
- `if row.UsageReported != nil && !*row.UsageReported {`: Settlement rates nothing for a row whose upstream reported no usage, so neither price charges it.
- `obs := dialect.RatedUsage(billingceiling.Observed{`: The counts settlement rated under the row's dialect: an Images, transcription or web tool row is rated on its whole-unit lines only, whatever token counts it stored.
- `Requests: 1,`: Each usage row is one request, so a per_request price re-rates.
- `oldAmount, err := billingceiling.RateLines(o.Old.Lines, obs)`: A row the rater refuses (stored counts it cannot reconcile, such as more 1h cache writes than cache writes) is counted and left out, not allowed to fail the whole preview.

### `samePrices`

samePrices reports whether two offerings re-rate a row identically.

## resolver.go

Package offeringprice turns an offering into what it sells for and what it costs to serve, from the append-only price versions.

### `Resolved`

Resolved is an offering's sell price and cost, each with the version it came from. A nil version id with Priced false means there is none.

### `Resolved.SellOverride`

SellOverride reports that the sell price is the offering's own override rather than the model default.

### `Resolved.CostSource`

CostSource is the source of the cost in effect; empty when there is none.

### `Resolved.Identity`

Identity is the offering as the same statement read it; nil when the repository reads no identity (test fakes).

### `Pick`

Pick applies the pricing rules to one offering's open versions:

- sell: the open override for the offering, otherwise the open model default, otherwise not priced;
- cost: the open manual version, otherwise the open synced version, otherwise the open legacy version.

sells are the open sell versions of the offering's model (default and every override); costs are the offering's open cost versions. It is pure, so a caller inside a transaction can resolve without the cache.

### `Resolver`

Resolver resolves offerings from the database on every call, with NO process-local cache: inference prices every request at the versions open when it is priced, whichever core replica published or closed them, so a replica can never serve a closed sell or cost version. Each call is one statement (the repository's OpenPrices).

### `NewResolver`

NewResolver returns a resolver reading the given versions.

### `Resolver.Resolve`

Resolve returns one offering's prices.

### `Resolver.ResolveMany`

ResolveMany returns the prices of every offering, keyed by offering id, read in one pass (Load).

### `SnapshotReader`

SnapshotReader is a repository that reads the open sell and cost versions and the offerings' identity in one statement (modelrepo.OfferingPriceRepository.OpenPrices).

### `openPrices`

openPrices reads the open versions of a scope: from one snapshot, with the offerings' identity, when the repository can (every production one), so a sell and a cost published between two reads are never paired with the other's old version; else (test fakes) with two reads and no identity (nil).

### `Load`

Load resolves offerings straight from the repository, with no cache. It is what a caller inside a transaction uses. The sell and cost versions, and each offering's identity, come from one snapshot (openPrices). Sells are picked by the model link of the row passed in; a caller that routes compares it with Identity's (pricesource.Fresh).

- `id := identities[pm.ID]`: zero (Found false) when the offering is gone
