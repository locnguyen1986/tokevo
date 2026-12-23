# tokevo-services/services/core/internal/handlers/people/mebootstrap: tests

## handler_personal_org_test.go

### `TestBootstrapNeverFailsLoginOnPersonalOrgError`

TestBootstrapNeverFailsLoginOnPersonalOrgError: bootstrap is the login path. An auth outage on the ensure call reports `unavailable` and still answers 200.
