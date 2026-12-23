package rbac

import (
	"strconv"
	"strings"

	"tokevo/contract"
)

type Permission struct {
	ID          int64  `json:"id"`
	PublicID    string `json:"public_id"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	ScopeKind   string `json:"scope_kind"`
	Resource    string `json:"resource"`
	Action      string `json:"action"`
}

type Snapshot struct {
	UserID      uint                       `json:"user_id"`
	Permissions map[string]map[string]bool `json:"permissions"`
	Version     int                        `json:"version"`
}

func RequestedPermissions(req contract.AuthorizationCheckRequest) []string {
	if len(req.Permissions) > 0 {
		return compactStrings(req.Permissions)
	}
	if strings.TrimSpace(req.Permission) == "" {
		return nil
	}
	return []string{strings.TrimSpace(req.Permission)}
}

func Allows(snapshot Snapshot, req contract.AuthorizationCheckRequest, permissions []string) (bool, string) {
	for _, permission := range permissions {
		if permission == "" {
			continue
		}
		if Can(snapshot, req.Scope, permission) {
			return true, permission
		}
		if scopedAdminFallback(snapshot, req, permission) {
			return true, permission
		}
	}
	return false, ""
}

func Can(snapshot Snapshot, scope contract.ScopeRef, permission string) bool {
	if permission == "" {
		return false
	}
	bucket := snapshot.Permissions[ScopeKey(scope)]
	return bucket != nil && bucket[permission]
}

func ScopeKey(scope contract.ScopeRef) string {
	switch scope.Kind {
	case contract.ScopePlatform:
		return "platform:"
	case contract.ScopeNone, "":
		return "none:"
	default:
		if scope.ID <= 0 {
			return string(scope.Kind) + ":"
		}
		return string(scope.Kind) + ":" + strconv.FormatInt(scope.ID, 10)
	}
}

func scopedAdminFallback(snapshot Snapshot, req contract.AuthorizationCheckRequest, permission string) bool {
	switch req.Scope.Kind {
	case contract.ScopeOrg:
		if isRBACAdminPath(req.Path) &&
			Can(snapshot, contract.ScopeRef{Kind: contract.ScopePlatform}, "admin.workspace.manage") {
			return true
		}
		orgID := req.Scope.ID
		if orgID <= 0 {
			orgID = req.OrganizationID
		}
		if orgID == 0 {
			return false
		}
		target := contract.ScopeRef{Kind: contract.ScopeOrg, ID: orgID}
		return Can(snapshot, target, permission) || Can(snapshot, target, "org.admin")
	case contract.ScopeTeam:
		if req.OrganizationID == 0 {
			return false
		}
		orgScope := contract.ScopeRef{Kind: contract.ScopeOrg, ID: req.OrganizationID}
		if orgAdminInheritsTeamPermission(permission) &&
			Can(snapshot, orgScope, "org.admin") {
			return true
		}
		if permission == "team.usage.view" &&
			Can(snapshot, orgScope, "org.usage_limits.manage") {
			return true
		}
		return false
	default:
		return false
	}
}

func isRBACAdminPath(path string) bool {
	path = strings.TrimSpace(path)
	return path == "/v1/admin/rbac" || strings.HasPrefix(path, "/v1/admin/rbac/")
}

func compactStrings(values []string) []string {
	out := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value != "" {
			out = append(out, value)
		}
	}
	return out
}

func orgAdminInheritsTeamPermission(permission string) bool {
	switch permission {
	case "team.admin", "team.view", "team.members.view", "team.usage.view":
		return true
	default:
		return false
	}
}
