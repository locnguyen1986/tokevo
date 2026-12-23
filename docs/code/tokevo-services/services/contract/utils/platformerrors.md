# tokevo-services/services/contract/utils/platformerrors

## errors.go

### `placeholderUUID`

placeholderUUID is the historical sentinel value that ended up in error responses whenever a caller of NewError forgot to pass a UUID. AsErrorWithUUID still recognises it so it can be replaced when wrapping a deeper error.

### `classifyDBError`

classifyDBError translates well-known Postgres SQLSTATE codes into the platform's high-level ErrorType + a clean user-facing message. Used by AsError / AsErrorWithUUID so handlers don't have to special-case driver text. Returns (ErrorTypeInternal, "", false) when no specific class applies — caller should fall back to the generic message.

Foreign-key violations (23503) cover two opposite directions:

- INSERT/UPDATE writes a child row pointing at a missing parent (Detail: "Key (X)=(Y) is not present in table ...")
- DELETE/UPDATE removes/changes a parent row still referenced by children (Detail: "Key (X)=(Y) is still referenced from table ...")

pgErr.Detail distinguishes them, so we can return an accurate message instead of always blaming a "missing reference".

Caveat: pgErr.Detail is localized via Postgres's lc_messages. Tokevo's production deployments run with the default English messages (verified via `SHOW lc_messages` -> 'C' or 'en_US.UTF-8'); if a future deploy changes that, the FK-direction split silently degrades to the "INSERT missing parent" fallback. The fallback is wrong for the DELETE case but never returns the wrong HTTP class for INSERT/UPDATE, so the safety floor here is "Validation 400 with a slightly off message" rather than a 500 leak.

- `case "22001":`: string_data_right_truncation

### `getRequestIDFromContext`

getRequestIDFromContext extracts request ID from context

### `ErrorType`

ErrorType represents the category of error

### `Layer`

Layer represents the application layer where the error occurred

### `PlatformError`

PlatformError represents an error with context and metadata

### `PlatformError.Error`

Error implements the error interface

### `PlatformError.Unwrap`

Unwrap returns the underlying error

### `PlatformError.GetErrorType`

GetErrorType returns the error type

### `PlatformError.GetRequestID`

GetRequestID returns the request ID

### `PlatformError.GetUUID`

GetUUID returns the error UUID

### `NewError`

NewError creates a new PlatformError with the specified parameters

### `NewErrorWithContext`

NewErrorWithContext creates a new PlatformError with additional context fields

### `AsError`

AsError wraps an error with layer context

### `AsErrorWithUUID`

AsErrorWithUUID wraps an error with layer context and a specific UUID for traceability

- `existingUUID := platformErr.UUID`: If the wrapped error already has a UUID, use it; otherwise use the provided one

### `ErrorTypeToHTTPStatus`

ErrorTypeToHTTPStatus maps error types to HTTP status codes

### `IsErrorType`

IsErrorType checks if an error is a PlatformError with the specified type

### `IsValidationError`

IsValidationError checks if an error is a validation error

### `LogError`

LogError logs a platform error with proper structure
