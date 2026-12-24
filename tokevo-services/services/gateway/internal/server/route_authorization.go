package server

import (
	"errors"
	"net/http"
	"strings"

	"tokevo/contract"
)

const permissionAuthenticated = "auth.authenticated"

var errMissingAuthorizationScope = errors.New("authorization scope is required")

func coreAuthorizationRequest(r *http.Request, scope requestScope) (contract.AuthorizationCheckRequest, error) {
	path := coreAuthorizationPath(r)
	return gatewayAuthorizationRequest(contract.ServiceCore, r.Method, path, scope)
}

func gatewayAuthorizationRequest(defaultService contract.Service, method, path string, scope requestScope) (contract.AuthorizationCheckRequest, error) {
	policy, _ := matchRoutePolicy(method, path)
	service := policy.Service
	if service == "" {
		service = defaultService
	}
	base := contract.AuthorizationCheckRequest{
		Service:        service,
		Method:         strings.ToUpper(strings.TrimSpace(method)),
		Path:           path,
		Scope:          contract.ScopeRef{Kind: scope.Kind, ID: scope.ID},
		OrganizationID: scope.OrganizationID,
		ParentTeamID:   scope.ParentTeamID,
	}
	if strings.TrimSpace(policy.Permission) == "" || policy.PurposeBased {
		base.Scope = contract.ScopeRef{Kind: contract.ScopeNone}
		if policy.ScopeKind != "" {
			base.Scope.Kind = policy.ScopeKind
		}
		base.OrganizationID = 0
		base.ParentTeamID = 0
		if policy.PurposeBased {
			base.Permission = contract.PurposeCoreAccess
		}
		return base, nil
	}
	if policy.ScopeKind != "" {
		base.Scope.Kind = policy.ScopeKind
		if policy.ScopeSource == contract.ScopeStatic {
			base.Scope.ID = 0
			base.OrganizationID = 0
			base.ParentTeamID = 0
		}
	}

	base.Permission = policy.Permission
	return base, nil
}

func coreAuthorizationPath(r *http.Request) string {
	if r == nil || r.URL == nil {
		return ""
	}
	path := r.URL.Path
	if strings.HasPrefix(path, "/api/core") {
		path = "/v1" + strings.TrimPrefix(path, "/api/core")
		if path == "/v1" {
			path = "/v1/"
		}
	}
	return path
}

func isReadMethod(method string) bool {
	switch strings.ToUpper(strings.TrimSpace(method)) {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return true
	default:
		return false
	}
}

func signedScope(authzReq contract.AuthorizationCheckRequest, authzResp contract.AuthorizationCheckResponse) requestScope {
	scope := requestScope{Kind: authzReq.Scope.Kind}
	if scope.Kind == contract.ScopePlatform || strings.TrimSpace(authzReq.Permission) == "" || !authzResp.Allowed {
		return scope
	}
	switch scope.Kind {
	case contract.ScopeOrg:
		scope.ID = authzReq.Scope.ID
		scope.OrganizationID = authzReq.Scope.ID
	case contract.ScopeTeam:
		scope.ID = authzReq.Scope.ID
		scope.ParentTeamID = authzReq.Scope.ID
	default:
	}
	if scope.OrganizationID == 0 && authzReq.OrganizationID == authzResp.OrganizationID {
		scope.OrganizationID = authzResp.OrganizationID
	}
	return scope
}

func delegationPermissions(authzReq contract.AuthorizationCheckRequest, authzResp contract.AuthorizationCheckResponse) []string {
	if len(authzResp.Permissions) > 0 {
		return compactNonEmpty(authzResp.Permissions)
	}
	if strings.TrimSpace(authzResp.Permission) != "" {
		return []string{strings.TrimSpace(authzResp.Permission)}
	}
	if strings.TrimSpace(authzReq.Permission) != "" {
		return []string{strings.TrimSpace(authzReq.Permission)}
	}
	return []string{permissionAuthenticated}
}

func compactNonEmpty(values []string) []string {
	out := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value != "" {
			out = append(out, value)
		}
	}
	return out
}
