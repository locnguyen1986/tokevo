package usage

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"tokevo/contract"
	"tokevo/core/internal/domain/usage/tokenusage"
	middlewares "tokevo/core/internal/middleware"
)

type UsageRoute struct {
	handler     *UsageHandler
	authHandler contract.AuthGate
	rbacMW      *middlewares.RBACMiddlewares
}

func NewUsageRoute(handler *UsageHandler, authHandler contract.AuthGate, rbacMW *middlewares.RBACMiddlewares, _ tokenusage.BillingStatusWired) *UsageRoute {
	return &UsageRoute{
		handler:     handler,
		authHandler: authHandler,
		rbacMW:      rbacMW,
	}
}

func (r *UsageRoute) RegisterRouter(router gin.IRouter) {
	reg := contract.NewRegistrar(router.Group("/usage"), nil, contract.ServiceCore, nil)
	policy := contract.RoutePolicy{
		AuthzKind:       contract.AuthzAuthOnly,
		TargetAuthzKind: contract.AuthzAuthOnly,
		ScopeKind:       contract.ScopeNone,
		ScopeSource:     contract.ScopeNotApplicable,
	}
	mw := r.authHandler.RequireAuth()

	reg.Register(http.MethodGet, "/me", policy, r.handler.GetMyUsage, mw)
	reg.Register(http.MethodGet, "/me/daily", policy, r.handler.GetMyDailyUsage, mw)
	reg.Register(http.MethodGet, "/me/activity", policy, r.handler.GetMyActivityV2, mw)
	reg.Register(http.MethodGet, "/me/requests", policy, r.handler.ListMyRequests, mw)
	reg.Register(http.MethodGet, "/me/keys", policy, r.handler.GetMyKeyUsage, mw)
	reg.Register(http.MethodGet, "/me/keys/:apiKeyId", policy, r.handler.GetMyKeyDetail, mw)
	reg.Register(http.MethodGet, "/limits/current", policy, r.handler.GetCurrentUsageLimitStatus, mw)
	reg.Register(http.MethodGet, "/limits/mine", policy, r.handler.GetMyBudgets, mw)

	registerAnalyticsSurface(reg, "/me/analytics", policy, r.handler, r.handler.MeAnalyticsSurface(), mw)
	registerMeInsights(reg, "/me/analytics", policy, r.handler, r.handler.MeInsightsSurface(), mw)
	reg.Register(http.MethodGet, "/me/teams", policy, r.handler.GetMyTeams, mw)
	registerAnalyticsSurface(reg, "/teams/:teamId/analytics", policy, r.handler, r.handler.TeamAnalyticsSurface(), mw)
	registerAnalyticsSurface(reg, "/active-org/analytics", policy, r.handler, r.handler.OrgMemberAnalyticsSurface(), mw)

	reg.Register(http.MethodGet, "/active-org", policy, r.handler.GetActiveOrgMemberUsage, mw)
	reg.Register(http.MethodGet, "/active-org/trends/daily", policy, r.handler.GetActiveOrgMemberUsageTrends, mw)
	reg.Register(http.MethodGet, "/active-org/members", policy, r.handler.GetActiveOrgMemberUsageMembers, mw)
}

func registerMeInsights(reg *contract.Registrar, prefix string, policy contract.RoutePolicy, h *UsageHandler, s analyticsSurface, mw ...gin.HandlerFunc) {
	reg.Register(http.MethodGet, prefix+"/activity/summary", policy, h.SessionsSummary(s), mw...)
	reg.Register(http.MethodGet, prefix+"/activity/heatmap", policy, h.SessionsHeatmap(s), mw...)
	reg.Register(http.MethodGet, prefix+"/activity/digest", policy, h.ActivityDigest(s), mw...)
	reg.Register(http.MethodGet, prefix+"/sessions", policy, h.SessionsList(s), mw...)
	reg.Register(http.MethodGet, prefix+"/sessions/:sessionId", policy, h.SessionDetail(s), mw...)
	reg.Register(http.MethodGet, prefix+"/sessions/:sessionId/timeline", policy, h.SessionTimeline(s), mw...)
	reg.Register(http.MethodGet, prefix+"/sessions/:sessionId/summary", policy, h.SessionSummaryDetail(s), mw...)
}

func registerAnalyticsSurface(reg *contract.Registrar, prefix string, policy contract.RoutePolicy, h *UsageHandler, s analyticsSurface, mw ...gin.HandlerFunc) {
	reg.Register(http.MethodGet, prefix+"/summary", policy, h.AnalyticsSummary(s), mw...)
	reg.Register(http.MethodGet, prefix+"/series", policy, h.AnalyticsSeries(s), mw...)
	reg.Register(http.MethodGet, prefix+"/breakdown", policy, h.AnalyticsBreakdown(s), mw...)
	reg.Register(http.MethodGet, prefix+"/reliability", policy, h.AnalyticsReliability(s), mw...)
	reg.Register(http.MethodGet, prefix+"/reliability/series", policy, h.AnalyticsReliabilitySeries(s), mw...)
	reg.Register(http.MethodGet, prefix+"/value", policy, h.AnalyticsValue(s), mw...)
	reg.Register(http.MethodGet, prefix+"/waste", policy, h.AnalyticsWaste(s), mw...)
	reg.Register(http.MethodGet, prefix+"/forecast", policy, h.AnalyticsForecast(s), mw...)
	reg.Register(http.MethodGet, prefix+"/cache", policy, h.AnalyticsCache(s), mw...)
	reg.Register(http.MethodGet, prefix+"/tools", policy, h.AnalyticsTools(s), mw...)
	reg.Register(http.MethodGet, prefix+"/routing", policy, h.AnalyticsRouting(s), mw...)
	reg.Register(http.MethodGet, prefix+"/export/focus", policy, h.AnalyticsExportFocus(s), mw...)
	if s.requests {
		reg.Register(http.MethodGet, prefix+"/requests", policy, h.AnalyticsRequests(s), mw...)
	}
	if s.costToServe {
		reg.Register(http.MethodGet, prefix+"/cost-to-serve", policy, h.AnalyticsCostToServe(s), mw...)
	}
	if s.insights {
		reg.Register(http.MethodGet, prefix+"/activity/summary", policy, h.SessionsSummary(s), mw...)
		reg.Register(http.MethodGet, prefix+"/activity/heatmap", policy, h.SessionsHeatmap(s), mw...)
	}
	if s.insights && s.sessions {
		reg.Register(http.MethodGet, prefix+"/sessions", policy, h.SessionsList(s), mw...)
		reg.Register(http.MethodGet, prefix+"/sessions/:sessionId", policy, h.SessionDetail(s), mw...)
		reg.Register(http.MethodGet, prefix+"/sessions/:sessionId/timeline", policy, h.SessionTimeline(s), mw...)
		reg.Register(http.MethodGet, prefix+"/activity/members", policy, h.SessionsMembers(s), mw...)
		reg.Register(http.MethodGet, prefix+"/activity/series", policy, h.SessionsSeries(s), mw...)
		reg.Register(http.MethodGet, prefix+"/activity/insights", policy, h.SessionsInsights(s), mw...)
		reg.Register(http.MethodGet, prefix+"/sessions/:sessionId/summary", policy, h.SessionSummaryDetail(s), mw...)
		reg.Register(http.MethodGet, prefix+"/activity/digest", policy, h.ActivityDigest(s), mw...)
		reg.Register(http.MethodPost, prefix+"/activity/digest/regenerate", policy, h.ActivityDigestRegenerate(s), mw...)
	}
}

func RegisterAnalyticsSurface(reg *contract.Registrar, prefix string, policy contract.RoutePolicy, h *UsageHandler, s analyticsSurface, mw ...gin.HandlerFunc) {
	registerAnalyticsSurface(reg, prefix, policy, h, s, mw...)
}
