# tokevo-services/services/core/internal/domain/platform/jobmetrics

## metrics.go

Package jobmetrics owns the freshness gauges of core's background jobs: when each last ran, how long that run took, and when it last succeeded. A job whose last success falls behind its cadence is stale even though the process is up, which is the failure these gauges exist to catch.

CARDINALITY: the only label is the job name, folded onto a fixed allow-list; anything else is "other".

### `InsightsSummary`

Job names (`job` label).

### `PrometheusCollectors`

PrometheusCollectors returns every collector this package owns, for the runtime to register on its explicit per-process registry.

### `Job`

Job folds a job name onto the allow-list.

### `ObserveRun`

ObserveRun records one run of job that started at start. err nil is a success. Call it once per run, after the run finished.
