package rbac

import (
	"strconv"
	"time"
)

type ScopeKind string

const (
	ScopePlatform ScopeKind = "platform"
	ScopeOrg      ScopeKind = "org"
	ScopeTeam     ScopeKind = "team"
)

type RoleName string

const (
	RoleOwner  RoleName = "owner"
	RoleAdmin  RoleName = "admin"
	RoleMember RoleName = "member"
)

func (r RoleName) IsSystem() bool {
	switch r {
	case RoleOwner, RoleAdmin, RoleMember:
		return true
	}
	return false
}

func (r RoleName) Rank() int {
	switch r {
	case RoleOwner:
		return 4
	case RoleAdmin:
		return 3
	case RoleMember:
		return 1
	}
	return 0
}

type PrincipalKind string

const (
	PrincipalUser   PrincipalKind = "user"
	PrincipalAPIKey PrincipalKind = "api_key"
)

type Scope struct {
	Kind ScopeKind
	ID   *uint
}

func (s Scope) Key() string {
	if s.ID == nil {
		return string(s.Kind) + ":"
	}
	return string(s.Kind) + ":" + strconv.FormatUint(uint64(*s.ID), 10)
}

func (s Scope) Equal(other Scope) bool {
	if s.Kind != other.Kind {
		return false
	}
	if (s.ID == nil) != (other.ID == nil) {
		return false
	}
	if s.ID == nil {
		return true
	}
	return *s.ID == *other.ID
}

type Role struct {
	ID             uint
	PublicID       string
	Name           RoleName
	DisplayName    string
	Description    string
	ScopeKind      ScopeKind
	IsSystem       bool
	OrganizationID *uint
	PermissionIDs  []uint
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

type RoleHierarchyEdge struct {
	ID                 uint      `json:"id"`
	RoleID             uint      `json:"role_id"`
	InheritsFromRoleID uint      `json:"inherits_from_role_id"`
	CreatedAt          time.Time `json:"created_at"`
}

type RoleHierarchyRef struct {
	RoleID      uint      `json:"role_id"`
	RoleName    RoleName  `json:"role_name"`
	DisplayName string    `json:"display_name"`
	ScopeKind   ScopeKind `json:"scope_kind"`
}

type RoleDetail struct {
	Role
	InheritsFrom           []RoleHierarchyRef `json:"inherits_from"`
	InheritedBy            []RoleHierarchyRef `json:"inherited_by"`
	DirectPermissionIDs    []uint             `json:"direct_permission_ids"`
	EffectivePermissionIDs []uint             `json:"effective_permission_ids"`
}

type Permission struct {
	ID            uint
	PublicID      string
	Name          string
	Description   string
	ScopeKind     ScopeKind
	Resource      string
	Action        string
	CallSiteCount int
}

type Assignment struct {
	ID              uint
	PublicID        string
	PrincipalKind   PrincipalKind
	PrincipalID     uint
	RoleID          uint
	RoleName        RoleName
	ScopeKind       ScopeKind
	ScopeID         *uint
	GrantedByUserID *uint
	GrantedAt       time.Time
	ExpiresAt       *time.Time
	Reason          *string
}

type ScopeRoleGrant struct {
	ID              uint       `json:"id"`
	PublicID        string     `json:"public_id"`
	ScopeKind       ScopeKind  `json:"scope_kind"`
	ScopeID         *uint      `json:"scope_id,omitempty"`
	RoleID          uint       `json:"role_id"`
	RoleName        RoleName   `json:"role_name,omitempty"`
	GrantedByUserID *uint      `json:"granted_by_user_id,omitempty"`
	GrantedAt       time.Time  `json:"granted_at"`
	ExpiresAt       *time.Time `json:"expires_at,omitempty"`
	Reason          *string    `json:"reason,omitempty"`
}

type EffectivePermission struct {
	AssignmentID       uint
	RoleID             uint
	RoleName           RoleName
	ScopeKind          ScopeKind
	ScopeID            *uint
	PermissionID       uint
	PermissionPublicID string
	PermissionName     string
	Description        string
	Resource           string
	Action             string
}

type PermissionRoleGrant struct {
	RoleID    uint      `json:"role_id"`
	RoleName  RoleName  `json:"role_name"`
	ScopeKind ScopeKind `json:"scope_kind"`
}

type PermissionInheritedRoleGrant struct {
	RoleID    uint               `json:"role_id"`
	RoleName  RoleName           `json:"role_name"`
	ScopeKind ScopeKind          `json:"scope_kind"`
	Via       []RoleHierarchyRef `json:"via"`
}

func PtrUint(v uint) *uint {
	if v == 0 {
		return nil
	}
	return &v
}

type Snapshot struct {
	UserID      uint                       `json:"user_id"`
	IsAPIKey    bool                       `json:"is_api_key"`
	Assignments []Assignment               `json:"assignments"`
	Permissions map[string]map[string]bool `json:"permissions"`
	LoadedAt    time.Time                  `json:"loaded_at"`
	Version     int                        `json:"version"`
}
