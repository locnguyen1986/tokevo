package team

import (
	"context"
	"strings"

	"github.com/google/uuid"
	"github.com/rs/zerolog/log"

	"tokevo/contract"
)

type Service struct {
	store       Store
	mirror      RBACMirror
	transferrer OwnershipTransferrer
	orgMembers  OrgMembershipReader
}

func NewService(store Store, mirror RBACMirror) *Service {
	return &Service{store: store, mirror: mirror}
}

func (s *Service) SetOrgMembershipReader(r OrgMembershipReader) {
	if s == nil {
		return
	}
	s.orgMembers = r
}

func (s *Service) SetOwnershipTransferrer(t OwnershipTransferrer) {
	if s == nil {
		return
	}
	s.transferrer = t
}

func NewPublicID(prefix string) string {
	return prefix + strings.ReplaceAll(uuid.New().String(), "-", "")[:16]
}

func (s *Service) Membership(ctx context.Context, teamID, userID uint) (*Member, error) {
	return s.store.GetTeamMembership(ctx, teamID, userID)
}

func (s *Service) ListTeamsForUser(ctx context.Context, organizationID, userID uint) ([]UserTeam, error) {
	return s.store.ListTeamsForUser(ctx, organizationID, userID)
}

func (s *Service) ListTeams(ctx context.Context, organizationID uint, includeArchived bool) ([]Team, error) {
	if organizationID == 0 {
		return nil, validationError(ctx, "organization is required", "433db56e-b976-46d1-bf8e-41aaac6f2f9d")
	}
	return s.store.ListTeams(ctx, organizationID, includeArchived)
}

func (s *Service) MemberCounts(ctx context.Context, organizationID uint, teams []Team) (map[uint]int, error) {
	ids := make([]uint, 0, len(teams))
	for _, t := range teams {
		if t.OrganizationID == organizationID {
			ids = append(ids, t.ID)
		}
	}
	if len(ids) == 0 {
		return map[uint]int{}, nil
	}
	return s.store.CountMembersByTeam(ctx, ids)
}

func (s *Service) GetTeam(ctx context.Context, organizationID, teamID uint) (*Team, error) {
	t, err := s.store.GetTeamByID(ctx, teamID)
	if err != nil {
		return nil, err
	}
	if t == nil || t.OrganizationID != organizationID {
		return nil, notFoundError(ctx, "team not found", "d34463aa-ee8c-42be-8bf6-bfad1c5545d4")
	}
	return t, nil
}

func (s *Service) CreateTeam(ctx context.Context, organizationID, ownerUserID uint, name, description string) (*Team, error) {
	return s.CreateTeamWithStructure(ctx, organizationID, ownerUserID, CreateTeamInput{Name: name, Description: description})
}

func (s *Service) createTeam(ctx context.Context, organizationID, ownerUserID uint, name, description string, decorate func(*Team)) (*Team, error) {
	if organizationID == 0 {
		return nil, validationError(ctx, "organization is required", "095d3bc4-1642-47f2-bdd4-8e9ae3abf778")
	}
	if ownerUserID == 0 {
		return nil, validationError(ctx, "team owner is required", "2d0de31f-c054-4b10-bbbb-916f560ba8e1")
	}
	slug, err := ValidateName(ctx, name)
	if err != nil {
		return nil, err
	}
	description, err = ValidateDescription(ctx, description)
	if err != nil {
		return nil, err
	}

	owner := ownerUserID
	t := &Team{
		PublicID:       NewPublicID(PublicIDPrefix),
		OrganizationID: organizationID,
		Name:           strings.TrimSpace(name),
		Slug:           slug,
		Description:    description,
		OwnerID:        &owner,
		CreatedBy:      &owner,
		AncestorIDs:    []uint{},
	}
	if decorate != nil {
		decorate(t)
	}
	if err := s.store.CreateTeam(ctx, t); err != nil {
		return nil, err
	}

	if err := s.mirror.MirrorTeamOwner(ctx, t.ID, ownerUserID, organizationID); err != nil {
		s.archiveFailedCreate(ctx, t.ID, "owner-grant")
		return nil, err
	}

	if err := s.store.UpsertTeamMember(ctx, &Member{
		PublicID: NewPublicID(MemberPublicIDPrefix),
		TeamID:   t.ID,
		UserID:   ownerUserID,
		Role:     RoleOwner,
	}); err != nil {
		s.archiveFailedCreate(ctx, t.ID, "owner-roster")
		return nil, err
	}
	return t, nil
}

func (s *Service) archiveFailedCreate(ctx context.Context, teamID uint, stage string) {
	if err := s.store.SetTeamArchived(ctx, teamID, true); err != nil {
		log.Error().Err(err).Uint("team_id", teamID).Str("stage", stage).
			Msg("[team-service] failed to archive team after a failed create")
	}
}

func (s *Service) UpdateTeam(ctx context.Context, organizationID, teamID uint, name, description *string, kindID *uint) (*Team, error) {
	t, err := s.GetTeam(ctx, organizationID, teamID)
	if err != nil {
		return nil, err
	}
	if name != nil {
		slug, err := ValidateName(ctx, *name)
		if err != nil {
			return nil, err
		}
		t.Name = strings.TrimSpace(*name)
		t.Slug = slug
	}
	if description != nil {
		desc, err := ValidateDescription(ctx, *description)
		if err != nil {
			return nil, err
		}
		t.Description = desc
	}
	kind := t.KindID
	if kindID != nil {
		if *kindID == 0 {
			return nil, validationError(ctx, "kind is required", "a3b4c5d6-e7f8-4a9b-8c0d-1e2f3a4b5c15")
		}
		k, err := s.resolveKind(ctx, organizationID, *kindID, "")
		if err != nil {
			return nil, err
		}
		kind = k.ID
	}
	if name != nil || description != nil {
		if err := s.store.UpdateTeam(ctx, t); err != nil {
			return nil, err
		}
	}
	if kind != t.KindID {
		if err := s.store.SetTeamKind(ctx, t.ID, kind); err != nil {
			return nil, err
		}
		t.KindID = kind
	}
	return t, nil
}

func (s *Service) DeleteTeam(ctx context.Context, organizationID, teamID uint) error {
	t, err := s.GetTeam(ctx, organizationID, teamID)
	if err != nil {
		return err
	}
	if err := s.refuseIfChildren(ctx, organizationID, t.ID, "delete", true); err != nil {
		return err
	}
	if err := s.mirror.PurgeScope(ctx, "team", t.ID); err != nil {
		return err
	}
	return s.store.DeleteTeam(ctx, t.ID)
}

func (s *Service) ListMembers(ctx context.Context, organizationID, teamID uint) ([]MemberView, error) {
	t, err := s.GetTeam(ctx, organizationID, teamID)
	if err != nil {
		return nil, err
	}
	return s.store.ListTeamMembers(ctx, t.ID)
}

func (s *Service) UpsertMember(ctx context.Context, organizationID, teamID, userID uint, role Role) (*Member, error) {
	t, err := s.GetTeam(ctx, organizationID, teamID)
	if err != nil {
		return nil, err
	}
	if userID == 0 {
		return nil, validationError(ctx, "user is required", "c5332428-59ae-45db-ab0d-08b68f9756ae")
	}
	if !role.IsAssignable() {
		return nil, validationError(ctx,
			"role must be one of admin, member", "00af7c9b-337c-428a-ad5b-649af5a0be76")
	}
	if t.OwnerID != nil && *t.OwnerID == userID {
		return nil, validationError(ctx,
			"the team owner's role cannot be changed here; transfer ownership instead",
			"e98044c9-97ff-470d-b4e1-267acba9499c")
	}

	existing, err := s.store.GetTeamMembership(ctx, t.ID, userID)
	if err != nil {
		return nil, err
	}
	m := &Member{
		TeamID: t.ID,
		UserID: userID,
		Role:   role,
	}
	if existing != nil {
		m.ID = existing.ID
		m.PublicID = existing.PublicID
		m.JoinedAt = existing.JoinedAt
	} else {
		m.PublicID = NewPublicID(MemberPublicIDPrefix)
	}

	if err := s.mirror.MirrorTeamRole(ctx, t.ID, userID, organizationID, string(role)); err != nil {
		return nil, err
	}
	if err := s.store.UpsertTeamMember(ctx, m); err != nil {
		return nil, err
	}
	return m, nil
}

func (s *Service) RemoveMember(ctx context.Context, organizationID, teamID, userID uint) error {
	t, err := s.GetTeam(ctx, organizationID, teamID)
	if err != nil {
		return err
	}
	if t.OwnerID != nil && *t.OwnerID == userID {
		return validationError(ctx,
			"the team owner cannot be removed; transfer ownership or delete the team",
			"91e1a24b-00b5-4307-ba8f-89b7c752a460")
	}
	if err := s.mirror.MirrorTeamMemberRemoval(ctx, t.ID, userID); err != nil {
		return err
	}
	return s.store.RemoveTeamMember(ctx, t.ID, userID)
}

func (s *Service) RemoveUserFromAllTeams(ctx context.Context, organizationID, userID uint) error {
	if organizationID == 0 || userID == 0 {
		return nil
	}
	teams, err := s.store.ListTeams(ctx, organizationID, true)
	if err != nil {
		return err
	}

	var ownerOf []string
	for i := range teams {
		t := teams[i]
		if t.OwnerID != nil && *t.OwnerID == userID {
			name := t.Name
			if t.IsArchived() {
				name += " (archived)"
			}
			ownerOf = append(ownerOf, name)
		}
	}
	if len(ownerOf) > 0 {
		return validationError(ctx,
			"this member still owns "+strings.Join(ownerOf, ", ")+
				" — transfer or delete those teams before removing them from the organization",
			"6ccf2e95-5e99-4178-8d74-9f03c43e0f33")
	}

	for i := range teams {
		t := teams[i]
		membership, err := s.store.GetTeamMembership(ctx, t.ID, userID)
		if err != nil {
			return err
		}
		if membership == nil {
			continue
		}
		if err := s.mirror.MirrorTeamMemberRemoval(ctx, t.ID, userID); err != nil {
			return err
		}
		if err := s.store.RemoveTeamMember(ctx, t.ID, userID); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) TransferOwnership(ctx context.Context, organizationID, teamID, newOwnerUserID uint) (*Team, error) {
	t, err := s.GetTeam(ctx, organizationID, teamID)
	if err != nil {
		return nil, err
	}
	if newOwnerUserID == 0 {
		return nil, validationError(ctx, "new owner is required", "ecd06d2e-a0a3-4795-bed8-7d37fe043d7e")
	}
	if t.OwnerID != nil && *t.OwnerID == newOwnerUserID {
		return t, nil
	}
	membership, err := s.store.GetTeamMembership(ctx, t.ID, newOwnerUserID)
	if err != nil {
		return nil, err
	}
	if membership == nil {
		return nil, validationError(ctx,
			"the new owner must already be a member of the team",
			"07169df0-d5a6-4f8b-91f2-04d280ecc038")
	}
	if s.orgMembers != nil {
		inOrg, err := s.orgMembers.IsOrgMember(ctx, organizationID, newOwnerUserID)
		if err != nil {
			return nil, err
		}
		if !inOrg {
			return nil, validationError(ctx,
				"the new owner must still be a member of this organization",
				"31cf379b-bae9-4815-9d32-566788078399")
		}
	}

	if s.transferrer == nil {
		return nil, validationError(ctx,
			"team ownership transfer is unavailable in this deployment",
			"2fe8a84a-a64d-4327-8f55-7e3cf71deaa9")
	}
	var previousOwner uint
	if t.OwnerID != nil {
		previousOwner = *t.OwnerID
	}
	actor := uint(0)
	if ar, ok := contract.AuthorizedRequestFromRequestContext(ctx); ok && ar.Principal.ID > 0 {
		actor = uint(ar.Principal.ID)
	}
	if err := s.transferrer.TransferTeamOwnership(ctx, t.OrganizationID, t.ID, previousOwner, newOwnerUserID, actor); err != nil {
		return nil, err
	}
	if err := s.store.SetTeamOwner(ctx, t.ID, newOwnerUserID); err != nil {
		return nil, err
	}
	if err := s.store.UpsertTeamMember(ctx, &Member{
		ID:       membership.ID,
		PublicID: membership.PublicID,
		TeamID:   t.ID,
		UserID:   newOwnerUserID,
		JoinedAt: membership.JoinedAt,
		Role:     RoleOwner,
	}); err != nil {
		return nil, err
	}

	if previousOwner != 0 && previousOwner != newOwnerUserID {
		if prev, err := s.store.GetTeamMembership(ctx, t.ID, previousOwner); err == nil && prev != nil {
			prev.Role = RoleAdmin
			if err := s.store.UpsertTeamMember(ctx, prev); err != nil {
				log.Error().Err(err).Uint("team_id", t.ID).Uint("user_id", previousOwner).
					Msg("[team-service] failed to record previous owner's demotion")
			}
		}
	}

	owner := newOwnerUserID
	t.OwnerID = &owner
	return t, nil
}
