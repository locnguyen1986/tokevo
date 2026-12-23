# tokevo-services/services/core/internal/infra/database/repository/platform/adminconfigrepo

## repo.go

### `GormRepository`

GormRepository implements adminconfig.Repository using GORM.

### `NewGormRepository`

NewGormRepository constructs a new admin config repository.

### `GormRepository.List`

List returns all admin config entries ordered by category, config_key.

### `GormRepository.GetByKey`

GetByKey retrieves a single admin config entry by config_key.

### `GormRepository.Upsert`

Upsert inserts or updates a single admin config entry.

### `GormRepository.BulkUpsertEnvValues`

BulkUpsertEnvValues upserts env values for all registry keys. Always updates env_value. Only updates config_value when source='env' (preserves admin overrides).

- `"config_value": gorm.Expr("CASE WHEN admin_config.source = 'env' THEN ? ELSE admin_config.config_value END"...`: Only update config_value when source is still 'env'

### `GormRepository.ResetAllToEnv`

ResetAllToEnv resets all entries to source='env' and config_value=env_value.

### `GormRepository.ResetKeyToEnv`

ResetKeyToEnv resets a single entry to source='env' and config_value=env_value.

### `GormRepository.Fingerprint`

Fingerprint returns a value that changes whenever any admin_config row changes. Row count and newest updated_at cover almost every write (each write path touches updated_at with NOW()), and the content digest closes the residual window: NOW() is the transaction timestamp, so two writes landing in the same clock tick with an unchanged row count would otherwise produce identical fingerprints. The table is small (tens of rows), so the per-poll aggregate is cheap.

### `GormRepository.RetireKeys`

RetireKeys removes only the reviewed obsolete configuration rows. The bounded transaction can be retried at startup; no schema or financial tables change.
