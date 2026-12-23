package organization

import (
	"context"
	"errors"
	"time"

	"github.com/rs/zerolog/log"

	"tokevo/contract/utils/platformerrors"
)

const (
	MemberMutationOwnerRequired = "owner_required"
	MemberMutationSelf          = "self_member_mutation"
	MemberMutationAdminRequired = "org_admin_required"
)

type MemberMutationDenied struct {
	Code    string
	Message string
}

func (e *MemberMutationDenied) Error() string { return e.Code + ": " + e.Message }

func IsMemberMutationDenied(err error) (*MemberMutationDenied, bool) {
	var denied *MemberMutationDenied
	if errors.As(err, &denied) {
		return denied, true
	}
	return nil, false
}

type MemberActor struct {
	UserID   uint
	IsOwner  bool
	Role     Role
	Disabled bool
}

type MemberTarget struct {
	UserID  uint
	Role    Role
	IsOwner bool
}

func ownerRowMessage(newRole Role) string {
	if newRole != "" {
		return "the organization owner's role cannot be changed here; transfer ownership instead"
	}
	return "the organization owner cannot be removed or disabled; transfer ownership first"
}

func authorizeMemberMutation(ctx context.Context, caller MemberActor, target MemberTarget, newRole Role) error {
	if target.IsOwner {
		return platformerrors.NewError(ctx,
			platformerrors.LayerDomain,
			platformerrors.ErrorTypeValidation,
			ownerRowMessage(newRole),
			nil,
			"8d3f5a27-6b19-4c40-9e28-5a7f1b3c6d92")
	}
	if caller.UserID != 0 && caller.UserID == target.UserID {
		return &MemberMutationDenied{Code: MemberMutationSelf,
			Message: "you cannot change, disable or remove your own membership here"}
	}
	if !caller.IsOwner && (caller.Disabled || !caller.Role.AtLeastAdmin()) {
		return &MemberMutationDenied{Code: MemberMutationAdminRequired,
			Message: "only the organization owner or an admin can manage members"}
	}
	if (target.Role.AtLeastAdmin() || newRole.AtLeastAdmin()) && !caller.IsOwner {
		return &MemberMutationDenied{Code: MemberMutationOwnerRequired,
			Message: "only the organization owner can change an admin or make someone an admin"}
	}
	return nil
}

type MemberMutationRows struct {
	OwnerID uint
	Caller  *Member
	Target  *Member
}

type MemberChange struct {
	Member  *Member
	Pending bool
}

type FactOutcome struct {
	State  string
	Code   string
	Detail string
}

const (
	FactApplied  = "applied"
	FactPending  = "pending"
	FactRejected = "rejected"
)

type MemberSync interface {
	RecordMemberRole(ctx context.Context, orgID, userID uint, role string) (uint, error)
	RecordMemberState(ctx context.Context, orgID, userID uint, disabled bool) (uint, error)
	RecordMemberRemoval(ctx context.Context, orgID, userID uint) (uint, error)
	AwaitApplied(ctx context.Context, factID uint) (FactOutcome, error)
	MemberSyncStates(ctx context.Context, orgID uint, userIDs []uint) (map[uint]string, error)
	LatestMemberStateFact(ctx context.Context, orgID, userID uint, disabled bool) (uint, error)
}

type MemberSyncRefused struct {
	Code   string
	Detail string
}

func (e *MemberSyncRefused) Error() string {
	return "auth refused the membership change: " + e.Code + " " + e.Detail
}

func IsMemberSyncRefused(err error) (*MemberSyncRefused, bool) {
	var refused *MemberSyncRefused
	if errors.As(err, &refused) {
		return refused, true
	}
	return nil, false
}

func (s *Service) SetMemberSync(sync MemberSync, uow UnitOfWork) {
	if s == nil || sync == nil || uow == nil {
		return
	}
	s.memberSync = sync
	s.memberUOW = uow
}

func (s *Service) withinMemberTx(ctx context.Context, fn func(ctx context.Context) error) error {
	if s.memberUOW == nil {
		return fn(ctx)
	}
	return s.memberUOW.Within(ctx, fn)
}

type memberWrite func(ctx context.Context, orgID uint, target *Member) (uint, error)

func (s *Service) mutateMember(ctx context.Context, orgID, callerID, userID uint, newRole Role, write memberWrite) (*Organization, uint, error) {
	if userID == 0 {
		return nil, 0, platformerrors.NewError(ctx, platformerrors.LayerDomain, platformerrors.ErrorTypeValidation,
			"user_id is required", nil, "0b6f2d84-3e51-4a7c-9d10-6c2e8f4a1b37")
	}
	org, err := s.resolveOrgOrDefault(ctx, orgID)
	if err != nil {
		return nil, 0, err
	}
	var factID uint
	err = s.withinMemberTx(ctx, func(ctx context.Context) error {
		rows, err := s.store.LockMemberMutation(ctx, org.ID, callerID, userID)
		if err != nil {
			return err
		}
		target := MemberTarget{UserID: userID, IsOwner: rows.OwnerID != 0 && rows.OwnerID == userID}
		if rows.Target != nil {
			target.Role = rows.Target.Role
		}
		caller := MemberActor{UserID: callerID, IsOwner: rows.OwnerID != 0 && callerID == rows.OwnerID}
		if !caller.IsOwner && rows.Caller != nil {
			caller.Role, caller.Disabled = rows.Caller.Role, rows.Caller.DisabledAt != nil
		}
		if err := authorizeMemberMutation(ctx, caller, target, newRole); err != nil {
			return err
		}
		if rows.Target == nil {
			return memberNotFound(ctx)
		}
		factID, err = write(ctx, org.ID, rows.Target)
		return err
	})
	if err != nil {
		return nil, 0, err
	}
	return org, factID, nil
}

func (s *Service) awaitFact(ctx context.Context, factID uint) (FactOutcome, error) {
	if factID == 0 || s.memberSync == nil {
		return FactOutcome{State: FactApplied}, nil
	}
	return s.memberSync.AwaitApplied(ctx, factID)
}

func memberNotFound(ctx context.Context) error {
	return platformerrors.NewError(ctx, platformerrors.LayerDomain, platformerrors.ErrorTypeNotFound,
		"organization member not found", nil, "5e2c7a91-4b08-4f63-a1d7-3c9e0b6f8d24")
}

func refusedByAuth(o FactOutcome) error {
	code := o.Code
	if code == "" {
		code = "auth_refused"
	}
	return &MemberSyncRefused{Code: code, Detail: o.Detail}
}

func (s *Service) ChangeMemberRoleAs(ctx context.Context, orgID, callerID, userID uint, role Role) (*MemberChange, error) {
	if !role.IsValid() {
		return nil, platformerrors.NewError(ctx, platformerrors.LayerDomain, platformerrors.ErrorTypeValidation,
			"invalid organization role", nil, "7a1e4c02-8b35-4d96-b2f1-0e9c5d3a6f48")
	}
	org, factID, err := s.mutateMember(ctx, orgID, callerID, userID, role,
		func(ctx context.Context, orgID uint, _ *Member) (uint, error) {
			member := &Member{
				PublicID:       NewPublicID(MemberPublicIDPrefix),
				OrganizationID: orgID,
				UserID:         userID,
				Role:           role,
				JoinedAt:       time.Now(),
			}
			if err := s.store.UpsertOrganizationMember(ctx, member); err != nil {
				return 0, err
			}
			return s.recordRole(ctx, orgID, userID, string(role))
		})
	if err != nil {
		return nil, err
	}
	return s.finishMemberChange(ctx, org.ID, userID, factID)
}

func (s *Service) RemoveMemberAs(ctx context.Context, orgID, callerID, userID uint) (pending bool, err error) {
	org, factID, err := s.mutateMember(ctx, orgID, callerID, userID, "",
		func(ctx context.Context, orgID uint, _ *Member) (uint, error) {
			if err := s.purgeTeamMemberships(ctx, orgID, userID); err != nil {
				return 0, err
			}
			if err := s.store.RemoveOrganizationMember(ctx, orgID, userID); err != nil {
				return 0, err
			}
			return s.recordRemoval(ctx, orgID, userID)
		})
	if err != nil {
		return false, err
	}
	_ = org
	out, err := s.awaitFact(ctx, factID)
	if err != nil {
		return false, err
	}
	switch out.State {
	case FactRejected:
		return false, refusedByAuth(out)
	case FactPending:
		return true, nil
	}
	return false, nil
}

func (s *Service) DisableMemberAs(ctx context.Context, orgID, callerID, userID uint) (*MemberChange, error) {
	return s.setMemberDisabledAs(ctx, orgID, callerID, userID, true)
}

func (s *Service) EnableMemberAs(ctx context.Context, orgID, callerID, userID uint) (*MemberChange, error) {
	return s.setMemberDisabledAs(ctx, orgID, callerID, userID, false)
}

func (s *Service) setMemberDisabledAs(ctx context.Context, orgID, callerID, userID uint, disabled bool) (*MemberChange, error) {
	var by *uint
	if callerID != 0 {
		id := callerID
		by = &id
	}
	at := time.Now().UTC().Truncate(time.Microsecond)
	org, factID, err := s.mutateMember(ctx, orgID, callerID, userID, "",
		func(ctx context.Context, orgID uint, _ *Member) (uint, error) {
			changed, err := s.store.SetMemberDisabled(ctx, orgID, userID, disabled, by, at)
			if err != nil {
				return 0, err
			}
			if !changed {
				if s.memberSync == nil {
					return 0, nil
				}
				return s.memberSync.LatestMemberStateFact(ctx, orgID, userID, disabled)
			}
			return s.recordState(ctx, orgID, userID, disabled)
		})
	if err != nil {
		return nil, err
	}
	out, err := s.awaitFact(ctx, factID)
	if err != nil {
		return nil, err
	}
	if out.State == FactRejected {
		if disabled {
			if _, uerr := s.store.UndoMemberDisable(ctx, org.ID, userID, at); uerr != nil {
				log.Error().Err(uerr).Uint("org_id", org.ID).Uint("user_id", userID).
					Msg("[organization-service] auth refused a member disable and the roster undo failed")
			}
		}
		return nil, refusedByAuth(out)
	}
	m, err := s.store.GetMembership(ctx, org.ID, userID)
	if err != nil {
		return nil, err
	}
	return &MemberChange{Member: m, Pending: out.State == FactPending}, nil
}

func (s *Service) finishMemberChange(ctx context.Context, orgID, userID, factID uint) (*MemberChange, error) {
	out, err := s.awaitFact(ctx, factID)
	if err != nil {
		return nil, err
	}
	if out.State == FactRejected {
		return nil, refusedByAuth(out)
	}
	m, err := s.store.GetMembership(ctx, orgID, userID)
	if err != nil {
		return nil, err
	}
	return &MemberChange{Member: m, Pending: out.State == FactPending}, nil
}

func (s *Service) recordRole(ctx context.Context, orgID, userID uint, role string) (uint, error) {
	if s.memberSync != nil {
		return s.memberSync.RecordMemberRole(ctx, orgID, userID, role)
	}
	return 0, s.mirrorRole(ctx, orgID, userID, role)
}

func (s *Service) recordState(ctx context.Context, orgID, userID uint, disabled bool) (uint, error) {
	if s.memberSync != nil {
		return s.memberSync.RecordMemberState(ctx, orgID, userID, disabled)
	}
	if s.rbacMirror == nil {
		return 0, nil
	}
	return 0, s.rbacMirror.MirrorOrgMemberState(ctx, orgID, userID, disabled)
}

func (s *Service) recordRemoval(ctx context.Context, orgID, userID uint) (uint, error) {
	if s.memberSync != nil {
		return s.memberSync.RecordMemberRemoval(ctx, orgID, userID)
	}
	return 0, s.mirrorRoleRemoval(ctx, orgID, userID)
}

func (s *Service) MemberSyncStatesForOrg(ctx context.Context, orgID uint, userIDs []uint) (map[uint]string, error) {
	if s == nil || s.memberSync == nil || len(userIDs) == 0 {
		return nil, nil
	}
	org, err := s.resolveOrgOrDefault(ctx, orgID)
	if err != nil {
		return nil, err
	}
	return s.memberSync.MemberSyncStates(ctx, org.ID, userIDs)
}

func (s *Service) ListMemberTeamsForOrg(ctx context.Context, orgID uint) (map[uint][]MemberTeam, error) {
	org, err := s.resolveOrgOrDefault(ctx, orgID)
	if err != nil {
		return nil, err
	}
	return s.store.ListMemberTeams(ctx, org.ID)
}

type MemberTeam struct {
	ID       uint
	PublicID string
	Name     string
	Path     string
}
