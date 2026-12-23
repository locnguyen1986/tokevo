# tokevo-services/services/auth/cmd/auth

## main.go

### `main`

- `if len(os.Args) > 1 && os.Args[1] == "local-user" {`: `auth local-user …` manages the accounts of an install without an identity provider; Tokevo Lite runs it at every start.
