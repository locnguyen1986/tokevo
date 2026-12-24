package team

import (
	"context"
	"regexp"
	"strings"
	"time"

	"tokevo/contract/utils/platformerrors"
)

const (
	PublicIDPrefix       = "team_"
	MemberPublicIDPrefix = "tm_"

	MaxNameLength        = 255
	MaxSlugLength        = 100
	MaxDescriptionLength = 2000
)

type Role string

const (
	RoleOwner  Role = "owner"
	RoleAdmin  Role = "admin"
	RoleMember Role = "member"
)

func (r Role) IsValid() bool {
	switch r {
	case RoleOwner, RoleAdmin, RoleMember:
		return true
	}
	return false
}

func (r Role) IsAssignable() bool {
	switch r {
	case RoleAdmin, RoleMember:
		return true
	default:
	}
	return false
}

type Team struct {
	ID             uint
	PublicID       string
	OrganizationID uint
	Name           string
	Slug           string
	Description    string
	OwnerID        *uint
	CreatedBy      *uint
	ArchivedAt     *time.Time
	CreatedAt      time.Time
	UpdatedAt      time.Time

	ParentID    *uint
	KindID      uint
	AncestorIDs []uint
}

func (t *Team) Depth() int {
	if t == nil {
		return 0
	}
	return len(t.AncestorIDs)
}

func (t *Team) IsArchived() bool { return t != nil && t.ArchivedAt != nil }

type Member struct {
	ID        uint
	PublicID  string
	TeamID    uint
	UserID    uint
	Role      Role
	JoinedAt  time.Time
	CreatedAt time.Time
	UpdatedAt time.Time
}

type MemberView struct {
	Member
	Email string
	Name  string
}

type UserTeam struct {
	Team
	Role Role
}

func validationError(ctx context.Context, message, id string) error {
	return platformerrors.NewError(ctx, platformerrors.LayerDomain,
		platformerrors.ErrorTypeValidation, message, nil, id)
}

func notFoundError(ctx context.Context, message, id string) error {
	return platformerrors.NewError(ctx, platformerrors.LayerDomain,
		platformerrors.ErrorTypeNotFound, message, nil, id)
}

var slugSanitizer = regexp.MustCompile(`[^a-z0-9]+`)

func Slugify(name string) string {
	s := slugSanitizer.ReplaceAllString(strings.ToLower(strings.TrimSpace(name)), "-")
	s = strings.Trim(s, "-")
	if len(s) > MaxSlugLength {
		s = strings.Trim(s[:MaxSlugLength], "-")
	}
	return s
}

func ValidateName(ctx context.Context, name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", validationError(ctx, "team name is required", "2999219e-7be4-4212-afd3-14c23065ac6c")
	}
	if len(name) > MaxNameLength {
		return "", validationError(ctx, "team name is too long", "60b6060b-e0fc-417e-a460-4b6ad79c62ee")
	}
	slug := Slugify(name)
	if slug == "" {
		return "", validationError(ctx, "team name must contain at least one letter or number", "ac0d0434-b76c-448f-a9de-a1f9d1d911f4")
	}
	return slug, nil
}

func ValidateDescription(ctx context.Context, description string) (string, error) {
	description = strings.TrimSpace(description)
	if len(description) > MaxDescriptionLength {
		return "", validationError(ctx, "team description is too long", "056fd9a7-e41c-4097-9873-6dbd172a4973")
	}
	return description, nil
}

type Store interface {
	ListTeams(ctx context.Context, organizationID uint, includeArchived bool) ([]Team, error)
	GetTeamByID(ctx context.Context, id uint) (*Team, error)
	CreateTeam(ctx context.Context, t *Team) error
	UpdateTeam(ctx context.Context, t *Team) error
	SetTeamArchived(ctx context.Context, id uint, archived bool) error
	DeleteTeam(ctx context.Context, id uint) error
	SetTeamOwner(ctx context.Context, teamID, ownerUserID uint) error

	ListTeamMembers(ctx context.Context, teamID uint) ([]MemberView, error)
	GetTeamMembership(ctx context.Context, teamID, userID uint) (*Member, error)
	ListTeamsForUser(ctx context.Context, organizationID, userID uint) ([]UserTeam, error)
	UpsertTeamMember(ctx context.Context, m *Member) error
	RemoveTeamMember(ctx context.Context, teamID, userID uint) error
	CountMembersByTeam(ctx context.Context, teamIDs []uint) (map[uint]int, error)

	SetTeamParent(ctx context.Context, teamID uint, parentID *uint, ancestorsByTeam map[uint][]uint) error
	WithTreeLock(ctx context.Context, organizationID uint, fn func(Store) error) error
	SetTeamKind(ctx context.Context, teamID, kindID uint) error
	CountDistinctMembers(ctx context.Context, teamIDs []uint) (int, error)
	ListTeamMembersMany(ctx context.Context, teamIDs []uint) ([]MemberView, error)

	ListKinds(ctx context.Context, organizationID uint, includeArchived bool) ([]Kind, error)
	GetKindByID(ctx context.Context, id uint) (*Kind, error)
	GetKindByKey(ctx context.Context, organizationID uint, key string) (*Kind, error)
	CreateKind(ctx context.Context, k *Kind) error
	UpdateKind(ctx context.Context, k *Kind) error
	SetKindArchived(ctx context.Context, id uint, archived bool) error
	CountTeamsWithKind(ctx context.Context, kindID uint) (int64, error)
}

type RBACMirror interface {
	MirrorTeamOwner(ctx context.Context, teamID, userID, orgID uint) error
	MirrorTeamRole(ctx context.Context, teamID, userID, orgID uint, roleName string) error
	MirrorTeamMemberRemoval(ctx context.Context, teamID, userID uint) error
	PurgeScope(ctx context.Context, scopeKind string, scopeID uint) error
}

type OrgMembershipReader interface {
	IsOrgMember(ctx context.Context, organizationID, userID uint) (bool, error)
}

type OwnershipTransferrer interface {
	TransferTeamOwnership(ctx context.Context, organizationID, teamID, fromUserID, toUserID, grantedBy uint) error
}
