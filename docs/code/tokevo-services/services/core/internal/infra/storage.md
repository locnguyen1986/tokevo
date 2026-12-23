# tokevo-services/services/core/internal/infra/storage

## local_storage.go

### `LocalStorageConfig`

LocalStorageConfig holds configuration for local filesystem storage.

### `LocalStorage`

LocalStorage handles uploads and downloads to local filesystem.

### `NewLocalStorage`

NewLocalStorage creates a new local filesystem storage backend.

- `if err := os.MkdirAll(basePath, 0o750); err != nil {`: Create base directory if it doesn't exist

### `LocalStorage.resolve`

resolve maps a storage key to a path under basePath and rejects keys that would escape it.

### `LocalStorage.Upload`

Upload stores a file to the local filesystem.

- `if closeErr := file.Close(); err == nil {`: A write can fail as late as close (quota, network mounts).

### `LocalStorage.Download`

Download reads a file from the local filesystem.

### `LocalStorage.Health`

Health checks if the storage directory is accessible.

### `detectContentTypeFromPath`

detectContentTypeFromPath attempts to determine content type from file extension.

## s3_storage.go

### `S3Config`

S3Config holds configuration for S3-compatible storage.

### `S3Storage`

S3Storage handles uploads and downloads to S3-compatible storage.

### `NewS3Storage`

- `otelaws.AppendMiddlewares(&awsCfg.APIOptions)`: Trace S3 calls via the AWS SDK middleware (keeps the SDK's own tuned HTTP client). No-op tracer when OTEL is off.

### `S3Storage.Health`

Health performs a simple HeadBucket request.
