package organization

import (
	"context"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/rs/zerolog/log"

	"tokevo/contract/utils/platformerrors"
)

var slugRE = regexp.MustCompile(`[^a-z0-9]+`)

func slugify(name string) string {
	s := strings.ToLower(strings.TrimSpace(name))
	s = slugRE.ReplaceAllString(s, "-")
	s = strings.Trim(s, "-")
	if len(s) > 80 {
		s = s[:80]
	}
	return s
}

func (s *Service) ListOrganizations(ctx context.Context, includeArchived bool) ([]Organization, error) {
	return s.store.ListOrganizations(ctx, includeArchived)
}

func (s *Service) GetOrganizationByID(ctx context.Context, id uint) (*Organization, error) {
	return s.requireOrg(ctx, id)
}

func (s *Service) GetOrganizationByPublicID(ctx context.Context, publicID string) (*Organization, error) {
	return s.store.GetOrganizationByPublicID(ctx, publicID)
}

func (s *Service) CreateOrganization(ctx context.Context, name, template, ownerEmail string) (*Organization, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, platformerrors.NewError(ctx, platformerrors.LayerDomain, platformerrors.ErrorTypeValidation,
			"organization name is required", nil, "b1c2d3e4-f5a6-4b7c-8d9e-0a1b2c3d4e5f")
	}
	features, err := featuresForTemplate(ctx, strings.TrimSpace(template))
	if err != nil {
		return nil, err
	}
	base := slugify(name)
	if base == "" {
		base = "org"
	}
	org := &Organization{
		PublicID:            NewPublicID(PublicIDPrefix),
		Name:                name,
		Slug:                base + "-" + NewPublicID("")[:8],
		AllowedEmailDomains: []string{},
		EnabledFeatures:     features,
	}
	if err := s.withinTx(ctx, func(txCtx context.Context) error {
		if err := s.store.CreateOrganization(txCtx, org); err != nil {
			return err
		}
		return s.emitBillingLifecycle(txCtx, func(e BillingLifecycleEmitter) error {
			return e.OrgCreated(txCtx, org.PublicID, org.Name, org.Slug, time.Now().UTC(), actorFrom(txCtx), false)
		})
	}); err != nil {
		return nil, err
	}
	if err := s.syncOrganization(ctx, org); err != nil {
		return nil, err
	}
	if ownerEmail = strings.TrimSpace(ownerEmail); ownerEmail != "" {
		member, err := s.assignOwnerByEmail(ctx, org.ID, ownerEmail)
		if err != nil {
			if _, archiveErr := s.setArchived(ctx, org.ID, true); archiveErr != nil {
				log.Error().Err(archiveErr).Uint("org_id", org.ID).
					Msg("[organization-service] failed to archive organization after owner-grant failure")
			}
			return nil, err
		}
		org.OwnerID = &member.UserID
	}
	return org, nil
}

func (s *Service) assignOwnerByEmail(ctx context.Context, orgID uint, email string) (*Member, error) {
	userID, found, err := s.store.GetUserIDByEmail(ctx, strings.TrimSpace(email))
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, platformerrors.NewError(ctx, platformerrors.LayerDomain, platformerrors.ErrorTypeNotFound,
			"no user found with that email", nil, "c81f4a26-3d95-4b07-9e2c-6a4f10d8b573")
	}
	member, err := s.upsertMemberForOrg(ctx, orgID, userID, RoleAdmin, "owner")
	if err != nil {
		return nil, err
	}
	if err := s.store.SetOrganizationOwner(ctx, orgID, userID); err != nil {
		return nil, err
	}
	return member, nil
}

func (s *Service) ListOrganizationsForUser(ctx context.Context, userID uint) ([]OrganizationMembershipView, error) {
	if userID == 0 {
		return nil, platformerrors.NewError(ctx, platformerrors.LayerDomain, platformerrors.ErrorTypeValidation,
			"user_id is required", nil, "3c4d5e6f-7081-4a2b-9c0d-1e2f3a4b5c6d")
	}
	return s.store.ListOrganizationsForUser(ctx, userID)
}

func (s *Service) CreateOrganizationForUser(ctx context.Context, name, template string, userID uint) (*Organization, error) {
	if userID == 0 {
		return nil, platformerrors.NewError(ctx, platformerrors.LayerDomain, platformerrors.ErrorTypeValidation,
			"user_id is required", nil, "0f1e2d3c-4b5a-4968-8778-6655443322f1")
	}
	ctx = WithActor(ctx, strconv.FormatUint(uint64(userID), 10))

	org, err := s.CreateOrganization(ctx, name, template, "")
	if err != nil {
		return nil, err
	}
	if _, err := s.upsertMemberForOrg(ctx, org.ID, userID, RoleAdmin, "owner"); err != nil {
		if _, archiveErr := s.setArchived(ctx, org.ID, true); archiveErr != nil {
			log.Error().Err(archiveErr).Uint("org_id", org.ID).
				Msg("[organization-service] failed to archive orphaned organization after owner-grant failure")
		}
		return nil, err
	}
	if err := s.store.SetOrganizationOwner(ctx, org.ID, userID); err != nil {
		return nil, err
	}
	org.OwnerID = &userID
	s.deliverSyncNow()
	return org, nil
}

func (s *Service) UpdateOrganization(ctx context.Context, id uint, name string) (*Organization, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, platformerrors.NewError(ctx, platformerrors.LayerDomain, platformerrors.ErrorTypeValidation,
			"organization name is required", nil, "c2d3e4f5-a6b7-4c8d-9e0f-1a2b3c4d5e6f")
	}
	org, err := s.requireOrg(ctx, id)
	if err != nil {
		return nil, err
	}
	if err := s.withinTx(ctx, func(txCtx context.Context) error {
		if err := s.store.UpdateOrganizationName(txCtx, id, name); err != nil {
			return err
		}
		return s.emitBillingLifecycle(txCtx, func(e BillingLifecycleEmitter) error {
			return e.OrgRenamed(txCtx, org.PublicID, name, org.Slug)
		})
	}); err != nil {
		return nil, err
	}
	updated, err := s.store.GetOrganizationByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if err := s.syncOrganization(ctx, updated); err != nil {
		return nil, err
	}
	org = updated
	return org, nil
}

func (s *Service) ArchiveOrganization(ctx context.Context, id uint) (*Organization, error) {
	return s.setArchived(ctx, id, true)
}

func (s *Service) UnarchiveOrganization(ctx context.Context, id uint) (*Organization, error) {
	return s.setArchived(ctx, id, false)
}

func (s *Service) setArchived(ctx context.Context, id uint, archived bool) (*Organization, error) {
	org, err := s.requireOrg(ctx, id)
	if err != nil {
		return nil, err
	}
	if archived && org.IsDefault {
		return nil, platformerrors.NewError(ctx, platformerrors.LayerDomain, platformerrors.ErrorTypeValidation,
			"the default organization cannot be archived", nil, "d3e4f5a6-b7c8-4d9e-0f1a-2b3c4d5e6f70")
	}
	wasArchived := org.IsArchived()
	var updated *Organization
	if err := s.withinTx(ctx, func(txCtx context.Context) error {
		if err := s.store.SetOrganizationArchived(txCtx, id, archived); err != nil {
			return err
		}
		reread, err := s.store.GetOrganizationByID(txCtx, id)
		if err != nil {
			return err
		}
		updated = reread
		if archived == wasArchived {
			return nil
		}
		return s.emitBillingLifecycle(txCtx, func(e BillingLifecycleEmitter) error {
			if archived {
				archivedAt := time.Now().UTC()
				if reread != nil && reread.ArchivedAt != nil {
					archivedAt = reread.ArchivedAt.UTC()
				}
				return e.OrgArchived(txCtx, reread.PublicID, archivedAt, actorFrom(txCtx))
			}
			return e.OrgUnarchived(txCtx, reread.PublicID, actorFrom(txCtx))
		})
	}); err != nil {
		return nil, err
	}
	if err := s.syncOrganization(ctx, updated); err != nil {
		return nil, err
	}
	if err := s.emitArchivalLifecycle(ctx, updated, wasArchived); err != nil {
		return nil, err
	}
	return updated, nil
}

func (s *Service) emitArchivalLifecycle(ctx context.Context, org *Organization, wasArchived bool) error {
	if s == nil || s.orgLifecycle == nil || org == nil {
		return nil
	}
	isArchived := org.IsArchived()
	if isArchived == wasArchived {
		return nil
	}
	if isArchived {
		return s.orgLifecycle.OrgArchived(ctx, org, "")
	}
	return s.orgLifecycle.OrgUnarchived(ctx, org, "")
}

func (s *Service) RecordOrganizationDeleted(ctx context.Context, id uint, actor string) error {
	if s == nil || s.orgLifecycle == nil {
		return nil
	}
	org, err := s.requireOrg(ctx, id)
	if err != nil {
		return err
	}
	return s.orgLifecycle.OrgDeleted(ctx, org, actor)
}

func (s *Service) RecordOrganizationMerged(ctx context.Context, fromID, intoID uint, actor string) error {
	if s == nil || s.orgLifecycle == nil {
		return nil
	}
	if fromID == intoID {
		return platformerrors.NewError(ctx, platformerrors.LayerDomain, platformerrors.ErrorTypeValidation,
			"an organization cannot be merged into itself", nil, "5b8c1d2e-3f40-4a51-9b62-7c83d94e0f15")
	}
	from, err := s.requireOrg(ctx, fromID)
	if err != nil {
		return err
	}
	into, err := s.requireOrg(ctx, intoID)
	if err != nil {
		return err
	}
	return s.orgLifecycle.OrgMerged(ctx, from, into, actor)
}

func (s *Service) AddOrganizationAdmin(ctx context.Context, orgID uint, email string, actingUserID uint) (*Member, error) {
	email = strings.TrimSpace(email)
	if email == "" {
		return nil, platformerrors.NewError(ctx, platformerrors.LayerDomain, platformerrors.ErrorTypeValidation,
			"email is required", nil, "e4f5a6b7-c8d9-4e0f-1a2b-3c4d5e6f7081")
	}
	org, err := s.requireOrg(ctx, orgID)
	if err != nil {
		return nil, err
	}
	userID, found, err := s.store.GetUserIDByEmail(ctx, email)
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, platformerrors.NewError(ctx, platformerrors.LayerDomain, platformerrors.ErrorTypeNotFound,
			"no user found with that email", nil, "f5a6b7c8-d9e0-4f1a-2b3c-4d5e6f708192")
	}
	if err := refuseSelfAppointment(ctx, actingUserID, userID); err != nil {
		return nil, err
	}
	members, err := s.store.ListOrganizationMembers(ctx, orgID)
	if err != nil {
		return nil, err
	}
	rbacRole := string(RoleAdmin)
	if org.OwnerID == nil && len(members) == 0 {
		rbacRole = "owner"
	}
	member, err := s.upsertMemberForOrg(ctx, orgID, userID, RoleAdmin, rbacRole)
	if err != nil {
		return nil, err
	}
	if rbacRole == "owner" {
		if err := s.store.SetOrganizationOwner(ctx, orgID, userID); err != nil {
			return nil, err
		}
	}
	return member, nil
}

func (s *Service) SetOrganizationOwner(ctx context.Context, orgID uint, email string, actingUserID uint) (*Member, error) {
	email = strings.TrimSpace(email)
	if email == "" {
		return nil, platformerrors.NewError(ctx, platformerrors.LayerDomain, platformerrors.ErrorTypeValidation,
			"email is required", nil, "7d2e1b93-0c48-4a56-b71f-9e3a5c84d260")
	}
	org, err := s.requireOrg(ctx, orgID)
	if err != nil {
		return nil, err
	}
	userID, found, err := s.store.GetUserIDByEmail(ctx, email)
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, platformerrors.NewError(ctx, platformerrors.LayerDomain, platformerrors.ErrorTypeNotFound,
			"no user found with that email", nil, "9a5c3f18-6b27-4d09-8e14-2f7b0a6c9d35")
	}
	if err := refuseSelfAppointment(ctx, actingUserID, userID); err != nil {
		return nil, err
	}
	if org.OwnerID != nil && *org.OwnerID == userID {
		return s.upsertMemberForOrg(ctx, orgID, userID, RoleAdmin, "owner")
	}
	if existing, err := s.store.GetMembership(ctx, orgID, userID); err != nil {
		return nil, err
	} else if existing != nil && existing.DisabledAt != nil {
		return nil, platformerrors.NewError(ctx, platformerrors.LayerDomain, platformerrors.ErrorTypeConflict,
			"this member is disabled in the organization; re-enable them before making them the owner",
			nil, "c4a1e7d2-5b39-4f08-9e63-1d7b2a8c0f45")
	}

	if org.OwnerID == nil || s.ownership == nil {
		member, err := s.upsertMemberForOrg(ctx, orgID, userID, RoleAdmin, "owner")
		if err != nil {
			return nil, err
		}
		if err := s.store.SetOrganizationOwner(ctx, orgID, userID); err != nil {
			return nil, err
		}
		if org.OwnerID != nil {
			if err := s.mirrorRole(ctx, orgID, *org.OwnerID, string(RoleAdmin)); err != nil {
				log.Error().Err(err).Uint("org_id", orgID).Uint("previous_owner", *org.OwnerID).Uint("new_owner", userID).
					Msg("[organization-service] owner_id was updated but demoting the previous owner failed; the organization has two owners until this is re-run")
				return nil, err
			}
		}
		return member, nil
	}

	existing, err := s.store.GetMembership(ctx, orgID, userID)
	if err != nil {
		return nil, err
	}
	var member *Member
	if existing == nil {
		if member, err = s.upsertMemberRoster(ctx, orgID, userID, RoleAdmin); err != nil {
			return nil, err
		}
	}
	previousOwner := *org.OwnerID
	if err := s.ownership.TransferOrgOwnership(ctx, orgID, previousOwner, userID, actingUserID); err != nil {
		if existing == nil {
			if rbErr := s.store.RemoveOrganizationMember(ctx, orgID, userID); rbErr != nil {
				log.Error().Err(rbErr).Uint("org_id", orgID).Uint("user_id", userID).
					Msg("[organization-service] failed to roll back roster row after a failed ownership transfer")
			}
		}
		return nil, err
	}
	err = nil
	if existing != nil {
		member, err = s.upsertMemberRoster(ctx, orgID, userID, RoleAdmin)
	}
	if err == nil {
		err = s.store.SetOrganizationOwner(ctx, orgID, userID)
	}
	if err != nil {
		log.Error().Err(err).Uint("org_id", orgID).Uint("new_owner", userID).Uint("previous_owner", previousOwner).
			Msg("[organization-service] owner_id write failed after the auth-side transfer; rolling the transfer back")
		if rbErr := s.ownership.TransferOrgOwnership(ctx, orgID, userID, previousOwner, actingUserID); rbErr != nil {
			log.Error().Err(rbErr).Uint("org_id", orgID).Uint("auth_owner", userID).Uint("core_owner_id", previousOwner).
				Msg("[organization-service] OWNERSHIP SPLIT: the auth-side rollback also failed — auth and core disagree on this organization's owner; re-run POST /v1/admin/organizations/:id/owner to converge them")
		}
		return nil, err
	}
	return member, nil
}

func refuseSelfAppointment(ctx context.Context, actingUserID, targetUserID uint) error {
	if actingUserID == 0 || actingUserID != targetUserID {
		return nil
	}
	return platformerrors.NewError(ctx, platformerrors.LayerDomain, platformerrors.ErrorTypeValidation,
		"you cannot appoint yourself to an organization; appoint another user, or use impersonate-owner to act inside it",
		nil, "2e9f6c04-7b38-4a51-9d26-8c1f5b3a7e40")
}

func (s *Service) requireOrg(ctx context.Context, id uint) (*Organization, error) {
	org, err := s.store.GetOrganizationByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if org == nil {
		return nil, platformerrors.NewError(ctx, platformerrors.LayerDomain, platformerrors.ErrorTypeNotFound,
			"organization not found", nil, "a6b7c8d9-e0f1-4a2b-3c4d-5e6f70819203")
	}
	return org, nil
}
