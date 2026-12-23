package rbac

import (
	"errors"
	"strings"
	"time"
)

type PrincipalKind string

const (
	PrincipalKindUser    PrincipalKind = "user"
	PrincipalKindAPIKey  PrincipalKind = "api_key"
	PrincipalKindService PrincipalKind = "service"
)

func (p PrincipalKind) IsValid() bool {
	switch p {
	case PrincipalKindUser, PrincipalKindAPIKey, PrincipalKindService:
		return true
	}
	return false
}

var validScopeKinds = map[string]struct{}{
	"platform": {},
	"org":      {},
	"team":     {},
}

func IsValidScopeKind(value string) bool {
	_, ok := validScopeKinds[value]
	return ok
}

type RoleDefinition struct {
	ID             int64     `json:"id"`
	PublicID       string    `json:"public_id"`
	Name           string    `json:"name"`
	DisplayName    string    `json:"display_name"`
	Description    string    `json:"description,omitempty"`
	ScopeKind      string    `json:"scope_kind"`
	IsSystem       bool      `json:"is_system"`
	OrganizationID *int64    `json:"organization_id,omitempty"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
}

type CreateRoleInput struct {
	Name           string
	DisplayName    string
	Description    string
	ScopeKind      string
	OrganizationID *int64
}

type UpdateRoleInput struct {
	DisplayName string
	Description string
}

type Assignment struct {
	ID              int64         `json:"id"`
	PublicID        string        `json:"public_id"`
	PrincipalKind   PrincipalKind `json:"principal_kind"`
	PrincipalID     string        `json:"principal_id"`
	RoleID          int64         `json:"role_id"`
	ScopeKind       string        `json:"scope_kind"`
	ScopeID         *int64        `json:"scope_id,omitempty"`
	OrganizationID  *int64        `json:"organization_id,omitempty"`
	GrantedByUserID *int64        `json:"granted_by_user_id,omitempty"`
	GrantedAt       time.Time     `json:"granted_at"`
	ExpiresAt       *time.Time    `json:"expires_at,omitempty"`
}

type AssignInput struct {
	PrincipalKind   PrincipalKind
	PrincipalID     string
	RoleID          int64
	ScopeKind       string
	ScopeID         *int64
	OrganizationID  *int64
	GrantedByUserID *int64
	ExpiresAt       *time.Time
}

var (
	ErrInvalidPrincipalKind     = errors.New("rbac: invalid principal_kind")
	ErrInvalidScopeKind         = errors.New("rbac: invalid scope_kind")
	ErrInvalidScopeID           = errors.New("rbac: scope_id required for non-platform scope")
	ErrInvalidRole              = errors.New("rbac: role not found")
	ErrSystemRoleImmutable      = errors.New("rbac: system roles cannot be updated or deleted")
	ErrRoleNameRequired         = errors.New("rbac: name is required")
	ErrAssignmentNotFound       = errors.New("rbac: assignment not found")
	ErrLastPlatformAdminFloor   = errors.New("rbac: cannot revoke the last platform admin")
	ErrScopeOwnerFloor          = errors.New("rbac: scope would have no healthy owner")
	ErrRoleModelFrozen          = errors.New("rbac: the role model is frozen; custom and derived roles are no longer accepted")
	ErrOwnerNotAssignable       = errors.New("rbac: owner is granted through ownership transfer, not direct assignment")
	ErrRecoveryRoleCannotExpire = errors.New("rbac: owner and platform admin assignments cannot expire")
)

func (a *AssignInput) Validate() error {
	a.PrincipalID = strings.TrimSpace(a.PrincipalID)
	a.ScopeKind = strings.TrimSpace(a.ScopeKind)
	if !a.PrincipalKind.IsValid() {
		return ErrInvalidPrincipalKind
	}
	if a.PrincipalID == "" {
		return ErrInvalidPrincipalKind
	}
	if a.RoleID <= 0 {
		return ErrInvalidRole
	}
	if !IsValidScopeKind(a.ScopeKind) {
		return ErrInvalidScopeKind
	}
	if a.ScopeKind != "platform" && (a.ScopeID == nil || *a.ScopeID <= 0) {
		return ErrInvalidScopeID
	}
	if a.ScopeKind == "platform" && a.ScopeID != nil {
		a.ScopeID = nil
	}
	return nil
}

func (c *CreateRoleInput) Validate() error {
	c.Name = strings.TrimSpace(c.Name)
	c.DisplayName = strings.TrimSpace(c.DisplayName)
	c.ScopeKind = strings.TrimSpace(c.ScopeKind)
	if c.Name == "" {
		return ErrRoleNameRequired
	}
	if c.DisplayName == "" {
		c.DisplayName = c.Name
	}
	if !IsValidScopeKind(c.ScopeKind) {
		return ErrInvalidScopeKind
	}
	return nil
}
