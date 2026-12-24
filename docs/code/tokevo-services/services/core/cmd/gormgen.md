# tokevo-services/services/core/cmd/gormgen

## gormgen.go

### `init`

- `databaseDSN := os.Getenv("DB_POSTGRESQL_WRITE_DSN")`: Get database DSN from environment - fail fast if not set
- `db, err := gorm.Open(postgres.Open(databaseDSN), &gorm.Config{`: Connect directly without table prefix for schema inspection
