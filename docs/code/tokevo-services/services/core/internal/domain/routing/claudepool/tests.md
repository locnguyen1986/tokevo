# tokevo-services/services/core/internal/domain/routing/claudepool: tests

## affinity_test.go

### `lenientRepo`

lenientRepo returns EVERY row from ListSelectable, disabled or not, so the tests below prove it is Begin's own Selectable filter, not the repository, that keeps an ineligible credential out of an affinity hit.

### `sharedStore`

sharedStore is one AffinityStore two Service instances (two core replicas) share, as they share Redis.

### `TestAffinityNeverAdmitsAnIneligibleCredential`

THE INVARIANT: an affinity hit only reorders candidates that already passed Selectable. A disabled, invalid, rate-limited or over-ceiling credential named by the affinity is never chosen.

### `TestAffinityReordersAnEligibleCredential`

An affinity hit on an eligible credential moves it to the front.

### `TestAffinityIsPerSessionAndSharedAcrossReplicas`

Two sessions of one user no longer compete for one slot, and a second core replica sharing the store keeps each session on its own credential.

- `s1.Observe(ctx, Observation{Status: 200})`: session one served by a
- `s2.Observe(ctx, Observation{Status: 200})`: session two served by b
- `repoB.rows = []Credential{active(2, "b"), active(1, "a")}`: Replica B has never seen either session, and its repository prefers b.

### `TestAffinityWithoutASessionKeepsThePerUserKey`

A caller with no request session keeps the per-(user, model) key.

## session_round1_test.go

Tests for endpoint allowlist, upstream-model Haiku exemption, exact identity match, account-wide quarantine in the retry snapshot, the retry cap, injection semantics, the shared flag and rekey scope.

### `TestBegin_ReleasesSecretsOnlyToAllowlistedHTTPSHosts`

- `{"https://evil.example.com/v1"},`: wrong host: "anthropic" kind is just a label
- `{"https://api.anthropic.com/v1", "https://other.io/v1"},`: one bad endpoint poisons the row

### `TestBegin_HaikuExemptionUsesTheUpstreamModelID`

- `alias := RequestShape{Model: "my-haiku-alias", UpstreamModel: "claude-sonnet-4-5-20250929"}`: A public alias that says "haiku" but maps to a Sonnet upstream would be shape-rejected on a pooled token: it must go to the provider key.

### `TestSession_RealRateLimitQuarantinesTheWholeAccountInTheSnapshot`

- `b.AccountFingerprint = "acct-1"`: same Anthropic account as a

### `TestService_RekeyOnlyTouchesDecryptableKeyIDs`

- `repo := &recordingRekeyRepo{}`: The repository is asked for decryptable ids only; a row under an unknown (newer) key id is never selected, so an old pod cannot invalidate it.

## session_round2_test.go

Tests for a retry whose client never built is undone; corrupt rows are marked invalid.

### `TestSession_UndoRestoresTheContactedCredential`

- `s.Undo()`: The client for b could not be built: nothing contacted b.
- `if next, ok := s.Next(ctx, Observation{Status: 401}); !ok || next.Secret != "b" {`: And the retry budget is not consumed by a retry that never happened.

## session_round3_test.go

A rolling key rotation must never retire healthy rows.

### `TestBegin_UnknownKeyIDIsSkippedNotInvalidated`

During a rolling deploy an older pod meets rows the newer pods' rekey job has already rewritten under a key id it does not hold. That is a rotation artefact, not corruption: skip the row for this request, never invalidate it.

- `rotated.KeyID = "v2"`: plainCipher only holds v1 and legacy-mps

### `TestService_RekeyLeavesUndecryptableRowsUntouched`

The rekey sweep runs with no request behind it. A decrypt failure there — typically a pod booted with a wrong or stale MODEL_PROVIDER_SECRET — leaves the row exactly as it was for the next sweep; it must never turn every migrated credential invalid in one pass.

## session_test.go

### `plainCipher`

plainCipher stores "enc:" + plaintext so tests can read the secret back.

### `TestBegin_OffByDefault`

- `if s := newSvc(repo, plainCipher{}).Begin(context.Background(), BeginRequest{OrgID: org(7), UserID: 1, Prov...`: No settings row at all → off.
- `repo.settings = &OrgSettings{OrganizationID: 7, Enabled: false}`: Explicitly disabled row → off.
- `repo.settings = &OrgSettings{OrganizationID: 7, Enabled: true, CredentialOrder: OrderPoolFirst}`: Platform switch off beats an enabled org.

### `TestBegin_ClaudeCodeOnlyScopeDetectsShape`

- `s := svc.Begin(ctx, BeginRequest{OrgID: org(7), UserID: 1, ProviderKind: "anthropic", ProviderEndpoints: an...`: Claude Code shape → pool, no injection.
- `if s := svc.Begin(ctx, BeginRequest{OrgID: org(7), UserID: 1, ProviderKind: "anthropic", ProviderEndpoints:...`: SDK-shaped Sonnet request → provider key, zero pooled calls burned.
- `if s := svc.Begin(ctx, BeginRequest{OrgID: org(7), UserID: 1, ProviderKind: "anthropic", ProviderEndpoints:...`: Haiku is served regardless of shape.

### `TestSession_OrderAndRetry`

- `s.Observe(ctx, Observation{Status: 429, HasRetryAfter: true, RetryAfter: 30 * time.Second})`: A real 429 (retry-after present) marks the credential and moves on.
- `s.Observe(ctx, Observation{Status: 401})`: 401 marks invalid and falls through to the provider key (nil).
- `s.Observe(ctx, Observation{Status: 200})`: Served() reports the provider key after the fall-through.

### `TestSession_SuccessRecordsUseAndAffinity`

- `util := 0.42`: Simulate the repository's LRU putting b first next time; affinity must still pin user 1 to credential 1 within the TTL.

### `TestService_AddCredentialShapeChecks`

- `off := NewService(repo, plainCipher{}, nil, Config{})`: Platform off refuses registration.

### `TestBegin_OnlyClaudeModelsUseThePool`

TestBegin_OnlyClaudeModelsUseThePool: a provider row of kind anthropic can also carry other vendors' models (the in-cluster CLI proxy does). A pooled Anthropic subscription token sent for one of those is routed to the Claude account upstream, where the model is unknown, so the model check must hand it to the provider key before any credential is chosen.
