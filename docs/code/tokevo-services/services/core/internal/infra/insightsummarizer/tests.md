# tokevo-services/services/core/internal/infra/insightsummarizer: tests

## catalog_test.go

### `fakeAnswer`

fakeAnswer is one upstream attempt's outcome.

### `fakeForwarder`

fakeForwarder plays the shared forward: it records the request, walks the scripted answers, and on a credential rejection asks RetryCredential exactly as inference.ForwardPassthrough does before moving to the next answer.

### `fakeForwarder.creds`

- `creds   []*credentialsource.Credential`: the credential each answer was produced with

### `fakeSession.Next`

- `s.cred = nil`: The order falls through to the provider key, reported as nil.

### `TestRoutedUsesTheOrganizationModelThroughTheSharedForward`

- `if len(fwd.reqs) != 1 {`: An OpenAI-compatible provider gets chat completions with the provider's own model id, on its own credential, and the pool is never consulted.

### `TestRoutedSpeaksAnthropicMessagesToNativeProvidersThroughThePool`

- `if len(pool.begun) != 1 {`: The pool is asked with the request's real shape and the organization.
- `req := fwd.reqs[0]`: The Messages shape goes to /messages on the pooled credential.
- `if len(sess.observed) != 1 || sess.observed[0] != http.StatusOK || sess.nextCalls != 0 {`: The one answer is observed exactly once.

### `TestRoutedRotatesThePoolCredentialOnRejectionAndObservesEachAnswerOnce`

- `sess := &fakeSession{cred: pooled, nextOK: true}`: 429 on the pooled token, rotation to the provider key, then a 200.
- `sess = &fakeSession{cred: pooled, nextOK: false}`: The pool declines to rotate: the 429 is the final answer, observed once, and surfaces as the error.
- `fwd = &fakeForwarder{answers: ok(okAnthropic)}`: No session (pool does not apply): provider key, no hooks.

### `TestRoutedFallsBackToTheDeploymentDefaultThenReportsNoModel`

- `if r.RequiresOrganizationModel() || !r.Available(ctx, 3) || o.calls != 0 {`: A deployment default answers Available without reading the organization.
- `var body chatRequest`: No provider-side id recorded: the catalog id itself goes upstream.

### `TestRoutedPrefersTheOrganizationModelOverTheLegacyEndpoint`

- `if _, model, err := r.Complete(ctx, 1, "s", "u"); err != nil || model != "anthropic/claude-opus-5" || hits ...`: An organization with its own model never reaches the legacy endpoint.
- `if _, model, err := r.Complete(ctx, 2, "s", "u"); err != nil || model != "ext/model" || hits != 1 || len(re...`: One without it uses the legacy endpoint, ahead of the routed default.

### `TestRoutedSurfacesResolutionUpstreamAndTimeoutFailures`

- `slow := &fakeForwarder{answers: ok(okAnswer), block: 300 * time.Millisecond}`: The forward's upstream context is detached from ours, so the wait is bounded here: a slow model is abandoned, not waited on.
