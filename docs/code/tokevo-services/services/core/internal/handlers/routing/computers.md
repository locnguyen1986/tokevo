# tokevo-services/services/core/internal/handlers/routing/computers

## handler.go

### `Handler.Next`

The request goes back as its raw body with everything else in headers, so its bytes are the ones the client sent.

### `Handler.Answer`

The read deadline of the connection is set through `stream`, because the server's own limits are made for small bodies. `Connection: close` is sent after a failure: the computer may still be sending, and the rest of its body must not be read as the next request.
