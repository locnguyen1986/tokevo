package server

import (
	"net/http"
	"sort"
	"strings"

	"tokevo/contract"
)

type gatewayRoutePolicy struct {
	Service contract.Service

	Method string

	ExactPath       string
	PathPrefix      string
	ParameterSuffix string

	Permission string

	ScopeKind   contract.ScopeKind
	ScopeSource contract.ScopeSource
	ScopeParam  string

	KeyClass contract.KeyClass

	Class routeClass

	Public bool

	PurposeBased bool
}

var gatewayRoutePolicies = []gatewayRoutePolicy{
	{Service: contract.ServiceCore, Method: http.MethodGet, ExactPath: "/v1/me/mcp-activity", ScopeKind: contract.ScopeOrg, ScopeSource: contract.ScopeStatic},
	{Service: contract.ServiceCore, Method: http.MethodGet, ExactPath: "/v1/admin/active-org/mcp-activity", Permission: "org.admin", ScopeKind: contract.ScopeOrg, ScopeSource: contract.ScopeStatic},
	{Service: contract.ServiceAuth, Method: http.MethodPut, ExactPath: "/auth/mcp/organization-settings", Permission: "org.admin", ScopeKind: contract.ScopeOrg, ScopeSource: contract.ScopeFromBody, ScopeParam: "organization_id"},
	{Service: contract.ServiceAuth, Method: http.MethodPut, ExactPath: "/api/auth/mcp/organization-settings", Permission: "org.admin", ScopeKind: contract.ScopeOrg, ScopeSource: contract.ScopeFromBody, ScopeParam: "organization_id"},
	{Service: contract.ServiceCore, ExactPath: "/v1/mcp", ScopeKind: contract.ScopeOrg, ScopeSource: contract.ScopeStatic},
	{Service: contract.ServiceAuth, Method: http.MethodGet, ExactPath: "/.well-known/oauth-authorization-server", Public: true},
	{Service: contract.ServiceAuth, Method: http.MethodGet, ExactPath: "/.well-known/oauth-protected-resource/v1/mcp", Public: true},
	{Service: contract.ServiceAuth, Method: http.MethodPost, ExactPath: "/auth/mcp/register", Public: true},
	{Service: contract.ServiceAuth, Method: http.MethodPost, ExactPath: "/api/auth/mcp/register", Public: true},
	{Service: contract.ServiceCore, PathPrefix: "/swagger", Public: true},
	{Service: contract.ServiceCore, PathPrefix: "/api/swagger", Public: true},
	{Service: contract.ServiceCore, Method: http.MethodGet, ExactPath: "/v1/auth-config", Public: true},
	{Service: contract.ServiceCore, Method: http.MethodPost, ExactPath: "/v1/auth/oidc/token", Public: true},
	{Service: contract.ServiceCore, Method: http.MethodGet, ExactPath: "/v1/version", Public: true},
	{Service: contract.ServiceCore, Method: http.MethodGet, ExactPath: "/v1/status", Public: true},
	{Service: contract.ServiceCore, Method: http.MethodGet, ExactPath: "/v1/healthz", Public: true},
	{Service: contract.ServiceCore, Method: http.MethodGet, ExactPath: "/v1/readyz", Public: true},
	{Service: contract.ServiceCore, Method: http.MethodGet, ExactPath: "/healthcheck", Public: true},

	{Service: contract.ServiceAuth, Method: http.MethodGet, ExactPath: "/v1/me/identity"},
	{Service: contract.ServiceAuth, Method: http.MethodGet, ExactPath: "/v1/me/permissions"},
	{Service: contract.ServiceAuth, Method: http.MethodGet, ExactPath: "/v1/me/organizations"},
	{Service: contract.ServiceAuth, Method: http.MethodPut, ExactPath: "/v1/me/active-organization"},
	{Service: contract.ServiceCore, Method: http.MethodPost, ExactPath: "/v1/me/bootstrap"},
	{Service: contract.ServiceCore, Method: http.MethodGet, ExactPath: "/v1/me/org-provider-models"},
	{Service: contract.ServiceCore, PathPrefix: "/v1/invites/",
		ScopeKind: contract.ScopeNone, ScopeSource: contract.ScopeNotApplicable},

	{Service: contract.ServiceCore, PathPrefix: "/v1/internal/", PurposeBased: true},
	{Service: contract.ServiceCore, PathPrefix: "/v1/admin/rbac", Permission: "org.admin",
		ScopeKind: contract.ScopeOrg, ScopeSource: contract.ScopeStatic},
	{Service: contract.ServiceCore, PathPrefix: "/v1/admin/providers", Permission: "admin.models.manage",
		ScopeKind: contract.ScopePlatform, ScopeSource: contract.ScopeStatic},
	{Service: contract.ServiceCore, PathPrefix: "/v1/admin/models", Permission: "admin.models.manage",
		ScopeKind: contract.ScopePlatform, ScopeSource: contract.ScopeStatic},
	{Service: contract.ServiceCore, PathPrefix: "/v1/admin/active-org/usage", Permission: "org.usage_limits.manage",
		ScopeKind: contract.ScopeOrg, ScopeSource: contract.ScopeStatic},
	{Service: contract.ServiceCore, PathPrefix: "/v1/admin/active-org/usage-limits/webhook", Permission: "org.usage_limits.manage",
		ScopeKind: contract.ScopeOrg, ScopeSource: contract.ScopeStatic, KeyClass: contract.KeyClassManagement},
	{Service: contract.ServiceCore, PathPrefix: "/v1/admin/active-org/usage/analytics/activity", Permission: "org.admin",
		ScopeKind: contract.ScopeOrg, ScopeSource: contract.ScopeStatic},
	{Service: contract.ServiceCore, PathPrefix: "/v1/admin/active-org/usage/analytics/sessions", Permission: "org.admin",
		ScopeKind: contract.ScopeOrg, ScopeSource: contract.ScopeStatic},
	{Service: contract.ServiceCore, Method: http.MethodGet, ExactPath: "/v1/admin/active-org/members", Permission: "org.members.view",
		ScopeKind: contract.ScopeOrg, ScopeSource: contract.ScopeStatic},
	{Service: contract.ServiceCore, Method: http.MethodGet, ExactPath: "/v1/admin/active-org/teams", Permission: "org.members.view",
		ScopeKind: contract.ScopeOrg, ScopeSource: contract.ScopeStatic},
	{Service: contract.ServiceCore, Method: http.MethodGet, PathPrefix: "/v1/admin/active-org/teams/", Permission: "org.members.view",
		ScopeKind: contract.ScopeOrg, ScopeSource: contract.ScopeStatic},
	{Service: contract.ServiceCore, Method: http.MethodGet, ExactPath: "/v1/admin/active-org/team-kinds", Permission: "org.members.view",
		ScopeKind: contract.ScopeOrg, ScopeSource: contract.ScopeStatic},
	{Service: contract.ServiceCore, PathPrefix: "/v1/admin/active-org/provider-credentials", Permission: "org.providers.manage",
		ScopeKind: contract.ScopeOrg, ScopeSource: contract.ScopeStatic, KeyClass: contract.KeyClassManagement},
	{Service: contract.ServiceCore, PathPrefix: "/v1/admin/active-org/byok-templates", Permission: "org.providers.manage",
		ScopeKind: contract.ScopeOrg, ScopeSource: contract.ScopeStatic, KeyClass: contract.KeyClassManagement},
	{Service: contract.ServiceCore, PathPrefix: "/v1/admin/active-org/model-prices", Permission: "org.models.manage",
		ScopeKind: contract.ScopeOrg, ScopeSource: contract.ScopeStatic, KeyClass: contract.KeyClassManagement},
	{Service: contract.ServiceCore, Method: http.MethodGet, ExactPath: "/v1/admin/active-org/byok/usage", Permission: "org.billing.view",
		ScopeKind: contract.ScopeOrg, ScopeSource: contract.ScopeStatic, KeyClass: contract.KeyClassManagement},
	{Service: contract.ServiceCore, Method: http.MethodGet, ExactPath: "/v1/admin/active-org/byok/budget-usage", Permission: "org.usage_limits.manage",
		ScopeKind: contract.ScopeOrg, ScopeSource: contract.ScopeStatic, KeyClass: contract.KeyClassManagement},
	{Service: contract.ServiceCore, PathPrefix: "/v1/admin/active-org/capture-", Permission: "org.admin",
		ScopeKind: contract.ScopeOrg, ScopeSource: contract.ScopeStatic, KeyClass: contract.KeyClassManagement},
	{Service: contract.ServiceCore, PathPrefix: "/v1/admin/active-org/captures", Permission: "org.admin",
		ScopeKind: contract.ScopeOrg, ScopeSource: contract.ScopeStatic, KeyClass: contract.KeyClassManagement},
	{Service: contract.ServiceCore, PathPrefix: "/v1/me/captures",
		ScopeKind: contract.ScopeOrg, ScopeSource: contract.ScopeStatic, KeyClass: contract.KeyClassManagement},
	{Service: contract.ServiceCore, PathPrefix: "/v1/admin/active-org/usage-report", Permission: "org.admin",
		ScopeKind: contract.ScopeOrg, ScopeSource: contract.ScopeStatic, KeyClass: contract.KeyClassManagement},
	{Service: contract.ServiceCore, PathPrefix: "/v1/admin/active-org/prompts", Permission: "org.admin",
		ScopeKind: contract.ScopeOrg, ScopeSource: contract.ScopeStatic, KeyClass: contract.KeyClassManagement},
	{Service: contract.ServiceCore, PathPrefix: "/v1/admin/active-org/projects", Permission: "org.admin",
		ScopeKind: contract.ScopeOrg, ScopeSource: contract.ScopeStatic, KeyClass: contract.KeyClassManagement},
	{Service: contract.ServiceCore, Method: http.MethodGet, ExactPath: "/v1/admin/active-org/workload-runs", Permission: "org.admin",
		ScopeKind: contract.ScopeOrg, ScopeSource: contract.ScopeStatic, KeyClass: contract.KeyClassManagement},
	{Service: contract.ServiceCore, PathPrefix: "/v1/admin/active-org/weekly-summary", Permission: "org.admin",
		ScopeKind: contract.ScopeOrg, ScopeSource: contract.ScopeStatic, KeyClass: contract.KeyClassManagement},
	{Service: contract.ServiceCore, PathPrefix: "/v1/admin/active-org/guardrail", Permission: "org.admin",
		ScopeKind: contract.ScopeOrg, ScopeSource: contract.ScopeStatic, KeyClass: contract.KeyClassManagement},
	{Service: contract.ServiceCore, Method: http.MethodPost, PathPrefix: "/v1/admin/active-org/members/", Permission: "org.admin",
		ScopeKind: contract.ScopeOrg, ScopeSource: contract.ScopeStatic},
	{Service: contract.ServiceCore, PathPrefix: "/v1/admin/active-org", Permission: "org.admin",
		ScopeKind: contract.ScopeOrg, ScopeSource: contract.ScopeStatic},
	{Service: contract.ServiceCore, PathPrefix: "/v1/admin/users", Permission: "admin.users.manage",
		ScopeKind: contract.ScopePlatform, ScopeSource: contract.ScopeStatic},
	{Service: contract.ServiceCore, PathPrefix: "/v1/admin/directory", Permission: "admin.users.manage",
		ScopeKind: contract.ScopePlatform, ScopeSource: contract.ScopeStatic},
	{Service: contract.ServiceCore, PathPrefix: "/v1/admin/audit", Permission: "admin.users.manage",
		ScopeKind: contract.ScopePlatform, ScopeSource: contract.ScopeStatic},
	{Service: contract.ServiceCore, PathPrefix: "/v1/admin/organizations", Permission: "admin.workspace.manage",
		ScopeKind: contract.ScopePlatform, ScopeSource: contract.ScopeStatic},
	{Service: contract.ServiceCore, PathPrefix: "/v1/admin/analytics", Permission: "admin.workspace.manage",
		ScopeKind: contract.ScopePlatform, ScopeSource: contract.ScopeStatic},
	{Service: contract.ServiceCore, PathPrefix: "/v1/admin/billing/pricing-breakers", Permission: "admin.workspace.manage",
		ScopeKind: contract.ScopePlatform, ScopeSource: contract.ScopeStatic},
	{Service: contract.ServiceCore, ExactPath: "/v1/admin/config", Permission: "admin.settings.manage",
		ScopeKind: contract.ScopePlatform, ScopeSource: contract.ScopeStatic},
	{Service: contract.ServiceCore, PathPrefix: "/v1/admin/config/", Permission: "admin.settings.manage",
		ScopeKind: contract.ScopePlatform, ScopeSource: contract.ScopeStatic},
	{Service: contract.ServiceCore, Method: http.MethodGet, ExactPath: "/v1/admin/status", Permission: "admin.settings.manage",
		ScopeKind: contract.ScopePlatform, ScopeSource: contract.ScopeStatic},
	{Service: contract.ServiceCore, ExactPath: "/v1/admin/traffic-policy", Permission: "admin.settings.manage",
		ScopeKind: contract.ScopePlatform, ScopeSource: contract.ScopeStatic},
	{Service: contract.ServiceCore, PathPrefix: "/v1/admin/traffic-policy/", Permission: "admin.settings.manage",
		ScopeKind: contract.ScopePlatform, ScopeSource: contract.ScopeStatic},
	{Service: contract.ServiceCore, ExactPath: "/v1/admin/audio-settings", Permission: "admin.settings.manage",
		ScopeKind: contract.ScopePlatform, ScopeSource: contract.ScopeStatic},
	{Service: contract.ServiceCore, PathPrefix: "/v1/admin/audio-settings/", Permission: "admin.settings.manage",
		ScopeKind: contract.ScopePlatform, ScopeSource: contract.ScopeStatic},
	{Service: contract.ServiceCore, ExactPath: "/v1/admin/sign-in-methods", Permission: "admin.settings.manage",
		ScopeKind: contract.ScopePlatform, ScopeSource: contract.ScopeStatic},
	{Service: contract.ServiceCore, PathPrefix: "/v1/admin/sign-in-methods/", Permission: "admin.settings.manage",
		ScopeKind: contract.ScopePlatform, ScopeSource: contract.ScopeStatic},
	{Service: contract.ServiceCore, PathPrefix: "/v1/admin", Permission: "admin.workspace.manage",
		ScopeKind: contract.ScopePlatform, ScopeSource: contract.ScopeStatic},

	{Service: contract.ServiceCore, Method: http.MethodPost, PathPrefix: "/v1/connect/computers/", Class: classUpload,
		ScopeKind: contract.ScopeOrg, ScopeSource: contract.ScopeStatic},
	{Service: contract.ServiceCore, PathPrefix: "/v1/connect/",
		ScopeKind: contract.ScopeOrg, ScopeSource: contract.ScopeStatic},

	{Service: contract.ServiceCore, Method: http.MethodGet, PathPrefix: "/v1/prompts",
		ScopeKind: contract.ScopeOrg, ScopeSource: contract.ScopeStatic},

	{Service: contract.ServiceCore, Method: http.MethodGet, ExactPath: "/v1/generation",
		ScopeKind: contract.ScopeOrg, ScopeSource: contract.ScopeStatic},
	{Service: contract.ServiceCore, Method: http.MethodGet, ExactPath: "/v1/generations",
		ScopeKind: contract.ScopeOrg, ScopeSource: contract.ScopeStatic},

	{Service: contract.ServiceBilling, Method: http.MethodPost,
		ExactPath: "/v1/billing/webhooks/stripe", Public: true},
	{Service: contract.ServiceBilling, Method: http.MethodPost,
		ExactPath: "/v1/billing/webhooks/airwallex", Public: true},
	{Service: contract.ServiceBilling, Method: http.MethodGet,
		PathPrefix: "/v1/billing/checkout/", Public: true},

	{Service: contract.ServiceBilling, Method: http.MethodGet, PathPrefix: "/v1/billing", Permission: "org.billing.view",
		ScopeKind: contract.ScopeOrg, ScopeSource: contract.ScopeStatic},
	{Service: contract.ServiceBilling, Method: http.MethodHead, PathPrefix: "/v1/billing", Permission: "org.billing.view",
		ScopeKind: contract.ScopeOrg, ScopeSource: contract.ScopeStatic},
	{Service: contract.ServiceBilling, PathPrefix: "/v1/billing", Permission: "org.billing.manage",
		ScopeKind: contract.ScopeOrg, ScopeSource: contract.ScopeStatic, KeyClass: contract.KeyClassManagement},

	{Service: contract.ServiceCore, PathPrefix: "/v1/media", Class: classUpload,
		ScopeKind: contract.ScopeNone, ScopeSource: contract.ScopeStatic},
	{Service: contract.ServiceCore, PathPrefix: "/v1/files", Class: classUpload,
		ScopeKind: contract.ScopeNone, ScopeSource: contract.ScopeStatic},

	{Service: contract.ServiceCore, Method: http.MethodGet, PathPrefix: "/v1/models",
		ScopeKind: contract.ScopeOrg, ScopeSource: contract.ScopeStatic},

	{Service: contract.ServiceCore, PathPrefix: "/v1/usage/me",
		ScopeKind: contract.ScopeOrg, ScopeSource: contract.ScopeStatic},
	{Service: contract.ServiceCore, PathPrefix: "/v1/usage/limits/",
		ScopeKind: contract.ScopeOrg, ScopeSource: contract.ScopeStatic},
	{Service: contract.ServiceCore, PathPrefix: "/v1/usage/teams/",
		ScopeKind: contract.ScopeOrg, ScopeSource: contract.ScopeStatic},
	{Service: contract.ServiceCore, Method: http.MethodGet, ExactPath: "/v1/usage/active-org/projects",
		ScopeKind: contract.ScopeOrg, ScopeSource: contract.ScopeStatic},
	{Service: contract.ServiceCore, PathPrefix: "/v1/usage/active-org",
		ScopeKind: contract.ScopeOrg, ScopeSource: contract.ScopeStatic},
	{Service: contract.ServiceCore, PathPrefix: "/v1/workload-experiments/", Method: "POST", Permission: "org.outcomes.verify", ScopeKind: contract.ScopeOrg, ScopeSource: contract.ScopeStatic, KeyClass: contract.KeyClassManagement},
	{Service: contract.ServiceCore, PathPrefix: "/v1/workload-experiments", Method: "POST", Permission: "org.outcomes.report", ScopeKind: contract.ScopeOrg, ScopeSource: contract.ScopeStatic, KeyClass: contract.KeyClassManagement},
	{Service: contract.ServiceCore, PathPrefix: "/v1/workload-experiments", ScopeKind: contract.ScopeOrg, ScopeSource: contract.ScopeStatic, KeyClass: contract.KeyClassManagement},

	{Service: contract.ServiceCore, ExactPath: "/v1/integrations/github/webhook", Method: "POST", Public: true, ScopeKind: contract.ScopeNone, ScopeSource: contract.ScopeNotApplicable},
	{Service: contract.ServiceCore, PathPrefix: "/v1/integrations/github", Permission: "org.admin", ScopeKind: contract.ScopeOrg, ScopeSource: contract.ScopeStatic, KeyClass: contract.KeyClassManagement},

	{Service: contract.ServiceCore, PathPrefix: "/v1/outcomes/", ParameterSuffix: "/verify", Method: "POST", KeyClass: contract.KeyClassManagement, Permission: "org.outcomes.verify", ScopeKind: contract.ScopeOrg, ScopeSource: contract.ScopeStatic},
	{Service: contract.ServiceCore, ExactPath: "/v1/outcomes", Method: "POST", Permission: "org.outcomes.report", ScopeKind: contract.ScopeOrg, ScopeSource: contract.ScopeStatic},
	{Service: contract.ServiceCore, ExactPath: "/v1/workload-runs", Method: "POST", Permission: "org.outcomes.report", ScopeKind: contract.ScopeOrg, ScopeSource: contract.ScopeStatic},
	{Service: contract.ServiceCore, PathPrefix: "/v1/workload-runs/", ParameterSuffix: "/end", Method: "POST", Permission: "org.outcomes.report", ScopeKind: contract.ScopeOrg, ScopeSource: contract.ScopeStatic},
	{Service: contract.ServiceCore, PathPrefix: "/v1/workload-runs/", Method: "GET", ScopeKind: contract.ScopeOrg, ScopeSource: contract.ScopeStatic},
	{Service: contract.ServiceCore, ExactPath: "/v1/outcomes", Method: "GET",
		ScopeKind: contract.ScopeOrg, ScopeSource: contract.ScopeStatic},

	{Service: contract.ServiceCore, ExactPath: "/v1/usage",
		ScopeKind: contract.ScopePlatform, ScopeSource: contract.ScopeStatic},
	{Service: contract.ServiceCore, ExactPath: "/v1/usage/by-organization",
		ScopeKind: contract.ScopePlatform, ScopeSource: contract.ScopeStatic},
	{Service: contract.ServiceCore, ExactPath: "/v1/usage/stats",
		ScopeKind: contract.ScopePlatform, ScopeSource: contract.ScopeStatic},
	{Service: contract.ServiceCore, ExactPath: "/v1/usage/statistics",
		ScopeKind: contract.ScopePlatform, ScopeSource: contract.ScopeStatic},
	{Service: contract.ServiceCore, ExactPath: "/v1/usage/leaderboard",
		ScopeKind: contract.ScopePlatform, ScopeSource: contract.ScopeStatic},
	{Service: contract.ServiceCore, ExactPath: "/v1/usage/users",
		ScopeKind: contract.ScopePlatform, ScopeSource: contract.ScopeStatic},
	{Service: contract.ServiceCore, PathPrefix: "/v1/usage/organizations/",
		ScopeKind: contract.ScopePlatform, ScopeSource: contract.ScopeStatic},
	{Service: contract.ServiceCore, PathPrefix: "/v1/usage/trends/",
		ScopeKind: contract.ScopePlatform, ScopeSource: contract.ScopeStatic},
	{Service: contract.ServiceCore, PathPrefix: "/v1/usage/users/",
		ScopeKind: contract.ScopePlatform, ScopeSource: contract.ScopeStatic},

	{Service: contract.ServiceCore, PathPrefix: "/v1/chat/", KeyClass: contract.KeyClassInference, Class: classInference},
	{Service: contract.ServiceCore, Method: http.MethodGet, ExactPath: "/v1/agent-pool/launch-auth"},
	{Service: contract.ServiceCore, PathPrefix: "/v1/messages", KeyClass: contract.KeyClassInference, Class: classInference},
	{Service: contract.ServiceCore, PathPrefix: "/v1/responses", KeyClass: contract.KeyClassInference, Class: classInference},
	{Service: contract.ServiceCore, PathPrefix: "/v1/images", KeyClass: contract.KeyClassInference, Class: classInference},
	{Service: contract.ServiceCore, PathPrefix: "/v1/audio", KeyClass: contract.KeyClassInference, Class: classInference},
	{Service: contract.ServiceCore, PathPrefix: "/v1/realtime", KeyClass: contract.KeyClassInference, Class: classRealtime},
	{Service: contract.ServiceCore, PathPrefix: "/v1/systemone", KeyClass: contract.KeyClassInference, Class: classInference},
	{Service: contract.ServiceCore, PathPrefix: "/v1/web_search", KeyClass: contract.KeyClassInference, Class: classInference},
	{Service: contract.ServiceCore, PathPrefix: "/v1/web_fetch", KeyClass: contract.KeyClassInference, Class: classInference},
}

func administrative(p gatewayRoutePolicy) bool {
	path := p.ExactPath + p.PathPrefix
	return path == "/v1/admin" || strings.HasPrefix(path, "/v1/admin/") || p.ScopeKind == contract.ScopePlatform
}

func init() {
	for i := range gatewayRoutePolicies {
		if administrative(gatewayRoutePolicies[i]) {
			gatewayRoutePolicies[i].KeyClass = contract.KeyClassManagement
		}
	}
	sort.SliceStable(gatewayRoutePolicies, func(i, j int) bool {
		a, b := gatewayRoutePolicies[i], gatewayRoutePolicies[j]
		if (a.ExactPath != "") != (b.ExactPath != "") {
			return a.ExactPath != ""
		}
		return len(a.PathPrefix) > len(b.PathPrefix)
	})
}

func matchRoutePolicy(method, path string) (gatewayRoutePolicy, bool) {
	method = strings.ToUpper(strings.TrimSpace(method))
	path = strings.TrimSpace(path)
	for _, entry := range gatewayRoutePolicies {
		if entry.Method != "" && !strings.EqualFold(entry.Method, method) {
			continue
		}
		if entry.ExactPath != "" {
			if entry.ExactPath == path {
				return entry, true
			}
			continue
		}
		if entry.PathPrefix == "" {
			continue
		}
		if strings.HasPrefix(path, entry.PathPrefix) {
			if entry.ParameterSuffix != "" {
				tail := strings.TrimPrefix(path, entry.PathPrefix)
				if !strings.HasSuffix(tail, entry.ParameterSuffix) {
					continue
				}
				param := strings.TrimSuffix(tail, entry.ParameterSuffix)
				if param == "" || strings.Contains(param, "/") {
					continue
				}
			}
			return entry, true
		}
	}
	return gatewayRoutePolicy{}, false
}
