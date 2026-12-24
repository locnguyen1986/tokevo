# tokevo-services/services/core/internal/application/audit

## logger.go

### `AdminAuditLogger`

AdminAuditLogger records admin actions to the audit_logs table.

### `AdminAuditLogger.Log`

Log persists the admin action; best-effort (logs warning on failure).
