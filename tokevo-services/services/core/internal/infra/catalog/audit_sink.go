package catalog

import (
	"context"
	"net/http"

	"tokevo/contract"
	"tokevo/core/internal/application/audit"
	"tokevo/core/internal/domain/catalog/catalogadmin"
)

type AuditSink struct {
	logger *audit.AdminAuditLogger
}

var _ catalogadmin.AuditSink = (*AuditSink)(nil)

func NewAuditSink(logger *audit.AdminAuditLogger) *AuditSink {
	return &AuditSink{logger: logger}
}

func (s *AuditSink) Log(ctx context.Context, e catalogadmin.Entry) {
	if s == nil || s.logger == nil {
		return
	}
	entry := audit.AdminAuditEntry{
		AdminUserID: e.ActorID,
		Action:      e.Action,
		Resource:    e.Resource,
		ResourceID:  e.ResourceID,
		Payload:     e.Payload,
		StatusCode:  http.StatusOK,
	}
	if ar, ok := contract.AuthorizedRequestFromRequestContext(ctx); ok {
		entry.AdminEmail = ar.Principal.Email
	}
	s.logger.Log(ctx, entry)
}
