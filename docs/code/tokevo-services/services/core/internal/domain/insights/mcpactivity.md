# tokevo-services/services/core/internal/domain/insights/mcpactivity

## service.go

### `Service.Record`

Record never changes admission or the protocol result. It attempts one bounded write even when the caller has disconnected; operational logs remain available if history persistence fails. No body or credential fields exist in Record.

### `Service.StartCleanup`

StartCleanup is tied to the HTTP server lifecycle, so retention continues even when no organization is making MCP calls. Each replica deletes disjoint batches.
