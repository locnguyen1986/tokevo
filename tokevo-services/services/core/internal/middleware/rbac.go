package middlewares

import (
	"context"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"tokevo/contract"
	"tokevo/contract/utils/platformerrors"
	"tokevo/core/internal/domain/people/authz"
	"tokevo/core/internal/domain/people/rbac"
	"tokevo/core/internal/responses"
)

const (
	rbacSnapshotKey = "rbac_snapshot"
	rbacAppUserKey  = "app_user"
)

type rbacSnapshotContextKey struct{}

type RBACMiddlewares struct {
	access authz.AccessReader
}

func NewRBACMiddlewares(access authz.AccessReader) *RBACMiddlewares {
	return &RBACMiddlewares{access: access}
}

func (m *RBACMiddlewares) LoadAccessIntoContext() gin.HandlerFunc {
	return func(c *gin.Context) {
		m.AttachSnapshot(c)
		c.Next()
	}
}

func (m *RBACMiddlewares) AttachSnapshot(c *gin.Context) {
	if m == nil || m.access == nil {
		return
	}
	if _, ok := SnapshotFromContext(c); ok {
		return
	}
	userID, isAPIKey := principalUserID(c)
	snap := m.loadSnapshot(c, userID, isAPIKey)
	c.Set(rbacSnapshotKey, snap)
	c.Request = c.Request.WithContext(ContextWithSnapshot(c.Request.Context(), snap))
}

func (m *RBACMiddlewares) loadSnapshot(c *gin.Context, userID uint, isAPIKey bool) *rbac.Snapshot {
	if userID == 0 {
		return rbac.NewEmptySnapshot(0, isAPIKey)
	}
	minVersion := int64(0)
	if ar, ok := contract.AuthorizedRequestFromContext(c); ok {
		minVersion = ar.SnapshotVersion
	}
	if isAPIKey {
		return m.apiKeySnapshot(c, userID, minVersion)
	}
	snap, err := m.access.PermissionSnapshot(c.Request.Context(), userID, minVersion)
	if err != nil {
		return rbac.NewEmptySnapshot(userID, isAPIKey)
	}
	return rbac.NewSnapshotFromPermissions(userID, snap.Permissions, int(snap.Version))
}

func (m *RBACMiddlewares) apiKeySnapshot(c *gin.Context, userID uint, minVersion int64) *rbac.Snapshot {
	orgID := apiKeyOrganizationID(c)
	if orgID == 0 {
		return rbac.NewAPIKeySnapshot(userID)
	}
	snap, err := m.access.PermissionSnapshot(c.Request.Context(), userID, minVersion)
	if err != nil {
		return rbac.NewAPIKeySnapshot(userID)
	}
	return rbac.NewAPIKeySnapshotForOrg(userID, orgID, snap.Permissions, int(snap.Version))
}

func apiKeyOrganizationID(c *gin.Context) uint {
	if ar, ok := contract.AuthorizedRequestFromContext(c); ok && ar.Principal.OrgID > 0 {
		return uint(ar.Principal.OrgID)
	}
	if v, ok := c.Get("organization_id"); ok {
		switch id := v.(type) {
		case uint:
			return id
		case int64:
			if id > 0 {
				return uint(id)
			}
		case int:
			if id > 0 {
				return uint(id)
			}
		}
	}
	return 0
}

func delegationGrants(c *gin.Context, permission string) bool {
	if permission == "" {
		return false
	}
	ar, ok := contract.AuthorizedRequestFromContext(c)
	if !ok {
		return false
	}
	return ar.Permission == permission
}

func (m *RBACMiddlewares) RequirePermission(permission string) gin.HandlerFunc {
	if strings.HasPrefix(permission, "org.") {
		return m.RequireOrgPermission(permission, nil)
	}
	if strings.HasPrefix(permission, "admin.") || strings.HasPrefix(permission, "platform.") {
		return func(c *gin.Context) {
			snap, ok := SnapshotFromContext(c)
			if !ok || snap == nil || !snap.Can(rbac.Scope{Kind: rbac.ScopePlatform}, permission) {
				denyForbidden(c, "rbac: platform access denied",
					"9208143d-85fa-49f0-82a6-b9756fc8d451")
				return
			}
			c.Next()
		}
	}
	return func(c *gin.Context) {
		denyForbidden(c, "rbac: unsupported permission scope",
			"31e684f4-7bf4-45a1-a54b-dbfdb87b8a4f")
	}
}

func (m *RBACMiddlewares) RequireOrgPermission(permission string, orgIDFn func(*gin.Context) uint) gin.HandlerFunc {
	return func(c *gin.Context) {
		if delegationGrants(c, permission) {
			c.Next()
			return
		}
		snap, ok := SnapshotFromContext(c)
		if !ok || snap == nil {
			denyForbidden(c, "rbac: org-permission check requires authenticated principal",
				"e808b927-398b-4050-9c01-37d77b2827ec")
			return
		}
		var orgID uint
		if orgIDFn != nil {
			orgID = orgIDFn(c)
		}
		if orgID == 0 {
			if SnapshotCanAnyOrgPermission(snap, permission) {
				c.Next()
				return
			}
			denyForbidden(c, "rbac: org access denied",
				"da507e08-44a6-4d54-a9fb-c8fb31cab680")
			return
		}
		scope := rbac.Scope{Kind: rbac.ScopeOrg, ID: rbac.PtrUint(orgID)}
		if !snap.Can(scope, permission) {
			denyForbidden(c, "rbac: org access denied",
				"bebd3db1-551c-42ed-82f3-61098e81550d")
			return
		}
		c.Next()
	}
}

func (m *RBACMiddlewares) RequireScopePermission(scopeKind rbac.ScopeKind, paramName string, permission string) gin.HandlerFunc {
	return func(c *gin.Context) {
		snap, ok := SnapshotFromContext(c)
		if !ok || snap == nil {
			denyForbidden(c, "rbac: scope-permission check requires authenticated principal",
				"3b815656-d61d-4f7e-92c0-9f1f68cdf9d6")
			return
		}
		raw := c.Param(paramName)
		if id, err := strconv.ParseUint(raw, 10, 64); err == nil && id > 0 {
			scope := rbac.Scope{Kind: scopeKind, ID: rbac.PtrUint(uint(id))}
			if snap.Can(scope, permission) {
				c.Next()
				return
			}
		}
		denyForbidden(c, "rbac: scope access denied",
			"2e7ca261-4d0b-4e4a-a7f2-60192fc482dc")
	}
}

func denyForbidden(c *gin.Context, msg, uuid string) {
	responses.HandleNewError(c,
		platformerrors.ErrorTypeForbidden,
		msg,
		uuid)
	c.Abort()
}

func ContextWithSnapshot(ctx context.Context, snap *rbac.Snapshot) context.Context {
	return context.WithValue(ctx, rbacSnapshotContextKey{}, snap)
}

func SnapshotFromRequestContext(ctx context.Context) (*rbac.Snapshot, bool) {
	if ctx == nil {
		return nil, false
	}
	snap, ok := ctx.Value(rbacSnapshotContextKey{}).(*rbac.Snapshot)
	return snap, ok && snap != nil
}

func SetSnapshotInContext(c *gin.Context, snap *rbac.Snapshot) {
	if c == nil {
		return
	}
	c.Set(rbacSnapshotKey, snap)
}

func SnapshotFromContext(c *gin.Context) (*rbac.Snapshot, bool) {
	val, ok := c.Get(rbacSnapshotKey)
	if !ok || val == nil {
		return nil, false
	}
	snap, ok := val.(*rbac.Snapshot)
	return snap, ok
}

func SnapshotForUserFromContext(c *gin.Context, userID uint) (*rbac.Snapshot, bool) {
	if c == nil || userID == 0 {
		return nil, false
	}
	if snap, ok := SnapshotFromContext(c); ok && snap != nil && snap.UserID == userID {
		return snap, true
	}
	if c.Request == nil {
		return nil, false
	}
	return SnapshotForUserFromRequestContext(c.Request.Context(), userID)
}

func SnapshotForUserFromRequestContext(ctx context.Context, userID uint) (*rbac.Snapshot, bool) {
	if userID == 0 {
		return nil, false
	}
	snap, ok := SnapshotFromRequestContext(ctx)
	if !ok || snap == nil || snap.UserID != userID {
		return nil, false
	}
	return snap, true
}

func SnapshotCanAnyOrgPermission(snap *rbac.Snapshot, permission string) bool {
	if snap == nil || permission == "" {
		return false
	}
	for scopeKey, bucket := range snap.Permissions {
		if strings.HasPrefix(scopeKey, string(rbac.ScopeOrg)+":") && bucket[permission] {
			return true
		}
	}
	return false
}

func SnapshotCanOrgPermission(snap *rbac.Snapshot, orgID uint, permission string) bool {
	if snap == nil || permission == "" {
		return false
	}
	if orgID == 0 {
		return SnapshotCanAnyOrgPermission(snap, permission)
	}
	return snap.Can(rbac.Scope{Kind: rbac.ScopeOrg, ID: rbac.PtrUint(orgID)}, permission)
}

func IsCentralPlatformAdmin(snap *rbac.Snapshot) bool {
	if snap == nil {
		return false
	}
	bucket := snap.Permissions["platform:"]
	if bucket == nil {
		return false
	}
	return bucket[rbac.PermAdminUsersManage] || bucket[rbac.PermAdminWorkspaceManage]
}

func HasPlatformAdminSignal(c *gin.Context) bool {
	if c == nil {
		return false
	}
	if snap, ok := SnapshotFromContext(c); ok && IsCentralPlatformAdmin(snap) {
		return true
	}
	if principal, ok := PrincipalFromContext(c); ok {
		return IsAdminPrincipal(principal)
	}
	return false
}

func HasCentralPlatformAdminUserID(ctx context.Context, userID uint) bool {
	if userID == 0 {
		return false
	}
	snap, ok := SnapshotForUserFromRequestContext(ctx, userID)
	if !ok {
		return false
	}
	return IsCentralPlatformAdmin(snap)
}

func principalUserID(c *gin.Context) (uint, bool) {
	isAPIKey := IsAPIKeyPrincipal(c)
	val, ok := c.Get(rbacAppUserKey)
	if !ok || val == nil {
		if rawID, ok := c.Get("user_id"); ok {
			if s, ok := rawID.(string); ok {
				if id, err := strconv.ParseUint(s, 10, 64); err == nil {
					return uint(id), isAPIKey
				}
			}
		}
		return 0, isAPIKey
	}
	if usr, ok := val.(*contract.AppUser); ok && usr != nil {
		return usr.ID, isAPIKey
	}
	return 0, isAPIKey
}

func InjectTestAdminSnapshot(c *gin.Context, userID uint) {
	c.Set(rbacSnapshotKey, &rbac.Snapshot{
		UserID: userID,
		Permissions: map[string]map[string]bool{
			"platform:": {
				rbac.PermAdminUsersManage:     true,
				rbac.PermAdminWorkspaceManage: true,
			},
		},
	})
}
