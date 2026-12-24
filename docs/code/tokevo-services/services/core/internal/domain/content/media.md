# tokevo-services/services/core/internal/domain/content/media

## errors.go

### `ingestError`

ingestError classifies the failing operation, not its dependency's error text. Messages and operation names are constants; raw causes stay out of diagnostics.

## model.go

### `MediaObject`

MediaObject represents stored media metadata.

### `IngestRequest`

IngestRequest defines the payload for ingesting new media.

### `Source`

Source describes the media source.

## service.go

### `MediaConfig`

MediaConfig holds media-specific configuration extracted from the main config.

### `minDedupRetention`

minDedupRetention leaves an hour for immediate use and retries without extending an existing object's lifetime. Older copies get a fresh upload.

### `Repository`

Repository defines persistence operations needed by the service.

### `Repository.FindByHash`

FindByHash returns the scoped, unexpired match with the latest retention deadline.

### `Storage`

Storage defines media storage operations.

### `Service`

Service orchestrates media ingestion and retrieval.

### `Service.Ingest`

Ingest stores media and returns metadata. bool indicates whether content was deduplicated.

### `Service.Download`

Download fetches object contents for proxying.

### `Service.Get`

Get returns media metadata.
