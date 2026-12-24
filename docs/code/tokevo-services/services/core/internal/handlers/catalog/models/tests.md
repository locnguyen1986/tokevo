# tokevo-services/services/core/internal/handlers/catalog/models: tests

## auto_model_listing_test.go

### `TestGetModels_ListsAutoOnlyForOrganizationsThatCanUseIt`

- `if last.ContextLength != 200000 || last.MaxCompletionTokens != 32000 {`: The smallest window and cap among the CANDIDATES — "other" (8k) is not one.

## catalog_admin_handler_test.go

### `fakeCatalogAdmin`

fakeCatalogAdmin answers every call with err when it is set, and with a small fixed result otherwise. It records the actor it was called with.

### `fakeCatalogAdmin.expectedPrice`

expectedPrice is the price SetUnlinkedOfferingPrice was called with.

### `fakeCatalogAdmin.remapped`

remapped is the offering RemapDiscovered was called with.

### `fakeCatalogAdmin.upstream`

upstream is the expected upstream id the last write was called with.

### `catalogRoutes`

catalogRoutes lists each route with a valid body, its success code and the error types the catalog admin reference lists for it.

### `TestCatalogAdminMapOntoAnExistingOffering`

offering_id maps the discovered row onto that existing offering, answering 200 rather than the 201 of a new offering; 0 is refused.

### `TestCatalogAdminRoutesValidateInput`

A write without a reason, and a malformed path id, are refused before the service is called.

### `TestAppendSellPricePassesTheExpectedOpenVersion`

expected_open_version_id reaches the service as sent: absent or null is no check, 0 is "none was open".

### `TestCatalogWritesPassTheExpectedUpstreamModelID`

expected_upstream_model_id reaches the service as sent on each write the pricing script makes (an override, token limits, an unlinked offering's price), and stays nil when absent.

### `TestSetUnlinkedOfferingPriceRequiresTheExpectedPrice`

Pricing an offering with no model requires expected_price, the price the editor read: without it the request is refused before the service is called, with it the price reaches the service as sent.

### `TestCloseSellOverrideRequiresTheExpectedOpenVersion`

Removing an override requires expected_open_version_id, the override the confirmation was opened on: without it the request is refused before the service is called, with it the id reaches the service as sent.

### `TestCatalogAdminRoutesRequirePlatformScope`

Every manage route carries the admin area's platform-scope policy; the parent /v1/admin group's RequireAdmin and the gateway's admin.models.manage entry gate it.

### `editableCatalogs`

editableCatalogs adds the writes and batch reads the old catalog endpoints use to catalogRows.

### `editableCatalogs.UpdateEditableColumns`

UpdateEditableColumns stores the description, the one column these tests edit; the old endpoint never calls the whole-row Update.

### `TestOldCatalogEndpointsRefuseOnlyAChange`

The old catalog endpoints refuse an activation change and accept an unchanged value, so existing callers keep saving everything else.

- `h, _ = oldCatalogHandler(false, true)`: Disabling an already disabled catalog whose offerings are all off, or excepted, changes nothing.

### `TestOldProviderModelBulkToggleRefusesOnlyAChange`

The old bulk-toggle of provider models refuses only when some row would change.

### `TestCatalogAdminBindErrorsCarryACode`

A malformed body answers 400 with a non-empty error code.

### `TestCatalogAdminBindErrorsNameJSONFields`

A 400 names the JSON field and the rule, never a Go struct, field or validator tag.

- `` {http.MethodPost, manage + "/models", `{"public_id":"x","reason":"r","display_name":5}`, "invalid request b... ``: Fields of the embedded attributes struct keep their JSON names only.
- `` {http.MethodPost, manage + "/models", `{"public_id":"x","reason":"r","default_price":{"lines":5}}`, "invali... ``: A nested JSON object keeps its real path.
- `` require.NotRegexp(t, `[A-Z][a-z]`, strings.TrimPrefix(body.Message, "invalid request body: "), tc.body) ``: No Go identifier (a capitalised word) after the fixed prefix.

### `TestOldAdminEndpointsBindErrorsCarryACode`

The older catalog and provider-model endpoints answer a bad body with 400 and a non-empty error code.

## catalog_admin_swagger_test.go

### `TestManageRoutesAreInTheSwaggerSpec`

Every route the Models area (/v1/admin/models/manage) registers is in the core swagger.json, by method and path, so `make swagger` cannot be forgotten for a new manage route again (#666, PR-B review round 2, item 5).

### `TestManageSchemasAreInTheSwaggerSpec`

The schemas the manage API changed carry their new properties in swagger.json: the provider-model response's offering fields, and the upstream guard on every request that takes it (#666, PR-B review round 3, item 6).

## model_alias_listing_test.go

### `stubAliases`

stubAliases is a fake modelAliasSource: a fixed rename map, or a failure.

### `TestApplyModelAliases_RenamesOnlyAliasedRowsAndLeavesInputAlone`

- `"openai/gpt-5-4":            "",`: an empty alias is no alias

### `TestGetModels_ListsTheAliasInsteadOfTheModelID`

The plain listing shows the alias IN PLACE OF the model's id, not beside it. The provider-data shape feeds admin forms (usage-limit policies), so it keeps the canonical id and carries the alias in its own field.

### `TestGetModels_AliasLookupFailureFallsBackToPlainIDs`

A broken alias table must not take /v1/models down: every OpenAI-compatible client reads it, and the aliases are presentation only.

## model_catalog_handler_test.go

### `catalogRows`

catalogRows answers FindByPublicID only; every other repository method is the embedded nil interface and would panic.

### `modelsByCatalog`

modelsByCatalog answers FindByFilter on ModelCatalogID (+Active).

### `liveProvider`

Providers come from providersByID (provider_alias_resolution_test.go). One missing from its map is what a soft-deleted provider looks like: the read skips it.

### `TestClientCatalogFallsBackToTheServedWindow`

A provider whose /v1/models lists ids only leaves the catalog without a window while its model rows carry the real one. tokevo-cli reads this endpoint first, so a NULL here pinned its 200k built-in for a 1M model.

- `servedBy(25, false, 200_000),`: an inactive row serves nothing
- `servedUnder(disabledProvider, 25, true, 300_000),`: nor does a disabled provider's row

### `TestClientCatalogHidesWhatTheListingHides`

The client catalog answers only for what /v1/models lists. Everything else is 404, the same answer as a catalog that does not exist.

- `if _, err := h.GetCatalog(context.Background(), tc.catalog.PublicID); err != nil {`: The admin read still shows it: the console edits inactive catalogs.

### `TestClientCatalogSurfacesAFailedServingLookup`

A failed serving-row lookup decides visibility, so it is an error rather than a guess in either direction.

### `columnCatalog`

columnCatalog serves one model and records column-scoped writes; a whole-row Update would hit the embedded nil interface and panic.

### `columnCatalog.FindByPublicID`

- `retired := false`: A lifecycle change lands between the handler's read and its write.

### `TestUpdateCatalogWritesOnlyItsOwnColumns`

The old catalog PATCH writes only the columns it edits, so a stale active flag never undoes a lifecycle change.

## provider_alias_resolution_test.go

### `modelsByKey`

modelsByKey is a ProviderModelRepository that only answers FindByFilter on ModelPublicID or ModelPublicIDs (+Active) and ListActiveModelPublicIDs; every other method is the embedded nil interface and would panic, which is the point — resolution must not need them.

### `TestSelectProviderModel_ExactIDBeatsAlias`

A real id always beats an alias of the same spelling: the alias table is consulted only after the exact lookup returns nothing.

### `TestSelectProviderModel_AliasFollowsTheTargetsActiveState`

An alias whose target has only inactive rows resolves through IncludingInactive (the router's policy catalog check) and not through the active-only path every inference route uses — the same rule the target id itself follows.

### `TestSelectProviderModel_AliasLookupFailureIsAnErrorNotANotFound`

An unreachable alias table is an internal failure, not an unknown model: a 404 "model not found" for every aliased request would hide the outage. The exact id still resolves, because the alias table is consulted only on a miss.

## provider_bare_id_resolution_test.go

### `TestSelectProviderModel_BareIDResolvesToTheOneNamespacedModel`

The Codex app's picker lists Codex's built-in OpenAI models and sends their bare ids. The catalog carries them under "openai/", and a bare id resolves to that model's own rows, so pricing and usage see the real id.

- `if ok, err := h.ModelResolvable(context.Background(), requested, false); err != nil || !ok {`: The model gate asks the same question before traffic-guard.

### `TestSelectProviderModel_ExactIDAndAliasBeatTheNamespace`

The exact id and an alias are both asked before the namespace: a bare catalog id ("tokevo-1-preview" is seeded that way) or an alias of that spelling is never redirected to a vendor's model.

- `for name, sel := range bothPaths(h) {`: A case variant of the bare catalog id misses the exact step, and the bare step must not then serve (and bill) it as "acme/tokevo-1-preview".

### `TestSelectProviderModel_AliasWithAnUnservableTargetNeverFallsToTheNamespace`

A published alias is the admin's answer for its spelling. When its target cannot serve, the request misses as it did before the bare step existed, rather than reaching another vendor's model of the same name.

- `plain := newAliasAwareHandler(map[string]string{},`: The same id with no alias published is a plain bare id.

### `TestSelectProviderModel_InactiveBareCatalogIDNeverFallsToTheNamespace`

A bare catalog id that is itself inactive misses the exact step, and its spelling still never reaches another vendor's copy.

### `TestSelectProviderModel_AmbiguousOrNamespacedIDsStayNotFound`

Two vendors carrying the same bare id is a question only the caller can answer, so neither is guessed. Ids with a namespace, or with more than one, are never retried under another.

### `TestSelectProviderModel_BareIDFollowsTheActiveRule`

The bare id follows the target's own active state, like an alias does, and an inactive duplicate does not make the active path's model ambiguous.

### `TestSelectProviderModel_PolicyCatalogCheckNeverResolvesABareID`

The policy catalog check (the only includeInactive caller) validates ids a routing policy then stores as written, so it accepts catalog ids only: a bare id it accepted would be stored bare and could become ambiguous after a later sync. It never resolves one, and never loads the bare-id index.

### `TestSelectProviderModel_HiddenCatalogDoesNotMakeABareIDAmbiguous`

A model whose catalog is hidden is not served by id, so it does not compete with a listed model for the same bare id either.

### `listCountingModels`

listCountingModels counts the id listings the bare-id index loads, and can fail them or the row reads that follow.

### `newBareIDHandler`

- `h.resolutions = nil`: No resolution cache: every lookup below reaches the catalog.

### `TestSelectProviderModel_UnservableDuplicateDoesNotMakeABareIDAmbiguous`

Vendors are counted among rows a provider can serve. A copy left under a disabled provider, or one whose provider is gone, never hides the model that can serve; a bare id whose only copy has no live provider answers as that id would ("model has no active provider").

- `},`: 3: deleted, so it is never returned

### `TestSelectProviderModel_PinnedFamilyResolvesOnlyUnderItsVendor`

A bare id of a family a dialect pins ("claude-" to anthropic, "jev-" to jev) only ever names that vendor's copy: another vendor's "acme/claude-x" never answers a bare "claude-x", even when Anthropic's row is missing (the Messages handler then discovers Anthropic's models instead), and it does not make Anthropic's own copy ambiguous.

### `TestSelectProviderModel_UnknownBareIDsNeverQueryRows`

An id no vendor carries costs no row query: the index of catalog ids answers it, and the index is loaded once, not per request.

### `TestSelectProviderModel_BareIDIndexFollowsCatalogWrites`

A catalog write in this process rebuilds the index, so a model added after the first bare lookup resolves at once.

### `TestSelectProviderModel_BareIDMatchesAMixedCaseStoredID`

The exact step matches the stored spelling; the bare step (like the alias step) is case-insensitive, including against a stored id that is not lowercase.

### `TestSelectProviderModel_BareIDLookupFailureIsAnErrorNotANotFound`

A failed index load or row read is ours, not the caller's unknown model: a 404 would hide the outage. Nothing failed is cached, so the next request asks again.

### `TestSelectProviderModel_NamespacedGoogleIDReachesABareLegacyRow`

A namespaced Google id reaches a row stored under the legacy bare spelling only while the namespace is the vendor the family implies. The same rule keeps another vendor's namespace from claiming it.

## provider_catalog_resolution_test.go

### `catalogsByID`

catalogsByID answers FindByIDs. A catalog missing from the map is what a soft-deleted one looks like: the read skips it.

### `modelsByEitherKey`

modelsByEitherKey answers FindByFilter on ModelPublicID or ProviderOriginalModelID (+Active).

### `TestSelectProviderModel_SkipsRowsOfInactiveOrDeletedCatalogs`

Inference must not serve what /v1/models hides. A catalog switched off by PATCH (which does not cascade to its rows) or soft-deleted leaves active provider-model rows behind; resolution drops them as the listing does.

### `TestSelectProviderModel_ACatalogWriteDropsTheCachedResolution`

A catalog write must drop cached resolutions, or a PATCHed-off catalog keeps serving from this replica's cache for the whole TTL. The catalog repository calls NoteCatalogWrite on every write (modelrepo tests pin that).

## provider_handler_test.go

### `TestRegisterProviderAutoEnableDefaultsOff`

A provider registered without auto_enable_new_models gets it off, so its synced models arrive inactive; an explicit value is kept.

## provider_model_handler_test.go

### `fakeProviderModelRepo`

fakeProviderModelRepo serves one row; the embedded nil interface makes any other call panic, which keeps the test honest about what the handler touches.

### `fakeProviderModelRepo.afterRead`

afterRead runs once, after the first read, standing in for a write that lands between the handler's read and its update.

### `fakeProviderModelRepo.columns`

columns records each UpdateEditableColumns call.

### `fakeProviderModelRepo.UpdateEditableColumns`

UpdateEditableColumns copies only the named columns, as the database does.

### `TestUpdateProviderModelRefusesAPriceOrActivationChange`

The old endpoint no longer changes a price or activation: those go through the Models area, which versions and audits them.

### `TestUpdateProviderModelAcceptsUnchangedPriceAndActivation`

The console's edit dialog sends pricing and active on every save. Values equal to the row's are accepted and ignored, so the rest of the edit saves.

### `TestUpdateProviderModelWritesOnlyItsOwnColumns`

The old endpoint writes only the columns it edits, never the whole row, so a Models-area write that lands after its read survives.

### `TestUpdateProviderModelWithNothingToEditWritesNothing`

A request that edits nothing writes nothing.

### `TestListProviderModelsRefusesAnUnknownProvider`

An unknown provider must not turn a filtered list into the whole list.

## provider_price_source_test.go

### `textPrice`

textPrice bills text: a prompt and a completion line at micro.

### `TestSelectionGoesThroughThePriceSource`

TestSelectionGoesThroughThePriceSource: every inference selection reads the installed price source, so PRICE_SOURCE=offerings routes by the admins' order and hands admission the offering prices, while the cached candidates stay untouched.

### `TestProviderOriginalIDSelectorsGoThroughThePriceSource`

TestProviderOriginalIDSelectorsGoThroughThePriceSource: the selectors by provider-original id route and price like the model-key ones, through the installed price source.

### `TestCallProviderForModelKeyReadsNoPrice`

TestCallProviderForModelKeyReadsNoPrice: the provider of a realtime call recorded without offering ids is found by the legacy selection over the key's rows, with no offering price read, so it answers in every PRICE_SOURCE mode, where a selection fails on an unreadable price.

### `TestRealtimeSelectionIsLegacyInEveryMode`

TestRealtimeSelectionIsLegacyInEveryMode is decision D-6a2: the selection realtime uses (SelectProviderModelAtLegacyPrices) picks as PRICE_SOURCE=legacy does, the cheapest provider_models.pricing, and returns that column with no offering prices, in every mode; it reads no offering price, so an unreadable price store changes nothing. Inference's own selection still routes and prices from the offerings.

### `TestKnownModelCheckIgnoresServingEligibility`

TestKnownModelCheckIgnoresServingEligibility: SelectProviderModelForModelPublicIDIncludingInactive (policy validation, the JEV classifier's catalog check) answers whether a model key is known. A model whose only offering is inactive or paused, on an active provider, is known in every PRICE_SOURCE mode, as in legacy, whatever the offering price read says of its serving eligibility, and even when that read fails.

### `twoOfferings`

twoOfferings is one model served by two offerings with distinct legacy prices (1 and 2) and sell versions (7000 and 5000) under offerings, 2 ordered first.

### `TestModelsProviderDataRowsCarryTheirOwnSellVersions`

TestModelsProviderDataRowsCarryTheirOwnSellVersions goes through GET /v1/models with X-PROVIDER-DATA: true. Under PRICE_SOURCE=offerings each row is listed at its OWN sell version, not provider_models.pricing, and the response keeps the same shape.

- `decode := func(rec *httptest.ResponseRecorder) ([]map[string]json.RawMessage, map[uint]string) {`: decode returns the raw items and each row's prompt price in USD per 1M tokens, by row (offering 1, then 2).

### `TestModelsListOverHTTPShowsTheRoutedSellPrice`

TestModelsListOverHTTPShowsTheRoutedSellPrice: without X-PROVIDER-DATA the model is listed once, at the sell version of the offering the route order serves.

### `TestModelsListShowsTheServingOfferingsSellPrice`

TestModelsListShowsTheServingOfferingsSellPrice for /v1/models: under PRICE_SOURCE=offerings each model is listed from the offering the route order serves, at its sell version, not from the cheapest provider_models.pricing row.

### `countingPriceResolver`

countingPriceResolver counts its reads (ResolveMany calls) and the rows each read asked for.

### `TestModelsListReadsEveryKeysPricesInOneRead`

TestModelsListReadsEveryKeysPricesInOneRead: under PRICE_SOURCE=offerings GET /v1/models reads the offering prices of every key in the response with ONE resolver call (one statement), not one per key. 100 keys of two offerings each: one read of all 200 rows, and each key is still listed from its own route-order winner at its sell.

- `pm.RoutePosition = pos(2 - i%2)`: The second offering of each key is first in the route order.
- `want[pm.ModelPublicID] = fmt.Sprint(i + 1)`: µUSD per 1K × 1000 = USD per 1M

## provider_resolution_cache_test.go

### `countingModels`

countingModels counts the catalog reads resolution makes, and can fail them.

### `TestCachedAndFreshCandidatesSelectTheSame`

B2's verify item: a cached candidate list and a fresh one produce the same Select result, and the same recorded routing decision.

- `freshHandler.resolutions = nil`: no cache: every call reads the catalog

### `TestUnknownModelIsCachedWithItsOwnError`

"No such model" is cached too: after the first miss, a request for an unknown model costs no catalog read, and gets the same 404 as the first.

- `_, _, inactive := h.SelectProviderModelForModelPublicIDIncludingInactive(context.Background(), "ghost/model")`: The IncludingInactive miss keeps ITS uuid; the key includes the flag.

### `TestCatalogWriteMakesANewModelVisible`

Any catalog write drops what this process cached, so a model an admin adds is visible on the next request here (other replicas: within the TTL).

### `TestSelectReturnsCopiesOfCachedValues`

The cached rows are shared; what a caller is handed is its own copy.

### `TestMemoKeepsOneRequestConsistent`

Within one request the gate's answer is final: the memo holds it even when the catalog changes between the gate and the handler.

## provider_selection_test.go

### `TestSyncProviderModelsRedirectDoesNotTouchCatalog`

- `providerService := domainmodel.NewProviderService(&redirectSyncProviderRepo{provider: provider}, pmService,...`: The nil catalog service and embedded repository writes panic if sync proceeds. A redirect must fail before any catalog read or mutation.

### `TestFilterServableProviderModels_DropsInactiveProvider`

TestFilterServableProviderModels_DropsInactiveProvider is the regression guard for the routing bug the schema exposed.

That migration seeds a deliberately INACTIVE "Tokevo (in-house)" provider with an ACTIVE provider_models row for tokevo-1-preview, purely so the cost calculator has an admin-editable pricing source. It has no base_url and no endpoints. FindActiveByModelKey filters on provider_models.active only, and routingcost.Select prefers the lowest known price — so the pricing stub (the only candidate carrying a price) won every selection for that model and inference failed with "provider has no endpoints configured", while /v1/models still advertised the live provider.

### `TestFilterServableProviderModels_DropsUnresolvedAndNil`

TestFilterServableProviderModels_DropsUnresolvedAndNil covers the defensive paths: a provider id with no row (soft-deleted, so GetByIDs omits it), an explicit nil provider, and a nil candidate.

### `TestFilterServableProviderModels_AllActiveKeepsOrder`

TestFilterServableProviderModels_AllActiveKeepsOrder proves the filter is not reordering candidates — routingcost.Select owns ranking, this only removes.

### `TestFilterServableProviderModels_Empty`

TestFilterServableProviderModels_Empty keeps the empty-input contract.

## route_test.go

### `TestGetModelCatalogServesAnExperimentalModel`

A catalog the listing shows and requests may use is readable by its id too.

### `stubSource`

stubSource is a fake accessibleModelSource standing in for \*ModelHandler, so the /v1/models tests exercise the real handler body without a DB. MergeModels is the identity here: de-duplication across providers is ModelHandler's concern and is not what these tests are about.

### `accessible`

accessible builds one active provider plus one provider_model per id, which is all the response builders need.

### `TestGetModels_SourcesFromProviderModels`

TestGetModels_SourcesFromProviderModels proves /v1/models builds its listing from the provider_models aggregation across active providers, not from an exposed-models curation layer or an external proxy catalogue.

### `TestGetModels_EmptyCatalogIsOKNotNotFound`

TestGetModels_EmptyCatalogIsOKNotNotFound guards the behavior 36166fe introduced: a deployment with no providers configured yet returns 200 with an empty list. OpenAI-compatible clients treat a 404 here as a hard failure.

### `TestGetModels_ReturnsFullActiveCatalog`

TestGetModels_ReturnsFullActiveCatalog pins the router's contract: /v1/models lists every active provider_model, with no per-caller filtering layer in between.

### `TestGetModels_ProviderDataShape`

TestGetModels_ProviderDataShape covers the X-PROVIDER-DATA branch, which is built by a different response builder (one row per provider_model) than the default merged shape.

### `TestGetModels_PublishesCatalogCapabilities`

TestGetModels_PublishesCatalogCapabilities covers the wiring: the catalog rows BuildAccessibleProviderModels returns reach both listing shapes, and an alias rename keeps its catalog.

## voice_listing_test.go

### `TestGetModels_LeavesOrgKeyVoiceModelsOff`

An organization's own key does not bring a voice model back onto the list.

### `TestGetModels_LeavesVoiceModelsOffTheAgentList`

Coding agents pick from /v1/models, so the voice-only models are left off it; the provider-data rows admin forms read still carry them.

### `TestAppendBYOKModelsKnowsThePlatformAlias`

A platform model listed under its alias is not listed again under its own id because the organization's key serves it too.
