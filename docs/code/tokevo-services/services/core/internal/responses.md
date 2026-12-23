# tokevo-services/services/core/internal/responses

## response.go

### `HandleInternalError`

HandleInternalError answers a failure of ours: 500 with a fixed message and an error id, and the cause logged under that id.

### `HandleError`

HandleError handles domain errors and returns appropriate HTTP responses The message parameter is used directly as the error message in the response Status code is automatically determined from the error type

- `responseMessage := domainErr.Message`: Use the domain error's message for the response message field if available
- `errResp := ErrorResponse{`: assign generic error response for non-domain errors

### `ErrorText`

ErrorText is err as a client may read it. A PlatformError's Error() carries its layer, type and cause, which are for the log.

### `HandleErrorWithStatus`

HandleErrorWithStatus handles domain errors with a custom status code Use this when you need to override the default status code mapping

- `errResp := ErrorResponse{`: assign generic error response for non-domain errors

### `HandleNewError`

HandleNewError creates a new typed error at the route layer and handles it This is a convenience function for route-level validations and errors The uuid parameter should be provided from the route for error tracking

- `err := platformerrors.NewError(ctx, platformerrors.LayerRoute, errorType, message, nil, uuid)`: Use the provided UUID

### `NewCookieWithSecurity`

- `if config.IsDev() {`: For cross-origin requests (e.g., frontend at different domain), we need SameSite=None with Secure This is required for both dev and production when the frontend is on a different origin
