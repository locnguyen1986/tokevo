# tokevo-services/services/core/internal/domain/platform/adminconfig: tests

## config_apply_test.go

### `TestRegistryIsApplicableAndNonSensitive`

- `if _, ok := envField(cfg, entry.ConfigKey); ok {`: A peer key is delivered to its own binary, never applied here. The assertion inverts: it must resolve to NO core field, so a peer runtime name that collides with a core env tag — which would let a gateway setting rewrite core's configuration — is caught at build time rather than in production.

### `TestAnUnparseableStoredOverrideIsRejectedAndTheEnvValueKept`

TestAnUnparseableStoredOverrideIsRejectedAndTheEnvValueKept is the answer to "what happens on a rollback after a policy save".

The concern raised in review was that a stored INFERENCE_TRAFFIC_POLICY containing a field an older build does not know ("enforce") would make that build fail to boot, because ParsePolicy uses DisallowUnknownFields and ProvideTrafficLimit turns a parse error into a boot failure.

It does not. applyStoredOverrides validates BEFORE applying, so the entry lands in the rejected list and is never written to cfg; boot then parses the untouched environment value and succeeds. run.go logs the rejection as a WARNING, not a fatal.

What a rollback DOES cost is the whole override: the operator's tuned limits revert to the environment value too, not just the unknown field. That is the real operational note, and it is a property of any new policy field rather than of this one.

- `err := applyStoredOverrides(cfg, []AdminConfigEntry{{`: A value from a NEWER build: valid JSON, unknown field to this parser.
- `if _, err := trafficlimit.ParsePolicy(cfg.InferenceTrafficPolicy); err != nil {`: And the value boot will parse is one this build can parse.

### `TestAValidOverrideStillReachesTheConfig`

TestAValidOverrideStillReachesTheConfig guards the other direction: the rejection path above must not be so eager that a good value is dropped.

## login_methods_apply_test.go

### `TestLoginMethodsApplyUsesTheBootParser`

The live list must be what boot would produce from the same value, not a plain comma split of it.

## peer_delivery_test.go

### `TestPeerSnapshotCarriesOnlyOverrides`

- `moved := snap.Fingerprint`: A core-only write must not move a peer fingerprint: the gateway would re-apply its traffic plane for a change it never sees.

### `TestPeerOverrideDoesNotReachCoreConfig`

A peer override must never touch core's own configuration, even when its runtime name is the one thing core stores about it.

### `TestPeerValueValidation`

- `{"TOKEVO_GATEWAY_RATELIMIT_MODE", "shadow", false},`: The gateway's parser also accepts "shadow" as an alias for observe; the console offers the three canonical names only.
- `{"TOKEVO_GATEWAY_RL_ORG_RPM", "0", true},`: Zero is legal: the gateway reads RPM 0 as "dimension disabled".
- `{"TOKEVO_GATEWAY_MAX_INFLIGHT", "0", false},`: A ceiling is not an RPM: the gateway's normalize() rewrites a non-positive inflight ceiling to its built-in default, so accepting 0 would show the operator "unlimited" while 2000 stayed in force.

## registry_build_test.go

### `TestCoreCatalogClassificationIsPinned`

TestCoreCatalogClassificationIsPinned pins the platform-settings class of every exposable core catalog key. When a new key is added to the configenv catalog this test FAILS until the key is consciously triaged: extend the rules or name lists in registry_overlay.go, then add the key here with the class the rules now produce. Never make this test pass by deleting entries you have not reasoned about — the classes are the security review.

### `TestPeerEditableIsPinned`

TestPeerEditableIsPinned pins the peer allowlist from both directions: every promoted key must still exist in its service's catalog (a rename or removal otherwise leaves a dead entry the delivery endpoint would never fill), and the promoted set itself is enumerated here so widening it is a reviewed change rather than a one-line edit in registry_peer.go.

Unlike the core golden table this does NOT pin every peer catalog key: peer keys default to read-only, so a new one is inert until someone promotes it.

- `if entry.Reload != ReloadHot && entry.Reload != ReloadRestart {`: A hot label promises the owning binary re-reads the value per use. Nothing in core can check that, so the pin is the review record.

### `TestPeerEditableEntriesAreEditableAndHot`

TestPeerEditableEntriesAreEditableAndHot asserts the build wires the peer allowlist into the editable registry rather than the read-only one.

### `TestOverlayReferencesExistingKeys`

TestOverlayReferencesExistingKeys keeps every hand-maintained name in the overlay anchored to a real, exposable catalog key.

### `TestRegistryExposesNoForbiddenOrSensitiveKey`

TestRegistryExposesNoForbiddenOrSensitiveKey asserts the built registries never leak an excluded key, in either the editable or the read-only list.

- `key := r.ConfigKey`: non-core rows carry the runtime name in ConfigKey; recover the catalog key for the lookups

### `TestStreamSettingsAreBounded`

The three live stream settings refuse values that would take effect at once and hurt: a keep-alive in a tight loop, an idle timeout that cuts every non-streaming answer, an early-commit window so short that ordinary errors lose their real status (or so long the edge cuts first). Zero (off) is always accepted.

## service_test.go

### `fakeRepo`

fakeRepo is an in-memory Repository for service-level tests.

### `TestRebuildSnapshotDoesNotPublishOnStoreFailure`

- `if config.Runtime().ModelSyncEnabled {`: The last good snapshot must survive a transient store failure — publishing the pristine baseline here would revert every hot override.

### `TestEmptyStoredAdminOverrideIsReportedNotSilentlyDropped`

- `cfg := &config.Config{OAuthFrontendURL: "https://app.example"}`: Reachable only via a direct DB edit or legacy data — the API refuses empty values — but such a row must land in the rejection report, not vanish while the UI still shows an "override" badge.

### `TestUpdateRestartKeyReportsPendingRestart`

- `if got := config.GetGlobal(); got != nil && got.StreamTimeout.String() == "300s" {`: The boot config is untouched by an online write.

### `TestPendingRestartFollowsWhatTheNextBootApplies`

A process that booted with an override keeps running it after a reset, until the next boot applies the environment value.

### `TestListMergesEditableAndReadOnlyEntries`

- `t.Fatalf("peer-service entry claims an env value: %+v", e)`: Core cannot read another binary's environment, so no peer row — editable or not — may present an env value as if it had.
