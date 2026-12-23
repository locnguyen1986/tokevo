# tokevo-services/services/core/internal/requests/messages

## anthropic_request.go

Package messagesrequests holds the two facts core reads from an Anthropic Messages request in order to route it. Nothing else in the body is decoded: the bytes are forwarded to the provider as received.

### `AnthropicMessagesRequest`

AnthropicMessagesRequest is the routing view of a /v1/messages body.

### `AnthropicMessagesRequest.Model`

Model selects the provider model (required to route).

### `AnthropicMessagesRequest.System`

System is read for its first block so the Claude Pool can tell a Claude Code request from any other.

### `AnthropicMessagesRequest.UnmarshalJSON`

UnmarshalJSON reads both members by their exact key, the last occurrence winning, as the provider reads the same bytes. Decoding into the struct would also take `Model` for `model`, and route on a key the provider ignores.

### `AnthropicSystemPrompt`

AnthropicSystemPrompt is a system prompt in either of the dialect's shapes: a plain string or an array of content blocks.

### `AnthropicSystemContentBlock`

AnthropicSystemContentBlock is one block of an array-shaped system prompt.

### `AnthropicSystemPrompt.UnmarshalJSON`

UnmarshalJSON accepts both shapes and never fails: this view exists to route, not to validate. A `system` in a shape it does not recognise is left empty (the pool then simply does not match) and the bytes still go to the provider, which is the party entitled to reject them.
