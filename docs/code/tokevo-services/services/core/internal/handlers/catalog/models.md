# tokevo-services/services/core/internal/handlers/catalog/models

## admin_alias_route.go

### `AdminModelRoute.registerAliasRoutes`

registerAliasRoutes mounts /v1/admin/models/aliases under the same platform-scope policy as the rest of the admin model surface. The model id is a wildcard because catalog ids contain '/'.

## admin_provider_route.go

### `AdminProviderRoute.RegisterRouter`

RegisterRouter mounts /v1/admin/providers/\*. AuthzAuthOnly + ScopePlatform; the parent admin group's RequireAdmin middleware does the actual gate. :providerPublicId grandfathered (rename to :providerPublicId tracked in legacy_param_grandfather.txt).

## admin_route.go

### `AdminModelRoute.RegisterRouter`

RegisterRouter mounts /v1/admin/models/\*. AuthzAuthOnly + ScopePlatform; the parent admin group's RequireAdmin middleware does the actual gate. Wildcard params (\*modelPublicId) and snake_case (:providerModelPublicId) are grandfathered alongside the public model wildcards.

- `catalogReg.Register(http.MethodGet, "/*modelPublicId", policy, route.GetModelCatalog)`: Catalog detail (wildcard supports IDs containing '/').
- `route.registerAliasRoutes(reg, policy)`: Model aliases (admin_alias_route.go).
- `route.registerVirtualModelRoutes(reg, policy)`: Virtual models (admin_virtual_model_route.go, ADR-0005).
- `if route.catalogAdminHandler != nil {`: Models, offerings, prices and the discovery inbox, addressed by numeric id under manage/ (catalog_admin_handler.go).

### `errUseModelsArea`

errUseModelsArea refuses a price or activation change through the old endpoints: those changes would skip the price versions and the audit log, so they go through /v1/admin/models/manage.

## admin_virtual_model_route.go

### `AdminModelRoute.registerVirtualModelRoutes`

registerVirtualModelRoutes mounts /v1/admin/models/virtual (ADR-0005) under the admin model surface's platform-scope policy. The id is a wildcard because virtual model ids contain '/'.

## auto_model_listing.go

### `autoModelSource`

autoModelSource answers whether an organization may use `tokevo/auto` (\*modelrouter.Router).

### `autoModelMetadata`

autoModelMetadata sizes the virtual model for clients that read limits from the listing (Claude Code auto-compacts at the listed context length): the SMALLEST window and completion cap among the candidates, because any of them may serve the next request. Unknown limits are left out.

### `autoModelRow`

autoModelRow is the merged-listing entry for `tokevo/auto`.

### `autoModelProviderRow`

autoModelProviderRow is the X-PROVIDER-DATA entry: there is no single provider, so the router stands in for one.

## byok_listing.go

### `byokModelSource`

byokModelSource lists the models the caller organization's own provider keys serve (domain/routing/orgcredential). It exists so a model only the org's key can reach — Tokevo has no route for it — still appears in /v1/models, which is where Codex, OpenCode and Pi pick their model from.

### `ModelRoute.appendBYOKModels`

appendBYOKModels adds the org-key models the platform listing lacks. A model both list stays the platform's row: the id is the same, and the request is routed to the org key either way. aliases maps a catalog id to the name the platform row was listed under.

- `alias := aliases[m.ModelPublicID]`: Voice-only models stay off the agent list here too.

## catalog_admin_handler.go

### `catalogAdminService`

catalogAdminService is what the catalog admin routes call; \*catalogadmin.Service implements it.

### `CatalogAdminHandler`

CatalogAdminHandler serves /v1/admin/models/manage: models, their provider offerings, sell prices, costs and the discovery inbox. Each route binds and validates its input, calls one service method and converts the result; the rules live in catalogadmin.

### `NewCatalogAdminHandler`

NewCatalogAdminHandler builds the handler.

### `CatalogAdminHandler.registerManageRoutes`

registerManageRoutes mounts the manage sub-group. Model public ids contain "/", so models are addressed by numeric id.

### `bindErrorMessage`

bindErrorMessage says what is wrong with a request body in terms of its JSON fields. The validator's own text names Go structs, fields and tags, which are not the API.

### `typeErrPath`

typeErrPath drops the Go type names encoding/json puts in the path of a field that belongs to an embedded struct ("CatalogModelAttributes.display_name" becomes "display_name"). Segments that are real JSON names, including nested objects such as "token_limits.context_length", are kept.

### `jsonPath`

jsonPath turns a validator namespace such as "ReorderOfferingsRequest.OfferingIDs[1]" into "offering_ids[1]", following embedded structs and json tags.

- `t = f.Type`: An embedded struct's fields sit at this level in JSON.

## model_alias_listing.go

### `modelAliasSource`

modelAliasSource is the narrow alias surface ModelRoute needs: the listing's rename map (already without shadowed aliases, see ModelAliasService.AliasesByModel) and the catalog route's alias → id lookup. Production injects \*domainmodel.ModelAliasService; tests inject a fake or nil.

### `applyModelAliases`

applyModelAliases returns the listing rows with each aliased model's id replaced by its alias. The input rows are not mutated — the merged and the per-provider listings are built from the same provider models, and the X-PROVIDER-DATA rows are the handler's own pointers.

Only the id changes. Display name, owner, pricing metadata and order all stay the target's, so an alias row is the same model under another name and clients that key on `id` (Claude Code's /model picker, tokevo-cli) hand the alias back on the next request, where resolution maps it home.

## model_catalog_handler.go

### `ModelCatalogHandler.GetCatalogForClient`

GetCatalogForClient is GetCatalog for the client-facing catalog route.

It answers only for a catalog /v1/models would list: the catalog is active and at least one active model row under an active provider serves it. Any other catalog is 404, so an inactive, deleted or unserved model is not described to clients here either.

A catalog row with no context window of its own answers with the window of those serving rows. A provider whose /v1/models lists ids only (Model Router's carries no limits) leaves every synced catalog without one while its model rows carry the real window, and clients read this endpoint first — tokevo-cli did, and pinned its 200k built-in for 1M models. The admin route keeps GetCatalog, so the console shows and edits what is actually stored, inactive catalogs included.

### `ModelCatalogHandler.servingRows`

servingRows are the catalog's model rows /v1/models lists: active, and under a provider that is itself active and not deleted.

A failed lookup is an error, not an empty answer: it decides whether the catalog may be shown at all, so guessing either way is wrong.

### `smallestContextLength`

smallestContextLength is the smallest context window the rows declare, 0 when none does. The smallest, because a client told the larger of two windows would overflow the provider with the smaller one; the auto-model listing takes the same minimum.

### `ModelCatalogHandler.UpdateCatalog`

- `if req.Active != nil && *req.Active != (catalog.Active == nil || *catalog.Active) {`: Activation goes through the Models area's lifecycle; an active value equal to the model's is accepted and ignored.
- `var columns []string`: Only the columns this endpoint may still change are written, so the active flag of the read above never undoes a lifecycle change that lands in between.
- `if catalog.ID != 0 {`: Update model_display_name in all provider_models that reference this catalog
- `catalog.Status = domainmodel.ModelCatalogStatusUpdated`: Mark as updated by admin (prevents auto-sync from overwriting)
- `updatedCatalog, err := h.modelCatalogService.FindByID(ctx, catalog.ID)`: The response shows the model as stored, including any concurrent write.

### `ModelCatalogHandler.BulkToggleCatalogs`

BulkToggleCatalogs no longer changes activation: that goes through the Models area, which audits it. A request that would change no catalog and no offering is a no-op; one that would change any is refused with 409.

## model_handler.go

### `ModelHandler.MergeModels`

- `iCatOrder := candidates[i].response.CategoryOrderNumber`: Then by category order number (lower = higher priority)
- `iModelOrder := candidates[i].response.ModelOrderNumber`: Then by model order number within category (lower = higher priority)
- `return candidates[i].response.ID < candidates[j].response.ID`: Finally by ID as tiebreaker

### `textModels`

textModels leaves out the voice-only models (domainmodel.IsVoiceModel): the agent-facing list and the default chat model are drawn from what the text APIs serve.

## native_refresh.go

### `ProviderHandler.RefreshNativeModels`

RefreshNativeModels repairs opted-in providers at most once per minute per process, including failures. Concurrent callers share the bounded operation.

## provider_handler.go

### `ProviderHandler.modelAliasService`

modelAliasService answers "is this string an alias of a model id?" when an exact lookup misses. Nil is a supported state (tests, and any caller that never configured aliases): resolution then stays exact-only.

### `ProviderHandler.resolutions`

resolutions caches what a public model id resolves to, found or not (domainmodel.ResolutionCache). Nil caches nothing, which is what a handler built as a struct literal in a test gets.

### `ProviderHandler.aliasTarget`

aliasTarget returns the model id behind `requested` when it is a published alias and not a model id of its own. Called only after an exact lookup on `requested` found nothing, so a real id is never shadowed by an alias.

A failed lookup is returned, not read as "not an alias": an unreachable alias table would otherwise turn every aliased request into a 404 "model not found" with nothing logged and no 5xx to alert on.

### `ProviderHandler.RegisterProvider`

- `provider, err := providerHandler.providerService.FindProviderByVendor(ctx, addProviderRequest.Vendor)`: Check if provider with the same vendor already exists if vendor != "custom". Web search providers are exempt: the same search engine may be added twice with different modes and prices (Exa auto and Exa deep).
- `if result.Category != domainmodel.ProviderCategoryLLM {`: Only LLM providers expose /v1/models; skip sync for OCR/custom non-LLM categories.

### `registerAutoEnableNewModels`

registerAutoEnableNewModels is the auto_enable_new_models a registered provider gets: the request's value, else off, so synced models arrive inactive until an admin enables them.

### `ProviderHandler.keepServableProviderModels`

keepServableProviderModels drops candidates whose parent provider cannot actually serve a request: inactive, soft-deleted, or missing.

FindActiveByModelKey / FindActiveByProviderOriginalModelID filter on provider_models.active ONLY — they never look at the parent provider. That gap is not theoretical: the schema seeds a deliberately INACTIVE "Tokevo (in-house)" provider carrying an active provider_models row for tokevo-1-preview purely so the cost calculator has an admin-editable pricing source. It has no base_url and no endpoints. Because routingcost.Select prefers the candidate with the lowest known price, and the pricing stub is the only candidate WITH a price, it used to win every selection for that model — producing "provider has no endpoints configured" while /v1/models happily advertised the live provider (that listing goes through BuildAccessibleProviderModels, which does filter on active providers). Listing and routing must agree.

Returns the survivors plus the providers it resolved, so callers do not have to look the winner up a second time.

### `filterServableProviderModels`

filterServableProviderModels is the pure decision half of keepServableProviderModels, split out so it can be unit-tested without a ProviderService. Keeps only models whose provider was resolved and is active: domainmodel.ServableRows, the rule bring your own key's list price shares.

### `ProviderHandler.SelectProviderModelAtLegacyPrices`

SelectProviderModelAtLegacyPrices is SelectProviderModelForModelPublicID as PRICE_SOURCE=legacy selects, in EVERY mode: routingcost.Select over the servable rows at provider_models.pricing, with no offering price read and no route order. Realtime (WebSocket and WebRTC sessions, their re-attachment and input transcription, and speech, which runs on a realtime session) stays on legacy pricing until its own cutover (decision D-6a2): under offerings the catalog admin mirror keeps that column at each offering's current sell price (its override, else the model default), so realtime charges the sell price of the offering the legacy selection picks.

### `legacySelect`

legacySelect is routingcost.Select as a pick: what PRICE_SOURCE=legacy selects, no price read.

### `ProviderHandler.ModelResolvable`

ModelResolvable reports whether a public model id resolves to at least one servable candidate, through the same cache and per-request memo the Select methods read. The model gate calls it before traffic-guard; a later Select for the same id in the same request then answers from the memo.

### `ProviderHandler.resolveCandidates`

resolveCandidates is the cached half of public-id resolution: the servable candidates after alias resolution, or which kind of miss it was, before routingcost.Select (B2, B15). Order of reads: this request's memo, then the process-wide cache, then the database. A failed lookup is returned and never cached, so the next request asks again.

The key is the trimmed lookup string plus includeInactive. The two finders already trim, so "  x " and "x" are one resolution.

- `version := domainmodel.CatalogVersion()`: Read BEFORE the lookups: a catalog write that lands while they run moves the version on, and Put then refuses to store what may be stale.

### `ProviderHandler.lookupCandidates`

lookupCandidates reads the catalog: the exact id, then an alias on a miss, then (inference only) for an id without a vendor namespace the one catalog id carrying it under one, then the servable filter. includeInactive selects FindByModelKey (inactive provider MODELS allowed) over FindActiveByModelKey; an inactive PROVIDER never serves either way. Only the model router's policy catalog check asks for inactive rows; every inference route resolves active ones.

- `aliased := false`: The exact id wins; an alias is consulted only when nothing carries the requested spelling. The rows returned are the TARGET's, so everything downstream (pricing, usage, limits) sees the real model_public_id.
- `if len(providerModels) == 0 && !includeInactive && !aliased {`: The bare step serves clients with a built-in model list, so inference only. The policy catalog check (includeInactive) validates ids a routing policy then stores as written; it must name a catalog id, not a bare one a later sync could make ambiguous. A published alias is the admin's answer for its spelling: when its target cannot serve, the request misses rather than reaching another vendor's model of that name.
- `providerModels, providers, err := providerHandler.keepServableProviderModels(ctx, providerModels)`: Drop candidates whose parent provider cannot serve (see keepServableProviderModels) BEFORE ranking, so a cheaper-but-dead provider cannot win the selection.

### `ProviderHandler.lookupBareCandidates`

lookupBareCandidates is the last step, for an id no model or alias carries: a bare id ("gpt-6-astra", which the Codex app's built-in picker sends) resolves to the one catalog id carrying it under a vendor namespace ("openai/gpt-6-astra"). Vendors are counted AFTER the servable filter, so a duplicate under a disabled or deleted provider never hides the model that can serve; two servable vendors stay a miss, never a guess. Like an alias it returns the target's own rows.

- `if _, ok := domainmodel.SingleModelPublicID(rows); ok && len(servable) == 0 {`: One id with no provider left answers as that id would.

### `ProviderHandler.lookupNamespacedBareCandidates`

lookupNamespacedBareCandidates serves a namespaced request from rows stored under the legacy bare spelling: "google/gemini-4-x" reaches "gemini-4-x". It is the inverse of the bare-id step and applies only when the requested namespace is the vendor the model family itself implies, so "acme/gpt-6-x" never claims "gpt-6-x". A namespaced row was already tried by the exact lookup above, so only bare rows qualify here.

### `selectFromResolution`

selectFromResolution turns a resolution into the (model, provider) pair, with the same 404s the uncached path answered: noModelUUID when nothing carries the id, noProviderUUID when nothing servable does.

Selection runs per request (it reads this request's units and records its decision). The winner and its provider are returned as COPIES: the cached values are shared across requests, and a caller that set a field on what it was handed must not change the next request's answer.

### `pickFromResolution`

pickFromResolution is selectFromResolution with the pick passed in.

### `offeringDisplayRows`

offeringDisplayRows are the rows /v1/models lists a model from. Until PRICE_SOURCE=offerings they are rows, which MergeModels reduces to one per model by their legacy price. From then on each model key's eligible rows go through the process's selector (pricesource.Source.SelectEach: the admins' route order, one price read for every key in the response), and the one row it would serve the model from is listed, priced at its sell version, so the list shows what a request is charged, not provider_models.pricing. A price read failure is returned.

- `selected, err := src.SelectEach(routingcost.Detached(ctx), groups)`: One price read for every key in the response. Detached: listing a model routes no request.

### `offeringProviderRows`

offeringProviderRows are the rows the X-PROVIDER-DATA variant of /v1/models lists, one per provider model, in the same response shape. Until PRICE_SOURCE=offerings they are rows; from then on each row is a copy priced at ITS OWN resolved sell version (pricesource.Source .Annotate: empty when it has none), never at provider_models.pricing nor at another offering's price. A price read failure is returned.

### `ProviderHandler.ProviderModelByID`

ProviderModelByID reads an offering and its provider by id, whatever their state, with NO selection and NO price read: what a realtime call recorded on the offering it was created on needs to hang up or re-attach to the same offering, whatever the routing (or the price source) would pick now. Copies, like every selection.

### `ProviderHandler.CallProviderForModelKey`

CallProviderForModelKey is the provider a realtime call recorded before the offering ids were kept was most likely created on: the key's rows (inactive provider models included, an inactive provider never) picked by the legacy selection (routingcost.LegacySelect), which is what created such a call. It reads NO offering price and goes through no price source, so ending an old call works the same in every PRICE_SOURCE mode, an unpriced or unreadable offering included. Nil when nothing serves the key.

### `selectPriced`

selectPriced picks the offering a request is routed to through the process's price source (pricesource.Current): the legacy selection, or, with PRICE_SOURCE=offerings, the admins' route order, the winner carrying its offering prices for admission and the usage row. An offering price that cannot be read is a retryable error: the request cannot be priced.

### `ProviderHandler.SelectProviderModelForProviderOriginalModelID`

- `providerModels, providers, err := providerHandler.keepServableProviderModels(ctx, providerModels)`: Drop candidates whose parent provider cannot serve (see keepServableProviderModels) BEFORE ranking, so a cheaper-but-dead provider cannot win the selection.
- `selectedProvider := providers[selectedProviderModel.ProviderID]`: Already resolved above; no second lookup.

### `ProviderHandler.SelectProviderModelForModelPublicIDIncludingInactive`

- `res, err := providerHandler.resolveCandidates(ctx, modelPublicID, true)`: Same alias fallback and servable filter as SelectProviderModelForModelPublicID. "IncludingInactive" refers to the provider_MODEL being inactive; an inactive or deleted PROVIDER still cannot serve.
- `return pickFromResolution(ctx, res, legacyPick, "1c8f485c-78b0-4a79-9605-213e96c4ef7a", "2d66c2d4-49ef-4f7d...`: It answers whether a model key is known (policy validation, the JEV classifier's catalog check), not which offering serves: the legacy pick, with NO price read and no serving eligibility, in every PRICE_SOURCE mode, so a model with only inactive offerings is known as in legacy.

### `legacyPick`

legacyPick is routingcost.LegacySelect as a pick: no price read.

### `ProviderHandler.SelectProviderModelForProviderOriginalModelIDIncludingInactive`

- `providerModels, providers, err := providerHandler.keepServableProviderModels(ctx, providerModels)`: "IncludingInactive" refers to the provider_MODEL being inactive — an inactive or deleted PROVIDER still cannot serve, so filter it out here too (see keepServableProviderModels).

## provider_model_handler.go

### `ProviderModelHandler.ListProviderModels`

- `providerIDSlice := make([]uint, 0, len(providerIDs))`: Convert maps to slices for batch lookup
- `providerMap, err := h.providerService.GetByIDs(ctx, providerIDSlice)`: Batch fetch providers and catalogs

### `ProviderModelHandler.UpdateProviderModel`

- `if changesPriceOrActivation(providerModel, req) {`: A price or activation change goes through the Models area, which versions and audits it. The console's edit dialog sends both on every save, so a value equal to the row's is accepted and ignored. An offering with no model has no sell price; its price is written by PUT /v1/admin/models/manage/offerings/:offeringId/price, guarded as a sell-price write.
- `var columns []string`: Only the columns this endpoint may still change are written, so a Models-area write (a sell price, an activation, a pause) that lands after the read above is not reverted by the stale row.
- `updatedModel, err := h.providerModelService.FindByPublicID(ctx, publicID)`: The response shows the row as stored, including any concurrent write.

### `changesPriceOrActivation`

changesPriceOrActivation reports whether the request would change the row's price, price source or activation.

### `ProviderModelHandler.BulkEnableDisableProviderModels`

BulkEnableDisableProviderModels no longer changes activation: that goes through the Models area, which audits it. A request that would change no row is a no-op that reports every row as skipped; one that would change any row is refused with 409.

## provider_route.go

### `ModelProviderRoute.RegisterRouter`

RegisterRouter mounts /v1/models/providers. Accepts a \*contract.Registrar for the parent /models group; the signature change is the only place the package-internal coupling shows up.

## route.go

### `accessibleModelSource`

accessibleModelSource is the narrow read surface ModelRoute needs to build the /v1/models listing. Production injects the concrete \*ModelHandler; the listing tests inject a fake (see route_test.go).

### `ModelRoute.autoModels`

autoModels lists `tokevo/auto` for organizations that may use it; nil never lists it.

### `ModelRoute.modelAliases`

modelAliases renames listed ids and maps an aliased catalog request home. Nil means "no aliases" (tests); an error from it degrades to the un-aliased listing rather than failing /v1/models, because a listing every OpenAI-compatible client depends on must not go down with a presentation-layer table.

### `ModelRoute.byokModels`

byokModels appends models only the caller org's own provider keys serve; nil lists the platform's models alone.

### `ModelRoute.virtualModels`

virtualModels lists virtual models (ADR-0005); nil lists none.

### `ModelRoute.catalogAliasTarget`

catalogAliasTarget is the model id behind an aliased catalog request, or false when the request is not an alias or aliases are unavailable.

- `log.Warn().Err(err).Str("requested", requested).Msg("[models] alias lookup failed; catalog lookup stays exa...`: A catalog read stays a 404 on a miss, but an outage must be visible.

### `ModelRoute.aliasesByModel`

aliasesByModel is the listing's rename map; empty when aliases are unconfigured or unavailable.

### `ModelRoute.RegisterRouter`

RegisterRouter mounts the /v1/models surface.

/v1/models requires the app-user auth chain (the handler indirectly resolves caller-accessible providers).

/v1/models/catalogs/\*modelPublicId is registered without WithAppUserAuthChain — the parent group already runs the standard auth middleware, so the JWT-validated principal is present, but the handler does not need a fully-resolved DB user. Wildcard param name kept snake_case (`model_public_id`) for now because the same name appears on /v1/admin/models/catalogs/\*modelPublicId and renaming requires touching both — tracked in legacy_param_grandfather.txt.

### `ModelRoute.GetModels`

- `reqCtx.Header(HeaderNativeClaudeRouting, "unconfigured")`: Advertise configuration support, not account entitlement or model access. Older/unconfigured servers must not silently receive unpinned CLI runs. This is an any-provider capability for this deployment, independent of iteration order. Caller-organization Pool eligibility remains an inference check; the signal does not expose which organization supplies discovery.
- `autoPolicy := ModelRoute.autoModelPolicy(reqCtx)`: `tokevo/auto` is listed, last, only where a request naming it would be routed: the caller's organization has an enabled policy.
- `rows, err := offeringProviderRows(ctx, accessibleModels.ProviderModels)`: The provider-data rows keep the canonical id and carry the alias beside it. Their consumers are admin forms (usage-limit policies pick a model from them), and chat/responses admit and record under the canonical id, so a policy saved on the alias would never match.
- `for _, vm := range virtual {`: The virtual model is appended after the aliases apply: it is never renamed, and an alias cannot take its id (domainmodel.ValidateAlias).
- `listed, err := offeringDisplayRows(ctx, textModels(accessibleModels.ProviderModels))`: Coding agents pick from this list, so voice-only models (Realtime, transcription) stay off it: they answer only the voice routes. The provider-data rows above keep them for admin forms.

### `ModelRoute.autoModelPolicy`

autoModelPolicy is the caller organization's enabled routing policy, or nil.

### `ModelRoute.GetModelCatalog`

- `publicID := strings.TrimPrefix(reqCtx.Param("modelPublicId"), "/")`: Wildcard param includes leading slash, so trim it
- `if err != nil && platformerrors.IsErrorType(err, platformerrors.ErrorTypeNotFound) {`: The listing may have handed the client an alias; the catalog row lives under the model id. Exact id first, alias only on a miss (same rule as request resolution), so an id is never shadowed.

## virtual_model_listing.go

### `virtualModelSource`

virtualModelSource lists the enabled virtual models (\*domainmodel.VirtualModelService).

### `listedVirtualModels`

listedVirtualModels are the enabled virtual models with at least one candidate among the caller's listed models: a request naming any other one would find nothing to serve it.

### `virtualModelMetadata`

virtualModelMetadata sizes a virtual model like tokevo/auto: the SMALLEST window and completion cap among its candidates, because a fallback may hand the next request to any of them. Unknown limits are left out.
