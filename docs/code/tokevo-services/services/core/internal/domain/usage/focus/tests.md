# tokevo-services/services/core/internal/domain/usage/focus: tests

## focus_test.go

### `TestBuild_FocusShape`

TestBuild_FocusShape pins the columns a FOCUS consumer will key on: the charge period is the day, the billing period is its month, costs are the price charged four times over, quantities are tokens, and the account and sub-account are the organisation and the team.

- `if !strings.HasPrefix(r.ListUnitPrice, "0.00000236849") {`: Unit price is cost ÷ tokens, exact to 12 places, never a float.

### `TestWriteCSV_NeutralisesFormulasInText`

A name a person chose cannot run as a formula in the file's reader; numbers and the JSON fields are left alone.
