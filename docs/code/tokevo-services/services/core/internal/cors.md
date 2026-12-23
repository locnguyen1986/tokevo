# tokevo-services/services/core/internal/cors

## cors.go

### `DefaultAllowedOrigins`

DefaultAllowedOrigins contains the standard origins allowed across all services.

### `DefaultAllowedHeaders`

DefaultAllowedHeaders contains the standard headers allowed across all services.

### `DefaultAllowedMethods`

DefaultAllowedMethods contains the standard HTTP methods allowed.

### `DefaultExposedHeaders`

DefaultExposedHeaders contains headers exposed to the browser.

### `Config`

Config holds CORS configuration options.

### `Config.AllowedOrigins`

AllowedOrigins is the list of origins allowed to make requests. If empty, DefaultAllowedOrigins is used.

### `Config.AllowedHeaders`

AllowedHeaders is the list of headers allowed in requests. If empty, DefaultAllowedHeaders is used.

### `Config.AllowedMethods`

AllowedMethods is the list of HTTP methods allowed. If empty, DefaultAllowedMethods is used.

### `Config.ExposedHeaders`

ExposedHeaders is the list of headers exposed to the browser. If empty, DefaultExposedHeaders is used.

### `Config.AllowCredentials`

AllowCredentials indicates whether credentials (cookies, auth headers) are allowed.

### `Config.MaxAge`

MaxAge is the max age (in seconds) for preflight cache. Defaults to 3600 (1 hour).

### `DefaultConfig`

DefaultConfig returns a Config with sensible defaults for all services.

### `Config.MergeOrigins`

MergeOrigins returns a new Config with additional origins appended to the defaults.

### `ParseOrigins`

ParseOrigins splits a comma-separated string of origins into a slice. Useful for parsing environment variables like CORS_ALLOWED_ORIGINS.

### `GinMiddleware`

GinMiddleware returns a Gin middleware handler that applies CORS headers.
