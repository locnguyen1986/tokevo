package rbac

import (
	"context"
	"encoding/json"
	"strings"
	"time"
)

type AuditContext struct {
	ActorKind string
	ActorID   *uint
	Reason    string
	IPAddress string
	RequestID string
}

type AuditLogQuery struct {
	ActorKind  string
	ActorID    *uint
	Action     string
	TargetKind string
	TargetID   *uint
	From       *time.Time
	To         *time.Time
	Page       int
	PageSize   int
}

type AuditLogEntry struct {
	ID         uint
	OccurredAt time.Time
	ActorKind  string
	ActorID    *uint
	Action     string
	TargetKind string
	TargetID   uint
	Before     json.RawMessage
	After      json.RawMessage
	Reason     *string
	IPAddress  *string
	RequestID  *string
}

type AuditLogPage struct {
	Rows     []AuditLogEntry
	Page     int
	PageSize int
	Total    int64
}

type auditContextKey struct{}

func ContextWithAudit(ctx context.Context, audit AuditContext) context.Context {
	return context.WithValue(ctx, auditContextKey{}, audit)
}

func AuditFromContext(ctx context.Context) AuditContext {
	if ctx != nil {
		if audit, ok := ctx.Value(auditContextKey{}).(AuditContext); ok {
			audit.ActorKind = normalizeAuditActorKind(audit.ActorKind)
			audit.Reason = strings.TrimSpace(audit.Reason)
			audit.IPAddress = strings.TrimSpace(audit.IPAddress)
			audit.RequestID = strings.TrimSpace(audit.RequestID)
			return audit
		}
	}
	return AuditContext{ActorKind: "system"}
}

func normalizeAuditActorKind(kind string) string {
	switch strings.TrimSpace(kind) {
	case "user", "api_key", "system":
		return strings.TrimSpace(kind)
	default:
		return "system"
	}
}
