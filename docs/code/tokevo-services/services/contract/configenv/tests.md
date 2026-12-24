# tokevo-services/services/contract/configenv: tests

## config_test.go

### `prodCoreBase`

prodCoreBase is the minimum a production core has to supply. Every field is a production check in its own right (32-char non-default secrets, an explicit JWKS URL), so a test that wants to assert ONE thing has to satisfy the rest.

### `TestAmbiguousPermissiveRevocationIsRefused`

A value that is neither on nor off is refused, not quietly read as off.

### `TestProductionBillingRejectsPermissiveRevocation`

"TRUE" once slipped through a comparison against "", "0" and "false".

### `TestProductionBillingBandFollowsDefaultProvider`

The default payment provider is the payments switch. Production loads its secret item whole, so a staged provider key on its own must not demand the live band; naming a provider does.
