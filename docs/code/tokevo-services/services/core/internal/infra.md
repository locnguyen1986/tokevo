# tokevo-services/services/core/internal/infra

## billing_provider.go

### `BillingProvider`

BillingProvider is the wire set for the billing plan's C0 slice.

It is a separate set from InfrastructureProvider so the whole of billing can be read (and reviewed) in one place rather than interleaved with forty unrelated providers. Everything it builds is inert while the activation mode is DISABLED, which is the default.

- `wire.Bind(new(billingsettle.LimitFinalizer), new(*billing.LimitReserver)),`: C2 settlement binds

  They live HERE rather than in BillingSettlementProvider for the reason the note below already records: wire requires a bind and the provider of the concrete type to be in ONE set, and every concrete type on the right-hand side of these five is provided above.

  The two clock binds are the same concrete type reached through two ports, and that is deliberate rather than redundant: the settler and the dispatcher must sample ONE clock, or a fenced write and the backoff it schedules would be reasoning about different "now"s.
- `wire.Bind(new(billingcharge.Resolver), new(*billing.AuthorizationClient)),`: The resolution transport is the SAME client that speaks Authorize, Cancel and Strand — see billing.AuthorizationClient.Resolve for why a second client would be a second place to decode the peer's two response spellings.
- `wire.Bind(new(billingcharge.DeliveryGate), new(*billing.AuthorizationClient)),`: The charge dispatcher's gate is the AUTHORIZATION CLIENT rather than the activation source, and the difference is a stranded hold.

  The lifecycle outbox gates on "is billing switched on", which is right for it: its messages describe subjects, and a DISABLED deployment has no peer that wants them. A RESOLUTION is different — it releases or captures a hold billing is ALREADY holding — so gating it on the current mode means an operator rolling back to DISABLED during an incident strands every outstanding authorization for the duration, which is exactly when nobody is watching the billing dashboards. The only question that makes delivery genuinely impossible is whether a peer is configured at all.
- `)`: ExposureReader and OrgReader are bound in repository_provider.go, next to the providers of the concrete repositories they name: wire requires the bind and the provider to live in one set.

### `ProvideBillingOpsClient`

ProvideBillingOpsClient builds the relay to billing's operator surface. It is built unconditionally, like the settlement ops handler and for the same reason: an admin route that answers 503 "not configured" is a state an operator can read, a missing route is a 404 they have to guess about.

### `ProvideBillingAdminHandler`

ProvideBillingAdminHandler is the admin console's door into that surface.

### `ProvideBillingAuthorizationClient`

ProvideBillingAuthorizationClient builds the ADR-0001 client.

### `ProvideBillingStatusClient`

ProvideBillingStatusClient builds the internal subject-status client.

It is a SEPARATE client from the authorization one even though both speak to the same peer with the same token, and the reason is the timeout: the authorization call is a write on the hot path where a slow answer costs a user latency, while the status read is cached and its slow path is a cache miss. Sharing one http.Client would make the two share a timeout that suits neither.

### `ProvideBillingActivationSource`

ProvideBillingActivationSource builds the billing-backed activation cache, failing boot on a configuration it cannot honestly serve.

The error return is what makes the config check real: wire propagates it out of CreateApplication, run.go logs it fatally, and the process does not start. A provider that swallowed it and returned a DISABLED source would silently un-bill a deployment its operator believed was enrolled.

The snapshot source is passed even under the DISABLED ceiling, and the cache never calls it there. That is deliberate rather than wasteful: a wiring that only existed once billing was switched on is a wiring nobody has exercised, and activation day is the worst time to discover a nil dependency.

### `ProvideBillingSubjectResolver`

ProvideBillingSubjectResolver builds the numeric-org to billing-subject translator.

### `ProvideBillingBreakerRepository`

ProvideBillingBreakerRepository builds the durable AZ-29 breaker store.

### `ProvideBillingOverageBreaker`

ProvideBillingOverageBreaker builds the breaker service.

### `ProvideBillingBreakerGate`

ProvideBillingBreakerGate adapts the breaker to the coordinator's port.

### `ProvideBillingCeilingConfig`

ProvideBillingCeilingConfig maps env config onto the ceiling calculator.

### `ProvideBillingUnitOfWork`

ProvideBillingUnitOfWork adapts the transaction handle to the domain port.

### `ProvideBillingClock`

ProvideBillingClock provides the production clock.

### `ProvideBillingIDSource`

ProvideBillingIDSource provides the production id minter.

### `ProvideBillingLimitReserver`

ProvideBillingLimitReserver adapts the usage-limit service.

### `ProvideBillingCoordinatorConfig`

ProvideBillingCoordinatorConfig maps env config onto the coordinator's knobs.

- `SettlementPolicyVersion: billingadmission.DefaultSettlementPolicyVersion,`: The billability-matrix version is a constant rather than an env value: AT-40 requires an attempt to keep the version it was admitted under forever, and a version an operator can change per deployment would make two environments disagree about what "bm-v1" meant.

### `ProvideBillingCoordinatorDeps`

ProvideBillingCoordinatorDeps assembles the coordinator's dependency set.

It exists as its own provider so wire resolves each seam by its INTERFACE type rather than by position: the previous ten-parameter constructor had reached the point where two same-shaped additions would have been silently swappable.

### `ProvideBillingCoordinator`

ProvideBillingCoordinator builds the ADR-0002 §7 saga.

### `ProvideCreditGate`

ProvideCreditGate builds the handler-facing admission gate.

- `Enabled:     activation.DeliveryEnabled,`: DeliveryEnabled is the same predicate the lifecycle outbox gates on: "is billing switched on for this deployment at all". Sharing it is deliberate — two predicates that answered that question could disagree, and a deployment where the outbox delivers but the gate does not would provision wallets for orgs it never admits.
- `Settler: settler,`: The settlement half (PR C2)
- `Usage: usage,`: The analytics recorder is still wired in because the BYPASSED path still needs it: a deployment with billing DISABLED must record usage exactly as it did before billing existed, cost estimate and usage-limit finalize included.
- `PersistTimeout: cfg.BillingSettlePersistTimeout,`: The bound on the synchronous settlement tail. It is the Responses producer's own pre-existing timeout by default, which is why making the other four producers synchronous does not make any of them unbounded.

### `ProvideBillingReaper`

ProvideBillingReaper builds the incomplete-admission sweeper.

The owner id includes the hostname so a stuck compensation claim can be traced to a pod rather than merely observed. The claim lease and the minimum age are left at their defaults, which derive from the configured maximum request duration — an attempt cannot legitimately sit pre-dispatch for longer than a request may take, so anything older is abandoned rather than slow.

### `ProvideBillingAdmissionReaperJob`

ProvideBillingAdmissionReaperJob builds the reaper's background loop.

It takes the authorization client as well as the reaper, and only to READ its off-protocol counter. The client alerts at the moment of each mismatch, which is what pages; the sweep tick is what keeps telling an operator that the peer is STILL answering wrongly, and a peer whose codes have drifted does not heal itself. The job is always CONSTRUCTED, and decides for itself whether to loop: with the flag off it watches for outstanding durable work and stays idle only while there is none. Constructing it unconditionally is what makes that possible — returning nil here would have made "disabled" mean "abandon anything the system still owes".

A CONFIGURATION THAT CANNOT FINISH THE JOB IS WARNED ABOUT, NOT REFUSED. DISABLED mode does not require a billing URL or token, so work forced into recovery may find no peer to cancel authorizations against. Refusing to boot would take the whole inference router down over a billing backlog, which trades a money problem for an availability outage.

Be clear about what that costs: a pre-dispatch CREDIT_AUTHORIZED attempt CANNOT reach CANCELLED while the Cancel call keeps failing — AT-33 forbids writing "compensated" on a compensation that did not happen — so it stays nonterminal and retries. The warning is the mechanism that gets the peer configured; the reaper alone cannot finish those rows.

### `unfinishedAttempts`

unfinishedAttempts adapts the attempt repository to the job's probe.

### `pendingOutbox`

pendingOutbox adapts the outbox repository to the job's probe.

### `ProvideBillingLifecycleSender`

ProvideBillingLifecycleSender builds the HTTP sender for org lifecycle facts.

Its timeout comes from a separate, longer default inside the sender rather than from BillingHTTPTimeout: the authorization call is on the request path where a slow answer costs a user latency, while a lifecycle event has nobody waiting on it, so a short timeout there would only manufacture retries.

### `ProvideBillingOutboxService`

ProvideBillingOutboxService builds the lifecycle-fact emitter.

### `ProvideBillingOutboxDispatcher`

ProvideBillingOutboxDispatcher builds the drain loop's logic.

### `ProvideOrgLifecycleAdapter`

ProvideOrgLifecycleAdapter builds the seam the organization service reports lifecycle facts through.

### `ProvideOrgLifecycleWiring`

ProvideOrgLifecycleWiring attaches the emitter and the transaction boundary to the organization service.

The marker return is load-bearing, not ceremony: Wire prunes a provider whose result nobody consumes, and this provider's whole job is a side effect. Without a consumed value the emitter would be silently dropped and the outbox would stay empty forever, with nothing failing to say so. Same reason RBACMirrorWired exists.

- `if cfg == nil || !cfg.BillingJobsEnabled {`: PRODUCTION IS GATED BY THE SAME FLAG AS THE DRAIN, and it has to be.

  The emitter appends a lifecycle fact inside every organization write. The dispatcher that delivers those facts is behind TOKEVO_BILLING_JOBS_ENABLED. If production were left unconditional, the default configuration would append rows forever with nothing draining them — an unbounded backlog in every deployment that has no billing service at all, and a first-drain that replays the entire history of org changes on the day billing is switched on.

  The flag therefore stops NEW production here. It does not stop delivery of what is already recorded: the dispatcher watches for a non-empty outbox and drains it regardless, because another pod may still be producing.

  Changes made while this is off leave no fact. When it is on again, billingoutbox.Service.ReportMissing records what billing missed.
- `orgSvc.SetBillingLifecycle(adapter, uow)`: SetBillingLifecycle installs the emitter and the unit of work together, or neither: an emitter without a transaction boundary would append lifecycle facts that can commit independently of their cause, which is the exact failure the outbox pattern exists to prevent.

### `ProvideBillingLifecycleDispatcherJob`

ProvideBillingLifecycleDispatcherJob builds the drain loop's background job.

Behind the same flag as the reaper AND as lifecycle emission, so a deployment never produces facts it does not drain. Like the reaper it is always constructed and, when disabled, watches the outbox rather than checking once: rows appended before the flag was turned off — or by a pod that still has it on — have to be delivered, and nothing else delivers them.

## billing_settlement_provider.go

### `BillingSettlementProvider`

BillingSettlementProvider is the C2 settlement wiring.

It is a separate set from BillingProvider for the reason that one is separate from InfrastructureProvider: the settlement half is a readable unit on its own, and interleaving it with admission would make the file that already holds thirty providers hold fifty. Everything it builds is inert while delivery is gated off, which is the default.

- `wire.Bind(new(billingsettle.BreakerWork), new(*billingsettlerepo.PostgresRepository)),`: The failed-interaction breaker work lives on the same store: it is written in the settle transaction and read by the finalizer's drain (AT-14).

### `ProvideSettlementResolutions`

ProvideSettlementResolutions builds the settlement-side Postgres repository.

### `ProvideChargeOutboxRepository`

ProvideChargeOutboxRepository builds the AT-19 outbox repository.

### `ProvideSettlementUsageWriter`

ProvideSettlementUsageWriter adapts the token-usage service.

### `ProvideSettlementBreakerTripper`

ProvideSettlementBreakerTripper adapts the AZ-29 breaker.

### `ProvideProviderEvidence`

ProvideProviderEvidence supplies the AT-26 authoritative-evidence seam.

It returns the "no provider is queryable" implementation, which is the honest answer for this build: none of core's provider clients exposes a generation lookup. See billing.NoProviderEvidence for why that is a TYPE rather than a nil port.

### `ProvideSettlementDeps`

ProvideSettlementDeps assembles the settler's dependency set.

It exists as its own provider so wire resolves each seam by its INTERFACE type rather than by position, for the reason ProvideBillingCoordinatorDeps gives: a nine-parameter constructor of same-shaped ports is one where two arguments can be silently swapped.

### `ProvideSettler`

ProvideSettler builds the AT-17 settle transaction.

### `ProvideSettlementFinalizerConfig`

ProvideSettlementFinalizerConfig maps env config onto the finalizer's knobs.

- `OwnerID: workerID("billing-finalizer"),`: The owner id names this worker in the claims it takes, so a stuck lease can be traced to a process. HOSTNAME is what the deposit sweeper's ShedLock uses for the same purpose, and an empty one falls back to the constructor's default rather than producing an unattributable claim.

### `ProvideSettlementFinalizer`

ProvideSettlementFinalizer builds the fenced finalizer.

### `ProvideSettlementReconciler`

ProvideSettlementReconciler builds the settlement invariant checker.

### `ProvideSettlementOps`

ProvideSettlementOps builds the audited operator verbs.

### `workerID`

workerID names this process in the claims and leases it takes, so a stuck one can be traced to a host rather than merely observed.

It mirrors ProvideBillingReaper's shape rather than sharing it, because the two prefixes have to differ: a fence claim and a compensation claim on the same attempt are held by different workers, and an operator reading `settlement_owner` needs to know which loop is stuck.

### `ProvideChargeDispatcherConfig`

ProvideChargeDispatcherConfig maps env config onto the dispatcher's knobs.

### `ProvideChargeDispatcher`

ProvideChargeDispatcher builds the delivery loop's engine.

### `ProvideBillingChargeDispatcherJob`

ProvideBillingChargeDispatcherJob builds the delivery loop.

### `ProvideBillingSettlementFinalizerJob`

ProvideBillingSettlementFinalizerJob builds the finalizer loop.

### `ProvideBillingSettlementReconcilerJob`

ProvideBillingSettlementReconcilerJob builds the reconciliation loop.

### `ProvideBillingOpsHandler`

ProvideBillingOpsHandler builds the audited operator surface for the charge outbox.

It is wired unconditionally, like the three settlement loops, and for the same reason: a route that only exists once billing is switched on is a route nobody has called. With billing off it answers 503, which is a state an operator can read; a missing route is a 404 they have to guess about.

### `ProvidePricingBreakerHandler`

ProvidePricingBreakerHandler builds the operator surface for tripped pricing versions.

## capture_provider.go

### `ProvideCaptureService`

ProvideCaptureService builds data capture (domain/content/capture): a DEDICATED small connection pool — on CAPTURE_DB_DSN when set, on the core DSN otherwise — so capture can never take a connection from settlement or the usage writer; the platform bucket from ARCHIVE_S3_\* (or, when no bucket is set, the CAPTURE_LOCAL_STORAGE_PATH directory) under CAPTURE_S3_KEY_PREFIX; and the Claude Pool cipher for organization bucket secrets (nil when no key is configured, which refuses destination writes). Never nil: a deployment without a pool or bucket gets a service whose Available() is false or whose platform destination is absent.

### `platformBackendRecord`

platformBackendRecord is the durable record of which backend owns the platform capture objects (capturerepo.Repository).

### `capturePlatformStore`

capturePlatformStore picks the platform store: the ARCHIVE_S3_\* bucket when ARCHIVE_S3_BUCKET is set, else CAPTURE_LOCAL_STORAGE_PATH (single-host Lite), else none. A set bucket is the operator's choice of S3: when its configuration is incomplete or invalid there is NO platform store (an error is logged), never a silent fall back to local disk.

Capture rows record the "platform" provider, not which backend received the object; capture_platform_backend (migration 000002) records which backend owns the platform objects. Before the store is handed to anything (reads, presigns, deletes and writes alike), the owner is claimed atomically: recorded if absent ("s3" when platform object references already exist, since the platform store was S3-only before Tokevo Lite; the configured backend on a fresh install) and read back. When the owner is the other backend, no platform store is started: rows fail to resolve with a clear "platform capture bucket is not configured" instead of reaching a store that never held them, and the error log points to the move procedure. Errors fail closed.

Local disk is claimed only once it is usable: an owner already recorded for S3 refuses it before anything is created, then NewLocal runs, and only after it succeeds is "local" claimed. A failed local start therefore leaves no claim behind (a later S3 start is not blocked by it), and if another start claimed S3 meanwhile, the local store is closed unused.

- `return nil`: checked first: nothing is created on disk
- `_ = s.Close()`: another backend won the claim: never exposed

### `backendNotOwnedElsewhere`

backendNotOwnedElsewhere reports whether no other backend is recorded as the owner, without recording anything. Any error fails closed. No record source (no database) admits it.

### `logBackendMismatch`

logBackendMismatch explains a refused platform store and points to the move procedure (docs/reference/data-capture.md, "Storage layout").

### `backendAdmitted`

backendAdmitted claims the platform backend owner atomically and reports whether it is the configured backend. Any error fails closed. No record source (no database) admits it.

### `ProvideCaptureImporter`

ProvideCaptureImporter runs imports from Langfuse. It shares the operator's switch for private capture endpoints: both are addresses an organization types in.

### `ProvideLangfuseSyncer`

ProvideLangfuseSyncer copies captured calls to Langfuse, under the same switch.

### `ProvideCaptureUploader`

ProvideCaptureUploader is Stage 2 of the capture pipeline.

### `ProvideCaptureRetention`

ProvideCaptureRetention sweeps expired capture records, objects and blocks.

### `ProvideCaptureManifester`

ProvideCaptureManifester folds records into sessions and writes session manifests.

### `ProvideCaptureExporter`

ProvideCaptureExporter runs queued training-data exports.

## catalog_admin_provider.go

### `CatalogAdminProvider`

CatalogAdminProvider wires the catalog admin area: the offering price resolver, the admin service and its ports.

### `ProvideOfferingPriceResolver`

ProvideOfferingPriceResolver returns a resolver reading the price versions from the database on every call. It keeps no cache, so instances need not be shared between injectors.

### `ProvideCatalogRepos`

ProvideCatalogRepos groups the repositories a catalog admin write uses.

### `ProvideCatalogAdminService`

ProvideCatalogAdminService builds the catalog admin service. Cost edits are allowed only once prices come from offerings (PRICE_SOURCE=offerings, read at call time from the installed price source: boot installs it after wiring); until then every sell write also keeps the legacy cost equal to the price, as the legacy readers see it.

- `Invalidate: func() {`: Read at call time: boot registers the callbacks after wiring.

## catalog_sync_provider.go

### `CatalogSyncProvider`

CatalogSyncProvider wires inbox-mode provider sync.

### `ProvideInboxSync`

ProvideInboxSync reads TOKEVO_CORE_CATALOG_SYNC_MODE once, at startup, and gathers what inbox-mode sync writes through.

- `SyncInterval: interval,`: Overlapping syncs within half this interval count one miss.
- `Invalidate: func() {`: Read at call time: boot registers the callback after wiring.
- `OfferingProblems: func(ctx context.Context, rows []*model.ProviderModel) (map[uint][]string, bool, error) {`: PRICE_SOURCE=offerings's rule for the resume and pause decisions, read at call time (boot installs the price source after wiring): the offering's versions, read in the sync's transaction.
- `if problems := pricesource.Problems(pm, resolved[pm.ID]); len(problems) > 0 {`: No problem is pricesource.Priced: a sell version (which needs a model) billing the dialect and a cost version.

## guardrail_provider.go

### `ProvideGuardrailService`

ProvideGuardrailService wires guardrails (domain/content/guardrail). The feature switch resolves through the organization service; cloak keys derive from TOKEVO_GUARDRAILS_CLOAK_SECRET (empty: cloak rules mask).

## infrastructure_provider.go

### `RBACMirrorWired`

RBACMirrorWired is a marker returned by ProvideRBACMirrorWiring so Wire keeps the side-effecting provider in the graph. The HTTPServer constructor takes it as a hidden parameter; without that, Wire would prune the wiring as unused and the centralized RBAC tables would drift on every legacy write.

### `ProvideOutboxSyncAdapter`

ProvideOutboxSyncAdapter builds the adapter business services report membership facts through.

### `ProvideAuthSyncRecorder`

ProvideAuthSyncRecorder builds the enqueue facade over the outbox.

### `ProvideAuthSyncDispatcher`

ProvideAuthSyncDispatcher builds the outbox drainer backed by the HTTP sender to auth's internal sync API.

### `ProvideMemberFactSync`

ProvideMemberFactSync builds the People actions' outbox port: facts with their ids, and synchronous delivery through the same dispatcher.

### `ProvideAuthSyncDispatcherJob`

ProvideAuthSyncDispatcherJob builds the background dispatch loop. It also drains when the recorder is asked to (Recorder.RequestDispatch), so a member disable or removal reaches auth without waiting for the tick.

### `ProvideOrgProvisioningDriver`

ProvideOrgProvisioningDriver builds the core-side personal-org provisioning driver (billing subject contract §2.3).

The outbox repository is taken CONCRETELY rather than as authsync.Outbox because the driver needs PendingFor, which is not part of that interface — widening authsync.Outbox for one consumer would force every fake in the dispatcher's tests to grow a method it never calls.

- `return orgprovisioning.NewDriver(`: The subject projection is nil: core has no view of billing's subjects to read. The driver logs each activation made without PP-3's billing read-back, which the contract permits.

### `ProvideOrgProvisioningClient`

ProvideOrgProvisioningClient is the one client over auth's intent API, shared by the driver (list/transition) and the web-bootstrap path (ensure).

### `ProvideOrgProvisioningBootstrap`

ProvideOrgProvisioningBootstrap builds the D1 web-bootstrap entry point: POST /v1/me/bootstrap asks it for a zero-org user's personal-org intent. Gated by the same ORG_PROVISIONING_ENABLED as the driver, because an intent the driver is not running to advance would sit "pending" forever.

### `ProvideUsageBillingStatusWiring`

ProvideUsageBillingStatusWiring attaches the billing-status resolver to the usage service so GET /v1/usage/me/requests can say per row whether the generation is final, pending or not billed — the same derivation GET /v1/generation uses (billinggeneration.DeriveStatus), read from the same tables. The marker return is consumed by usage.NewUsageRoute so Wire keeps the provider; see ProvideRBACMirrorWiring for why that matters.

### `ProvideOrgProvisioningDriverJob`

ProvideOrgProvisioningDriverJob builds the driver's poll loop. Gated by ORG_PROVISIONING_ENABLED (default false).

### `ProvideAccessReader`

ProvideAccessReader builds the auth-backed access reader the RBAC middleware and the authorization service load permission snapshots through — the auth service is the single RBAC engine.

### `ProvideConfig`

ProvideConfig provides the process-wide application configuration. Shared, not Load: every wire injector (application, data initializer) and run.go must hold the same \*config.Config, otherwise admin config overrides are applied to an instance the serving path never reads.

### `ProvideLogger`

ProvideLogger creates a zerolog.Logger that respects LOG_LEVEL and LOG_FORMAT from config.

### `ProvideJWTIssuer`

ProvideJWTIssuer provides a self-signed JWT token issuer.

### `ProvideAPIKeyValidator`

ProvideAPIKeyValidator asks the auth service about the API keys telemetry exporters send straight to core.

### `ProvideDatabase`

ProvideDatabase provides a database connection. The DSN gets the configured DB schema injected as a `search_path` Postgres runtime option before the connection is opened, which is the single source of schema resolution — every TableName() in dbschema returns an unqualified name and every raw SQL query references unqualified tables.

- `dsn, err := dbutil.WithSearchPath(cfg.GetDatabaseWriteDSN(), cfg.DBSchema)`: A DSN that cannot carry the schema is a BOOT FAILURE, not something to open anyway: an unbound connection resolves every unqualified table to `public`, which looks healthy and reads the wrong rows.
- `if cfg.AutoMigrate {`: Run migrations if AUTO_MIGRATE is enabled

### `ProvideTransactionDatabase`

ProvideTransactionDatabase provides a transaction database wrapper

### `ProvideMediaConfig`

ProvideMediaConfig extracts media configuration from the main config.

### `ProvideMediaStorage`

ProvideMediaStorage creates either S3 or local storage based on configuration.

### `ProvideAdminAuditLogger`

ProvideAdminAuditLogger supplies audit logging helper.

### `ProvideResponseRouteReaperJob`

ProvideResponseRouteReaperJob creates the background job that prunes response_routes past 30 days.

### `ProvideBudgetAlertService`

ProvideBudgetAlertService wires budget alert delivery. An invalid SMTP configuration fails boot rather than silently dropping every alert; a missing one leaves email off and deliveries logged as skipped.

### `ProvideBudgetAlertJob`

ProvideBudgetAlertJob creates the loop that drains the notification outbox.

### `ProvideInsightsSummaryGenerator`

ProvideInsightsSummaryGenerator builds the model call for Insights summaries. An organization's summaries use the internal model a platform administrator chose for it in the console (organizations.internal_model), resolved through the same catalog → provider selection as /v1/chat/completions and sent through the same forward as every public route (endpoint selection, provider credential, capacity, and for `anthropic` providers the organization's Claude Pool order and rotation). TOKEVO_INSIGHTS_SUMMARY_MODEL is the deployment-wide default for organizations without one, and the legacy TOKEVO_INSIGHTS_SUMMARY_{BASE_URL,API_KEY,MODEL} trio, when all three are set, still points those organizations at an external OpenAI-compatible endpoint. The generator is never nil: an organization with no model anywhere is simply not summarised (insightsummary.ErrNoModel) until one is chosen.

### `ProvideModelRouterCatalog`

ProvideModelRouterCatalog checks routing policies against the catalog: the classifier must be a `jev` model, no candidate may be one.

### `ProvideModelRouterClassifier`

ProvideModelRouterClassifier answers the `tokevo/auto` tier question with a Jev System One call through the ordinary provider forward.

### `ProvideModelRouter`

ProvideModelRouter builds the `tokevo/auto` router the dialect handlers and the model listing consult.

### `ProvideInsightsSummaryJob`

ProvideInsightsSummaryJob constructs the summary loop. The generator always exists, so the loop always runs; on a deployment where no organization has chosen a model a sweep simply finds nothing to do.

### `ProvideInsightsLinkConfig`

ProvideInsightsLinkConfig reads the reconciler's cadence and bounds.

### `ProvideInsightsLinkJob`

ProvideInsightsLinkJob constructs the Insights ↔ usage reconciler loop. Always constructed: the tick is one cheap query when no organization has Insights.

### `ProvideUsagePartitionJob`

ProvideUsagePartitionJob creates the token_usage partition maintainer, which pre-creates upcoming monthly partitions and drops none.

### `Infrastructure`

Infrastructure holds all infrastructure dependencies

### `NewInfrastructure`

NewInfrastructure creates a new infrastructure instance

### `InfrastructureProvider`

InfrastructureProvider provides all infrastructure dependencies

- `ProvidePricingDBSource,`: The DB-backed price catalog, as a SINGLETON.

  It used to be constructed inline in data_initializer.Install, which was fine while its only consumer was the analytics cost figure. Billing PR C1 adds a second consumer with a stricter requirement: the admission ceiling reads the same rows, and the two must never disagree — an admin price edit that took effect for the dashboard but not for the ceiling would leave core authorizing at a rate it no longer charges, and the difference would be platform loss on every request until the cache TTL expired.

  One instance means one cache and one invalidation, so pricing.SetCacheInvalidator clears both views at once.
- `CatalogAdminProvider,`: The catalog admin area and the offering price resolver.
- `CatalogSyncProvider,`: Inbox-mode provider sync.
- `ProvideAccessReader,`: Centralized RBAC: the auth service is the single RBAC store and engine. Core wires the auth-backed access reader, the permission middlewares that consume it, and the side-effect wiring that hooks org / team mutation paths up to the auth-sync outbox.
- `ProvideAuthSyncRecorder,`: Auth-sync outbox: recorder + adapter for business services, dispatcher + job for delivery to the auth service (single RBAC writer).
- `wire.Bind(new(team.RBACMirror), new(*auth.OutboxSyncAdapter)),`: Team membership facts travel the same outbox as org membership. Bound at construction rather than through a setter (as organization uses) because team.Service has no useful behaviour without a mirror — an unmirrored team would list members the gateway refuses.
- `auth.NewSignInSettingsClient,`: The platform console's sign-in methods page reads and writes the auth service's sign-in overrides through this port.
- `ProvideOrgProvisioningClient,`: Personal-org provisioning driver (billing subject contract §2.3). Constructed unconditionally so a misconfigured deployment logs why it is idle; ORG_PROVISIONING_ENABLED (default false) decides whether the loop actually runs.
- `ProvideMediaConfig,`: Media storage and configuration
- `ProvideLogger,`: Logger (config-aware: respects LOG_LEVEL and LOG_FORMAT from env)
- `crontab.NewCrontab,`: Crontab for model sync
- `ProvideResponseRouteReaperJob,`: API key reaper (purges expired system keys)
- `ProvideCaptureService,`: Data capture (domain/content/capture)
- `guardrailrepo.NewRepository,`: Guardrails (domain/content/guardrail)
- `ProvideWebSearchService,`: Web search and fetch (handlers/inference/websearch).
- `usagereportrepo.NewRepository,`: Monthly usage reports (domain/usage/usagereport)

### `ProvideRBACMirrorWiring`

ProvideRBACMirrorWiring attaches the auth-sync adapter to the business services that report membership facts, registers the agent-principal registrar, and installs the first-login materialization hook.

team.Service takes its mirror at construction (see the wire.Bind in the provider set above), but its owner-transfer path is attached here for the same reason the org one is: ownership must not travel the membership outbox.

- `orgSvc.SetMemberSync(memberSync, uow)`: The People actions' unit of work: lock, roster write and outbox fact in ONE transaction, wired unconditionally — NOT through SetBillingLifecycle, whose unit of work exists only when billing jobs are on.
- `userSvc.SetPrincipalRegistrar(rbacAdminClient)`: Agent principals are minted by auth so every credentialed identity shares the auth id space.
- `orgSvc.SetOrgLifecycle(syncAdapter)`: Explicit org lifecycle facts (org.archived / .unarchived / .deleted / .merged). Same adapter, separate port: a consumer that stores money orders its projection by these, not by the upsert snapshot (billing subject contract BS-18).
- `orgSvc.SetOwnershipTransferrer(auth.OrgOwnershipTransferrer{Admin: rbacAdminClient})`: Owner transfer must not travel the membership outbox: the owner floor forbids demote-then-promote, and promote-then-demote as two events leaves two owners if the second never lands. Auth does both sides in one transaction.
- `orgSvc.SetTeamMembershipPurger(teamSvc)`: Leaving the organization must also leave its teams — team membership is a subset of org membership, and the teams handler already refuses to add a non-member on the way in.
- `teamSvc.SetOrgMembershipReader(orgSvc)`: The reverse direction: teams ask the org service whether a user is still on the roster, so the ownership-transfer guard holds no matter which caller reaches the domain method.
- `teamSvc.SetOwnershipTransferrer(auth.TeamOwnershipTransferrer{Admin: rbacAdminClient})`: Same hazard as orgs, plus one specific to teams: auth's SyncTeamMember leaves a current owner untouched and returns success, so a promote-then-demote through the outbox would silently skip the demote and leave two owners in auth against one in core.

### `ProvidePricingDBSource`

ProvidePricingDBSource builds the DB-backed price catalog.

A nil provider-model service yields a DBSource with no lookup, whose LookupCatalog answers "not found" for every model — which admission turns into 422 not safely billable (AZ-27), the right answer for a build that cannot read its own catalog, and whose Lookup prices nothing. There is no other price source to fall back to.

### `ProvideOrgCredentialService`

ProvideOrgCredentialService builds bring your own key (domain/routing/orgcredential): its repository, the Claude Pool cipher under the same key (a nil cipher when none is configured, which refuses writes), the side-effect-free prober and the endpoint policy.

- `ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)`: Which organizations must never fall back is known before the first request, so a lookup that fails on a fresh replica still fails closed for them (orgcredential.strictSet). Best effort: the request path re-reads it every minute.

### `ProvideClaudePoolConfig`

ProvideClaudePoolConfig maps the env switches onto the pool domain config.

### `claudePoolAffinityStore`

claudePoolAffinityStore is the Redis-backed affinity store every core replica shares, built once per process and only when the pool is enabled and REDIS_URL is set. Nil keeps the per-process store: a Redis that cannot be reached at boot is logged and never fails the boot, because affinity is an optimisation.

### `ProvideClaudePoolCipher`

ProvideClaudePoolCipher builds the at-rest cipher for pooled credentials. When the pool is disabled and no key is configured, a cipher with a placeholder key is returned so the graph still resolves; it can never be reached because Service.Begin and the admin API both gate on the platform switch, and config.Load refuses ENABLED=true without a key.

### `ProvideClaudePoolValidator`

ProvideClaudePoolValidator proves a token live before it is stored.

### `ProvideBYOKMaintenanceJob`

ProvideBYOKMaintenanceJob re-seals and re-checks organizations' own provider keys.

### `ProvideClaudePoolRekeyJob`

ProvideClaudePoolRekeyJob re-encrypts legacy / previous-key credentials.

## orgcredential_list_prices.go

### `ModelKeyRows`

ModelKeyRows reads the active rows serving a model key (model.ProviderModelService.FindActiveByModelKey).

### `ProvidersByID`

ProvidersByID reads providers by id (model.ProviderService.GetByIDs).

### `offeringListPrices`

offeringListPrices is bring your own key's repository with its list price read from the price source. The list price is the default internal price an organization's own key is metered at. Until PRICE_SOURCE=offerings it is provider_models.pricing, as the repository reads it; from then on it is the sell price of the offering the router would serve the model from: the key's eligible rows through the process's selector (pricesource.Source.Select, the admins' route order), priced at their resolved sell version. The rows are inference's candidates: eligible, on an active provider (model.ServableRows), so the list price is never that of an offering inference cannot route to. A model none of whose offerings has a sell price has no list price, as an unpriced model had none before.

### `listPricesRepository`

listPricesRepository is the repository ProvideOrgCredentialService hands bring your own key: repo with its list price read from the price source, over the inference candidates of models and providers.

### `offeringListPrices.ListPrices`

- `pm, err := src.Select(routingcost.Detached(ctx), eligible)`: Detached: this lookup prices a list, it routes no request.

## orgdomain_provider.go

### `ProvideOrgDomainService`

ProvideOrgDomainService wires verified organization domains (domain/people/orgdomain). The organization repository is both the claim store and the eligibility reader.

A domain is released from the organization's SSO connection (in auth) before it is removed or loses verification.

### `ProvideSSOClient`

ProvideSSOClient is core's client for auth's organization SSO endpoints.

### `ProvideOrgDomainRecheckJob`

ProvideOrgDomainRecheckJob builds the periodic re-verification loop. A zero interval turns it off.

## requestprompt_provider.go

### `ProvideRequestPromptService`

ProvideRequestPromptService builds request prompt staging on the core pool. Never nil; it stages only for organizations whose prompt-summary switch is on.

## traffic_provider.go

### `livePolicy`

livePolicy resolves INFERENCE_TRAFFIC_POLICY from the runtime snapshot on every admission decision, so an admin edit applies to the next request.

PARSING IS CACHED ON THE RAW STRING, not done per call. The policy is read once per bucket and a request takes several, so re-decoding the JSON each time would put a parse on the hot admission path for a value that changes perhaps monthly. The cache key is the raw setting itself: when the snapshot publishes a new value the string differs and the next read re-parses, so there is nothing to invalidate.

A value that fails to parse keeps the LAST GOOD policy rather than falling back to defaults. Defaults are far tighter than any deployment that has tuned these numbers, so silently adopting them on a bad write would look like a sudden outage; adminconfig validates before storing, so reaching this branch at all means something bypassed that path.

### `livePolicy.get`

- `l.raw = raw`: Record the raw string anyway so a persistently bad value is parsed once rather than on every request, and keep serving what worked.

### `ProvideTrafficLimit`

- `seed, err := trafficlimit.ParsePolicy(cfg.InferenceTrafficPolicy)`: Parsed once here so a malformed BOOT value still fails the boot, exactly as it did before the setting became editable. Only admin edits are applied online, and those are validated at the write boundary.

## usage_report_provider.go

### `reportMailer`

reportMailer adapts the notification SMTP sender to usagereport.Notifier.

### `ProvideUsageReportService`

ProvideUsageReportService wires the monthly usage report (domain/usage/usagereport). It reads usage through its own repository, reliability through the token-usage service and the tokevo/auto figures through the routing report, and announces scheduled reports over the same SMTP settings as budget alerts — when none are configured, reports are still generated and nothing is emailed.

### `ProvideWeeklySummaryService`

The weekly email over the same SMTP settings. Without them the page works and nothing is sent.

### `ProvideUsageReportJob`

ProvideUsageReportJob generates queued reports, runs the monthly schedule and sends the weekly emails.

## websearch_provider.go

### `ProvideWebSearchService`

ProvideWebSearchService wires POST /v1/web_search and /v1/web_fetch: the providers are the console's web search provider rows (provider service), served by one adapter per kind.

### `ProvideWebFetchHostGuard`

ProvideWebFetchHostGuard is the DNS check a fetch URL's host must pass.
