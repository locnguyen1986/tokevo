# tokevo-services/services/core/internal/handlers/routing/evaladmin

## handler.go

Package evaladmin stores and lists evaluations for platform administrators with `admin.models.manage`. The evaluation itself runs in the client, through the inference API.

### `Handler.Create`

The id, the time and the author come from the server. Whatever the client sent for them is replaced.
