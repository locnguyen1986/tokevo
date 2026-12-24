package rbacadmin

import (
	"strings"

	"github.com/gin-gonic/gin"

	"tokevo/contract/utils/platformerrors"
	"tokevo/core/internal/domain/people/rbac"
	middlewares "tokevo/core/internal/middleware"
	"tokevo/core/internal/responses"
)

func (h *Handler) authorizeTargetScope(c *gin.Context, scope rbac.Scope) bool {
	snap, hasSnap := middlewares.SnapshotFromContext(c)

	switch scope.Kind {
	case rbac.ScopePlatform:
		if middlewares.HasPlatformAdminSignal(c) {
			return true
		}
		denyScope(c, "rbac: platform-scope grants require platform-admin standing",
			"9c4d1e77-52b8-4a6f-8d0b-3f7e1a5c2d84")
		return false

	case rbac.ScopeOrg:
		if scope.ID == nil || *scope.ID == 0 {
			denyScope(c, "rbac: org-scope target requires scope_id",
				"1f8a3b62-7d94-4e05-b3c8-6a0d9e4f2571")
			return false
		}
		if !hasSnap || snap == nil {
			denyScope(c, "rbac: target-scope authorization requires an authenticated principal",
				"6b0e8f4a-1c53-4f7c-9c1e-8a2f5d3b9e70")
			return false
		}
		if middlewares.SnapshotCanOrgPermission(snap, *scope.ID, rbac.PermOrgAdmin) {
			return true
		}
		denyScope(c, "rbac: org access denied for target scope",
			"2a9b4c73-8e05-4f16-a4d9-7b1e0f5a3682")
		return false

	default:
		denyScope(c, "rbac: unsupported target scope kind",
			"5dc7ef06-b138-4249-d70c-ae403c8d6915")
		return false
	}
}

func (h *Handler) authorizeRoleTarget(c *gin.Context, roleID uint) bool {
	if !h.requireSvc(c) {
		return false
	}
	detail, err := h.svc.GetRoleDetail(c.Request.Context(), roleID)
	if err != nil {
		responses.HandleError(c, err, "failed to resolve role")
		return false
	}
	if detail == nil {
		responses.HandleNewError(c, platformerrors.ErrorTypeNotFound, "role not found",
			"6ed80f17-c249-435a-e81d-bf514d9e7a26")
		return false
	}
	return h.authorizeTargetScope(c, roleScope(detail.Role))
}

func roleScope(role rbac.Role) rbac.Scope {
	if role.OrganizationID != nil && *role.OrganizationID != 0 {
		return rbac.Scope{Kind: rbac.ScopeOrg, ID: role.OrganizationID}
	}
	return rbac.Scope{Kind: rbac.ScopePlatform}
}

func (h *Handler) authorizeAssignmentTarget(c *gin.Context, id uint, kind rbac.PrincipalKind, principalID uint) bool {
	if !h.requireSvc(c) {
		return false
	}
	assignments, err := h.svc.ListAssignmentsByPrincipal(c.Request.Context(), kind, principalID)
	if err != nil {
		responses.HandleError(c, err, "failed to resolve assignment")
		return false
	}
	for i := range assignments {
		if assignments[i].ID != id {
			continue
		}
		return h.authorizeTargetScope(c, rbac.Scope{
			Kind: assignments[i].ScopeKind,
			ID:   assignments[i].ScopeID,
		})
	}
	responses.HandleNewError(c, platformerrors.ErrorTypeNotFound, "assignment not found",
		"7fe91028-d35a-446b-f92e-c0625eaf8b37")
	return false
}

func (h *Handler) authorizeScopeGrantTarget(c *gin.Context, scope rbac.Scope, id uint) bool {
	if !h.requireSvc(c) {
		return false
	}
	if !h.authorizeTargetScope(c, scope) {
		return false
	}
	grants, err := h.svc.ListScopeRoleGrants(c.Request.Context(), scope)
	if err != nil {
		responses.HandleError(c, err, "failed to resolve scope role grant")
		return false
	}
	for i := range grants {
		if grants[i].ID == id {
			return true
		}
	}
	responses.HandleNewError(c, platformerrors.ErrorTypeNotFound, "scope role grant not found",
		"80fa2139-e46b-4570-0a3f-d1736fb09c48")
	return false
}

func scopeFromQuery(c *gin.Context) (rbac.Scope, bool) {
	kind := strings.TrimSpace(c.Query("scope_kind"))
	if kind == "" {
		return rbac.Scope{}, false
	}
	scope := rbac.Scope{Kind: rbac.ScopeKind(kind)}
	if raw := strings.TrimSpace(c.Query("scope_id")); raw != "" {
		if id, ok := uintFromContextValue(raw); ok {
			scope.ID = &id
		}
	}
	return scope, true
}

func denyScope(c *gin.Context, msg, uuid string) {
	responses.HandleNewError(c, platformerrors.ErrorTypeForbidden, msg, uuid)
}
