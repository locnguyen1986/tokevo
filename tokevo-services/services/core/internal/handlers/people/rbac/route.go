package rbacadmin

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"tokevo/contract"
	"tokevo/core/internal/domain/people/rbac"

	middlewares "tokevo/core/internal/middleware"
)

type Route struct {
	handler     *Handler
	authHandler contract.AuthGate
	rbacMW      *middlewares.RBACMiddlewares
}

func NewRoute(
	handler *Handler,
	authH contract.AuthGate,
	rbacMW *middlewares.RBACMiddlewares,
) *Route {
	return &Route{handler: handler, authHandler: authH, rbacMW: rbacMW}
}

func (r *Route) RegisterAdminRouter(v1 gin.IRouter) {
	if r == nil || r.handler == nil {
		return
	}
	loadAccess := r.rbacMW.LoadAccessIntoContext()
	requireAdmin := r.rbacMW.RequirePermission(rbac.PermOrgAdmin)
	auditCtx := AuditContextMiddleware()
	authChain := r.authHandler.RequireAuth()

	gw := contract.NewRegistrar(v1, nil, contract.ServiceGateway, nil)
	admin := gw.Group("/admin/rbac")

	readPolicy := contract.RoutePolicy{
		AuthzKind:       contract.AuthzPermission,
		TargetAuthzKind: contract.AuthzPermission,
		ScopeKind:       contract.ScopeOrg,
		ScopeSource:     contract.ScopeStatic,
		Permission:      rbac.PermOrgAdmin,
	}
	writePolicy := readPolicy

	mwRead := []gin.HandlerFunc{authChain, loadAccess, requireAdmin}
	mwWrite := []gin.HandlerFunc{authChain, loadAccess, requireAdmin, auditCtx}

	admin.Register(http.MethodGet, "/audit", readPolicy, r.handler.ListAudit, mwRead...)

	admin.Register(http.MethodGet, "/roles", readPolicy, r.handler.ListRoles, mwRead...)
	admin.Register(http.MethodGet, "/roles/:roleId", readPolicy, r.handler.GetRole, mwRead...)
	admin.Register(http.MethodPost, "/roles", writePolicy, r.handler.CreateRole, mwWrite...)
	admin.Register(http.MethodPut, "/roles/:roleId", writePolicy, r.handler.UpdateRole, mwWrite...)
	admin.Register(http.MethodDelete, "/roles/:roleId", writePolicy, r.handler.DeleteRole, mwWrite...)
	admin.Register(http.MethodPost, "/roles/:roleId/inherits", writePolicy, r.handler.AddRoleInheritance, mwWrite...)
	admin.Register(http.MethodDelete, "/roles/:roleId/inherits/:parentRoleId", writePolicy, r.handler.DeleteRoleInheritance, mwWrite...)

	admin.Register(http.MethodGet, "/permissions", readPolicy, r.handler.ListPermissions, mwRead...)
	admin.Register(http.MethodGet, "/permissions/:permissionId/roles", readPolicy, r.handler.ListPermissionRoles, mwRead...)

	admin.Register(http.MethodGet, "/principals/:principalKind/:principalId/assignments", readPolicy, r.handler.ListPrincipalAssignments, mwRead...)
	admin.Register(http.MethodGet, "/principals/:principalKind/:principalId/effective-permissions", readPolicy, r.handler.ListPrincipalEffectivePermissions, mwRead...)

	admin.Register(http.MethodGet, "/assignments", readPolicy, r.handler.ListAssignments, mwRead...)
	admin.Register(http.MethodPost, "/assignments", writePolicy, r.handler.Assign, mwWrite...)
	admin.Register(http.MethodDelete, "/assignments/:assignmentId", writePolicy, r.handler.Revoke, mwWrite...)

	admin.Register(http.MethodGet, "/scope-role-grants", readPolicy, r.handler.ListScopeRoleGrants, mwRead...)
	admin.Register(http.MethodPost, "/scope-role-grants", writePolicy, r.handler.AttachScopeRole, mwWrite...)
	admin.Register(http.MethodDelete, "/scope-role-grants/:grantId", writePolicy, r.handler.DetachScopeRole, mwWrite...)

	gw.Register(http.MethodGet, "/me/permissions", contract.RoutePolicy{
		AuthzKind:       contract.AuthzAuthOnly,
		TargetAuthzKind: contract.AuthzAuthOnly,
		ScopeKind:       contract.ScopeNone,
		ScopeSource:     contract.ScopeNotApplicable,
	}, r.handler.MyPermissions, authChain, loadAccess)
}
