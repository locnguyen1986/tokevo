# tokevo-services/services/core/internal/handlers/inference/trafficguard: tests

## guard_test.go

### `repository.onAcquire`

onAcquire observes the token reservation the middleware computed, which is otherwise invisible from the HTTP outcome.

### `newGuard`

newGuard wires the middleware over a policy, returning the router and the repository so a test can assert both the HTTP outcome and what reached admission.

### `TestTheRateSwitchReachesTheMiddlewareRefusal`

TestTheRateSwitchReachesTheMiddlewareRefusal is the regression for the leak where the middleware decided needsTokens from the limit alone and refused a non-JSON body BEFORE Acquire was ever reached, so a multipart image edit still got traffic_token_bound_required while disable_rate was on.

### `TestTheRateSwitchDoesNotStopTokenCounting`

TestTheRateSwitchDoesNotStopTokenCounting pins the invariant the switches claim: suppress the refusal, never the accounting. A JSON body still has its reservation computed and handed to Acquire while the switch is off, so the minute window keeps telling the truth and re-enabling resumes against real numbers rather than a blind spot.

- `` body := `{"model":"m","max_tokens":64,"messages":[{"role":"user","content":"a reasonably long prompt to res... ``: max_tokens is what makes the request BOUNDABLE. Without it TokenReservation returns -1 and the request is unbounded by nature, not by the switch — which is the documented exception, not this case.

### `TestAnUnboundableRequestIsTheDocumentedGap`

TestAnUnboundableRequestIsTheDocumentedGap pins the one place the switches' invariant does not hold, so it stays a known exception rather than becoming a surprise. A body TokenReservation cannot bound is admitted with a zero reservation while the rate switch is off; with the switch on it is refused.

- `` request := httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(`{"model":"m","messages":[... ``: No max_tokens: nothing to reserve against.
- `if repo.acquired != 1 {`: The request itself is still counted exactly; only the token figure is short.

### `TestSystemOneIsBoundedUnderATokenPolicy`

TestSystemOneIsBoundedUnderATokenPolicy pins the new dialect where the zero-TPM default cannot: a System One body declares no max_tokens, so with the generic estimator every request would be refused 422 once an operator sets a TPM. The dialect's own estimator bounds it from the questions the caller sent, and a body without questions is still refused.

### `TestImageEditsAreBoundedUnderATokenPolicy`

An Images API edit is OpenAI's multipart form: under a TPM policy it is bounded from its own fields with the Content-Type boundary (text bytes plus n × the per-image allowance), never refused as unbounded and never read from the body's first line.

- `body := "--decoy\r\n" +`: a preamble line that is not the boundary

## reject_metrics_test.go

### `TestGuardRefusalsAreCountedAtTheGuardStage`

Every traffic-guard refusal is counted at stage=guard under the code the caller received in the body, and an admitted request is not counted.

### `TestWriteErrorDoesNotCount`

WriteError on its own renders and does not count: the provider capacity step shares it and records its own stage.

## reservation_memo_test.go

### `TestGuardPlanIsReusedByTheForward`

The token-reservation parse traffic-guard makes is the one the passthrough forward uses: for the same captured buffer and the same estimator the plan is reused; any other buffer or estimator is estimated from scratch, as before.

- `other := append([]byte(nil), raw...)`: Another buffer, or the other estimator, is estimated afresh.

## stage_outcome_test.go

### `TestCapacityOutcome`

A limit or bound refusal is the customer's answer; a store failure is ours.

## unknown_model_test.go

### `TestExemptedUnknownModelSkipsTheCapacityTransaction`

A request the model gate exempted as an unknown model pays no capacity transaction, even when a limit would refuse it or the store is down.

### `TestExemptionDoesNotSkipTheAuthorizationCheck`

The exemption does not lift authentication.

### `TestGuardReadsTheCapturedBody`

With the body already captured (the gate runs first), the guard bounds the reservation from that capture and the handler still reads the same bytes.
