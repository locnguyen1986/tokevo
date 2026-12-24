# tokevo-services/services/core/internal/handlers/inference/fusion: tests

## fusion_test.go

### `upstream`

upstream stands for the inner engine. It reads the fusion part the way the handlers do, from the routing record of the request's context.

### `TestOtherRequestsPassUntouched`

The handler behind the middleware must still see the whole body, also when it is not JSON.
