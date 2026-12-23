# tokevo-services/services/core/internal/domain/platform/platformstatus: tests

## status_test.go

### `report`

report builds a service report the way configenv.BuildReport would: every catalog entry of the service, at its default, with the given settings applied. A sensitive setting carries no value, only its state.

### `healthy`

healthy is a fully wired production deployment.

### `TestReplacedPodsAreNotDrift`

A pod a rolling deploy replaced is not drift once it stops reporting.

### `TestBillingModeIgnoresCase`

Core upper-cases TOKEVO_BILLING_MODE, but the report carries the raw value.

### `TestEnumSettingsIgnoreCase`

Enum settings read the way their service parses them.

### `TestRotationMismatchSaysTheKeysAreEqual`

A rotation pair "mismatches" when the rotation key equals the current one.

### `TestPublicOmitsDisabledBilling`

- `in.Probes[ProbeBillingReady] = Probe{OK: true}`: billing runs, core does not use it

### `TestEverySettingIsInTheCatalog`

Every setting a rule reads must exist in the configuration catalog: a misspelt name would otherwise read as "unset" and report a false outage.

### `TestCatalogSyncModeSetting`

The catalog sync mode is an enum setting: inbox is on, any other value is off, and an unreported value is unknown.

### `TestPriceSourceSetting`

The price source is an enum setting: offerings is on, legacy and shadow are off, and an unreported value is unknown.

### `TestUsageRetentionSaysRowsAreKept`

Usage rows are never dropped, so a retention setting is reported as not applied rather than as a promise.

### `TestTrafficLimitsAreOnWithoutAPolicy`

Without a policy the default limits still admit and refuse requests.
