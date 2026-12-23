package application

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"tokevo/contract/utils/idgen"

	"tokevo/auth/internal/domain/invite"
)

type InviteRepository interface {
	CreateInvite(ctx context.Context, in invite.Invite) (invite.Invite, error)
	FindInviteByID(ctx context.Context, id string) (invite.Invite, error)
	FindInviteByToken(ctx context.Context, token string) (invite.Invite, error)
	ListInvites(ctx context.Context, status invite.Status) ([]invite.Invite, error)
	ApproveInvite(ctx context.Context, id, token string, expiresAt time.Time, reviewerID int64, notes string) (invite.Invite, error)
	RejectInvite(ctx context.Context, id string, reviewerID int64, notes string) (invite.Invite, error)
	MarkInviteUsed(ctx context.Context, token string) (invite.Invite, error)
	SoftDeleteInvite(ctx context.Context, id string) error
	CountPendingInvites(ctx context.Context) (int64, error)
	HasApprovedInvite(ctx context.Context, email string) (bool, error)
	EnsureApprovedInvite(ctx context.Context, id, email string, reviewerID int64) (invite.Invite, error)
}

type InviteService struct {
	repo        InviteRepository
	now         func() time.Time
	emailSender invite.EmailSender
}

func (s *InviteService) SetEmailSender(sender invite.EmailSender) { s.emailSender = sender }

func NewInviteService(repo InviteRepository) *InviteService {
	return &InviteService{repo: repo, now: time.Now}
}

func (s *InviteService) CreateRequest(ctx context.Context, in invite.CreateRequestInput) (invite.Invite, error) {
	if s == nil || s.repo == nil {
		return invite.Invite{}, errors.New("invite service is not initialized")
	}
	if err := in.Validate(); err != nil {
		return invite.Invite{}, err
	}
	id, err := idgen.GenerateSecureID("inv", 18)
	if err != nil {
		return invite.Invite{}, fmt.Errorf("generate invite id: %w", err)
	}
	row := invite.Invite{ID: id, Email: in.Email, Notes: in.Notes, Status: invite.StatusPending}
	return s.repo.CreateInvite(ctx, row)
}

func (s *InviteService) ValidateToken(ctx context.Context, token string) (invite.Invite, error) {
	if s == nil || s.repo == nil {
		return invite.Invite{}, errors.New("invite service is not initialized")
	}
	row, err := s.repo.FindInviteByToken(ctx, token)
	if err != nil {
		return invite.Invite{}, err
	}
	if row.Status == invite.StatusUsed {
		return row, invite.ErrAlreadyUsed
	}
	if row.ExpiresAt != nil && s.now().After(*row.ExpiresAt) {
		return row, invite.ErrExpired
	}
	if row.Status != invite.StatusApproved {
		return row, invite.ErrInvalidToken
	}
	return row, nil
}

func (s *InviteService) Approve(ctx context.Context, id string, reviewerID int64, in invite.ApproveInput) (invite.Invite, error) {
	if s == nil || s.repo == nil {
		return invite.Invite{}, errors.New("invite service is not initialized")
	}
	expiresAt := s.now().Add(invite.DefaultExpiry)
	if in.ExpiresAt != nil && !in.ExpiresAt.IsZero() {
		expiresAt = in.ExpiresAt.UTC()
	}
	token, err := idgen.GenerateSecureID("invtok", 32)
	if err != nil {
		return invite.Invite{}, fmt.Errorf("generate invite token: %w", err)
	}
	return s.repo.ApproveInvite(ctx, id, token, expiresAt, reviewerID, in.Notes)
}

func (s *InviteService) EnsureApproved(ctx context.Context, email string, reviewerID int64) (invite.Invite, error) {
	if s == nil || s.repo == nil {
		return invite.Invite{}, errors.New("invite service is not initialized")
	}
	em, err := invite.NormalizeEmail(email)
	if err != nil {
		return invite.Invite{}, err
	}
	id, err := idgen.GenerateSecureID("inv", 18)
	if err != nil {
		return invite.Invite{}, fmt.Errorf("generate invite id: %w", err)
	}
	return s.repo.EnsureApprovedInvite(ctx, id, em, reviewerID)
}

func (s *InviteService) Reject(ctx context.Context, id string, reviewerID int64, in invite.RejectInput) (invite.Invite, error) {
	if s == nil || s.repo == nil {
		return invite.Invite{}, errors.New("invite service is not initialized")
	}
	return s.repo.RejectInvite(ctx, id, reviewerID, in.Notes)
}

func (s *InviteService) List(ctx context.Context, status invite.Status) ([]invite.Invite, error) {
	if s == nil || s.repo == nil {
		return nil, errors.New("invite service is not initialized")
	}
	if status != "" && !status.IsValid() {
		return nil, invite.ErrInvalidStatus
	}
	return s.repo.ListInvites(ctx, status)
}

func (s *InviteService) GetByID(ctx context.Context, id string) (invite.Invite, error) {
	if s == nil || s.repo == nil {
		return invite.Invite{}, errors.New("invite service is not initialized")
	}
	return s.repo.FindInviteByID(ctx, id)
}

func (s *InviteService) Delete(ctx context.Context, id string) error {
	if s == nil || s.repo == nil {
		return errors.New("invite service is not initialized")
	}
	return s.repo.SoftDeleteInvite(ctx, id)
}

func (s *InviteService) CountPending(ctx context.Context) (int64, error) {
	if s == nil || s.repo == nil {
		return 0, errors.New("invite service is not initialized")
	}
	return s.repo.CountPendingInvites(ctx)
}

func (s *InviteService) HasApprovedInvite(ctx context.Context, email string) (bool, error) {
	if s == nil || s.repo == nil {
		return false, errors.New("invite service is not initialized")
	}
	return s.repo.HasApprovedInvite(ctx, email)
}

func (s *InviteService) MarkUsed(ctx context.Context, token string) (invite.Invite, error) {
	if s == nil || s.repo == nil {
		return invite.Invite{}, errors.New("invite service is not initialized")
	}
	return s.repo.MarkInviteUsed(ctx, token)
}

type OrgInviteRepository interface {
	CreateOrgInvite(ctx context.Context, in invite.Invite) (invite.Invite, error)
	ListOrgInvites(ctx context.Context, orgID int64) ([]invite.Invite, error)
	FindOrgInviteByToken(ctx context.Context, token string) (invite.Invite, error)
	RevokeOrgInvite(ctx context.Context, orgID int64, id string) error
	MarkOrgInviteAccepted(ctx context.Context, token string, acceptedBy int64) (invite.Invite, error)
	FindOrgInviteByID(ctx context.Context, orgID int64, id string) (invite.Invite, error)
	UpdateOrgInviteTeams(ctx context.Context, orgID int64, id string, ids []int64) (invite.Invite, error)
	ClaimOrgInviteDelivery(ctx context.Context, orgID int64, id string) (invite.Invite, bool, error)
	RecordOrgInviteDelivery(ctx context.Context, orgID int64, id string, attempt int, delivered bool) (invite.Invite, error)
	CompleteOrgInviteAcceptance(ctx context.Context, token string, userID int64) error
}

func (s *InviteService) orgRepo() OrgInviteRepository {
	if s == nil || s.repo == nil {
		return nil
	}
	repo, ok := s.repo.(OrgInviteRepository)
	if !ok {
		return nil
	}
	return repo
}

func (s *InviteService) CreateOrgInvite(ctx context.Context, in invite.CreateOrgInviteInput) (invite.Invite, error) {
	repo := s.orgRepo()
	if repo == nil {
		return invite.Invite{}, errors.New("invite service is not initialized")
	}
	if err := in.Validate(); err != nil {
		return invite.Invite{}, err
	}
	id, err := idgen.GenerateSecureID("inv", 18)
	if err != nil {
		return invite.Invite{}, fmt.Errorf("generate invite id: %w", err)
	}
	token, err := idgen.GenerateSecureID("invtok", 32)
	if err != nil {
		return invite.Invite{}, fmt.Errorf("generate invite token: %w", err)
	}
	expiresAt := s.now().Add(invite.DefaultExpiry)
	if in.ExpiresAt != nil && !in.ExpiresAt.IsZero() {
		expiresAt = *in.ExpiresAt
	}
	orgID := in.OrganizationID
	row := invite.Invite{
		ID:               id,
		Email:            in.Email,
		Status:           invite.StatusApproved,
		InviteToken:      token,
		ExpiresAt:        &expiresAt,
		OrganizationID:   &orgID,
		RoleName:         in.Role,
		OrganizationName: in.OrganizationName,
		TeamIDs:          append([]int64{}, in.TeamIDs...),
		DeliveryStatus:   "not_configured",
	}
	if in.InvitedBy > 0 {
		inviter := in.InvitedBy
		row.InvitedByUserID = &inviter
	}
	created, err := repo.CreateOrgInvite(ctx, row)
	if err != nil || s.emailSender == nil {
		return created, err
	}
	delivered, deliveryErr := s.DeliverOrgInvite(ctx, orgID, created.ID)
	if deliveryErr != nil {
		created.DeliveryStatus = "pending"
		created.DeliveryError = "Invitation created; delivery status is unavailable. Refresh invitations or share this link."
		return created, nil
	}
	return delivered, nil
}

func (s *InviteService) DeliverOrgInvite(ctx context.Context, orgID int64, id string) (invite.Invite, error) {
	repo := s.orgRepo()
	if repo == nil {
		return invite.Invite{}, errors.New("invite service is not initialized")
	}
	row, err := repo.FindOrgInviteByID(ctx, orgID, id)
	if err != nil {
		return row, err
	}
	if row.UsedAt != nil {
		return row, invite.ErrAlreadyUsed
	}
	if row.ExpiresAt != nil && !s.now().Before(*row.ExpiresAt) {
		return row, invite.ErrExpired
	}
	if row.Status != invite.StatusApproved {
		return row, invite.ErrInvalidToken
	}
	if s.emailSender == nil || row.DeliveryStatus == "delivered" {
		return row, nil
	}
	row, claimed, err := repo.ClaimOrgInviteDelivery(ctx, orgID, id)
	if err != nil || !claimed {
		return row, err
	}
	deliveryCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	sendErr := s.emailSender.SendInvitation(deliveryCtx, row)
	cancel()
	recordCtx, recordCancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	defer recordCancel()
	return repo.RecordOrgInviteDelivery(recordCtx, orgID, id, row.DeliveryAttempts, sendErr == nil)
}

func (s *InviteService) UpdateOrgInviteTeams(ctx context.Context, orgID int64, id string, ids []int64) (invite.Invite, error) {
	repo := s.orgRepo()
	if repo == nil {
		return invite.Invite{}, errors.New("invite service is not initialized")
	}
	if err := invite.ValidateTeamIDs(ids); err != nil {
		return invite.Invite{}, err
	}
	row, err := repo.FindOrgInviteByID(ctx, orgID, id)
	if err != nil {
		return row, err
	}
	if row.UsedAt != nil {
		return row, invite.ErrAlreadyUsed
	}
	if row.ExpiresAt != nil && !s.now().Before(*row.ExpiresAt) {
		return row, invite.ErrExpired
	}
	return repo.UpdateOrgInviteTeams(ctx, orgID, id, ids)
}

func (s *InviteService) CompleteOrgInviteAcceptance(ctx context.Context, token string, userID int64) error {
	repo := s.orgRepo()
	if repo == nil {
		return errors.New("invite service is not initialized")
	}
	if userID <= 0 {
		return invite.ErrWrongRecipient
	}
	return repo.CompleteOrgInviteAcceptance(ctx, token, userID)
}

func (s *InviteService) ListOrgInvites(ctx context.Context, orgID int64) ([]invite.Invite, error) {
	repo := s.orgRepo()
	if repo == nil {
		return nil, errors.New("invite service is not initialized")
	}
	return repo.ListOrgInvites(ctx, orgID)
}

func (s *InviteService) RevokeOrgInvite(ctx context.Context, orgID int64, id string) error {
	repo := s.orgRepo()
	if repo == nil {
		return errors.New("invite service is not initialized")
	}
	return repo.RevokeOrgInvite(ctx, orgID, id)
}

func (s *InviteService) InspectOrgInviteToken(ctx context.Context, token string) (invite.Invite, error) {
	repo := s.orgRepo()
	if repo == nil {
		return invite.Invite{}, errors.New("invite service is not initialized")
	}
	row, err := repo.FindOrgInviteByToken(ctx, token)
	if err != nil {
		return invite.Invite{}, err
	}
	if !row.IsOrganizationInvite() {
		return row, invite.ErrNotOrgInvite
	}
	if row.UsedAt != nil || row.Status == invite.StatusUsed {
		return row, nil
	}
	if row.ExpiresAt != nil && s.now().After(*row.ExpiresAt) {
		return row, invite.ErrExpired
	}
	if row.Status != invite.StatusApproved {
		return row, invite.ErrInvalidToken
	}
	return row, nil
}

func (s *InviteService) AcceptOrgInvite(ctx context.Context, token, acceptorEmail string, acceptorID int64) (invite.Invite, error) {
	repo := s.orgRepo()
	if repo == nil {
		return invite.Invite{}, errors.New("invite service is not initialized")
	}
	row, err := s.InspectOrgInviteToken(ctx, token)
	if err != nil {
		return row, err
	}
	normalized, err := invite.NormalizeEmail(acceptorEmail)
	if err != nil {
		return row, invite.ErrWrongRecipient
	}
	if !strings.EqualFold(normalized, row.Email) {
		return row, invite.ErrWrongRecipient
	}
	if acceptorID <= 0 {
		return row, invite.ErrWrongRecipient
	}
	if row.UsedAt != nil || row.Status == invite.StatusUsed {
		if row.AcceptedByUserID == nil || *row.AcceptedByUserID != acceptorID {
			return row, invite.ErrAlreadyUsed
		}
		return row, nil
	}
	return repo.MarkOrgInviteAccepted(ctx, token, acceptorID)
}
