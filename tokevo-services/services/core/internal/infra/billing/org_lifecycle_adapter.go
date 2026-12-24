package billing

import (
	"context"
	"time"

	"tokevo/core/internal/domain/billing/billingoutbox"
	"tokevo/core/internal/domain/people/organization"
)

type OrgLifecycleAdapter struct {
	outbox *billingoutbox.Service
}

var _ organization.BillingLifecycleEmitter = (*OrgLifecycleAdapter)(nil)

func NewOrgLifecycleAdapter(outbox *billingoutbox.Service) *OrgLifecycleAdapter {
	return &OrgLifecycleAdapter{outbox: outbox}
}

func (a *OrgLifecycleAdapter) OrgCreated(ctx context.Context, publicID, name, slug string, createdAt time.Time, createdBy string, isPersonal bool) error {
	return a.emit(ctx, billingoutbox.OrgCreated(publicID, name, slug, createdAt, createdBy, isPersonal))
}

func (a *OrgLifecycleAdapter) OrgRenamed(ctx context.Context, publicID, name, slug string) error {
	return a.emit(ctx, billingoutbox.OrgRenamed(publicID, name, slug))
}

func (a *OrgLifecycleAdapter) OrgArchived(ctx context.Context, publicID string, archivedAt time.Time, actor string) error {
	return a.emit(ctx, billingoutbox.OrgArchived(publicID, archivedAt, actor))
}

func (a *OrgLifecycleAdapter) OrgUnarchived(ctx context.Context, publicID, actor string) error {
	return a.emit(ctx, billingoutbox.OrgUnarchived(publicID, actor))
}

func (a *OrgLifecycleAdapter) RequestDispatch() {
	if a != nil && a.outbox != nil {
		a.outbox.RequestDispatch()
	}
}

func (a *OrgLifecycleAdapter) emit(ctx context.Context, req billingoutbox.EmitRequest) error {
	if a == nil || a.outbox == nil {
		return nil
	}
	_, err := a.outbox.Emit(ctx, req)
	return err
}

type OrgLifecycleWiring struct{}
