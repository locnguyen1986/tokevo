# tokevo-services/services/core/internal/domain/platform/jobmetrics: tests

## metrics_test.go

### `TestJobSeriesPreCreated`

The three jobs are pre-created at zero, so "never ran" is visible before the first tick, and the job label is the only label.

### `TestObserveRun`

A success moves both timestamps; a failure moves the run, not the success. An unknown job name lands on "other".
