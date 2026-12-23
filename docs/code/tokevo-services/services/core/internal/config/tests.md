# tokevo-services/services/core/internal/config: tests

## billing_config_test.go

### `loadWithBilling`

loadWithBilling sets the one env var Load requires unconditionally, applies the given billing settings, and loads.

- `t.Setenv("DB_POSTGRESQL_WRITE_DSN", "postgres://test:test@localhost:5432/test")`: The only notEmpty var in the struct; everything else defaults.

### `TestBillingDefaultsAreInert`

TestBillingDefaultsAreInert is the safety property of the whole PR: an existing deployment that sets nothing gets a configuration in which the admission coordinator writes no attempt row and contacts no peer.

### `TestBillingModeRejectsThePerOrgStates`

TestBillingModeRejectsThePerOrgStates. ENFORCING, ENFORCED and PAUSED_CLOSED are per-organization states reached through the two-phase cutover. A process-wide setting cannot express "this org is enforced and that one is not", and a blanket ENFORCED would enrol every org at once — including ones with no wallet, which is exactly what staged enrolment exists to prevent.

- `if !strings.Contains(err.Error(), BillingModeAuthority) {`: C1 gave the refusal something to point AT. Before it, the message said the capability "arrives in a later PR", which is now false and would send an operator looking for a release that has already shipped.

### `TestBillingModeAcceptsAuthority`

TestBillingModeAcceptsAuthority is the C1 addition: the ceiling that acts on billing's per-org answer verbatim.

It is a separate value from the per-org state names on purpose. "This process will act on what billing decides" and "every org is enforced" are different statements, and only the first is something a process-wide setting can truthfully make. The two halves are SUBTESTS rather than sequential calls, for the reason the SHADOW peer test already documents: t.Setenv unsets at the end of the TEST, not at the end of an iteration, so a second load in the same function would still see the first one's TOKEVO_BILLING_URL.

- `t.Run("without a peer", func(t *testing.T) {`: It needs a peer, for the same reason SHADOW does: without one it would 503 every billable request and the operator would find out from traffic.

### `TestBillingC1KnobsAreValidatedRatherThanTrusted`

TestBillingC1KnobsAreValidatedRatherThanTrusted.

Each of the four is a value that decides money or bounds risk, so each has a stated behaviour for a bad input rather than an implicit one.

- `if _, err := loadWithBilling(t, map[string]string{`: The exposure cap is MONEY, so it is a decimal string rather than a float — a float64 env value would put a rounding error into a figure compared against numeric(24,12) sums. A malformed one is refused rather than silently disabling the bound.
- `if cfg.BillingMaxInFlightPerSubject != 0 {`: A negative in-flight cap becomes 0, which the coordinator reads as "no cap".
- `if cfg.BillingMaxImagesPerRequest <= 0 {`: The image cap is the one that CANNOT mean "no cap": an unbounded image count is an unbounded cost, which AZ-27 refuses rather than authorizes.

### `TestBillingModeRejectsAnUnknownValue`

TestBillingModeRejectsAnUnknownValue. A typo must not silently fall back to DISABLED: an operator who wrote SHADOWW believes billing is observing.

### `TestBillingModeIsCaseInsensitive`

TestBillingModeIsCaseInsensitive keeps a lower-case env value from being read as a typo.

### `TestShadowRequiresAPeer`

TestShadowRequiresAPeer. SHADOW without a reachable billing service writes attempt rows that nothing will ever settle, and the operator would discover that from a growing table rather than from a startup error.

- `for name, env := range map[string]map[string]string{`: Subtests, not a bare loop: t.Setenv unsets at the end of the TEST, not the iteration, so a loop would leak the previous case's URL into the next one and the "token but no URL" case would silently pass for the wrong reason.

### `TestEvidenceWindowMustOutlastTheStaleDeadline`

TestEvidenceWindowMustOutlastTheStaleDeadline is the cross-field check, and it is the one that protects a customer's money rather than an operator's convenience.

AT-9 derives stale_after from the maximum request duration plus a clock-skew allowance. AT-34's evidence window has to outlast that, or an attempt's single resolution window can expire before it is even eligible to be swept — and AT-36 would then release a hold the finalizer never had a chance to resolve, booking the whole authorization as an evidence-free platform loss.

### `TestFixedBillingValuesFitEachOther`

TestFixedBillingValuesFitEachOther pins the relations between the values in fixed.go. A dispatch or finalizer claim that expires while its own call is in flight lets a second worker repeat or discard the work.

### `TestZeroRequestDurationTakesTheDefault`

TestZeroRequestDurationTakesTheDefault. Zero would make stale_after earlier than the request could finish.

## catalog_sync_mode_test.go

### `TestCatalogSyncModeInboxLoads`

The catalog admin freeze lifts the earlier boot refusal of inbox-mode sync: every value loads and is kept as given; the sync reads an empty or unknown value as legacy.

### `TestPriceSourceLoads`

PRICE_SOURCE loads as given (default legacy); pricesource.ParseMode reads it at boot, an unknown value as legacy.

## cooldown_default_test.go

### `TestTheShippedCooldownCeilingIsSixtySeconds`

One upstream 429 parks a scope for at most INFERENCE_COOLDOWN_MAX, and the shipped value is 60 s, not the 15 minutes it used to be: a single transient upstream rate limit must not become minutes of instant refusals for every caller of that model.

- `cfg, err = loadWithBilling(t, map[string]string{"INFERENCE_COOLDOWN_MAX": "5m"})`: Still an operator setting.

## login_methods_test.go

### `TestNormalizeLoginMethods`

- `{"password"}, {"email_code"},`: The Tokevo-served methods belong to the auth service, not this list.

## model_provider_secret_test.go

### `TestDefaultModelProviderSecretMatchesTheEnvDefault`

Boot warns when MODEL_PROVIDER_SECRET is the built-in default, by comparing against DefaultModelProviderSecret; if the envDefault tag and the constant drift apart, that warning silently stops firing.

## realtime_config_test.go

### `TestRealtimeMaxSessionsPerOrg`

A per-org Realtime cap of 0 is "no cap"; a negative one is a mistake and takes the default rather than lifting the limit.

## runtime_test.go

### `TestCloneCoversReferenceFields`

TestCloneCoversReferenceFields walks Config and fails when a reference-typed field exists that Clone does not deep-copy. Extend Clone AND this allowlist together when adding such a field; a shallow-copied reference field would let a published runtime snapshot alias (and race with) the boot config.

- `}`: values not listed above need no handling here

### `TestRuntimePublishAndFallback`

- `defer runtimePtr.Store(runtimePtr.Load())`: Not parallel: exercises package-level pointers.
- `PublishRuntime(nil)`: nil publish is ignored, snapshot retained

### `TestPristineReturnsPrivateClone`

- `base.OAuthFrontendURL = "changed-after-capture"`: Baseline captured by value: mutating the source later must not change it.

### `TestRuntimeConcurrentAccess`

Run with -race: concurrent readers against publishers must be race-free.

- `PublishRuntime(&Config{ModelSyncIntervalMinutes: 1})`: Seed the snapshot so readers never hit the GetGlobal() fallback, which is nil in unit tests (production always has a loaded global config).

## shared_test.go

### `TestSharedReturnsSameInstance`

TestSharedReturnsSameInstance guards the process-wide config identity: run.go and every wire injector must observe the exact same \*Config, or admin overrides applied at boot land on an instance the serving path never reads (the bug this invariant was added for).

- `t.Setenv("DB_POSTGRESQL_WRITE_DSN", "postgres://test:test@localhost:5432/test")`: The only env var Load requires (notEmpty) — everything else defaults.
