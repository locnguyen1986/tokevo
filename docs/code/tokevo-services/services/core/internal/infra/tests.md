# tokevo-services/services/core/internal/infra: tests

## capture_provider_test.go

### `TestCapturePlatformStoreSelection`

- `got := capturePlatformStore(&config.Config{CaptureLocalStoragePath: dir, CaptureS3KeyPrefix: "captures"}, n...`: Local path only: the local store is the platform store on Linux; on any other platform it is refused (ErrLocalStoreUnsupported) and there is no platform store.
- `t.Cleanup(func() { _ = local.Close() })`: release the root before TempDir removes it
- `got = capturePlatformStore(&config.Config{CaptureLocalStoragePath: dir, CaptureS3KeyPrefix: "captures",`: Both set: the S3 bucket keeps precedence.
- `for _, cfg := range []*config.Config{`: A set bucket selects S3 even when incomplete: a missing access key or secret means no platform store, never a fall back to local disk.
- `got = capturePlatformStore(&config.Config{}, nil, zerolog.Nop())`: Neither: no platform store (an untyped nil, so Platform() == nil).

### `fakeRecord`

fakeRecord is an in-memory capture_platform_backend: the first claim records (s3 when legacy platform rows exist), later claims read back.

### `fakeRecord.PlatformBackend`

- `return capturestore.BackendS3, nil`: as a claim would settle it

### `TestCapturePlatformBackendRecord`

- `require.Nil(t, capturePlatformStore(s3(""), &fakeRecord{recorded: capturestore.BackendLocal}, zerolog.Nop()))`: Local recorded, the local path no longer configured at all: S3 refused.
- `rec := &fakeRecord{legacy: true}`: An upgrade (legacy platform rows, no record) claims s3 at startup: S3 starts, and local disk is refused with nothing created.
- `rec = &fakeRecord{}`: The owner is claimed at startup, before the store is returned: a fresh S3 install records s3 immediately.
- `require.True(t, isS3(capturePlatformStore(s3(t.TempDir()), rec, zerolog.Nop())))`: A restart with a stale local directory still configured starts S3.

### `TestBackendAdmittedConcurrentStarts`

Two starts racing with different backends: exactly one is admitted.

### `TestFailedLocalStartLeavesNoClaim`

A failed local start claims nothing, so a later S3 start is admitted without manual repair.

- `bad := &config.Config{CaptureLocalStoragePath: filepath.Join(t.TempDir(), "root"), CaptureS3KeyPrefix: ".st...`: An invalid prefix fails NewLocal on every platform (off Linux NewLocal refuses anyway); either way the store never initializes.

### `raceRecord`

raceRecord reports no owner on the read-only check, but another start wins the claim with S3 in between.

### `TestLocalStartLosingTheClaimIsClosed`

If another start claims S3 between the check and the claim, the local store that was initialized is closed and not exposed.

- `s, err := capturestore.NewLocal(dir, "captures")`: The store was closed: its ownership lock is free again.

## catalog_admin_provider_test.go

### `oneOffering`

oneOffering serves offering 10 to the service's pre-transaction read; any other repository method panics through the nil embedded interface.

### `stopAtWrite`

stopAtWrite records that the service got past its cutover refusal and stops before any repository write.

### `TestProvideCatalogAdminServiceOpensCostEditsOnlyUnderOfferings`

The wired catalog admin service reads PRICE_SOURCE at call time from the installed price source: a manual cost edit is refused (409) before the cutover and reaches the write once PRICE_SOURCE=offerings, and refused again after a rollback to legacy.

## catalog_sync_provider_test.go

### `TestProvideInboxSyncWiresStampsInEveryMode`

Legacy sync records last_synced_at through Stamps alone, so the stamps are wired in every sync mode, not only inbox.

### `openVersions`

openVersions answers the two open-version reads offeringprice.Load makes.

### `TestProvideInboxSyncWiresTheOfferingsVersionGuard`

TestProvideInboxSyncWiresTheOfferingsVersionGuard: the InboxSync wire builds judges an offering by the boot preflight's rule over its versions, read through the wired price repository, once PRICE_SOURCE=offerings is installed, and does not apply before it.

## orgcredential_list_prices_test.go

### `TestBYOKListPriceFollowsThePriceSource`

TestBYOKListPriceFollowsThePriceSource: the default internal price of an organization's own key is provider_models.pricing until PRICE_SOURCE=offerings, then the sell price of the offering the admins' route order serves.

### `activeProviders`

activeProviders answers GetByIDs: each id it names, active or not.

### `TestBYOKListPriceUsesInferencesCandidates`

TestBYOKListPriceUsesInferencesCandidates: the list price is chosen among the rows inference may route to (model .ServableRows), so an offering ordered first on an inactive provider, or one with no provider, never sets it.
