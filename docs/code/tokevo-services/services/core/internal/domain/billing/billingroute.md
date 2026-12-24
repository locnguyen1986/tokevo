# tokevo-services/services/core/internal/domain/billing/billingroute

## classification.go

Package billingroute is the canonical table of inference producers, expressed as code, plus the rules that make it checkable.

ADR-0002 AT-41: "Every producer of inference is enumerated and classified, and the classification is CI-enforced: a new route that reaches a provider without a billability classification MUST fail the build." The build failure is the point. A route that reaches an upstream provider and nobody decided whether it costs money is not a gap in a document — it is unmetered spend, and it gets in by being added without the question being asked.

The enforcement lives in conformance_test.go, which discovers provider-reaching handler packages from the source tree rather than from this file, so a package that is missing here is discovered rather than overlooked.

This package is pure data plus predicates. It imports nothing from handlers, infra or bootstrap (R1, depguard's domain-purity fence).

There is deliberately no Producer key for handlers/documents' OCR scan or for handlers/catalog/models' catalog probes. Both packages reach a provider and are declared at PACKAGE level with a Rationale and a FollowUp, because neither produces a customer-billable generation — and minting a producer key for a non-producer would put a value on the attempt row's route_producer column that no attempt row will ever carry.

### `Producer`

Producer is the stable key for one inference producer. It is written onto every attempt row (billing_attempts.route_producer) so a settlement can be re-read against the classification that admitted it, and it survives route renames — the path is a wire detail, the producer is the thing money is attributed to.

### `ProducerAudioTranscription`

The voice producers. A realtime session is one route but many generations: each turn (response.create → response.done) is its own attempt, and each transcribed input item is another on the transcription model.

### `ProducerWebSearch`

The web tools: one call of a search provider (handlers/inference/websearch).

### `Admission`

Admission is how a producer obtains permission to contact a provider.

### `AdmissionCreditOrStatus`

AdmissionCreditOrStatus is "credit authorization (ENFORCED) or status admission (SHADOW/FREE)". Which of the three admission kinds applies is a per-request property of the wallet's activation state (ADR-0002 AT-1), not of the route — the route only declares that it needs admission at all.

### `AdmissionNone`

AdmissionNone means the producer contacts no provider on behalf of a customer, so there is nothing to admit.

### `Charging`

Charging is what a producer may debit.

### `ChargePerSettlementResolution`

ChargePerSettlementResolution: the customer is debited exactly customer_charge from the attempt's single settlement resolution (ADR-0002 AT-18).

### `ChargeNoneV1`

ChargeNoneV1 means no customer debit in v1. It is NOT the same as "free": a producer that reaches a provider and charges nothing is absorbing a real cost, which is why FollowUp is mandatory for that combination.

### `UsageKey`

UsageKey is the identifier a producer's usage rows are keyed on.

### `UsageKeyExecutionID`

UsageKeyExecutionID is the A0 EX-1 server-minted per-attempt id.

### `UsageKeyOTLPRequestID`

UsageKeyOTLPRequestID is the exporter-supplied deduplication key, unique only within source='otlp' (A0 EX-4). It is deliberately a different key space: Tokevo does not mint it and cannot guarantee it against proxy traffic.

### `UsageKeyNone`

UsageKeyNone means the producer records no usage row.

### `CrashSettlement`

CrashSettlement is how an interrupted producer is resolved.

### `CrashFencedFinalizer`

CrashFencedFinalizer is "fenced finalizer + billability matrix" (ADR-0002 §5, §9).

### `CrashNotApplicable`

CrashNotApplicable is for producers with no authorization to resolve. It does not mean "nothing to clean up" — it means no MONEY decision is pending, which is the only thing the finalizer exists for.

### `RouteKind`

RouteKind distinguishes a mounted HTTP route from an in-handler forwarder.

### `KindHTTPRoute`

KindHTTPRoute is a route registered through contract.Registrar.

### `KindInHandlerForwarder`

KindInHandlerForwarder is a producer with no route of its own. Passthrough is the case: handlers/inference/passthrough.Forward is called from inside the chat, messages and responses handlers when the selected provider is flagged passthrough, so there is no path to classify — only a branch. It must be classified anyway, because it reaches a provider like any other.

### `Classification`

Classification is one row of the producer table.

### `Classification.HandlerPackage`

HandlerPackage is the import-path suffix of the package that registers the route, e.g. "handlers/inference/chat". The conformance check discovers packages from the tree and matches them against this field, so it is what ties a declaration to the code it describes.

### `Classification.Method`

Method and Path are the route as contract.Registrar records it (full path including the group prefix). Empty for KindInHandlerForwarder.

### `Classification.ReachesProvider`

ReachesProvider says whether this producer causes an outbound call to an upstream model provider on behalf of the caller. It is the fact the whole gate turns on.

### `Classification.Rationale`

Rationale is mandatory. A classification without a stated reason is a value someone can change without argument.

### `Classification.FollowUp`

FollowUp is mandatory when ReachesProvider is true and Charging is ChargeNoneV1 — i.e. exactly when the platform absorbs a real provider cost. Leaving that combination unexplained is how "wholly unmetered" survives a review.

### `Classification.Billable`

Billable reports whether this producer may debit a customer.

### `Classification.RequiresAttempt`

RequiresAttempt reports whether an admission attempt row must exist for this producer. It is the predicate C1's handlers branch on.

It is derived from Admission rather than stored, because an attempt row and an admission decision are the same fact: the row IS the durable record of the decision (ADR-0002 Context), so a producer that needs one without the other is not expressible.

## registry.go

### `ProviderReachingImport`

ProviderReachingImport is the import path that makes a handler package a candidate producer: it is the only way code under internal/handlers/ can issue an outbound call to an upstream model provider.

The conformance check discovers candidates by this import rather than by a hand-kept list of package names, because a hand-kept list is exactly what a new package is missing from.

### `WebSearchProviderImport`

WebSearchProviderImport is the second way out: domain/content/websearch selects a web search provider and hands back the adapter that calls it, so a handler importing it reaches Serper, Exa or DeepSeek without importing infra/inference.

### `ProviderReachingImports`

ProviderReachingImports is every import that makes a handler package a candidate producer.

### `PackageDeclaration`

PackageDeclaration classifies one handler package. It exists so a package that reaches a provider but produces nothing billable can be settled with one reviewed statement instead of a row per route — handlers/catalog/models has fifteen admin routes and none of them is a generation.

### `PackageDeclaration.HandlerPackage`

HandlerPackage is the import-path suffix, e.g. "handlers/inference/chat".

### `PackageDeclaration.ReachesProvider`

ReachesProvider mirrors the discovery predicate. It is declared as well as discovered so the two can be compared: a package declared not to reach a provider while importing the inference client is a declaration that has gone stale, and that is worth failing on.

### `PackageDeclaration.Producers`

Producers are this package's classified routes. A package may declare none.

### `PackageDeclaration.MutatingRoutesAreProducers`

MutatingRoutesAreProducers, when false, asserts that no POST/PUT/PATCH route in this package other than those listed in Producers causes a customer-billable generation.

This is the escape hatch for admin/catalog packages, and it is a REVIEWED assertion, not a waiver: the conformance check still requires Rationale, and it still fails if the package later starts metering usage or forwarding through passthrough — the two things a generation route cannot avoid doing.

### `PackageDeclaration.FollowUp`

FollowUp is mandatory when the package reaches a provider and declares no billable producer.

### `Declarations`

Declarations is the registry. It is a function rather than a package-level var so callers cannot mutate it, and so the returned slices cannot be aliased into shared state.

Every entry below is a decision about money. handlers/catalog/models is here because it reaches a provider for catalog probes (preview/sync), which is a platform-admin operation rather than a customer generation.

- `MutatingRoutesAreProducers: false,`: client_secrets mints a Tokevo token and hangup ends a call; neither starts a generation. The generations are the turns inside a session.
- `},`: The remaining five OTLP routes (the telemetry metrics stub and the four traces stubs) are the same drain-and-200 handler; they are covered by MutatingRoutesAreProducers = false plus this rationale rather than by five identical rows.

### `Lookup`

Lookup returns the classification for a route, if one is declared.

### `MustLookup`

MustLookup is the form C1's route wiring uses. It panics rather than returning a zero value, because a zero Classification would default to "AdmissionNone, ChargeNoneV1" — the most permissive possible answer — and a route that reaches a provider under that default is unmetered spend that boots cleanly.

### `LookupProducer`

LookupProducer returns the classification for a producer key.

It exists for the producers that have NO route of their own — passthrough is the case, and the only one today. MustLookup keys on (method, path), which a KindInHandlerForwarder deliberately does not carry (Validate refuses one that does), so a forwarder cannot be looked up that way at all.

### `MustLookupProducer`

MustLookupProducer is the form the in-handler forwarders use. It panics for the same reason MustLookup does: a zero Classification defaults to "AdmissionNone, ChargeNoneV1" — the most permissive answer available — and a producer that reaches a provider under that default is unmetered spend that boots cleanly.

### `DeclarationFor`

DeclarationFor returns the package declaration for an import-path suffix.

### `Validate`

Validate checks the registry's internal consistency. It returns every problem rather than the first, so a review sees the whole picture.

The rules are the ones that make a classification MEAN something. A registry that type-checks but says "reaches a provider, charges nothing, no follow-up" has recorded a decision nobody made.

- `if c.Billable() {`: A billable producer is exactly the AT-18 shape: it needs admission, it keys usage on execution_id, and it settles through the fenced finalizer. Any other combination is a producer that charges money without one of the three things that makes the charge recoverable.
- `if c.Admission == AdmissionNone && c.CrashSettlement == CrashFencedFinalizer {`: The converse: no admission means no attempt row, so nothing can be settled or reaped.
- `if c.ReachesProvider && !c.Billable() && c.FollowUp == "" {`: The absorbed-cost rule, per route.
- `if d.ReachesProvider && !anyBillable && d.FollowUp == "" {`: The absorbed-cost rule, per package: a package that reaches a provider and declares no billable producer at all is the "unmetered producer" case one level up.
- `required := []Producer{`: Coverage, by name. The discovery rule cannot find OTLP (it reaches no provider) or passthrough (it mounts no route), so they are checked explicitly.
