# tokevo-services/services/core/internal/handlers/routing/computers (tests)

## handler_test.go

The tests run the relay over real connections, because its hard parts are deadlines and half-open uploads.

### `TestTheComputerIsToldWhenNobodyWaits`

The upload stays open and silent. Only the deadline that follows the caller's end can free it.
