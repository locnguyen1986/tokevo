# tokevo-services/services/core/cmd/backfill_model_offerings

## main.go

Package main is a one-shot backfill that turns today's catalog into models, ordered offerings and versioned prices without changing what any request is routed to or charged.

Usage:

```text
go run ./cmd/backfill_model_offerings \
    -dsn "postgres://..."   (or BACKFILL_DSN) \
    -schema llm_api [-dry-run] [-reconcile]
```

It works per model key (provider_models.model_public_id), one transaction per key, with the key's rows locked:

1. Rows with no catalog are linked to the catalog with the key's public id, which is created (live) when there is none.
2. route_position ranks the rows by applying routingcost.LegacySelect repeatedly to the rows sorted by id, inactive rows included. That is the order the runtime picks today: the model-key lookup also returns rows in id order. A row that already has a position (the catalog admin's reorder or map) keeps it, and the ranked rows follow the key's maximum.
3. Every priced row gets a cost version from its pricing: manual when its pricing_source is manual, legacy otherwise.
4. A model with no open default sell price gets the price of its first-ranked row that is priced and routable (active, not paused, on an active provider: catalogadmin.EligibleOfferings). A model already given a default under another key keeps it. A model with priced rows but no routable one gets none and is counted in the summary.
5. A row whose price differs from what it resolves to (its override, else the default) gets an override: its own price if priced; otherwise the per-unit maximum over the key's active priced rows, which is what admission charges it today.
6. Lifecycle follows active: an active model is live, an inactive live one retired, and an inactive draft (never live) stays draft.

Cost and sell versions are written through the price repository (prices.go), by the rules every writer of those tables follows; a version that would start before any version of its key starts or ends is refused, and the key's transaction commits nothing.

Every row of a processed key is then marked pricing_source = 'manual', so native sync no longer rewrites a price the new tables now mirror, and stamped offerings_backfilled_at.

That stamp, written by this command alone, is completion: never route_position, which the catalog admin writes too. A key whose rows are all stamped was processed already and is skipped, so a rerun writes nothing. A key where only some are gained rows after the first run; only -reconcile handles it.

\-reconcile, run after sync stops creating offerings, also:

- positions and links the rows added since, as in steps 1 and 2;
- brings every priced row's cost version and sell price to its current pricing (a cost is legacy, or manual where the row's price was manual; an open manual cost is never replaced, since this command cannot prove it wrote one: that offering's cost is refused with a message and the other offerings go on), gives unpriced rows the current borrowed maximum, and gives a model with no default one, by the rule above;
- sets every model's lifecycle from active (see lifecycleFor).

\-dry-run plans every write, prints it and rolls back. It runs every key in one transaction, applying each key's plan before the next key plans, so a later key sees what an earlier one would write (a default sell price set under another key of the same model) and the printed plan is the real run's; the transaction is rolled back at the end. Because that transaction keeps every key's locks, it first locks every model in id order (lockAllCatalogs), and a model created since is locked NOWAIT: the dry run never waits on a model lock while holding offering rows, which deadlocked with an admin edit locking models in id order. Model edits wait for the dry run to finish.

### `stats.noRoutablePriced`

noRoutablePriced counts models left without a default sell price because none of their priced offerings is routable.

### `run`

run processes every model key, one transaction each. Writes and notes are printed to out.

- `var unpriced []string`: Judged once per model, after every key: a model shared by keys may have its routable priced row under another key.

### `keyAttempts`

keyAttempts bounds the retries of a key whose rows changed model while it was being locked (errCatalogsMoved).

### `processKey`

processKey plans and applies one key in its own transaction, retried from the start when a row changed model between the model and row locks (errCatalogsMoved). A dry run shares one transaction and is not retried.

### `op`

op is one planned write: a statement, or a price version written through the price repository (price).

### `beginTx`

beginTx starts a backfill transaction at READ COMMITTED, whatever the server's default. The backfill locks the price versions' parent rows FOR UPDATE (models, then the key's offerings), which waits out any price repository writer of those keys (it holds the same parents FOR KEY SHARE), and then writes its versions through that repository (priceWriter), which refuses any other level. Only at READ COMMITTED do the reads and writes after those locks see what such a writer committed.

### `executor`

executor runs each plan: in its own committed transaction, or, on a dry run, in the one transaction run rolls back at the end (dry).

### `executor.inTx`

inTx plans inside a transaction, prints the plan and applies it. A real run commits; a dry run leaves the writes in the shared transaction, where later plans see them, until run rolls it back. It returns the number of writes.

## plan.go

### `tables`

tables qualifies table names with the validated schema.

### `row`

row is one offering of the key being processed.

### `row.catalogAlive`

- `catalogAlive  bool`: the linked catalog exists and is not soft-deleted

### `row.backfilled`

backfilled: offerings_backfilled_at is set, so this command processed the row. Completion is never read from position, which the catalog admin writes too (a reorder, a map).

### `row.routable`

routable: inference can select the row today, by the catalog admin's rule (catalogadmin.EligibleOfferings: active, not paused, on an active provider).

### `keyState.locked`

locked are the model rows locked FOR UPDATE before the key's rows (lockCatalogs).

### `errCatalogsMoved`

errCatalogsMoved is returned when a row of the key, or the model with the key's public id, is not among the models lockCatalogs locked: a link, remap or model create committed between the two locks. The transaction is rolled back and the key retried (processKey), never written with a model it does not hold the lock of.

### `lockCatalogs`

lockCatalogs locks FOR UPDATE, in id order, every model the key's rows are linked to and the model with the key's public id, the one unlinked rows are linked to. It runs before loadKey locks the rows: the catalog admin takes a model's row lock before its offerings' rows, and a sell price, cost or link written here needs the model row (a sell version's foreign key takes FOR KEY SHARE on it), so taking the model locks first is the one order both follow; the reverse deadlocked with an admin sell edit.

A dry run (prelocked) already holds every model lockAllCatalogs found, and the locks of the keys it ran before: a wait here could close a cycle with a transaction holding a model created since, so it takes the models with NOWAIT and fails instead of waiting.

### `lockAllCatalogs`

lockAllCatalogs locks every model FOR UPDATE, in id order, for a dry run. A dry run keeps one transaction, and every lock it takes, across all keys, so ordering the model locks within each key orders nothing across the run: holding a model of an earlier key while waiting on a lower-id one of a later key deadlocked with an admin edit locking them in id order. Taken before the first key, the whole model set is locked in the catalog admin's order, before any offering row; the dry run blocks model edits until it rolls back.

### `lockCatalogIDs`

lockCatalogIDs runs a locking SELECT of model ids and returns the ids.

### `keyState.unprocessed`

unprocessed: no row of the key was backfilled yet.

### `keyState.processed`

processed: every row of the key was backfilled.

### `loadKey`

loadKey locks the key's models (lockCatalogs; prelocked on a dry run), then reads and locks the key's live rows, in id order. A row linked to a model that was not locked returns errCatalogsMoved.

### `loadRows`

loadRows reads and locks the key's live rows, in id order. A provider is read without a lock: a row's routability decides only which price seeds a model's default, and every row keeps its own price as an override where that default differs, so a provider toggled meanwhile changes no charge.

- `_ = json.Unmarshal(pricing, &r.pricing)`: A malformed document prices nothing, as the runtime's reader treats it.

### `rank`

rank orders rows the way the runtime picks among them: LegacySelect applied repeatedly, each pick removed, starting from id order so a tie goes the way the model-key lookup (also id order) sends it.

### `borrowedMax`

borrowedMax is the per-unit maximum over the key's active priced rows: what admission's catalog lookup charges a request whose serving row is unpriced.

### `priceJSON`

- `raw, _ := json.Marshal(p)`: a slice of plain structs always marshals

### `catalogRef`

catalogRef names the model a row's sell prices belong to: an existing catalog by id, or the one this transaction creates for the key.

### `catalogRef.publicID`

- `publicID string`: set when the catalog is created in this transaction

### `catalogRef.expr`

expr is the SQL for the catalog id, using placeholder $n.

### `maxCatalogPublicID`

maxCatalogPublicID is the length of model_catalogs.public_id (varchar(64)), which the catalog admin's public id validation also enforces. provider_models.model_public_id holds up to 128 characters.

### `fitsCatalogPublicID`

fitsCatalogPublicID reports whether key can be a model's public id: varchar counts characters, not bytes.

### `resolveCatalog`

resolveCatalog plans the catalog for rows with none: the key's own catalog if it exists and is active, a new live one if no catalog holds the public id. An inactive or soft-deleted catalog with that id would hide or block the rows, so they are left unlinked and reported.

- `fmt.Fprintf(out, "note: %s: the routing name is longer than a model id (%d characters); %d row(s) with no m...`: No catalog can hold the key, so none matches it and creating one would fail the insert and stop the run before the later keys. The rows stay unlinked, as for an inactive catalog, and are reported; the rest of the key (positions, costs) is still processed.
- `return catalogRef{}, nil, errCatalogsMoved`: Created after lockCatalogs ran: not locked, so not written to.

### `groupRows`

groupRows maps each row to the model its sell prices belong to. A row linked to a soft-deleted catalog, or left unlinked, has none.

### `markOps`

markOps completes the key: every row is marked pricing_source manual, so native sync no longer rewrites a price the version tables now mirror, and stamped offerings_backfilled_at, the key's completion mark.

### `lifecycleFor`

lifecycleFor is the lifecycle a model's active flag implies, along the allowed transitions: an active model (or one with active unset, which the listing treats as active) is live; an inactive live model is retired; an inactive draft or retired model stays as it is. Nothing returns to draft, so draft is only ever the column default of a model that was never live.

### `lifecycleOps`

lifecycleOps sets the lifecycle of existing catalogs from their active flag, where it differs.

### `planLifecycles`

planLifecycles is the reconcile pass over every model.

### `existingCatalogIDs`

existingCatalogIDs lists the distinct live catalogs the rows link to.

### `keyReport`

keyReport collects what a key's plan reports in the run summary.

### `keyReport.models`

models records, per model the key's rows belong to, whether any of them is priced and whether any is active and priced. The run combines these across keys, so a model shared by keys is judged once.

### `routablePriced`

routablePriced is the row a model's default sell price may be seeded from: priced, and one inference can select (row.routable).

### `planKey`

planKey plans one key: the first backfill of a key none of whose rows is backfilled, or a reconcile (reason) of one that was. Rows keep a position they already have (the backfill's, or the admin's from a reorder or map); the rest are ranked with LegacySelect among themselves and placed after the key's maximum, so on a first run of an unordered key every row is ranked from 1. Rows with no model are linked. Every priced row's cost and sell price is brought to its current pricing, unpriced rows get the current borrowed maximum, and every row is marked (markOps).

- `sort.SliceStable(placed, func(i, j int) bool { return *placed[i].position < *placed[j].position })`: The key's order: existing positions, then the new rows.

### `planCosts`

planCosts gives each priced row an open cost version equal to its pricing, so cost keeps equal to sell until costs are edited separately. The source is costSource's. Unpriced rows get no cost, as today. An open manual cost that differs from the price is never replaced: nothing on the version proves this command wrote it (an administrator's cost can carry any reason and no creator), so that offering's cost is refused with a message and the other offerings go on.

### `costSource`

costSource is the source of the cost version planCosts keeps equal to a priced row's pricing. It is manual when an administrator set the row's price before offerings existed: the row already has an open manual cost, or it is not yet backfilled (so markOps has not rewritten pricing_source), its pricing_source is manual and it has no open legacy cost. An unbackfilled row with an open legacy cost had its pricing_source set by the catalog admin's sell mirror (mirrorOffering), which before cutover marks the row manual and keeps its legacy cost equal to the sell price; a manual cost would outrank that legacy cost and stop following later sell edits. Otherwise it is legacy, so a synced version still takes priority later.

### `planSells`

planSells plans the sell prices of a key's rows, model by model, against the versions already open. A model can have rows under several keys, so an open default written for another key is kept, and this key's rows are compared with it.

- Default: when the model has none (or an empty one), the price of its first-ranked row that is priced and routable (active, not paused, on an active provider). A model with no such row gets no default: its active rows are refused today, and a tariff inference cannot serve would make them billable, and would be what offerings mapped later inherit.
- Override: a priced row's own price, or for an unpriced row the key's borrowed maximum, wherever that differs from what the row resolves to (its open override, else the default). An unpriced row with nothing to borrow has its old borrowed override closed.

- `hasDef = false`: A model created in this transaction has no versions, and an empty open default prices nothing: both get a default below.
- `if i := slices.IndexFunc(rows, routablePriced); i >= 0 {`: The first-ranked row that is priced and routable. Not simply the first row: an inactive, paused or disabled provider's row can rank first, and rows keep their positions, so an unpriced one can too.
- `if hasOverride {`: Nothing active is priced, so there is nothing to borrow; an earlier borrowed override is stale.

### `openCost`

openCost is an open cost version as planCosts needs it.

### `openCosts`

openCosts returns the open cost versions of the rows, per source.

## prices.go

### `priceWriter`

priceWriter writes the backfill's cost and sell versions through the price repository (modelrepo.OfferingPriceRepository), in the backfill's own transaction, so they follow the one set of rules every other writer of the version tables follows: the parent rows FOR KEY SHARE and the key's advisory lock, a start never before any version of the key starts or ends (closed versions included), and the open version closed by id. The repository times a version when it is written, which is after the backfill holds the key's model and offering rows FOR UPDATE: a writer that committed while the backfill waited for them is behind it.

### `priceWriter.ctx`

- `ctx  context.Context`: carries tx as the repository's caller transaction

### `newPriceWriter`

newPriceWriter wraps tx for the repository. The repository names its tables without a schema, so the transaction's search_path is set to the backfill's schema (validated by main; SET LOCAL ends with the transaction).

### `priceWriter.catalogID`

catalogID resolves ref; a model this transaction created is read by its public id.

### `versionPrice`

versionPrice is the price as the backfill writes it: an empty price has an empty list of lines, never null.

### `costOp`

costOp appends a cost version: the repository closes the open version of the same offering and source, then inserts.

### `sellOps`

sellOps appends a sell-price version, the model default when offering is nil: the repository closes the open version for the same key, then inserts.

### `closeSellOp`

closeSellOp closes an offering's open sell override, so it inherits the default again.
