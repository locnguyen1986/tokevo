# tokevo-services/services/core/internal/domain/insights/outcome: tests

## service_test.go

### `fakeRepo.aggregate`

- `aggregate  map[string]Aggregate`: keyed by start date

### `TestRecord_ExecutionsAreAttributedInsideTheLookback`

TestRecord_ExecutionsAreAttributedInsideTheLookback: the preferred linkage. Ids are normalised and deduplicated; the fact-table query is bounded to the lookback before occurred_at and a day after; the reporter's identity comes from the actor, never the body.

### `TestRecord_Refusals`

- `_, err = svc.Record(ctx, actor, Report{Kind: "deploy", ExecutionIDs: tooMany})`: 501 copies of one id dedupe to one — the cap is on what was sent.

### `TestValue_RatiosAndOrdering`

TestValue_RatiosAndOrdering pins the arithmetic the console shows: spend per outcome is the window's WHOLE spend over its outcomes, attributed share is attributed cost over that spend, cost per KLOC divides by thousands of lines, and nothing divides by zero — it reports null instead.

- `p := rep.PreviousOutcomes`: The previous window had no outcomes: every ratio is null, never zero.
