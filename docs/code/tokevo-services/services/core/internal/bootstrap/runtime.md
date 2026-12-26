# tokevo-services/services/core/internal/bootstrap/runtime

## adminconfig_poller.go

### `adminConfigPollInterval`

adminConfigPollInterval bounds how stale another replica's view of a platform-settings write can be. The writing replica applies instantly; the rest converge within one tick.

### `snapshotRebuilder`

snapshotRebuilder is the slice of \*adminconfig.Service the poller needs; narrowed for testability.

### `startAdminConfigPoller`

startAdminConfigPoller watches the admin_config store fingerprint and republishes the runtime configuration snapshot when it changes, so hot-reloadable settings written on any replica reach every replica online. It refreshes per-process state, so it runs in every core-binary process regardless of job-owner mode — deliberately not a runJob singleton.

### `adminConfigPollTick`

adminConfigPollTick performs one poll cycle and returns the fingerprint to carry into the next one. The fingerprint only advances past a change once a snapshot was actually published for it: a rebuild that could not publish (ErrSnapshotNotPublished, e.g. a transient store failure) keeps the old fingerprint so the SAME change is retried on the next tick — otherwise a single failed rebuild would leave every replica permanently stale until an unrelated later write. A rejection report, by contrast, means the snapshot WAS published (minus invalid overrides); retrying would rebuild the identical snapshot, so the fingerprint advances.

## billing_metrics.go

The billing settlement lag SLO

These are the FIRST tokevo_billing_\* series in the tree, and they exist because the three facts they carry are the only ones an operator cannot get from a log line at the moment they need them: a log says what one pass saw, and these say what is true NOW.

Each one is money that has not finished moving:

```text
outbox_pending          settlements committed on this side and unknown on the
                        other. Every one is a hold standing after the
                        customer's request finished.
outbox_oldest_seconds   how long the OLDEST of those has been waiting. It is a
                        separate series from the count because they fail
                        differently: ten thousand young rows is a throughput
                        problem and one three-hour-old row is a stuck
                        resolution, and an alert on the count misses the
                        second.
outbox_dead_lettered    resolutions nobody is trying to deliver at all. Above
                        zero means a human has to redrive something.
attempts_uncertain      AT-11's open alert as a number.
reconcile_inconsistent  the invariant check. Above zero means the
                        two sides disagree about a settled charge.
```

They are GAUGES rather than counters because every one answers "how much is outstanding", which is a level. The events — a delivery, a dead-letter, a discretionary release — are logged with stable event names instead, because an event is what an alert should fire on once rather than integrate over.

### `billingJobPanicsCounter`

billingJobPanicsCounter is the observable half of the settlement loops' panic recovery.

A COUNTER RATHER THAN A GAUGE, because the recovery makes the panic survivable and turns the question into a rate: one panic is a poisoned row, a steady rate is a loop that is doing no work at all while the process it runs in — the one serving gateway traffic — looks perfectly healthy. `loop` is a build-time constant, so the cardinality is the number of loops.

### `init`

- `promRegistry.MustRegister(billingsettle.PrometheusCollectors()...)`: The settlement-outcome counters live in the domain package that decides them (the same arrangement authsync and usagetracking use, and for the same reason: the settler must be able to observe without importing bootstrap), and they are registered explicitly here because this repo deliberately does not use the global prometheus registerer.

### `markBillingGaugesUnknown`

markBillingGaugesUnknown puts every "how much money is outstanding" gauge into the unknown state, and init() is its only production caller.

\-1 UNTIL THE FIRST PASS, for the reason jwksLastRefreshGauge is: a scrape before reconciliation has ever run would otherwise report 0 inconsistencies, which falsely satisfies an alert on "inconsistent > 0" — and a reconciler that is switched off looks exactly like one that keeps finding nothing.

THE SAME CONVENTION ON THE THREE OUTBOX FIGURES, where it carries a second job. A scrape landing between process start and the dispatcher's first pass would otherwise report an empty outbox — and so would every scrape during a database outage, because the dispatcher's count queries are the first thing to fail. Both cases are "nobody knows", and the one value that must never stand in for it is 0: 0 RESOLVES the alert that says a customer's hold is still standing.

See billingcharge.UnknownCount / UnknownAge for the producing end. The operator-facing contract is `< 0 for 5m` per series, written down in ee/docs/billing-settlement-observability.md §1.1.

EVERY "how much is outstanding" GAUGE IS HERE, not just the four that were first fixed. The reconciler writes `reconcile_undelivered` in the same call as `reconcile_inconsistent`, so a scrape before its first pass reported 0 undelivered envelopes next to -1 inconsistencies — one of the pair claiming to know. The finalizer's `attempts_uncertain` and `breaker_work_pending` were written only on a HEALTHY pass, so both held 0 from process start until the first successful read, and 0 on AT-11's open alert is a positive claim that no customer credit is held. The loops publish -1 on a failed pass too, so the boot state and the outage state are the same value.

It is a named function rather than seven lines inside init() so the boot state is assertable: init() runs once per process, so a test that read the live gauge would be pinning whatever ran before it rather than this code.

### `billingSettlementMetrics`

billingSettlementMetrics implements jobs.SettlementMetrics over the registry.

It is in this package because the registry is, and the interface is in `jobs` because runtime already imports jobs to construct them — the dependency can only point this way without a cycle.

### `billingSettlementMetrics.ChargeOutboxLag`

ChargeOutboxLag records the three delivery figures.

### `billingSettlementMetrics.UncertainBacklog`

UncertainBacklog records AT-11's backlog.

### `billingSettlementMetrics.BreakerWorkPending`

BreakerWorkPending records the depth of owed AT-14 trips.

### `billingSettlementMetrics.ReconcileState`

ReconcileState records the invariant check.

IT NO LONGER WRITES THE DEAD-LETTER GAUGE. Two loops writing one series means the published value is whichever loop ran last, and the two do NOT agree the way an earlier note here claimed: the dispatcher runs every 5s and the reconciler every 60s behind a flag, so the reconciler's minute-old figure routinely overwrote a fresh one — and, worse, a reconciler pass whose own count failed would have overwritten the dispatcher's reading of a real backlog. The dispatcher owns `tokevo_billing_charge_outbox_dead_lettered` alone, and it is the loop that is not optional.

The reconciler's own view of the dead-letter depth is not lost: it is a cross-check from the other side, and it is reported on the pass's log line.

### `billingSettlementMetrics.CyclePanic`

CyclePanic records a recovered settlement-loop panic.

### `ProvideBillingSettlementMetrics`

ProvideBillingSettlementMetrics is the wire provider.

## data_initializer.go

### `DataInitializer.Audit`

Audit records what boot changes on its own, such as a provider model it deactivated for having no price. Nil records nothing.

### `DataInitializer.PricingSource`

PricingSource is the process-wide DB-backed price catalog. It is shared with the admission ceilings (billing PR C1) — see Install for why it must be one instance rather than two.

### `DataInitializer.PriceResolver`

PriceResolver is the offering price resolver. It has no cache: every request reads the open versions.

### `DataInitializer.OfferingPrices`

OfferingPrices reads the offering price versions uncached, for the PRICE_SOURCE preflight and the admission catalog's overlay.

### `DataInitializer.DB`

DB runs the PRICE_SOURCE preflight in one snapshot (preflight). Nil reads statement by statement.

### `DataInitializer.installPriceSource`

installPriceSource reads PRICE_SOURCE and installs the process's price source. PRICE_SOURCE=offerings is refused, failing boot, unless every routable offering has a model, a sell and a cost version and a sell price that bills its dialect (pricesource.Preflight): the cutover never charges a routable offering from a price it does not have. Shadow runs the same preflight and only logs what it found. An unknown value runs as legacy and is logged.

- `log.Warn().Str("mode", string(mode)).`: Decision D-6a2: realtime's cutover is a follow-up.
- `prices := d.OfferingPrices`: The admission catalog (a request whose offering is not known yet) and the analytics estimate read the sell prices too. Uncached here: the DBSource has its own cache, cleared by the same hook.

### `DataInitializer.validatePriceSource`

validatePriceSource checks the PRICE_SOURCE configuration, with no read and no write: the mode (ok false for an unknown value, which runs as legacy), the offering price wiring it needs, and PRICE_SOURCE=offerings with CATALOG_SYNC_MODE=inbox. Install runs it BEFORE any boot-time writer, so a refused combination changes nothing; the catalog preflight still runs after the writers (installPriceSource).

### `validatePriceSourceConfig`

validatePriceSourceConfig is the configuration half of validatePriceSource: the mode and PRICE_SOURCE × CATALOG_SYNC_MODE, from the configuration alone. Run calls it before the data initializer is built, so a refused combination neither opens the database nor runs AUTO_MIGRATE (newDataInitializer).

- `return mode, ok, platformerrors.NewError(ctx, platformerrors.LayerInfrastructure, platformerrors.ErrorTypeV...`: Legacy sync creates and prices offerings in provider_models directly, so it could publish a routable offering with no price versions after the preflight passed.

### `DataInitializer.preflight`

preflight runs pricesource.Preflight in ONE consistent read: a READ ONLY, REPEATABLE READ transaction over DB, so the providers, the routable offerings and their price versions it judges are one snapshot, and a write committed while it reads cannot make it judge a mix. It takes no lock and writes nothing. Without DB (tests) it reads statement by statement.

### `DataInitializer.Install`

- `if _, _, err := d.validatePriceSource(ctx, cfg); err != nil {`: THE PRICE SOURCE CONFIGURATION IS VALIDATED FIRST, before any write below: a refused PRICE_SOURCE × CATALOG_SYNC_MODE combination leaves the catalog as it found it.
- `if d.PricingSource != nil {`: Wire the DB-backed price lookup so cost calculations read admin-edited provider_model.pricing rows. It is the only price source: before this line every model is unpriced and costs the $3/$6 fallback. Safe to install before any RecordUsage call reaches the hot path. The DBSource is INJECTED rather than constructed here (billing PR C1).

  It used to be built inline, which was fine while the analytics cost figure was its only consumer. Admission ceilings are now a second consumer of the same rows, and the two must not disagree: an admin price edit that took effect for the dashboard but not for the ceiling would leave core authorizing at a rate it no longer charges, and the difference would be platform loss on every request until the cache TTL expired. One injected instance means one cache, and SetCacheInvalidator below clears both views at once.
- `if err := d.checkPricingReadiness(ctx, cfg); err != nil {`: Calculator readiness (billing plan C0). The $3/$6 silent fallback is forbidden once any org can be billed.
- `return d.installPriceSource(ctx, cfg)`: THE PRICE SOURCE IS INSTALLED LAST: its preflight judges the catalog every boot-time writer above (readiness deactivations, provider bootstrap and its sync) has left, not one they change after it.

### `DataInitializer.bootstrapProviders`

bootstrapProviders registers the configured providers when none is active.

### `DataInitializer.checkPricingReadiness`

checkPricingReadiness makes sure a billing-enabled deployment never charges at the hardcoded $3/$6 per 1M fallback.

tokenusage.EstimateCost logs `fallback_pricing_used` and carries on. That is right for an analytics figure and wrong for a charge, because the fallback is a price nobody agreed to.

ONE UNPRICED MODEL DOES NOT STOP THE PROCESS. This used to be a boot failure, so a single model synced without a price (a new provider model, an alias target) crash-looped core and took every other model down with it. Now:

- AUTHORITY deactivates the unpriced rows and records that in audit_logs. An inactive model is neither listed in /v1/models nor resolved by any inference route, for any principal, so this takes it out of service.
- SHADOW only reports them. It observes and charges nothing, so an unpriced model costs nobody anything, and taking models out of service would change what a soak is meant to observe.

Admission stays the backstop for a model that loses its price under a running process: a credit-authorized request for a model with no rate is refused 422 not_safely_billable before any hold.

Boot still fails when NO servable row is priced. That is a catalog that was never seeded, and deactivating every model would hide the whole router and lose the record of which models were enabled. It also fails when the check cannot read the catalog.

The check is scoped to billing-enabled deployments. With billing DISABLED the cost is only ever a dashboard number.

- `return nil`: PRICE_SOURCE=offerings: prices come from the offering versions, and installPriceSource's preflight already refused boot unless every routable offering is priced from them. This check judges provider_models.pricing, which no longer prices anything.
- `if report.CatalogMissing() {`: Rows and model ids are counted separately on purpose: one model id can be unpriced under two providers, and reporting "1 of N" for two broken rows would understate the repair.
- `rows := make([]string, 0, len(report.ToDeactivate))`: The provider-model public ids are what the admin console and PATCH /v1/admin/models/provider-models/:providerModelPublicId take.
- `log.Error().Err(err).`: Not fatal: admission still refuses the model for enforced orgs. Until someone prices or disables it, it stays listed and servable to orgs that are not charged.
- `d.Audit.Log(ctx, audit.AdminAuditEntry{`: Only the replica whose UPDATE flipped rows records it: the write is limited to rows still active, so a replica booting alongside finds nothing left to change.

### `pricingReadinessActor`

pricingReadinessActor names boot as the actor in audit_logs, which has no user for a change nothing requested.

### `DataInitializer.ensureProvider`

ensureProvider creates the provider when it does not exist. It never changes one that does, so console edits survive a restart.

## metrics.go

Metrics exposition for the gateway/core split. Plan §7 / Phase 4.2.

Uses prometheus/client_golang for the wire-level exposition so the Prometheus default-collector metrics (process/go/build_info) are emitted automatically alongside the tokevo-specific gauges. The custom registry stays per-process so /metrics on the gateway and on the core report only that binary's series — no cross-process leakage even when both run on the same host.

### `promRegistry`

promRegistry is the per-process registry. We deliberately do NOT use the global prometheus.DefaultRegisterer so a future package can't inject metrics from another scope (e.g. a test) into the live /metrics output. promhttp.HandlerFor(promRegistry, ...) binds the registry explicitly.

### `init`

- `promRegistry.MustRegister(usagetracking.PrometheusCollectors()...)`: Request-grade usage series (analytics A4). The collectors live in the usagetracking domain package; registration stays here so the explicit per-process registry remains the only exposition path.
- `promRegistry.MustRegister(inferencemetrics.PrometheusCollectors()...)`: Inference-path series: stream ends, rejects by stage, cooldown parks and upstream connection reuse.
- `promRegistry.MustRegister(model.CatalogPrometheusCollectors()...)`: Inbox-mode provider sync: automatic pauses, resumes and inbox size.
- `jwksLastRefreshGauge.Set(-1)`: Initialize the JWKS gauge to -1 so a scrape immediately after boot observes "no refresh yet" rather than 0 (which would falsely satisfy the GatewayJWKSStale alert until the first refresh).

### `metricsState`

metricsState keeps the JWKS client pointer + the most recent peer label so the GaugeFunc-style updaters can sample on demand.

### `setMode`

setMode is called once at boot to publish the runtime mode on the metrics surface.

### `setJWKSClient`

setJWKSClient records the JWKS client used by AcceptGatewayJWT so the metrics goroutine can poll its last-refresh age.

### `pollJWKSAge`

pollJWKSAge sets the jwks_last_refresh gauge. Polled every second from startMetricsListener so the gauge reflects wall-clock age without each scrape having to walk into the JWKS client.

### `startMetricsListener`

startMetricsListener binds /metrics on cfg.MetricsPort using promhttp's standard handler bound to the per-process registry. A background goroutine ticks the JWKS age + peer-age gauges so the values stay current between probes. The listener is a separate http.Server from the gin engine so an inbound /metrics scrape cannot collide with any business route.

## probes.go

Health and readiness probes for the split. Plan §7 / Phase 4.2.

Liveness (/healthz) must never depend on a peer service — if it did, a transient core outage would also kill the gateway pod, defeating the resilience the split is supposed to provide. Readiness (/readyz) is allowed to depend on peers: a gateway whose core is unreachable SHOULD fall out of the load-balancer rotation until core recovers.

Gateway:

```text
/healthz — 200 when the process is up and the delegation minter
           is loaded. No outbound calls. Always cheap.
/readyz  — 200 only when /healthz passes AND core is reachable.
           Reachability is sampled once every 5s and the result is
           cached, so a flurry of /readyz requests doesn't generate
           one core RTT per check.
```

Core:

```text
/healthz — 200 when the process is up and a database ping returns
           under 100ms.
/readyz  — 200 when the database answers a ping and has been
           initialized. It does not compare migration versions.
```

The probe wiring is mounted by replacing the placeholder handlers http_server.go installed at boot.

### `coreLivenessHandler`

coreLivenessHandler is the core's /healthz — pings the database with a 100ms timeout. If the DB ping fails or exceeds the deadline, the pod is failing liveness and should be restarted.

### `coreReadinessHandler`

coreReadinessHandler is the core's /readyz: a database ping, then the migrationsReady callback when one is given.

## run.go

### `Run`

Run is the tokevo-core bootstrap loop. Core owns the database-backed application graph, business handlers, and background jobs. Other Tokevo services now run their own service-local bootstraps and reach Core over HTTP compatibility boundaries while domain extraction continues.

- `cfg, err := config.Shared()`: Shared so this cfg IS the instance wire injects everywhere — admin config overrides applied below must land on the config the serving path reads.
- `if cfg.ModelProviderSecret == config.DefaultModelProviderSecret {`: The routing-only session key is an HMAC under a secret derived from MODEL_PROVIDER_SECRET; set it before anything can serve a request.
- `if os.Getenv("VERSION_TAG") == "" {`: Install the W3C trace-context propagator at boot. With no SDK configured this is a no-op for span emission, but it still lets service-local HTTP clients carry traceparent headers into Core.
- `ctx, stopSignals := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)`: SIGINT/SIGTERM cancel ctx, which is what makes every graceful-shutdown path below reachable at all.

  Without this, `Application.Start`'s context was only ever cancelled when an internal component errored, so a SIGTERM from Docker or Kubernetes killed the process under the OS default disposition and none of the cancellation work ran: the billing pass was raced rather than cancelled, the HTTP server never entered its drain window, and every long-lived job was terminated mid-step. The handling existed and was unit-tested; nothing in production could reach it. `ee/services/billing` already does this in its own bootstrap.
- `shutdownTracing := serviceruntime.StartTracing(ctx, serviceName)`: Install the real OTLP span exporter when OTEL_ENABLED is set. With it off this is a no-op and the global TracerProvider stays a no-op (propagation still works via the propagator set above).
- `dataInitializer, err := newDataInitializer(ctx, cfg, CreateDataInitializer)`: Data install + admin config overrides run BEFORE CreateApplication on purpose: many wire constructors copy cfg fields into their own structs (provider clients, pricing caches, …), so overrides applied after wiring would never reach those subsystems — not even on restart. Install must precede ApplyOverrides because SyncFromConfig seeds the registry rows ApplyOverrides reads.
- `config.CapturePristine(cfg)`: The pristine baseline must be captured BEFORE ApplyOverrides mutates the shared config: online reloads rebuild snapshots from this baseline, and clearing an override could otherwise never restore the environment value.
- `if err := dataInitializer.AdminConfigService.RebuildSnapshot(ctx); err != nil {`: Publish the initial runtime snapshot for hot-reloadable settings and start the poll loop that folds in writes made on other replicas. The poller is deliberately NOT a runJob singleton: the snapshot is per-process state and every replica must converge on its own. A not-published initial rebuild is benign: Runtime() falls back to the boot config, which ApplyOverrides above has already mutated.
- `client, err := githubsignals.New(cfg.GitHubAppID, cfg.GitHubPrivateKey, func() string {`: OAUTH_FRONTEND_URL is hot-reloadable: hand the client a runtime snapshot read, not a boot-time copy.
- `jwksURL := os.Getenv("TOKEVO_DELEGATION_JWKS_URL")`: AcceptGatewayJWT is core's only sign-in check, so core does not start without the address of the gateway's public keys.
- `if err := keys.Refresh(ctx); err != nil {`: Eager refresh so the first inbound request doesn't pay the round-trip. Failure is non-fatal: the gateway may start later, and an unknown key is fetched on demand.
- `setJWKSClient(keys)`: Lets tokevo_gateway_jwks_last_refresh_seconds_ago be scraped.
- `Revocation: permissiveRevocation{},`: Core does not check for revoked tokens; see permissiveRevocation.
- `wireRuntimeMetrics(application)`: Mount mode-specific health probes and start the dedicated metrics listener on cfg.MetricsPort. Liveness never depends on the peer; readiness does.

### `wireProbes`

wireProbes swaps the placeholder /healthz and /readyz handlers on HTTPServer with Core-specific implementations. Core liveness checks DB reachability; readiness also leaves room for migration-state enforcement.

### `dbPingFunc`

dbPingFunc returns a closure that pings the global GORM database handle. Uses the underlying \*sql.DB so the ping respects a context deadline. Returns a fast error if database.DB has not been wired.

### `newDataInitializer`

newDataInitializer validates the PRICE_SOURCE × CATALOG_SYNC_MODE configuration and only then builds the data initializer with create, whose construction opens the database and runs AUTO_MIGRATE: a refused combination creates no schema and writes nothing. The checks that need the wired repositories stay in Install, after construction.

### `migrationsReadyFunc`

migrationsReadyFunc reports whether the database handle is open. It does not compare migration versions: with AUTO_MIGRATE on, boot has applied them.

### `permissiveRevocation`

permissiveRevocation always answers "not revoked". Nothing writes delegation_revocations, so there is no revocation to check for: a gateway token is valid until it expires, 60 seconds after it was minted.

### `jobOwner`

jobOwner names the service that owns a particular Core runtime job.

### `shouldRun`

shouldRun returns true when the given owner's jobs should fire in the current Mode. Owner must match the mode exactly.

### `startable`

startable is the runtime-job contract every long-lived worker satisfies. The runtime calls Start to kick off the loop and Stop to drain it on shutdown.

### `jobIsAbsent`

jobIsAbsent reports whether j carries no job at all.

A plain `j == nil` is NOT enough, and the difference is a boot panic. Every caller passes a concrete pointer (\*jobs.UsagePartitionJob, …), so a provider that declines to build its job hands over a NIL POINTER IN A NON-NIL INTERFACE: the interface value holds a type, `j == nil` is false, and runJob goes on to call Start on a nil receiver, which dereferences j.log and takes the process down before it ever serves a request.

That is the mechanism by which a provider returning nil — the natural way to express "this loop is switched off" — would turn a disabled feature into a crash loop. Hence the reflect check.

No provider currently relies on it: the billing jobs are always constructed and decide internally whether to loop, because returning nil would have made "disabled" mean "abandon durable work". The guard stays because it was broken for EVERY job in the list, and the next author to reach for the obvious idiom should not discover that at boot.

- `return false`: A value-typed job cannot be nil; treat it as present.

### `runJob`

runJob conditionally fires a Start/Stop pair, logging the placement decision so misdeployed binaries surface at boot.

### `Application.Start`

Start runs every long-lived loop the Core Application owns. Core-owned jobs include model sync, the API-key reaper, the auth-sync dispatcher, and the archive worker.

- `if application.UsageTrackingService != nil {`: Durable intake is ready before the server can accept inference requests.
- `defer runJob(mode, ownerCore, "billing-admission-reaper", application.BillingAdmissionReaperJob)()`: Billing (plan C0). Both are behind TOKEVO_BILLING_JOBS_ENABLED, which defaults false. They are always CONSTRUCTED and decide for themselves whether to loop: with the flag off each WATCHES its durable queue on a slow tick and starts if work ever appears, because disabling production must not abandon an attempt that is still holding a customer's credit — and another pod may still be producing.

  The flag is deliberately independent of TOKEVO_BILLING_MODE so the wiring can be rehearsed before activation day: a job that has only ever run in production is a job nobody has seen run.
- `defer runJob(mode, ownerCore, "billing-charge-dispatcher", application.BillingChargeDispatcherJob)()`: Billing (plan C2), the settlement half, and started for the same reason. The reconciler's own flag is checked inside its Start, so it is registered here unconditionally: a job whose registration is conditional is one whose wiring is only exercised in the deployments that already trust it.
- `defer runJob(mode, ownerCore, "org-provisioning-driver", application.OrgProvisioningDriverJob)()`: Personal-org provisioning driver. Started unconditionally so its own Start() can report whether ORG_PROVISIONING_ENABLED gated it off — a job missing from this list would be indistinguishable from one that silently declined to run.

### `servePprof`

servePprof serves the profiler until ctx ends. It closes at once: a profile still being taken must not hold up the shutdown.

### `Application.usageJournal`

usageJournal builds durable usage intake for USAGE_JOURNAL_MODE. "db" (the default) is the shared usage_journal_entries table every replica drains, with the file journal under USAGE_JOURNAL_DIR as its best-effort outage fallback; leftover file entries are moved into the table before intake opens. "file" keeps the per-replica file journal alone. Anything else, or db mode without a database, fails boot rather than silently changing where usage is kept.

signals is Run's signal context, which only SIGINT/SIGTERM cancels (ctx is Start's, which a failing component also cancels): a readiness check cut short by an actual shutdown exits cleanly instead of logging FTL.

- `log.Warn().Err(err).Msg("usage journal file fallback unavailable; database outages will refuse usage intake")`: The table is the durable store; the file is only its outage fallback. Without it a database outage refuses intake (Submit returns false and the caller keeps the reservation).

### `stoppedDuringStartup`

stoppedDuringStartup reports whether err is only the shutdown signal reaching a startup step. signals must be Run's signal context, cancelled by SIGINT or SIGTERM and nothing else; a context an internal failure can cancel would hide that failure. Kubernetes stops a pod mid-boot when a rollout is reverted or scaled down; such a stop exits cleanly instead of logging FTL, so it does not read as a crash.

## runtime_metrics_collectors.go

### `captureMetricsSnapshotSource`

captureMetricsSnapshotSource is deliberately smaller than capture.Service so the collector can be exercised with an in-memory snapshot. MetricsSnapshot returns the service-owned atomics; collection loads them individually without touching the database or starting any work.

### `captureMetricSeriesList`

captureMetricSeriesList is a fixed enum. The labels are code-owned and never derived from a request, organization, model, destination, error, or other caller-controlled value. Keep one entry for each atomic in capture.Metrics.

### `dbPoolStatsSource`

dbPoolStatsSource is implemented by \*sql.DB. Keeping the source as the one-method interface makes tests deterministic and makes it explicit that collection is limited to the in-memory sql.DB.Stats call.

### `wireRuntimeMetrics`

wireRuntimeMetrics attaches only Core-owned runtime sources to the existing per-process registry. It is called once after the Wire application is built; no scrape-time SQL, polling goroutine, or tenant/request labels are added.

## types.go

Package runtime owns the wire-injected Core Application and the tokevo-core bootstrap loop. Gateway, Auth and Billing have service-local bootstraps outside the Core module.

### `Mode`

Mode selects which service runtime Core is acting as. The Core module now supports only ModeCore; non-Core services use their own modules.

### `ModeCore`

ModeCore listens on CORE_HTTP_PORT (default 8090), runs core-side jobs, and accepts gateway-minted delegation tokens on private routes.

### `Application`

Application is the wire-injected bag of Core jobs, registrations, HTTP server, and crontab.

### `Application.BudgetAlertJob`

BudgetAlertJob drains the notification outbox budget thresholds fill.

### `Application.CaptureService`

Data capture: the Stage 1 writer (CaptureService), Stage 2 uploader and the retention sweep (domain/content/capture).

### `Application.CaptureManifester`

Session manifests, training-data exports and imports from Langfuse.

### `Application.GuardrailService`

GuardrailService writes guardrail match events and sweeps retention.

### `Application.InsightsSummaryJob`

InsightsSummaryJob is nil only when the summary service is absent; which model each organization is summarised with is decided inside the sweep.

### `Application.InsightsLinkJob`

InsightsLinkJob joins metered requests to client sessions.

### `Application.BillingAdmissionReaperJob`

Billing (plan C0). Both jobs are inert while the activation mode is DISABLED: the reaper finds no attempts because none are written, and the lifecycle dispatcher's gate refuses delivery.

### `Application.BillingCoordinator`

BillingCoordinator and BillingOutbox are held here so C1 can reach them when it wires admission into the four inference handlers, and so the whole graph is exercised at boot today — an unreferenced provider is one Wire prunes, and a pruned coordinator is one nobody discovers is misconfigured until the PR that needs it.

### `Application.BillingChargeDispatcherJob`

Billing (plan C2). The three settlement loops. All three are inert while nothing settles: the dispatcher's gate refuses delivery under a DISABLED ceiling, the finalizer finds no post-dispatch attempts because none are written, and the reconciler is behind its own flag.

### `Application.BillingSettlementOps`

BillingSettlementOps is held here for the same reason BillingCoordinator is: it is the audited operator surface (redrive, park, requeue) and the PR that mounts it as a route mounted under /admin/billing/settlements behind RequireAdmin, but an unreferenced provider is one Wire prunes — and a pruned ops verb is one nobody discovers is misconfigured until the day an operator needs to redrive a dead-lettered charge.

### `Application.UsageTrackingService`

UsageTrackingService is exposed so run.go can size and start the usage batch writer as a core-owned job (Start/Stop satisfy runJob's startable).

### `Application.UsageJournalDB`

UsageJournalDB is the write pool the shared usage journal claims and acknowledges on; its transactions are the ones the token usage and usage-limit repositories join.

### `Application.UsagePartitionJob`

UsagePartitionJob creates token_usage's upcoming monthly partitions. It drops none.

### `Application.ClaudePoolRekeyJob`

ClaudePoolRekeyJob re-encrypts pooled credentials that are not under the current key (legacy rows from the schema, or after a rotation). Inert while TOKEVO_CLAUDE_POOL_ENABLED is false.

### `Application.BYOKMaintenanceJob`

BYOKMaintenanceJob re-seals organizations' provider keys under the current encryption key and re-checks them daily.

## wire.go

### `AllProviders`

AllProviders is the single source of every provider and interface binding the runtime needs. The wire injectors below consume it — the gateway / core split is expressed at the wire.Build level via the struct targets, not via separate generated files.

- `wire.Bind(new(middleware.InviteChecker), new(*invite.Service)),`: Invite + domain-mapping checkers used by middleware.
- `wire.Bind(new(usagetracking.UsageLimitFinalizer), new(*usagelimits.Service)),`: Usage tracking finalizes preflight usage-limit reservations after actual token/cost accounting is persisted, and reuses the limit subject resolution to attribute org-less events (OTLP, webhooks).
- `wire.Bind(new(usagehandler.OrgDirectory), new(*organization.Service)),`: Member-facing active-org usage reads resolve the platform default org through the organization service.
- `wire.Bind(new(usagehandler.ValueReader), new(*outcome.Service)),`: The analytics value view reads outcomes through the reader interface the usage handler declares; the outcome service is the one implementation.
- `wire.Bind(new(usagehandler.SessionReader), new(*clientsessions.Service)),`: Insights reads client sessions through the reader the usage handler declares.
- `wire.Bind(new(usagehandler.AgentDirectory), new(*authinfra.RBACAdminClient)),`: Agent budget targets are checked against auth's service-principal directory.

### `CreateApplication`

CreateApplication resolves the Core Application struct.
