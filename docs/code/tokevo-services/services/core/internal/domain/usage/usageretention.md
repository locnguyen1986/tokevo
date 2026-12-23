# tokevo-services/services/core/internal/domain/usage/usageretention

## planner.go

Package usageretention plans token_usage's monthly partitions: which upcoming months the infra job (jobs.UsagePartitionJob) must create one for. Nothing plans a drop, because usage rows are kept forever.

### `MonthStart`

MonthStart returns the first instant of t's UTC month.

### `UpcomingMonths`

UpcomingMonths lists the month starts the maintainer must keep partitions for: the current month plus `ahead` future months. ahead \< 0 is treated as 0.
