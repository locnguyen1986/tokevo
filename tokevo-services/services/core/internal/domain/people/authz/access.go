package authz

import "context"

type ScopeAccess struct {
	ScopeIDs      map[uint]bool
	AdminOrgIDs   map[uint]bool
	PlatformAdmin bool
	Version       int64
}

func (a ScopeAccess) Allows(scopeID, scopeOrgID uint) bool {
	if a.PlatformAdmin {
		return true
	}
	if a.ScopeIDs[scopeID] {
		return true
	}
	return scopeOrgID != 0 && a.AdminOrgIDs[scopeOrgID]
}

type PermissionSnapshot struct {
	UserID      uint
	Permissions map[string]map[string]bool
	Version     int64
}

type AccessReader interface {
	ScopeAccess(ctx context.Context, userID uint, scopeKind, permission string, minVersion int64) (ScopeAccess, error)

	PermissionSnapshot(ctx context.Context, userID uint, minVersion int64) (PermissionSnapshot, error)
}
