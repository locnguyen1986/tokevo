# tokevo-services/services/core/internal/domain/insights/toolinsights: tests

## service_test.go

### `TestReportDenominatorsAndNonbillingActivity`

- `q.Scope.Provider, q.Scope.Tag = "", "exp-42"`: Client telemetry carries no request tags either.
- `q.Scope.Tag, q.Scope.AgentID = "", "agent-7"`: Nor the agent of a request.
