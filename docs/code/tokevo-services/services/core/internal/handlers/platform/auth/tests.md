# tokevo-services/services/core/internal/handlers/platform/auth: tests

## jwks_client_test.go

### `TestJWKSClient_FetchAndResolve`

- `if _, err := c.PublicKey("kid-1"); err != nil {`: Second call within refresh interval should be served from cache.

### `TestJWKSClient_FailedRefreshBacksOffAndServesTheCachedKey`

A gateway that cannot be reached must cost one waiting request at most, not one fetch per request.

### `TestJWKSClient_StaleKeyIsServedWhileAnotherRequestRefreshes`

- `if _, err := c.PublicKey("kid-1"); err != nil {`: would deadlock if it waited

### `TestJWKSClient_AcceptsTheFirstRequestAfterAFailedStart`

A service can start before the gateway. Its first fetch fails, and the first request, moments later, must still be accepted.
