# tokevo-services/services/core/internal/domain/insights/toolinsights

## service.go

Package toolinsights combines authoritative inference aggregates with separately labelled, nonbilling client activity. It never enforces by client label.

### `Service.ReportWithActivity`

- `telemetryAvailable := includeActivity && q.Scope.Provider == "" && q.Scope.Tag == "" && q.Scope.AgentID == ""`: Inference and client activity are independent statements over separate tables (they never shared a snapshot), so the activity read overlaps the inference read instead of waiting for it. The page then costs the slower read rather than both. An inference failure still wins and cancels the activity read; its buffered result is simply dropped. Client telemetry carries neither the routed provider, the request's tags nor the agent, so any of these filters leaves activity unanswerable rather than silently unfiltered.
