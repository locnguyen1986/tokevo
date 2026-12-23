# tokevo-services/services/core/cmd/provider-rekey

## main.go

Command provider-rekey is an operator-only offline job, never a startup hook.

### `selectKeys`

- `if len(current) < 32 && (!rollback || !allowLegacy) {`: Validate the effective write key after selecting the operation direction.
