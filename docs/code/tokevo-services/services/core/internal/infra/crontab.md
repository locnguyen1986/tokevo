# tokevo-services/services/core/internal/infra/crontab

## crontab.go

### `CronJobTimeout`

- `CronJobTimeout              = 10 * time.Minute`: Timeout for each cron job execution

### `Crontab.Run`

- `cfg := config.GetGlobal()`: Model sync discovers provider_models from each provider's own model list. It is load-bearing: provider_models IS the catalog /v1/models and every inference endpoint resolves against. Ordinary provider sync honors MODEL_SYNC_ENABLED for startup and recurring work. Native Claude sync requires its separate explicit provider-metadata opt-in.
- `c.syncAllProviderModels(ctx)`: execute once on server start

No env-reload job: a process's environment cannot change after exec, so the old once-a-minute config.Load() could never observe new values — it only re-pointed the GetGlobal singleton at a fresh env-only instance, silently discarding admin config overrides applied to the shared config.

### `runEvery`

runEvery calls job once per interval until ctx ends. Runs never overlap: a job that outlasts the interval delays the next one.

### `Crontab.syncAllProviderModels`

- `return`: shutting down: not a sync failure; a job timeout still logs

### `Crontab.syncProviderModels`

- `cfg := config.Runtime()`: Native discovery has its own explicit per-provider opt-in, independent of the general catalog-sync switch. MODEL_SYNC_ENABLED is hot-reloadable: read the runtime snapshot each iteration so an admin toggle takes effect without a restart.
- `if model.NativeModelsEnabled(provider) && c.providerService.CatalogSyncMode() != model.CatalogSyncInbox {`: Inbox-mode sync ignores auto-enable; only legacy native sync forces it.
