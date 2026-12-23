# tokevo-services/services/auth/internal/infrastructure/keycloakdir: tests

## directory_test.go

### `TestClearPasswordDeletesOnlyPasswordCredentials`

- `if len(fk.deleted) != 1 || fk.deleted[0] != "c1" {`: The fixture holds an "otp" credential (id "otp") and a "password" one (id "c1"); the authenticator must survive.
