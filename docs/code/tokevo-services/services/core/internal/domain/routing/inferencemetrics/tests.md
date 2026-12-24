# tokevo-services/services/core/internal/domain/routing/inferencemetrics: tests

## metrics_test.go

### `TestLabelsAreBounded`

Every label is folded onto an allow-list, so a caller-controlled string (a model name, a provider row's free-text kind, an unknown refusal code) can never mint a series.

### `TestEveryAdmissionRefusalIsACreditCode`

Every code in the billing admission table is a credit-stage code, so a refusal billing can return is never filed as "other".

### `TestLiveSeriesArePreCreated`

The series whose producers exist in this build are present at zero before the first event, so "series present on stag" does not wait for traffic.

### `TestObserversMoveTheirSeries`

- `ObserveCooldownPark("groq", 0)`: nothing was parked; not a sample

## stages_test.go

### `TestStageLabelsAreBounded`

Every stage, outcome and endpoint has a fixed label, and an out-of-range value folds to "other" instead of minting a series.

### `TestStageSeriesRegistrationAndCardinality`

The new series register, carry exactly their declared label names, and expose a bounded, pre-created set of children whose values are all on the allow-lists.

- `if found["tokevo_inference_admission_stage_seconds"] < int(admissionStageCount)+splitStages {`: Pre-created: every stage's ok child (both route kinds of a split stage) and every endpoint/stream pair.

### `assertRouteKindOnlyOnSplitStages`

route_kind is set exactly on the stages the router's latency lands in; every other stage keeps the series it had before the label existed.

### `TestObserveAdmissionStageRoute`

An auto request's model_resolution and total land on route_kind=auto and leave the direct children alone; a stage that does not split ignores the kind; the unlabelled reader sums both kinds.

### `TestObserveAdmissionStage`

- `ObserveAdmissionStage(AdmissionTotal, OutcomeOK, -time.Second)`: clock skew is clamped, not dropped

### `BenchmarkObserveAdmissionStageOK`

The success-path observation is an array index and one histogram update.
