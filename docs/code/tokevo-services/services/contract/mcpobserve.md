# tokevo-services/services/contract/mcpobserve

## observe.go

Package mcpobserve records MCP operational metadata, never credentials, caller-supplied arguments, response content, or billing usage.

### `Access`

Access is request-local, synchronized because SDK dispatch may use a goroutine.

### `Snapshot`

Snapshot contains only the same normalized metadata emitted by access logs.
