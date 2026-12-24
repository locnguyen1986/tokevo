# tokevo-services/services/core/internal/infra/database/repository/content/promptrepo

## repository.go

### `Create`

A taken name is a conflict that inserts nothing, rather than an error to recognize, because the error type differs between the two Postgres drivers in use.

### `change`

Locks the prompt's row, so two versions saved at once get two numbers, and a rollback cannot be lost between them.

### `AddVersion`

Text equal to the latest version adds nothing: a pipeline sends every prompt on every merge.
