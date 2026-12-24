# tokevo-services/services/core/internal/bootstrap/runtime: tests

## adminconfig_poller_test.go

### `TestAdminConfigPollTick`

- `s.rebuildErr = nil`: The failure clears: the SAME change must be picked up again.

## billing_metrics_test.go

E1 at the exposition end

The dispatcher's own tests pin that a failed count produces the sentinel instead of zero. These pin the other half: that the sentinel reaches the GAUGE unclamped, that the series is unknown before any pass has run, and that only one loop writes the dead-letter depth.

Read back through the registry rather than with prometheus/testutil, which would add a module requirement (kylelemons/godebug) for three assertions.

### `gaugeValue`

gaugeValue reads one unlabelled gauge off the process registry.

### `TestTheOutboxGaugesStartUnknown`

TestTheOutboxGaugesStartUnknown.

A scrape landing between process start and the dispatcher's first pass would otherwise report an empty outbox — and so would every scrape during a database outage, because the count queries are the first thing to fail. Both are "nobody knows", and 0 is the one value that must never stand in for it: 0 RESOLVES the alert that says a customer's hold is still standing.

It calls the boot routine itself rather than reading whatever the live gauges happen to hold: init() runs once per process, so a test that read them directly would be pinning whichever test ran before it.

- `var sink billingSettlementMetrics`: Every "how much is outstanding" gauge, including the three that were left out at first: `reconcile_undelivered` is written in the same call as `reconcile_inconsistent`, and the finalizer's two were written only on a healthy pass — so all three sat at 0 from boot until the first successful read, each a positive claim made by a process that had not looked.

### `TestTheFinalizerSentinelsReachTheGaugeUnclamped`

TestTheFinalizerSentinelsReachTheGaugeUnclamped: the finalizer loop publishes -1 for a backlog or depth it could not read, and the sink must pass that through the same way it does for the outbox figures.

### `TestTheSentinelReachesTheGaugeUnclamped`

TestTheSentinelReachesTheGaugeUnclamped: the dispatcher publishes -1 for a figure it could not read, and the sink must pass it through. Clamping it to zero — "a count cannot be negative" — would reintroduce the whole defect at the last hop.

### `TestOnlyTheDispatcherWritesTheDeadLetterGauge`

TestOnlyTheDispatcherWritesTheDeadLetterGauge.

Two loops writing one series means the published value is whichever ran last, and these two run at different rates: the dispatcher every 5s, the reconciler every 60s behind a flag. So the reconciler routinely overwrote a fresh reading with a minute-old one — and a reconciler pass whose own count came back stale or zero would overwrite the dispatcher's reading of a real backlog with it.

- `sink.ReconcileState(0, 3)`: The reconciler reports its own view of the invariants and NOTHING about the dead-letter depth. If ReconcileState still took a third figure this would not compile; that it does is the enforcement.

### `TestTheJobPanicCounterIsRegisteredPerLoop`

TestTheJobPanicCounterIsRegisteredPerLoop: the counter is what turns "this loop is crash-looping on one row" from log archaeology into a number, so it has to be on the registry and it has to separate the loops.

### `TestTheSettlementOutcomeCollectorsAreRegistered`

TestTheSettlementOutcomeCollectorsAreRegistered.

The counters live in the domain package that decides them, and this repo does not use the global prometheus registerer — so a collector nobody registers here is a metric that exists in the code and on no exposition endpoint. That failure is completely silent, which is why it is asserted.

- `if !seen["tokevo_billing_settled_charge_usd_total"] {`: settlements_total is a CounterVec with no children until something settles, so Gather does not report it; the charge total is a plain Counter and always present. Registration is proved by the second, and by the fact that a duplicate or missing registration would have panicked in init().

## data_initializer_test.go

### `fakeProviderModelRepo.affect`

affect, when set, overrides the rows-affected count, to play a replica that booted alongside and flipped the rows first.

### `fakeProviderModelRepo.FindByFilter`

FindByFilter honours the filters readiness sends: Active (the eligible rows) and ModelPublicID (FindByModelKey, the rows a key's model-wide rate is taken from). Ignoring the key gave every unpriced row another key's rate, so no row was ever deactivated.

### `TestCheckPricingReadiness_DeactivatesAnUnpricedActiveModel`

An unpriced ACTIVE model is deactivated and boot continues.

### `TestCheckPricingReadiness_AnUnpricedInactiveModelDoesNotStopBoot`

The case from the crash loop: the model is unpriced only on an INACTIVE row. Boot continues and nothing is written.

### `TestCheckPricingReadiness_AMissingCatalogStillStopsBoot`

No priced row at all is a missing catalog. Boot fails and nothing is written.

### `TestCheckPricingReadiness_AFailedDeactivationDoesNotStopBoot`

A failed deactivation is logged, not fatal. Admission still refuses the model per request.

### `capturedAudit`

capturedAudit is an audit logger over a dry-run database: the INSERT is built but not sent, and its bound values are captured.

### `TestCheckPricingReadiness_ShadowReportsAndLeavesModelsInService`

SHADOW observes and charges nothing, so an unpriced model costs nobody anything: boot reports it and leaves it in service.

- `missing := &fakeProviderModelRepo{rows: []*model.ProviderModel{unpricedRow(1, "a", true)}}`: A missing catalog still stops a SHADOW boot, as it always did.

### `TestCheckPricingReadiness_AuditsTheDeactivation`

A deactivation is recorded in audit_logs, not only in the boot log, so an admin can find out why a model went away.

- `if vars[0] != pricingReadinessActor || vars[2] != "provider_model.deactivate_unpriced" || vars[3] != "provi...`: (admin_user_id, admin_email, action, resource_type, resource_id, payload, …)

### `TestCheckPricingReadiness_AReplicaThatChangedNothingAuditsNothing`

A replica booting alongside finds the rows already flipped. It changed nothing, so it records nothing.

### `fakeCatalogRepo`

fakeCatalogRepo serves FindByIDs, the catalog read of the inference eligibility predicate.

### `initializerWithCatalogs`

initializerWithCatalogs is initializerOver whose provider-model service reads catalogs, as the wired one does.

### `draftCatalogs`

draftCatalogs holds a draft (inactive) model 7 and a live model 8.

### `TestCheckPricingReadiness_ADraftsActiveOfferingDoesNotStopBoot`

A billing-enabled installation with no published model and a draft whose discovery was mapped as active before it has a price: inference hides the draft, so the readiness check does not count its offering and boot is not refused as a missing catalog.

### `TestCheckPricingReadiness_AuthorityKeepsADraftsStagedActivation`

With other priced rows present, AUTHORITY deactivates unpriced rows inference serves, but never a draft's staged activation.

### `imageOnlyRow`

imageOnlyRow is a gpt-image offering priced per image only, the tariff the go-live guard and Images admission accept (domainmodel.AdmissionBillable).

### `TestCheckPricingReadiness_AnImageOnlyTariffStaysLive`

An AUTHORITY boot judges an offering in the dialect admission charges it: an image-only tariff is priced, so the offering stays live next to another priced one, and a deployment whose only priced offering it is boots instead of refusing to start as a missing catalog.

## inference_metrics_test.go

### `TestInferenceSeriesAreOnTheScrapedRegistry`

The inference series core owns are on the scraped registry. A collector that is defined but not registered here is a metric nobody sees.

- `for _, name := range []string{`: The histogram has no children until the first park, so it is not listed by Gather yet; its registration is covered by MustRegister not panicking at init.
- `"tokevo_inference_admission_stage_seconds",`: Request-stage timing and job freshness: pre-created.

## install_order_pg_test.go

### `remoteUpstream`

remoteUpstream is the provider bootstrap's upstream: it lists the one model id "boot" and counts the listings it served.

### `bootCatalog`

bootCatalog is a live model served by one offering of the configured bootstrap provider ("Remote LLM Provider"), which is INACTIVE: the offering is not routable, and it has a sell version but no cost version, so it is unpriced for PRICE_SOURCE=offerings once it becomes routable.

### `TestInstallLeavesAnExistingConfiguredProviderAlonePostgres`

TestInstallLeavesAnExistingConfiguredProviderAlonePostgres: the environment creates its provider once. An administrator disabled it, so boot neither re-activates it nor reads its listing, and its unpriced offering stays unroutable, which is what lets the PRICE_SOURCE=offerings preflight pass.

### `TestInstallRefusesAnInvalidPriceSourceBeforeAnyWriterPostgres`

TestInstallRefusesAnInvalidPriceSourceBeforeAnyWriterPostgres: PRICE_SOURCE=offerings with legacy catalog sync is refused before any boot-time writer runs, so the refused boot leaves the catalog as it was: the provider bootstrap neither re-activated its provider nor fetched a listing.

## install_pg_test.go

### `pgInstall`

pgInstall is Install's catalog on a fresh PostgreSQL schema, with the repositories and services wire_gen builds for the data initializer.

### `pgInstall.initializer`

initializer is the data initializer as wire_gen builds it.

### `TestInstallJudgesReadinessOnTheRowsLeftActivePostgres`

The reviewer's readiness case on PostgreSQL: under one key, a prompt-only row, a completion-only row and an unpriced row that would borrow the two rows' lines. AUTHORITY boot judges the key rate left after its own deactivations: the two partial rows are unpriced, and so is their borrower once they are gone.

- With another priced model, the first Install deactivates all three and a second Install finds nothing to change; the borrower is never left active on a rate nobody serves.
- With no other priced model, the catalog is missing: the first Install refuses before changing anything, and so does the second, rather than the first leaving a catalog with no usable rate behind.

- `` p := h.provider(t, "prov_ready", model.ProviderOpenAI, "Ready", `{}`) ``: One provider per row: a provider serves a key once.
- `borrower := h.offering(t, p3, "pmdl_borrower", "acme/split")`: The borrower first (lowest id), so a single pass would judge it while the partial rows still count in the key rate.

### `TestInstallResolverSeesASellPriceWrittenThroughTheWiredServicePostgres`

The offering price resolver Install registers is cleared by the catalog admin service as wire builds it (infrastructure.ProvideCatalogAdminService, whose Invalidate calls pricing.OnPricingUpdated): after Install, a warm resolve, then a different default sell price written through that service, the next resolve returns the new price. Removing the production writer's hook call leaves the cached price.

### `TestInstallUnderOfferingsOverlaysTheAdmissionCatalogPostgres`

TestInstallUnderOfferingsOverlaysTheAdmissionCatalogPostgres runs on PostgreSQL through Install as boot runs it: with PRICE_SOURCE=offerings and inbox sync, the preflight reads the catalog in one snapshot after the boot-time writers, and the admission catalog (the DBSource overlay) then reads the model's sell version for a real prompt line, not provider_models.pricing. With the offering's cost version closed, Install refuses and installs nothing.

### `DataInitializer.withOfferings`

withOfferings wires the offering price reads the cutover needs, as wire_gen does.

### `isolationRecorder`

isolationRecorder records the transaction each version read runs in ("\<isolation>/\<read only>", or "none" outside one).

## install_test.go

### `storedProviders`

storedProviders is a provider table: FindByFilter honours Active and Kind.

### `noAdminConfig`

noAdminConfig fails every admin config write; Install only logs that.

### `loadConfig`

loadConfig loads the process configuration from env, as boot does.

### `TestInstallLeavesThePriceResolverUncached`

After Install, the normal startup path, the offering price resolver reads the store on every resolve: it has no cache for a price write to clear, so a write on another replica, which runs no hook here, reaches the next request (it replaces the invalidation registration).

## price_resolver_invalidation_test.go

### `countingPrices`

countingPrices serves no versions and counts the reads. The embedded interface panics on any other method, which the resolver never calls.

### `TestPriceResolverReadsTheStoreOnEveryResolve`

The offering price resolver keeps no cache: every resolve reads the store, so no price write, on this replica or another, needs an invalidation to reach the next request.

## price_source_test.go

### `versionRepo`

versionRepo serves the two reads the preflight and the resolver make.

### `TestPriceSourceOfferingsIsRefusedUntilEveryRoutableOfferingIsPriced`

TestPriceSourceOfferingsIsRefusedUntilEveryRoutableOfferingIsPriced is the cutover's boot guard: PRICE_SOURCE=offerings fails boot while a routable offering lacks a sell or cost version, and installs once none does. Shadow boots either way and only reports.

- `row := linkedRow(1, 100, "vendor/a")`: A row priced only by its versions: provider_models.pricing is empty, which the legacy readiness check would deactivate under AUTHORITY.
- `if err := versioned.checkPricingReadiness(ctx, &config.Config{BillingMode: config.BillingModeAuthority, Pri...`: The legacy readiness check no longer judges provider_models.pricing.

### `TestPriceSourceOfferingsNeedsInboxSync`

TestPriceSourceOfferingsNeedsInboxSync: legacy provider sync could publish a routable offering with no price versions after the preflight passed, so PRICE_SOURCE=offerings refuses to boot unless sync runs in inbox mode, however ready the catalog is.

## run_jobs_test.go

### `fakeJob`

fakeJob captures Start/Stop calls so the placement can be asserted without spinning up the real worker pools.

### `TestRunJob_Skipped`

- `stop := runJob(Mode("gateway"), ownerCore, "core-only", j)`: Owner != mode means the job is not started and deferred Stop is a no-op.

### `panicOnUseJob`

panicOnUseJob stands in for a real job's nil receiver: every method dereferences the pointer, so calling either on nil takes the process down. The real jobs do this by touching j.log and j.interval in Start.

### `TestRunJob_TypedNilPointerIsNotStarted`

TestRunJob_TypedNilPointerIsNotStarted is the regression guard for the boot panic a disabled feature would otherwise cause.

A provider that declines to build its job returns a nil \*Job. Assigned into the startable interface that is a typed nil: the interface is NOT equal to nil, so the old `j == nil` guard let it through and Start dereferenced the nil receiver — crashing core at boot precisely because a feature was switched OFF. TOKEVO_BILLING_JOBS_ENABLED=false is exactly that path.

- `var absent *panicOnUseJob`: nil pointer, non-nil interface once passed

## run_price_source_pg_test.go

### `TestRefusedPriceSourceCreatesNoSchemaPostgres`

TestRefusedPriceSourceCreatesNoSchemaPostgres: PRICE_SOURCE=offerings with legacy catalog sync is refused from the configuration alone, before the data initializer is built, so the database is not opened and AUTO_MIGRATE creates no schema. The accepted combination runs the same constructor, which does create it (the control that the constructor under test is the one that migrates).

## run_startup_price_source_pg_test.go

### `runStartupChild`

runStartupChild marks the child process TestRunRefusesAnInvalidPriceSourceBeforeOpeningTheDatabasePostgres starts: it runs Run itself, which ends the process.

### `TestRunRefusesAnInvalidPriceSourceBeforeOpeningTheDatabasePostgres`

TestRunRefusesAnInvalidPriceSourceBeforeOpeningTheDatabasePostgres is It exercises Run's own startup path, not the helper. A child process (this test binary again) calls Run with PRICE_SOURCE=offerings, CATALOG_SYNC_MODE=legacy and AUTO_MIGRATE on a fresh schema. Run must refuse the configuration at its data initializer step, before the initializer is built: the process exits with the "create data initializer" error naming CATALOG_SYNC_MODE=inbox, and the schema does not exist. Were Run to build the initializer first, the constructor would open the database and migrate the schema, and the refusal would come later, from Install ("install data").

## runtime_metrics_collectors_test.go

### `TestCaptureMetricsCollectorReadsLiveAtomicsWithoutDoubleCounting`

A zero-value service supplies real atomics without constructing a repository or starting the capture pipeline. Every scrape reads absolute counter values, so repeated scrapes must not add them again.

## startup_stop_test.go

### `TestStoppedDuringStartup`

A startup step cancelled by the shutdown signal is a clean stop; the same error without the signal, or any other error, is still a failure.

### `TestPprofStopsWithTheProcess`

The profiler must not keep the process alive after the shutdown signal.
