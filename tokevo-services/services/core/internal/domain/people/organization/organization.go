package organization

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/rs/zerolog/log"

	"tokevo/contract/utils/platformerrors"
)

const (
	PublicIDPrefix               = "org_"
	MemberPublicIDPrefix         = "om_"
	DefaultOrganizationSlug      = "tokevo"
	DefaultOrganizationName      = "Tokevo"
	RoleAdmin               Role = "admin"
	RoleBillingAdmin        Role = "billing_admin"
	RoleMember              Role = "member"
)

type Role string

func (r Role) IsValid() bool {
	return r == RoleAdmin || r == RoleBillingAdmin || r == RoleMember
}

func (r Role) AtLeastAdmin() bool {
	return r == RoleAdmin
}

func (r Role) IsAdmin() bool {
	return r == RoleAdmin
}

type Organization struct {
	ID                  uint
	PublicID            string
	Name                string
	Slug                string
	IsDefault           bool
	AllowedEmailDomains []string
	EnabledFeatures     map[string]bool
	InternalModel       string
	OwnerID             *uint
	IsPersonal          bool
	ArchivedAt          *time.Time
	CreatedAt           time.Time
	UpdatedAt           time.Time
}

func (o *Organization) IsArchived() bool { return o != nil && o.ArchivedAt != nil }

type OrganizationMembershipView struct {
	Organization Organization
	Role         Role
}

type Member struct {
	ID             uint
	PublicID       string
	OrganizationID uint
	UserID         uint
	Role           Role
	DisabledAt     *time.Time
	DisabledBy     *uint
	JoinedAt       time.Time
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

type Store interface {
	GetDefaultOrganization(ctx context.Context) (*Organization, error)
	ListOrganizations(ctx context.Context, includeArchived bool) ([]Organization, error)
	ListOrganizationsByEmailDomain(ctx context.Context, domain string) ([]Organization, error)
	GetOrganizationByID(ctx context.Context, id uint) (*Organization, error)
	GetOrganizationBySlug(ctx context.Context, slug string) (*Organization, error)
	GetOrganizationByPublicID(ctx context.Context, publicID string) (*Organization, error)
	CreateOrganization(ctx context.Context, org *Organization) error
	UpdateOrganizationName(ctx context.Context, id uint, name string) error
	SetOrganizationArchived(ctx context.Context, id uint, archived bool) error
	GetUserIDByEmail(ctx context.Context, email string) (uint, bool, error)
	ListAutoJoinDomains(ctx context.Context, organizationID uint) ([]string, error)
	SetAutoJoinDomains(ctx context.Context, organizationID uint, domains []string) ([]string, error)
	SetOrganizationInternalModel(ctx context.Context, organizationID uint, model string) error
	SetOrganizationOwner(ctx context.Context, organizationID, ownerUserID uint) error
	MergeOrganizationFeatures(ctx context.Context, organizationID uint, partial map[string]bool) error
	GetMembership(ctx context.Context, organizationID, userID uint) (*Member, error)
	ListOrganizationMembers(ctx context.Context, organizationID uint) ([]Member, error)
	ListOrganizationsForUser(ctx context.Context, userID uint) ([]OrganizationMembershipView, error)
	UpsertOrganizationMember(ctx context.Context, member *Member) error
	EnrollOrganizationMember(ctx context.Context, member *Member, email string, publish func(context.Context) error) (bool, error)
	RemoveOrganizationMember(ctx context.Context, organizationID, userID uint) error
	SetMemberDisabled(ctx context.Context, organizationID, userID uint, disabled bool, by *uint, at time.Time) (changed bool, err error)
	LockMemberMutation(ctx context.Context, organizationID, callerID, userID uint) (*MemberMutationRows, error)
	UndoMemberDisable(ctx context.Context, organizationID, userID uint, at time.Time) (bool, error)
	ListMemberTeams(ctx context.Context, organizationID uint) (map[uint][]MemberTeam, error)
	ListUsersByEmailDomains(ctx context.Context, domains []string) ([]UserEmail, error)
}

type UserEmail struct {
	UserID uint
	Email  string
}

type RBACMirror interface {
	MirrorOrgRole(ctx context.Context, orgID, userID uint, roleName string) error
	MirrorOrgRoleRemoval(ctx context.Context, orgID, userID uint) error
	MirrorOrgMemberState(ctx context.Context, orgID, userID uint, disabled bool) error
}

type TeamMembershipPurger interface {
	RemoveUserFromAllTeams(ctx context.Context, organizationID, userID uint) error
}

type OwnershipTransferrer interface {
	TransferOrgOwnership(ctx context.Context, orgID, fromUserID, toUserID, grantedBy uint) error
}

type OrgSync interface {
	SyncOrganization(ctx context.Context, org *Organization) error
}

type OrgLifecycle interface {
	OrgArchived(ctx context.Context, org *Organization, actor string) error
	OrgUnarchived(ctx context.Context, org *Organization, actor string) error
	OrgDeleted(ctx context.Context, org *Organization, actor string) error
	OrgMerged(ctx context.Context, from, into *Organization, actor string) error
}

type BillingLifecycleEmitter interface {
	OrgCreated(ctx context.Context, publicID, name, slug string, createdAt time.Time, createdBy string, isPersonal bool) error

	OrgRenamed(ctx context.Context, publicID, name, slug string) error

	OrgArchived(ctx context.Context, publicID string, archivedAt time.Time, actor string) error
	OrgUnarchived(ctx context.Context, publicID, actor string) error
}

type UnitOfWork interface {
	Within(ctx context.Context, fn func(ctx context.Context) error) error
}

type Service struct {
	store          Store
	rbacMirror     RBACMirror
	orgSync        OrgSync
	orgLifecycle   OrgLifecycle
	ownership      OwnershipTransferrer
	teamPurger     TeamMembershipPurger
	billingEmitter BillingLifecycleEmitter
	uow            UnitOfWork
	memberSync     MemberSync
	memberUOW      UnitOfWork
}

func NewService(store Store) *Service {
	return &Service{store: store}
}

func (s *Service) SetRBACMirror(m RBACMirror) {
	if s != nil {
		s.rbacMirror = m
	}
}

func (s *Service) SetTeamMembershipPurger(p TeamMembershipPurger) {
	if s != nil {
		s.teamPurger = p
	}
}

func (s *Service) SetOrgSync(o OrgSync) {
	if s != nil {
		s.orgSync = o
	}
}

func (s *Service) SetOrgLifecycle(l OrgLifecycle) {
	if s != nil {
		s.orgLifecycle = l
	}
}

func (s *Service) SetOwnershipTransferrer(t OwnershipTransferrer) {
	if s != nil {
		s.ownership = t
	}
}

func (s *Service) SetBillingLifecycle(e BillingLifecycleEmitter, uow UnitOfWork) {
	if s == nil {
		return
	}
	if e == nil || uow == nil {
		return
	}
	s.billingEmitter = e
	s.uow = uow
}

func (s *Service) withinTx(ctx context.Context, fn func(ctx context.Context) error) error {
	if s == nil || s.uow == nil {
		return fn(ctx)
	}
	if err := s.uow.Within(ctx, fn); err != nil {
		return err
	}
	if d, ok := s.billingEmitter.(interface{ RequestDispatch() }); ok {
		d.RequestDispatch()
	}
	return nil
}

func (s *Service) emitBillingLifecycle(ctx context.Context, fn func(e BillingLifecycleEmitter) error) error {
	if s == nil || s.billingEmitter == nil {
		return nil
	}
	return fn(s.billingEmitter)
}

func NewPublicID(prefix string) string {
	return prefix + strings.ReplaceAll(uuid.New().String(), "-", "")[:16]
}

func (s *Service) GetDefaultOrganization(ctx context.Context) (*Organization, error) {
	return s.store.GetDefaultOrganization(ctx)
}

func (s *Service) FindUserIDByEmail(ctx context.Context, email string) (uint, bool, error) {
	email = strings.TrimSpace(email)
	if email == "" {
		return 0, false, nil
	}
	return s.store.GetUserIDByEmail(ctx, email)
}

func (s *Service) GetMembership(ctx context.Context, organizationID, userID uint) (*Member, error) {
	return s.store.GetMembership(ctx, organizationID, userID)
}

func (s *Service) IsOrgMember(ctx context.Context, organizationID, userID uint) (bool, error) {
	member, err := s.store.GetMembership(ctx, organizationID, userID)
	if err != nil {
		return false, err
	}
	return member != nil && member.DisabledAt == nil, nil
}

func (s *Service) AutoEnrollIfAllowed(ctx context.Context, userID uint, email string) (bool, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	local, domain, valid := strings.Cut(email, "@")
	if userID == 0 || !valid || local == "" || domain == "" || strings.Contains(domain, "@") {
		return false, nil
	}
	orgs, err := s.store.ListOrganizationsByEmailDomain(ctx, domain)
	if err != nil {
		return false, err
	}
	enrolled := false
	for _, org := range orgs {
		if org.IsArchived() || IsPersonalOrg(&org) {
			continue
		}
		member := &Member{PublicID: NewPublicID(MemberPublicIDPrefix), OrganizationID: org.ID, UserID: userID, Role: RoleMember, JoinedAt: time.Now()}
		inserted, err := s.store.EnrollOrganizationMember(ctx, member, email, func(txCtx context.Context) error {
			return s.mirrorRole(txCtx, org.ID, userID, string(RoleMember))
		})
		if err != nil {
			return enrolled, err
		}
		enrolled = enrolled || inserted
	}
	return enrolled, nil
}

func (s *Service) GetAllowedEmailDomainsForOrg(ctx context.Context, orgID uint) ([]string, error) {
	org, err := s.resolveOrgOrDefault(ctx, orgID)
	if err != nil {
		return nil, err
	}
	return s.store.ListAutoJoinDomains(ctx, org.ID)
}

func (s *Service) UpdateAllowedEmailDomainsForOrg(ctx context.Context, orgID uint, domains []string) ([]string, error) {
	normalized, err := s.normalizeDomains(ctx, domains)
	if err != nil {
		return nil, err
	}
	org, err := s.resolveOrgOrDefault(ctx, orgID)
	if err != nil {
		return nil, err
	}
	notVerified, err := s.store.SetAutoJoinDomains(ctx, org.ID, normalized)
	if err != nil {
		return nil, err
	}
	if len(notVerified) > 0 {
		return nil, platformerrors.NewError(ctx,
			platformerrors.LayerDomain,
			platformerrors.ErrorTypeValidation,
			"verify these domains before enabling auto-join: "+strings.Join(notVerified, ", "),
			nil,
			"4f6b1d2e-8a37-4c95-b0e1-6d3a9f2c7b58")
	}
	return normalized, nil
}

func (s *Service) normalizeDomains(ctx context.Context, domains []string) ([]string, error) {
	normalized := make([]string, 0, len(domains))
	seen := make(map[string]struct{}, len(domains))
	for _, d := range domains {
		d = strings.ToLower(strings.TrimSpace(d))
		if d == "" {
			continue
		}
		if strings.Contains(d, "@") || strings.Contains(d, " ") {
			return nil, platformerrors.NewError(ctx,
				platformerrors.LayerDomain,
				platformerrors.ErrorTypeValidation,
				"invalid domain: "+d,
				nil,
				"c1c6c3b1-4f98-4b7e-9dfb-9a3b7a9d5c11")
		}
		if _, ok := seen[d]; ok {
			continue
		}
		seen[d] = struct{}{}
		normalized = append(normalized, d)
	}
	return normalized, nil
}

func (s *Service) resolveOrgOrDefault(ctx context.Context, orgID uint) (*Organization, error) {
	if orgID == 0 {
		return s.GetDefaultOrganization(ctx)
	}
	org, err := s.store.GetOrganizationByID(ctx, orgID)
	if err != nil {
		return nil, err
	}
	if org == nil {
		return nil, platformerrors.NewError(ctx,
			platformerrors.LayerDomain,
			platformerrors.ErrorTypeNotFound,
			"organization not found",
			nil,
			"3f9d2c81-6b4e-4a17-9d5c-8e2f14b7a063")
	}
	return org, nil
}

func (s *Service) BackfillMembersForOrg(ctx context.Context, orgID uint) (int, error) {
	org, err := s.resolveOrgOrDefault(ctx, orgID)
	if err != nil {
		return 0, err
	}
	domains, err := s.store.ListAutoJoinDomains(ctx, org.ID)
	if err != nil {
		return 0, err
	}
	if len(domains) == 0 {
		return 0, nil
	}
	users, err := s.store.ListUsersByEmailDomains(ctx, domains)
	if err != nil {
		return 0, err
	}
	created := 0
	for _, u := range users {
		existing, err := s.store.GetMembership(ctx, org.ID, u.UserID)
		if err != nil {
			return created, err
		}
		if existing != nil {
			continue
		}
		if _, err := s.upsertMemberForOrg(ctx, org.ID, u.UserID, RoleMember, string(RoleMember)); err != nil {
			return created, err
		}
		created++
	}
	return created, nil
}

func (s *Service) ListMembersForOrg(ctx context.Context, orgID uint) ([]Member, error) {
	org, err := s.resolveOrgOrDefault(ctx, orgID)
	if err != nil {
		return nil, err
	}
	return s.store.ListOrganizationMembers(ctx, org.ID)
}

func (s *Service) UpsertMemberForOrgID(ctx context.Context, orgID, userID uint, role Role) (*Member, error) {
	org, err := s.resolveOrgOrDefault(ctx, orgID)
	if err != nil {
		return nil, err
	}
	if err := s.refuseOwnerRowMutation(ctx, org, userID, "the organization owner's role cannot be changed here; transfer ownership instead"); err != nil {
		return nil, err
	}
	return s.upsertMemberForOrg(ctx, org.ID, userID, role, string(role))
}

func (s *Service) refuseOwnerRowMutation(ctx context.Context, org *Organization, userID uint, msg string) error {
	if org == nil || org.OwnerID == nil || *org.OwnerID != userID {
		return nil
	}
	return platformerrors.NewError(ctx,
		platformerrors.LayerDomain,
		platformerrors.ErrorTypeValidation,
		msg,
		nil,
		"8d3f5a27-6b19-4c40-9e28-5a7f1b3c6d92")
}

func (s *Service) upsertMemberRoster(ctx context.Context, orgID, userID uint, role Role) (*Member, error) {
	if userID == 0 {
		return nil, platformerrors.NewError(ctx,
			platformerrors.LayerDomain,
			platformerrors.ErrorTypeValidation,
			"user_id is required",
			nil,
			"4f7b2c19-8d05-4e63-9a1f-3c8b7d20e654")
	}
	if !role.IsValid() {
		return nil, platformerrors.NewError(ctx,
			platformerrors.LayerDomain,
			platformerrors.ErrorTypeValidation,
			"invalid organization role",
			nil,
			"5a8c3d20-9e16-4f74-8b2c-4d9e8f31a765")
	}
	member := &Member{
		PublicID:       NewPublicID(MemberPublicIDPrefix),
		OrganizationID: orgID,
		UserID:         userID,
		Role:           role,
		JoinedAt:       time.Now(),
	}
	if err := s.store.UpsertOrganizationMember(ctx, member); err != nil {
		return nil, err
	}
	return member, nil
}

func (s *Service) upsertMemberForOrg(ctx context.Context, orgID, userID uint, role Role, rbacRoleName string) (*Member, error) {
	if userID == 0 {
		return nil, platformerrors.NewError(ctx,
			platformerrors.LayerDomain,
			platformerrors.ErrorTypeValidation,
			"user_id is required",
			nil,
			"1a83e2d1-44a3-4636-a5a5-3db0d918807f")
	}
	if !role.IsValid() {
		return nil, platformerrors.NewError(ctx,
			platformerrors.LayerDomain,
			platformerrors.ErrorTypeValidation,
			"invalid organization role",
			nil,
			"2d9e6174-5108-4b65-b02d-e58c7b44f8f3")
	}

	prior, err := s.store.GetMembership(ctx, orgID, userID)
	if err != nil {
		return nil, err
	}
	member := &Member{
		PublicID:       NewPublicID(MemberPublicIDPrefix),
		OrganizationID: orgID,
		UserID:         userID,
		Role:           role,
		JoinedAt:       time.Now(),
	}
	if err := s.store.UpsertOrganizationMember(ctx, member); err != nil {
		return nil, err
	}
	if err := s.mirrorRole(ctx, orgID, userID, rbacRoleName); err != nil {
		log.Warn().
			Err(err).
			Uint("org_id", orgID).
			Uint("user_id", userID).
			Str("role", rbacRoleName).
			Msg("[organization-service] auth-sync enqueue failed on UpsertOrganizationMember — rolling back roster write")
		rollback := func() error { return s.store.RemoveOrganizationMember(ctx, orgID, userID) }
		if prior != nil {
			rollback = func() error { return s.store.UpsertOrganizationMember(ctx, prior) }
		}
		if rbErr := rollback(); rbErr != nil {
			log.Error().
				Err(rbErr).
				Uint("org_id", orgID).
				Uint("user_id", userID).
				Msg("[organization-service] roster rollback failed after enqueue error — organization_members may be ahead of auth; the outbox reconciles on retry")
		}
		return nil, fmt.Errorf("mirror org role: %w", err)
	}
	return s.store.GetMembership(ctx, orgID, userID)
}

func (s *Service) RemoveMemberForOrg(ctx context.Context, orgID, userID uint) error {
	if userID == 0 {
		return platformerrors.NewError(ctx,
			platformerrors.LayerDomain,
			platformerrors.ErrorTypeValidation,
			"user_id is required",
			nil,
			"43bd6d7c-06ce-4857-a798-f5ebaa2be410")
	}
	org, err := s.resolveOrgOrDefault(ctx, orgID)
	if err != nil {
		return err
	}
	if err := s.refuseOwnerRowMutation(ctx, org, userID, "the organization owner cannot be removed; transfer ownership first"); err != nil {
		return err
	}
	prior, err := s.store.GetMembership(ctx, org.ID, userID)
	if err != nil {
		prior = nil
	}
	if err := s.purgeTeamMemberships(ctx, org.ID, userID); err != nil {
		return err
	}
	if err := s.store.RemoveOrganizationMember(ctx, org.ID, userID); err != nil {
		return err
	}
	if err := s.mirrorRoleRemoval(ctx, org.ID, userID); err != nil {
		log.Warn().
			Err(err).
			Uint("org_id", org.ID).
			Uint("user_id", userID).
			Msg("[organization-service] auth-sync enqueue failed on RemoveOrganizationMember — restoring roster row")
		if prior != nil {
			if rbErr := s.store.UpsertOrganizationMember(ctx, prior); rbErr != nil {
				log.Error().
					Err(rbErr).
					Uint("org_id", org.ID).
					Uint("user_id", userID).
					Msg("[organization-service] roster restore failed after enqueue error — member removed in core but auth keeps the grant; re-add and re-remove the member to reconcile")
			}
		}
		return fmt.Errorf("mirror org role removal: %w", err)
	}
	return nil
}

func (s *Service) mirrorRole(ctx context.Context, orgID, userID uint, roleName string) error {
	if s == nil || s.rbacMirror == nil {
		return nil
	}
	return s.rbacMirror.MirrorOrgRole(ctx, orgID, userID, roleName)
}

func (s *Service) purgeTeamMemberships(ctx context.Context, orgID, userID uint) error {
	if s == nil || s.teamPurger == nil {
		return nil
	}
	return s.teamPurger.RemoveUserFromAllTeams(ctx, orgID, userID)
}

func (s *Service) mirrorRoleRemoval(ctx context.Context, orgID, userID uint) error {
	if s == nil || s.rbacMirror == nil {
		return nil
	}
	return s.rbacMirror.MirrorOrgRoleRemoval(ctx, orgID, userID)
}

func (s *Service) syncOrganization(ctx context.Context, org *Organization) error {
	if s == nil || s.orgSync == nil {
		return nil
	}
	return s.orgSync.SyncOrganization(ctx, org)
}

func (s *Service) deliverSyncNow() {
	if d, ok := s.orgSync.(interface{ RequestDispatch() }); ok {
		d.RequestDispatch()
	}
}

func IsPublicID(raw string) bool {
	return strings.HasPrefix(raw, PublicIDPrefix)
}
