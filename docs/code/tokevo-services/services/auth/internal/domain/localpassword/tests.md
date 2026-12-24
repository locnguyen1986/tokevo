# tokevo-services/services/auth/internal/domain/localpassword: tests

## localpassword_test.go

### `TestDummyHashIsComputedLazily`

- `before := dummyHash`: Importing the package did not compute it (tests in this package that ran earlier may have, so only the contract after first use is checked when it is already set).
