package auth

import (
	"context"
	"errors"
	"fmt"
	"time"

	"tokevo/core/internal/domain/people/authsync"
	"tokevo/core/internal/domain/people/organization"
)

type OutboxSyncAdapter struct {
	recorder *authsync.Recorder
}

var (
	_ organization.RBACMirror   = (*OutboxSyncAdapter)(nil)
	_ organization.OrgSync      = (*OutboxSyncAdapter)(nil)
	_ organization.OrgLifecycle = (*OutboxSyncAdapter)(nil)
)

func NewOutboxSyncAdapter(recorder *authsync.Recorder) *OutboxSyncAdapter {
	return &OutboxSyncAdapter{recorder: recorder}
}

func (a *OutboxSyncAdapter) MirrorOrgRole(ctx context.Context, orgID, userID uint, roleName string) error {
	if a == nil || a.recorder == nil || orgID == 0 || userID == 0 || roleName == "" {
		return nil
	}
	return a.recorder.OrgMemberUpserted(ctx, orgID, userID, roleName)
}

func (a *OutboxSyncAdapter) MirrorOrgRoleRemoval(ctx context.Context, orgID, userID uint) error {
	if a == nil || a.recorder == nil || orgID == 0 || userID == 0 {
		return nil
	}
	return a.recorder.OrgMemberRemoved(ctx, orgID, userID)
}

func (a *OutboxSyncAdapter) MirrorOrgMemberState(ctx context.Context, orgID, userID uint, disabled bool) error {
	if a == nil || a.recorder == nil || orgID == 0 || userID == 0 {
		return nil
	}
	return a.recorder.OrgMemberStateUpserted(ctx, orgID, userID, disabled)
}

func (a *OutboxSyncAdapter) RequestDispatch() {
	if a != nil {
		a.recorder.RequestDispatch()
	}
}

func (a *OutboxSyncAdapter) SyncOrganization(ctx context.Context, org *organization.Organization) error {
	if a == nil || a.recorder == nil || org == nil || org.ID == 0 {
		return nil
	}
	return a.recorder.OrgUpserted(ctx, authsync.OrgUpsertPayload{
		ID:         org.ID,
		PublicID:   org.PublicID,
		Slug:       org.Slug,
		Name:       org.Name,
		ArchivedAt: org.ArchivedAt,
		IsPersonal: organization.IsPersonalOrg(org),
	})
}

func (a *OutboxSyncAdapter) OrgArchived(ctx context.Context, org *organization.Organization, actor string) error {
	p, ok, err := lifecyclePayload(a, org, actor)
	if err != nil || !ok {
		return err
	}
	if org.ArchivedAt != nil {
		p.OccurredAt = org.ArchivedAt.UTC()
	}
	return a.recorder.OrgArchived(ctx, p)
}

func (a *OutboxSyncAdapter) OrgUnarchived(ctx context.Context, org *organization.Organization, actor string) error {
	p, ok, err := lifecyclePayload(a, org, actor)
	if err != nil || !ok {
		return err
	}
	return a.recorder.OrgUnarchived(ctx, p)
}

func (a *OutboxSyncAdapter) OrgDeleted(ctx context.Context, org *organization.Organization, actor string) error {
	p, ok, err := lifecyclePayload(a, org, actor)
	if err != nil || !ok {
		return err
	}
	return a.recorder.OrgDeleted(ctx, p)
}

func (a *OutboxSyncAdapter) OrgMerged(ctx context.Context, from, into *organization.Organization, actor string) error {
	if a == nil || a.recorder == nil {
		return nil
	}
	if from == nil || into == nil || from.ID == 0 || into.ID == 0 ||
		from.PublicID == "" || into.PublicID == "" {
		return fmt.Errorf("%w: merge from=(%s) into=(%s)",
			ErrLifecycleFactUnemittable, describeOrg(from), describeOrg(into))
	}
	return a.recorder.OrgMerged(ctx, authsync.OrgMergedPayload{
		FromOrgID:            from.ID,
		FromBillingSubjectID: from.PublicID,
		IntoOrgID:            into.ID,
		IntoBillingSubjectID: into.PublicID,
		OccurredAt:           time.Now().UTC(),
		Actor:                actor,
	})
}

var ErrLifecycleFactUnemittable = errors.New("organization has no billing subject; lifecycle fact not emittable")

func lifecyclePayload(a *OutboxSyncAdapter, org *organization.Organization, actor string) (authsync.OrgLifecyclePayload, bool, error) {
	if a == nil || a.recorder == nil {
		return authsync.OrgLifecyclePayload{}, false, nil
	}
	if org == nil || org.ID == 0 || org.PublicID == "" {
		return authsync.OrgLifecyclePayload{}, false,
			fmt.Errorf("%w: org=(%s)", ErrLifecycleFactUnemittable, describeOrg(org))
	}
	return authsync.OrgLifecyclePayload{
		OrgID:            org.ID,
		BillingSubjectID: org.PublicID,
		OccurredAt:       time.Now().UTC(),
		Actor:            actor,
	}, true, nil
}

func describeOrg(org *organization.Organization) string {
	if org == nil {
		return "<nil>"
	}
	return fmt.Sprintf("id=%d public_id=%q", org.ID, org.PublicID)
}

func (a *OutboxSyncAdapter) MirrorTeamOwner(ctx context.Context, teamID, userID, orgID uint) error {
	if a == nil || a.recorder == nil || teamID == 0 || userID == 0 {
		return nil
	}
	return a.recorder.TeamOwnerUpserted(ctx, teamID, userID, orgID)
}

func (a *OutboxSyncAdapter) MirrorTeamRole(ctx context.Context, teamID, userID, orgID uint, roleName string) error {
	if a == nil || a.recorder == nil || teamID == 0 || userID == 0 || roleName == "" {
		return nil
	}
	return a.recorder.TeamMemberUpserted(ctx, teamID, userID, orgID, roleName)
}

func (a *OutboxSyncAdapter) MirrorTeamMemberRemoval(ctx context.Context, teamID, userID uint) error {
	if a == nil || a.recorder == nil || teamID == 0 || userID == 0 {
		return nil
	}
	return a.recorder.TeamMemberRemoved(ctx, teamID, userID)
}

func (a *OutboxSyncAdapter) PurgeScope(ctx context.Context, scopeKind string, scopeID uint) error {
	if a == nil || a.recorder == nil || scopeKind == "" || scopeID == 0 {
		return nil
	}
	return a.recorder.ScopePurged(ctx, scopeKind, scopeID)
}
