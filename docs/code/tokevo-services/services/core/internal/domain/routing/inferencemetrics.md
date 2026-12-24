# tokevo-services/services/core/internal/domain/routing/inferencemetrics

## metrics.go

Package inferencemetrics owns core's inference-path Prometheus series: how streams end, where requests are refused, how long an upstream 429 parks a scope, whether upstream connections are reused, and how often a client resends the same prompt in one session.

The collectors live in a domain package, not in bootstrap, so the handlers (traffic-guard, the credit gate, the dialect routes) and the passthrough infrastructure can all observe without importing each other or bootstrap. bootstrap/runtime registers PrometheusCollectors on its explicit per-process registry; nothing here touches the global registerer.

CARDINALITY: every label value is folded onto a fixed allow-list before it reaches a collector. No session id, org id, model string or raw error text can become a label; anything unrecognised is filed as "other".

The readers below exist for tests in other packages, which need a delta on one series without a module requirement on prometheus/testutil. They gather through a throwaway registry, so reading never creates a series.

### `Other`

Other is the label value for anything outside an allow-list.

### `StreamEndComplete`

Stream end reasons (`tokevo_inference_stream_end_total{reason}`).

### `liveStreamEndReasons`

liveStreamEndReasons are the reasons some producer in this build emits; they are pre-created at zero so the series exist before the first stream.

### `RepeatClientClaude`

Repeat-prompt client labels (`tokevo_inference_repeat_prompt_total{client}`). Anything else is Other.

### `Stage`

Stage is where on the inference path a request was refused (`tokevo_inference_reject_total{stage}`), in the order they run.

### `StageGuard`

StageGuard is core's traffic-guard middleware: the organization, user, team and key buckets.

### `StageModel`

StageModel is model resolution: an unknown model or a failed `tokevo/auto` route.

### `StageCooldown`

StageCooldown is the provider capacity step, which is where an upstream 429's cooldown is read. The code says whether the cooldown or the provider's own concurrency or rate limit refused.

### `StageCredit`

StageCredit is the credit gate: billing admission and usage limits.

### `CodeModelNotFound`

Reject codes that are not billing's own.

### `CodeUsageLimitExceeded`

CodeUsageLimitExceeded is a usage-limit refusal from the credit gate. It is a different system from money admission, and gets its own code so the two are never summed by accident.

### `rejectCodes`

rejectCodes is the fixed enum each stage can return.

- `for _, r := range billingcontract.AdmissionRefusals() {`: Billing's refusals come from the ADR-0001 §9 table itself, so a code added there is counted rather than filed as "other".

### `providerKinds`

providerKinds is the provider_kind allow-list: the kinds core knows. A row with any other kind (the column is free text) is filed as "other".

### `UnknownModelHandler`

Unknown-model answer paths (`tokevo_inference_unknown_model_total{path}`).

UnknownModelHandler: the dialect handler answered the 404 after the full admission path (user load, body validation and parse).

### `UnknownModelReplayed`

UnknownModelReplayed: the model gate replayed the 404 it recorded for the same organization, route and model.

### `ObserveUnknownModel`

ObserveUnknownModel counts one unknown-model 404 on endpoint, answered by path (UnknownModelHandler or UnknownModelReplayed; anything else is "other").

### `UnknownModelCount`

UnknownModelCount reads tokevo_inference_unknown_model_total{endpoint,path}.

### `PrometheusCollectors`

PrometheusCollectors returns every collector this package owns, for the runtime to register on its explicit per-process registry.

### `StreamEndReason`

StreamEndReason folds a producer's reason onto the enum.

### `ObserveStreamEnd`

ObserveStreamEnd counts one streamed response ending for reason.

### `RejectCode`

RejectCode folds a code onto the stage's enum. An unknown stage is itself refused as "other", so a typo cannot mint a new stage series.

### `ObserveReject`

ObserveReject counts one request refused at stage with code.

### `ProviderKindLabel`

ProviderKindLabel folds a provider row's kind onto the allow-list.

### `ObserveCooldownPark`

ObserveCooldownPark records how long one upstream 429 parked a scope. d is the duration actually stored, after every clamp.

### `ObserveUpstreamConn`

ObserveUpstreamConn counts one connection obtained for an upstream request.

### `RepeatClient`

RepeatClient folds a client label onto the repeat counter's allow-list.

### `ObserveRepeatPrompt`

ObserveRepeatPrompt counts one repeated prompt from client.

### `StreamEndCount`

StreamEndCount reads tokevo_inference_stream_end_total{reason}.

### `RejectCount`

RejectCount reads tokevo_inference_reject_total{stage,code}.

### `UpstreamConnCount`

UpstreamConnCount reads tokevo_upstream_conn_reused_total{reused}.

### `RepeatPromptCount`

RepeatPromptCount reads tokevo_inference_repeat_prompt_total{client}.

### `CooldownPark`

CooldownPark reads the sample count and sum of tokevo_inference_cooldown_park_seconds{provider_kind}.

### `read`

- `have := make(map[string]string, len(m.GetLabel()))`: A label the child does not carry reads as "", the way Prometheus stores an empty label value.

## modelrouter.go

`tokevo/auto` routing (domain/routing/modelrouter): how live auto-routed requests got their classification, and how often they took the fallback tier. Both label sets are fixed enums; anything else is "other".

### `ClassificationCacheHit`

Classification results (`tokevo_model_router_classifications_total{result}`).

ClassificationCacheHit: an earlier classification of the same turns.

### `ClassificationCoalesced`

ClassificationCoalesced: waited for an identical concurrent call.

### `ClassificationCalled`

ClassificationCalled: a classifier call that returned a usable tier.

### `ClassificationTimeout`

ClassificationTimeout: a classifier call that gave no answer within the policy's budget.

### `ClassificationFailed`

ClassificationFailed: a classifier call that failed otherwise (an error, an answer that is no tier) or no classifier at all.

### `ClassificationBackoff`

ClassificationBackoff: not called, the classifier is backing off after a recent failure.

### `ClassificationSkipped`

ClassificationSkipped: not called, a count_tokens request with no earlier classification of its turns.

### `RouterDecisionClassified`

Router decision reasons (`tokevo_model_router_decisions_total{reason}`): domain/routing/modelrouter's Reason values, plus RouterDecisionUnroutable.

### `RouterDecisionUnroutable`

RouterDecisionUnroutable: no candidate could serve the request.

### `ObserveModelRouterClassification`

ObserveModelRouterClassification counts one classification result.

### `ObserveModelRouterDecision`

ObserveModelRouterDecision counts one live routing decision by reason.

### `ModelRouterClassifications`

ModelRouterClassifications reads the classification counter, for tests.

### `ModelRouterDecisions`

ModelRouterDecisions reads the decision counter, for tests.

## pricesource.go

The offering price source's shadow comparison (domain/catalog/pricesource): with PRICE_SOURCE=shadow every inference request is priced both ways, the legacy provider_models.pricing (used) and the offering versions (compared only), and each comparison is counted here. Both labels are fixed enums.

### `PriceStageRoute`

Shadow comparison stages (`tokevo_price_source_shadow_total{stage}`).

PriceStageRoute: which offering routing picks (legacy cheapest line against the admins' route order).

### `PriceStageHold`

PriceStageHold: the admission ceiling (legacy against the highest sell price over the offerings the router may pick).

### `PriceStageSettle`

PriceStageSettle: the observed usage rated at the legacy snapshot against the serving offering's sell price.

### `PriceStageCost`

PriceStageCost: provider_cost_usd, legacy price against the serving offering's cost version.

### `PriceResultMatch`

Shadow comparison results (`tokevo_price_source_shadow_total{result}`).

### `PriceResultOfferingUnpriced`

PriceResultOfferingUnpriced: the legacy side has a figure, the offering side has no version to compute one from.

### `PriceResultLegacyUnpriced`

PriceResultLegacyUnpriced: the offering side has a figure, the legacy side has none.

### `PriceResultError`

PriceResultError: the offering side could not be read or rated.

### `PriceResultUnavailable`

PriceResultUnavailable: the comparison could not be made because the LEGACY side has no figure to compare with: no rated settlement (an unratable or missing snapshot), or a fallback served the request at a snapshot the shadow did not price. Counted rather than skipped, so a soak with no comparisons is visible as such.

### `PriceResultRealtimeLegacy`

PriceResultRealtimeLegacy: a realtime admission (session or call turn, transcribed item, speech), which is priced from provider_models.pricing in every mode until its own cutover (decision D-6a2): nothing is compared, and it is never a match.

### `ObservePriceUnpricedCandidates`

ObservePriceUnpricedCandidates counts n offerings a request's routing left out as unpriced, under mode (shadow or offerings).

### `PriceUnpricedCandidates`

PriceUnpricedCandidates reads tokevo_price_source_unpriced_candidates_total, for tests.

### `ObservePriceShadow`

ObservePriceShadow counts one shadow comparison.

### `ObservePriceShadowAmounts`

ObservePriceShadowAmounts compares two amounts of one stage: equal counts a match, unequal counts a difference and adds its absolute value.

### `PriceShadowCount`

PriceShadowCount reads tokevo_price_source_shadow_total, for tests.

### `PriceShadowDiffUSD`

PriceShadowDiffUSD reads tokevo_price_source_shadow_diff_usd_total, for tests.

## stages.go

Request-stage latency: where an inference request spends its time between core's handler entry and the upstream dispatch, and how long the upstream then takes to answer.

CARDINALITY: stage, outcome, endpoint family and stream are code-owned enums. Nothing derived from a tenant, user, key, session, model or request can reach a label: AdmissionStage, Outcome and Endpoint are small integers whose String forms are fixed, and EndpointFamily folds any path it does not recognise onto "other".

HOT PATH: every series an accepted request touches is resolved once at init into a fixed array, so an observation is an array index and one atomic histogram update, with no label hashing and no allocation.

### `AdmissionStage`

AdmissionStage is one timed step between handler entry and upstream dispatch.

### `AdmissionIdentity`

AdmissionIdentity is core's inbound identity chain: delegation-JWT acceptance, the auth middleware, the authorized-request population and the internal/invited email check — from the admission clock to the /v1 group's first middleware.

### `AdmissionUserLoad`

AdmissionUserLoad is the app-user load (the users row, self-heal provisioning when it is missing, and the RBAC snapshot attach).

### `AdmissionModelGate`

AdmissionModelGate is the pre-traffic-guard model gate (handlers/inference/modelgate), which resolves the model once and memoizes it.

### `AdmissionModelResolution`

AdmissionModelResolution is the dialect handler's own resolution: `tokevo/auto` routing and provider-model selection (usually a memo hit).

### `AdmissionTrafficAcquire`

AdmissionTrafficAcquire is traffic-guard's organization/user/team/key capacity transaction.

### `AdmissionBYOKRoute`

AdmissionBYOKRoute is the organization-key (bring your own key) lookup.

### `AdmissionPoolCredential`

AdmissionPoolCredential is the Claude Pool credential selection.

### `AdmissionGuardrailInput`

AdmissionGuardrailInput is the guardrail request (input) screen.

### `AdmissionProviderCapacity`

AdmissionProviderCapacity is the provider capacity acquire (cooldowns, the provider's own concurrency and rate scopes).

### `AdmissionUsageLimitReserve`

AdmissionUsageLimitReserve is the usage-limit reservation on the path billing does not authorize (billing off, the org not enrolled, an org key).

### `AdmissionCreditAuthorize`

AdmissionCreditAuthorize is billing admission through the coordinator. With billing enabled the usage-limit reservation is taken inside the same transaction, so it is part of this stage, not of usage_limit_reserve.

### `AdmissionBillingDispatch`

AdmissionBillingDispatch is the credit gate's pre-dispatch saga step (marking the attempt dispatched) before the upstream request is issued.

### `AdmissionTotal`

AdmissionTotal is handler entry (the admission clock) to the upstream dispatch. Observed only for requests that reached the upstream.

### `AdmissionStage.String`

String is the stage's label value; an out-of-range stage is "other".

### `RouteKind`

RouteKind is whether a request named `tokevo/auto` (and so may have waited for the classifier) or a model directly. It labels only the stages the router's latency lands in — model_resolution and total — so the auto tail is visible on its own; every other stage carries an empty route_kind, which Prometheus stores as no label at all, so those series are unchanged.

### `RouteDirect`

RouteDirect: the request named a model (or the router was not consulted).

### `RouteAuto`

RouteAuto: the request named `tokevo/auto` and was handed to the router (whether or not the organization has the router enabled).

### `RouteKind.String`

String is the route kind's label value; an out-of-range kind is "direct".

### `AdmissionStage.SplitsByRoute`

SplitsByRoute reports whether stage carries a non-empty route_kind.

### `routeLabel`

routeLabel is stage's route_kind value for kind: the kind on a split stage, "" elsewhere.

### `Outcome`

Outcome is how a timed stage ended.

### `OutcomeOK`

OutcomeOK: the stage let the request continue.

### `OutcomeRejected`

OutcomeRejected: the stage refused the request on its merits (a limit, a block, an unknown model, a credit refusal) — a customer-visible answer.

### `OutcomeError`

OutcomeError: the stage failed for an infrastructure reason.

### `Outcome.String`

String is the outcome's label value; an out-of-range outcome is "other".

### `Endpoint`

Endpoint is an inference endpoint family.

### `Endpoint.String`

String is the family's label value.

### `EndpointFamily`

EndpointFamily folds an inference path onto its family. It accepts either the public route ("/v1/chat/completions") or the upstream suffix a forward appends to the provider endpoint ("/chat/completions", "/messages", "/responses/compact"). Anything else is EndpointOther. It does not allocate.

### `admissionBuckets`

Buckets. Admission stages are mostly sub-millisecond cache hits with a tail of database and billing round trips; the upstream series are network and model latency.

### `admissionOK`

Pre-resolved children. The ok outcome of every stage (of both route kinds on the stages that split by route) and every endpoint/stream pair are created at init, so they exist at zero before the first request and observing them never hashes a label. Rejected and error outcomes are resolved on first use: they are off the success path, and pre-creating them would triple the stage series for combinations that mostly never occur.

### `stageCollectors`

stageCollectors are this file's collectors, appended to PrometheusCollectors.

### `ObserveAdmissionStage`

ObserveAdmissionStage records d against stage with outcome for a direct request. Out-of-range values fold to "other" rather than minting a series.

### `ObserveAdmissionStageRoute`

ObserveAdmissionStageRoute records d against stage with outcome; kind labels model_resolution and total and is ignored on every other stage.

### `ObserveAdmissionSince`

ObserveAdmissionSince is ObserveAdmissionStage(stage, outcome, time.Since(start)).

### `ObserveAdmissionRouteSince`

ObserveAdmissionRouteSince is ObserveAdmissionStageRoute(stage, kind, outcome, time.Since(start)).

### `ObserveUpstreamHeaders`

ObserveUpstreamHeaders records dispatch → response headers.

### `ObserveUpstreamFirstByte`

ObserveUpstreamFirstByte records response headers → first byte relayed.

### `ObserveUpstreamFirstContent`

ObserveUpstreamFirstContent records dispatch → first content event.

### `AdmissionStageSamples`

AdmissionStageSamples reads the sample count of tokevo_inference_admission_stage_seconds{stage,outcome}, summed over route_kind, for tests in other packages.

### `AdmissionStageRouteSamples`

AdmissionStageRouteSamples reads the sample count of one tokevo_inference_admission_stage_seconds{stage,outcome,route_kind} child.

### `UpstreamSamples`

UpstreamSamples reads the sample counts of the three upstream timing histograms for one endpoint family and stream value, for tests.
