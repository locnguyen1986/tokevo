package admin

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"tokevo/contract"
	"tokevo/core/internal/config"
	"tokevo/core/internal/domain/people/rbac"
	authhandler "tokevo/core/internal/gateway/auth"
	billingadminhandler "tokevo/core/internal/handlers/billing/billingadmin"
	billingopshandler "tokevo/core/internal/handlers/billing/billingops"
	adminmodel "tokevo/core/internal/handlers/catalog/models"
	"tokevo/core/internal/handlers/content/captureadmin"
	"tokevo/core/internal/handlers/content/guardrailadmin"
	"tokevo/core/internal/handlers/content/prompts"
	"tokevo/core/internal/handlers/insights/projects"
	adminhandler "tokevo/core/internal/handlers/people/adminusers"
	"tokevo/core/internal/handlers/people/orgdomains"
	"tokevo/core/internal/handlers/people/orgsso"
	teamshandler "tokevo/core/internal/handlers/people/teams"
	adminconfighandler "tokevo/core/internal/handlers/platform/adminconfig"
	autosetuphandler "tokevo/core/internal/handlers/platform/autosetup"
	platformstatushandler "tokevo/core/internal/handlers/platform/platformstatus"
	claudepooladmin "tokevo/core/internal/handlers/routing/claudepooladmin"
	"tokevo/core/internal/handlers/routing/computers"
	"tokevo/core/internal/handlers/routing/evaladmin"
	"tokevo/core/internal/handlers/routing/modelrouteradmin"
	"tokevo/core/internal/handlers/routing/orgcredentials"
	"tokevo/core/internal/handlers/usage/usage"
	"tokevo/core/internal/handlers/usage/usagereports"
	middleware "tokevo/core/internal/middleware"
)

type AdminRoute struct {
	adminModelRoute      *adminmodel.AdminModelRoute
	adminProviderRoute   *adminmodel.AdminProviderRoute
	userHandler          *adminhandler.AdminUserHandler
	personHandler        *adminhandler.PersonHandler
	organizationHandler  *adminhandler.AdminOrganizationHandler
	impersonateHandler   *adminhandler.ImpersonateHandler
	orgInviteHandler     *adminhandler.OrgInviteHandler
	teamsHandler         *teamshandler.Handler
	usageHandler         *usage.UsageHandler
	inviteHandler        *adminhandler.InviteHandler
	adminConfigHandler   *adminconfighandler.Handler
	domainMappingHandler *adminhandler.Handler
	claudePoolHandler    *claudepooladmin.Handler
	modelRouterHandler   *modelrouteradmin.Handler
	autoSetupHandler     *autosetuphandler.Handler
	evalHandler          *evaladmin.Handler
	computerHandler      *computers.Handler
	promptHandler        *prompts.Handler
	projectHandler       *projects.Handler
	byokHandler          *orgcredentials.Handler
	captureHandler       *captureadmin.Handler
	usageReportsHandler  *usagereports.Handler
	guardrailHandler     *guardrailadmin.Handler
	orgDomainsHandler    *orgdomains.Handler
	orgSSOHandler        *orgsso.Handler
	statusHandler        *platformstatushandler.Handler
	rbacMW               *middleware.RBACMiddlewares
	billingOpsHandler    *billingopshandler.Handler
	pricingBreakers      *billingopshandler.BreakerHandler
	billingAdminHandler  *billingadminhandler.Handler
	authHandler          *authhandler.AuthHandler
}

func NewAdminRoute(
	cfg *config.Config,
	adminModelRoute *adminmodel.AdminModelRoute,
	adminProviderRoute *adminmodel.AdminProviderRoute,
	userHandler *adminhandler.AdminUserHandler,
	personHandler *adminhandler.PersonHandler,
	organizationHandler *adminhandler.AdminOrganizationHandler,
	impersonateHandler *adminhandler.ImpersonateHandler,
	orgInviteHandler *adminhandler.OrgInviteHandler,
	teamsHandler *teamshandler.Handler,
	usageHandler *usage.UsageHandler,
	inviteHandler *adminhandler.InviteHandler,
	adminConfigHandler *adminconfighandler.Handler,
	domainMappingHandler *adminhandler.Handler,
	claudePoolHandler *claudepooladmin.Handler,
	modelRouterHandler *modelrouteradmin.Handler,
	autoSetupHandler *autosetuphandler.Handler,
	evalHandler *evaladmin.Handler,
	computerHandler *computers.Handler,
	promptHandler *prompts.Handler,
	projectHandler *projects.Handler,
	byokHandler *orgcredentials.Handler,
	captureHandler *captureadmin.Handler,
	usageReportsHandler *usagereports.Handler,
	guardrailHandler *guardrailadmin.Handler,
	orgDomainsHandler *orgdomains.Handler,
	orgSSOHandler *orgsso.Handler,
	statusHandler *platformstatushandler.Handler,
	rbacMW *middleware.RBACMiddlewares,
	billingOpsHandler *billingopshandler.Handler,
	pricingBreakers *billingopshandler.BreakerHandler,
	billingAdminHandler *billingadminhandler.Handler,
	authHandler *authhandler.AuthHandler,
) *AdminRoute {
	return &AdminRoute{
		adminModelRoute:      adminModelRoute,
		adminProviderRoute:   adminProviderRoute,
		userHandler:          userHandler,
		personHandler:        personHandler,
		organizationHandler:  organizationHandler,
		orgInviteHandler:     orgInviteHandler,
		impersonateHandler:   impersonateHandler,
		teamsHandler:         teamsHandler,
		usageHandler:         usageHandler,
		inviteHandler:        inviteHandler,
		adminConfigHandler:   adminConfigHandler,
		domainMappingHandler: domainMappingHandler,
		claudePoolHandler:    claudePoolHandler,
		modelRouterHandler:   modelRouterHandler,
		autoSetupHandler:     autoSetupHandler,
		evalHandler:          evalHandler,
		computerHandler:      computerHandler,
		promptHandler:        promptHandler,
		projectHandler:       projectHandler,
		byokHandler:          byokHandler,
		captureHandler:       captureHandler,
		usageReportsHandler:  usageReportsHandler,
		guardrailHandler:     guardrailHandler,
		orgDomainsHandler:    orgDomainsHandler,
		orgSSOHandler:        orgSSOHandler,
		statusHandler:        statusHandler,
		rbacMW:               rbacMW,
		billingOpsHandler:    billingOpsHandler,
		pricingBreakers:      pricingBreakers,
		billingAdminHandler:  billingAdminHandler,
		authHandler:          authHandler,
	}
}

func (r *AdminRoute) RegisterRouter(router gin.IRouter) {
	adminGroup := router.Group("/admin")
	adminGroup.Use(middleware.RequireAdmin(), middleware.RateLimitMiddleware(100))

	gw := contract.NewRegistrar(adminGroup, nil, contract.ServiceGateway, nil)
	core := contract.NewRegistrar(adminGroup, nil, contract.ServiceCore, nil)

	authPolicy := contract.RoutePolicy{
		AuthzKind:       contract.AuthzAuthOnly,
		TargetAuthzKind: contract.AuthzAuthOnly,
		ScopeKind:       contract.ScopePlatform,
		ScopeSource:     contract.ScopeStatic,
	}
	authMW := r.authHandler.RequireAuth()

	selfServeOrgGroup := router.Group("/organizations")
	selfServeOrgGroup.Use(middleware.RateLimitMiddleware(100))
	selfServeOrg := contract.NewRegistrar(selfServeOrgGroup, nil, contract.ServiceCore, nil)
	selfServeOrgPolicy := contract.RoutePolicy{
		AuthzKind:       contract.AuthzAuthOnly,
		TargetAuthzKind: contract.AuthzAuthOnly,
		ScopeKind:       contract.ScopeNone,
		ScopeSource:     contract.ScopeNotApplicable,
	}
	selfServeOrg.Register(http.MethodGet, "", selfServeOrgPolicy, r.organizationHandler.ListOrganizationsSelfServe, authMW)
	selfServeOrg.Register(http.MethodPost, "", selfServeOrgPolicy, r.organizationHandler.CreateOrganizationSelfServe, authMW)

	if r.orgInviteHandler != nil {
		inviteGroup := router.Group("/invites")
		inviteGroup.Use(middleware.RateLimitMiddleware(100))
		inviteReg := contract.NewRegistrar(inviteGroup, nil, contract.ServiceCore, nil)
		inviteReg.Register(http.MethodGet, "/:token", selfServeOrgPolicy, r.orgInviteHandler.PreviewInvite, authMW)
		inviteReg.Register(http.MethodPost, "/:token/accept", selfServeOrgPolicy, r.orgInviteHandler.AcceptInvite, authMW)
	}
	orgAdminGroup := router.Group("/admin")
	orgAdminGroup.Use(middleware.RateLimitMiddleware(100))
	coreOrg := contract.NewRegistrar(orgAdminGroup, nil, contract.ServiceCore, nil)
	orgPolicy := contract.RoutePolicy{
		AuthzKind:       contract.AuthzAuthOnly,
		TargetAuthzKind: contract.AuthzAuthOnly,
		ScopeKind:       contract.ScopeOrg,
		ScopeSource:     contract.ScopeStatic,
	}

	r.adminModelRoute.RegisterRouter(adminGroup)
	r.adminProviderRoute.RegisterRouter(adminGroup)
	if r.modelRouterHandler != nil {
		routerPolicy := contract.RoutePolicy{
			AuthzKind:       contract.AuthzPermission,
			TargetAuthzKind: contract.AuthzPermission,
			ScopeKind:       contract.ScopePlatform,
			ScopeSource:     contract.ScopeStatic,
			Permission:      rbac.PermAdminModelsManage,
		}
		if r.autoSetupHandler != nil {
			core.Register(http.MethodPost, "/models/routing-setup", routerPolicy, r.autoSetupHandler.Routing,
				authMW, r.rbacMW.LoadAccessIntoContext(), r.rbacMW.RequirePermission(rbac.PermAdminModelsManage))
		}
		r.modelRouterHandler.RegisterRouter(core, routerPolicy,
			authMW, r.rbacMW.LoadAccessIntoContext(), r.rbacMW.RequirePermission(rbac.PermAdminModelsManage))
		if r.computerHandler != nil {
			r.computerHandler.RegisterAdminRouter(core, routerPolicy,
				authMW, r.rbacMW.LoadAccessIntoContext(), r.rbacMW.RequirePermission(rbac.PermAdminModelsManage))
		}
		if r.evalHandler != nil {
			r.evalHandler.RegisterRouter(core, routerPolicy,
				authMW, r.rbacMW.LoadAccessIntoContext(), r.rbacMW.RequirePermission(rbac.PermAdminModelsManage))
		}
	}

	budgetPolicy := orgPolicy
	budgetPolicy.AuthzKind = contract.AuthzPermission
	budgetPolicy.Permission = rbac.PermOrgUsageLimitsManage
	budgetAdmin := r.rbacMW.RequireOrgPermission(rbac.PermOrgUsageLimitsManage, func(c *gin.Context) uint {
		ar, ok := contract.AuthorizedRequestFromContext(c)
		if !ok || ar.Principal.OrgID <= 0 {
			return 0
		}
		return uint(ar.Principal.OrgID)
	})
	coreOrg.Register(http.MethodGet, "/active-org/usage-limits/workspace", budgetPolicy, r.usageHandler.GetOrgBudgetWorkspace, budgetAdmin)
	coreOrg.Register(http.MethodGet, "/active-org/usage-limits/webhook", budgetPolicy, r.usageHandler.BudgetWebhook, budgetAdmin)
	coreOrg.Register(http.MethodPut, "/active-org/usage-limits/webhook", budgetPolicy, r.usageHandler.BudgetWebhook, budgetAdmin)
	coreOrg.Register(http.MethodGet, "/active-org/usage-limits/policies", budgetPolicy, r.usageHandler.ListOrgUsageLimitPolicies, budgetAdmin)
	coreOrg.Register(http.MethodPost, "/active-org/usage-limits/policies", budgetPolicy, r.usageHandler.CreateOrgUsageLimitPolicy, budgetAdmin)
	coreOrg.Register(http.MethodPatch, "/active-org/usage-limits/policies/:policyId", budgetPolicy, r.usageHandler.UpdateOrgUsageLimitPolicy, budgetAdmin)
	coreOrg.Register(http.MethodDelete, "/active-org/usage-limits/policies/:policyId", budgetPolicy, r.usageHandler.DeleteOrgUsageLimitPolicy, budgetAdmin)
	coreOrg.Register(http.MethodPost, "/active-org/usage-limits/windows/:windowId/reset", budgetPolicy, r.usageHandler.ResetOrgUsageLimitWindow, budgetAdmin)
	coreOrg.Register(http.MethodPost, "/active-org/usage-limits/windows/:windowId/extend", budgetPolicy, r.usageHandler.ExtendOrgUsageLimitWindow, budgetAdmin)
	coreOrg.Register(http.MethodGet, "/active-org/usage-limits/effective", budgetPolicy, r.usageHandler.GetOrgEffectiveUsageLimits, budgetAdmin)
	coreOrg.Register(http.MethodPut, "/active-org/usage-limits/settings", budgetPolicy, r.usageHandler.UpdateOrgBudgetSettings, budgetAdmin)
	coreOrg.Register(http.MethodGet, "/active-org/usage-limits/policies/:policyId/events", budgetPolicy, r.usageHandler.ListOrgBudgetEvents, budgetAdmin)
	coreOrg.Register(http.MethodGet, "/active-org/usage-limits/policies/:policyId/breakdown", budgetPolicy, r.usageHandler.GetOrgBudgetBreakdown, budgetAdmin)
	coreOrg.Register(http.MethodGet, "/active-org/usage-limits/policies/:policyId/adjustments", budgetPolicy, r.usageHandler.ListOrgBudgetAdjustments, budgetAdmin)

	if r.byokHandler != nil {
		activeOrg := func(c *gin.Context) uint {
			ar, ok := contract.AuthorizedRequestFromContext(c)
			if !ok || ar.Principal.OrgID <= 0 {
				return 0
			}
			return uint(ar.Principal.OrgID)
		}
		keysPolicy := orgPolicy
		keysPolicy.AuthzKind = contract.AuthzPermission
		keysPolicy.Permission = rbac.PermOrgProvidersManage
		keysMW := r.rbacMW.RequireOrgPermission(rbac.PermOrgProvidersManage, activeOrg)
		pricesPolicy := orgPolicy
		pricesPolicy.AuthzKind = contract.AuthzPermission
		pricesPolicy.Permission = rbac.PermOrgModelsManage
		pricesMW := r.rbacMW.RequireOrgPermission(rbac.PermOrgModelsManage, activeOrg)
		usagePolicy := orgPolicy
		usagePolicy.AuthzKind = contract.AuthzPermission
		usagePolicy.Permission = rbac.PermOrgBillingView
		usageMW := r.rbacMW.RequireOrgPermission(rbac.PermOrgBillingView, activeOrg)
		b := r.byokHandler
		coreOrg.Register(http.MethodGet, "/active-org/provider-credentials", keysPolicy, b.List, keysMW)
		coreOrg.Register(http.MethodPost, "/active-org/provider-credentials", keysPolicy, b.Create, keysMW)
		coreOrg.Register(http.MethodPost, "/active-org/provider-credentials/discover", keysPolicy, b.Discover, keysMW)
		coreOrg.Register(http.MethodGet, "/active-org/provider-credentials/settings", keysPolicy, b.GetSettings, keysMW)
		coreOrg.Register(http.MethodPut, "/active-org/provider-credentials/settings", keysPolicy, b.UpdateSettings, keysMW)
		coreOrg.Register(http.MethodGet, "/active-org/provider-credentials/:credId", keysPolicy, b.Get, keysMW)
		coreOrg.Register(http.MethodPatch, "/active-org/provider-credentials/:credId", keysPolicy, b.Update, keysMW)
		coreOrg.Register(http.MethodDelete, "/active-org/provider-credentials/:credId", keysPolicy, b.Delete, keysMW)
		coreOrg.Register(http.MethodPost, "/active-org/provider-credentials/:credId/rotate", keysPolicy, b.Rotate, keysMW)
		coreOrg.Register(http.MethodPost, "/active-org/provider-credentials/:credId/test", keysPolicy, b.Test, keysMW)
		coreOrg.Register(http.MethodPut, "/active-org/provider-credentials/:credId/models", keysPolicy, b.ReplaceModels, keysMW)
		coreOrg.Register(http.MethodGet, "/active-org/byok-templates", keysPolicy, b.Templates, keysMW)
		coreOrg.Register(http.MethodGet, "/active-org/model-prices", pricesPolicy, b.Prices, pricesMW)
		coreOrg.Register(http.MethodPut, "/active-org/model-prices", pricesPolicy, b.SetPrice, pricesMW)
		coreOrg.Register(http.MethodDelete, "/active-org/model-prices", pricesPolicy, b.ClearPrice, pricesMW)
		coreOrg.Register(http.MethodGet, "/active-org/model-prices/preview", pricesPolicy, b.PreviewPrice, pricesMW)
		coreOrg.Register(http.MethodPost, "/active-org/model-prices/bulk-discount", pricesPolicy, b.BulkDiscount, pricesMW)
		coreOrg.Register(http.MethodGet, "/active-org/byok/usage", usagePolicy, b.Usage, usageMW)
		budgetPolicy := orgPolicy
		budgetPolicy.AuthzKind = contract.AuthzPermission
		budgetPolicy.Permission = rbac.PermOrgUsageLimitsManage
		coreOrg.Register(http.MethodGet, "/active-org/byok/budget-usage", budgetPolicy, b.BudgetSplit,
			r.rbacMW.RequireOrgPermission(rbac.PermOrgUsageLimitsManage, activeOrg))

		me := contract.NewRegistrar(router.Group("/me"), nil, contract.ServiceCore, nil)
		me.Register(http.MethodGet, "/org-provider-models", contract.RoutePolicy{
			AuthzKind:       contract.AuthzAuthOnly,
			TargetAuthzKind: contract.AuthzAuthOnly,
			ScopeKind:       contract.ScopeNone,
			ScopeSource:     contract.ScopeNotApplicable,
		}, b.MemberModels, authMW)
	}

	coreOrg.Register(http.MethodGet, "/active-org/usage", orgPolicy, r.usageHandler.GetOrgUsage)
	coreOrg.Register(http.MethodGet, "/active-org/usage/trends/daily", orgPolicy, r.usageHandler.GetOrgUsageTrends)
	coreOrg.Register(http.MethodGet, "/active-org/usage/members", orgPolicy, r.usageHandler.GetOrgUsageMembers)
	coreOrg.Register(http.MethodGet, "/active-org/usage/metrics", orgPolicy, r.usageHandler.OrgUsageMetrics)
	usage.RegisterAnalyticsSurface(coreOrg, "/active-org/usage/analytics", orgPolicy, r.usageHandler, r.usageHandler.OrgAdminAnalyticsSurface())

	peopleReadPolicy := orgPolicy
	peopleReadPolicy.AuthzKind = contract.AuthzPermission
	peopleReadPolicy.Permission = rbac.PermOrgMembersView
	peopleRead := r.rbacMW.RequireOrgPermission(rbac.PermOrgMembersView, func(c *gin.Context) uint {
		ar, ok := contract.AuthorizedRequestFromContext(c)
		if !ok || ar.Principal.OrgID <= 0 {
			return 0
		}
		return uint(ar.Principal.OrgID)
	})
	coreOrg.Register(http.MethodGet, "/active-org/teams", peopleReadPolicy, r.teamsHandler.ListTeams, peopleRead)
	coreOrg.Register(http.MethodPost, "/active-org/teams", orgPolicy, r.teamsHandler.CreateTeam)
	coreOrg.Register(http.MethodPatch, "/active-org/teams/:teamId", orgPolicy, r.teamsHandler.UpdateTeam)
	coreOrg.Register(http.MethodDelete, "/active-org/teams/:teamId", orgPolicy, r.teamsHandler.DeleteTeam)
	coreOrg.Register(http.MethodGet, "/active-org/teams/:teamId/members", peopleReadPolicy, r.teamsHandler.ListTeamMembers, peopleRead)
	coreOrg.Register(http.MethodPut, "/active-org/teams/:teamId/members/:userId", orgPolicy, r.teamsHandler.UpsertTeamMember)
	coreOrg.Register(http.MethodDelete, "/active-org/teams/:teamId/members/:userId", orgPolicy, r.teamsHandler.RemoveTeamMember)
	coreOrg.Register(http.MethodPost, "/active-org/teams/:teamId/transfer-ownership", orgPolicy, r.teamsHandler.TransferTeamOwnership)
	coreOrg.Register(http.MethodPost, "/active-org/teams/:teamId/move", orgPolicy, r.teamsHandler.MoveTeam)
	coreOrg.Register(http.MethodPost, "/active-org/teams/:teamId/archive", orgPolicy, r.teamsHandler.ArchiveTeam)
	coreOrg.Register(http.MethodPost, "/active-org/teams/:teamId/unarchive", orgPolicy, r.teamsHandler.UnarchiveTeam)
	coreOrg.Register(http.MethodGet, "/active-org/teams/:teamId/delete-impact", peopleReadPolicy, r.teamsHandler.DeleteImpact, peopleRead)
	coreOrg.Register(http.MethodGet, "/active-org/team-kinds", peopleReadPolicy, r.teamsHandler.ListKinds, peopleRead)
	coreOrg.Register(http.MethodPost, "/active-org/team-kinds", orgPolicy, r.teamsHandler.CreateKind)
	coreOrg.Register(http.MethodPatch, "/active-org/team-kinds/:kindId", orgPolicy, r.teamsHandler.UpdateKind)
	coreOrg.Register(http.MethodDelete, "/active-org/team-kinds/:kindId", orgPolicy, r.teamsHandler.ArchiveKind)

	coreOrg.Register(http.MethodGet, "/active-org/members", peopleReadPolicy, r.organizationHandler.ListActiveOrgMembers, peopleRead)
	suspendedMembersPolicy := orgPolicy
	suspendedMembersPolicy.AuthzKind = contract.AuthzPermission
	suspendedMembersPolicy.Permission = rbac.PermOrgAdmin
	orgAdminRead := r.rbacMW.RequireOrgPermission(rbac.PermOrgAdmin, func(c *gin.Context) uint {
		ar, ok := contract.AuthorizedRequestFromContext(c)
		if !ok || ar.Principal.OrgID <= 0 {
			return 0
		}
		return uint(ar.Principal.OrgID)
	})
	coreOrg.Register(http.MethodGet, "/active-org/members/suspended", suspendedMembersPolicy, r.organizationHandler.ListActiveOrgSuspendedMembers, orgAdminRead)
	coreOrg.Register(http.MethodPut, "/active-org/members/:user_id", orgPolicy, r.organizationHandler.UpsertActiveOrgMember)
	coreOrg.Register(http.MethodDelete, "/active-org/members/:user_id", orgPolicy, r.organizationHandler.RemoveActiveOrgMember)
	coreOrg.Register(http.MethodPost, "/active-org/members/:user_id/disable", orgPolicy, r.organizationHandler.DisableActiveOrgMember)
	coreOrg.Register(http.MethodPost, "/active-org/members/:user_id/enable", orgPolicy, r.organizationHandler.EnableActiveOrgMember)
	coreOrg.Register(http.MethodGet, "/active-org/settings", orgPolicy, r.organizationHandler.GetActiveOrgSettings)
	coreOrg.Register(http.MethodPut, "/active-org/settings", orgPolicy, r.organizationHandler.UpdateActiveOrgSettings)
	coreOrg.Register(http.MethodPost, "/active-org/backfill", orgPolicy, r.organizationHandler.BackfillActiveOrgMembers)

	if r.captureHandler != nil {
		capturePolicy := orgPolicy
		capturePolicy.AuthzKind = contract.AuthzPermission
		capturePolicy.Permission = rbac.PermOrgAdmin
		ch := r.captureHandler
		coreOrg.Register(http.MethodGet, "/active-org/capture-settings", capturePolicy, ch.GetSettings, orgAdminRead)
		coreOrg.Register(http.MethodPut, "/active-org/capture-settings", capturePolicy, ch.UpdateSettings, orgAdminRead)
		coreOrg.Register(http.MethodPost, "/active-org/capture-settings/rules-preview", capturePolicy, ch.PreviewRules, orgAdminRead)
		coreOrg.Register(http.MethodPut, "/active-org/capture-destination", capturePolicy, ch.SetDestination, orgAdminRead)
		coreOrg.Register(http.MethodDelete, "/active-org/capture-destination", capturePolicy, ch.DeleteDestination, orgAdminRead)
		coreOrg.Register(http.MethodPost, "/active-org/capture-destination/verify", capturePolicy, ch.VerifyDestination, orgAdminRead)
		coreOrg.Register(http.MethodPost, "/active-org/captures/dead-letters/retry", capturePolicy, ch.RetryDeadLetters, orgAdminRead)
		coreOrg.Register(http.MethodPost, "/active-org/captures/purge", capturePolicy, ch.Purge, orgAdminRead)
		coreOrg.Register(http.MethodGet, "/active-org/captures", capturePolicy, ch.List, orgAdminRead)
		coreOrg.Register(http.MethodGet, "/active-org/captures/facets", capturePolicy, ch.Facets, orgAdminRead)
		coreOrg.Register(http.MethodGet, "/active-org/captures/sessions", capturePolicy, ch.Sessions, orgAdminRead)
		coreOrg.Register(http.MethodGet, "/active-org/captures/sessions/:sessionKey", capturePolicy, ch.Session, orgAdminRead)
		coreOrg.Register(http.MethodPost, "/active-org/captures/sessions/:sessionKey/labels", capturePolicy, ch.SetLabels, orgAdminRead)
		coreOrg.Register(http.MethodPost, "/active-org/captures/exports", capturePolicy, ch.CreateExport, orgAdminRead)
		coreOrg.Register(http.MethodGet, "/active-org/captures/exports", capturePolicy, ch.Exports, orgAdminRead)
		coreOrg.Register(http.MethodGet, "/active-org/captures/exports/preview", capturePolicy, ch.PreviewExport, orgAdminRead)
		coreOrg.Register(http.MethodGet, "/active-org/captures/exports/:exportId", capturePolicy, ch.Export, orgAdminRead)
		coreOrg.Register(http.MethodGet, "/active-org/captures/exports/:exportId/files/*fileName", capturePolicy, ch.ExportFile, orgAdminRead)
		coreOrg.Register(http.MethodPost, "/active-org/captures/imports/preview", capturePolicy, ch.PreviewImport, orgAdminRead)
		coreOrg.Register(http.MethodPost, "/active-org/captures/imports", capturePolicy, ch.CreateImport, orgAdminRead)
		coreOrg.Register(http.MethodGet, "/active-org/captures/imports", capturePolicy, ch.Imports, orgAdminRead)
		coreOrg.Register(http.MethodGet, "/active-org/captures/imports/:importId", capturePolicy, ch.Import, orgAdminRead)
		coreOrg.Register(http.MethodPost, "/active-org/captures/imports/:importId/cancel", capturePolicy, ch.CancelImport, orgAdminRead)
		coreOrg.Register(http.MethodGet, "/active-org/captures/langfuse-sync", capturePolicy, ch.LangfuseSync, orgAdminRead)
		coreOrg.Register(http.MethodPut, "/active-org/captures/langfuse-sync", capturePolicy, ch.ConnectLangfuseSync, orgAdminRead)
		coreOrg.Register(http.MethodDelete, "/active-org/captures/langfuse-sync", capturePolicy, ch.DisconnectLangfuseSync, orgAdminRead)
		coreOrg.Register(http.MethodPost, "/active-org/captures/langfuse-sync/state", capturePolicy, ch.SetLangfuseSyncState, orgAdminRead)
		coreOrg.Register(http.MethodPost, "/active-org/captures/langfuse-sync/retry", capturePolicy, ch.RetryLangfuseSync, orgAdminRead)
		coreOrg.Register(http.MethodGet, "/active-org/captures/records/:executionId", capturePolicy, ch.Detail, orgAdminRead)
		coreOrg.Register(http.MethodGet, "/active-org/captures/records/:executionId/raw", capturePolicy, ch.RecordRaw, orgAdminRead)

		selfGroup := router.Group("/me/captures")
		selfGroup.Use(middleware.RateLimitMiddleware(100))
		self := contract.NewRegistrar(selfGroup, nil, contract.ServiceCore, nil)
		selfPolicy := orgPolicy
		self.Register(http.MethodGet, "/summary", selfPolicy, ch.SelfSummary, authMW)
		self.Register(http.MethodGet, "/exports", selfPolicy, ch.SelfExports, authMW)
		self.Register(http.MethodPost, "/exports", selfPolicy, ch.SelfCreateExport, authMW)
		self.Register(http.MethodGet, "/exports/preview", selfPolicy, ch.SelfPreviewExport, authMW)
		self.Register(http.MethodGet, "/exports/:exportId", selfPolicy, ch.SelfExport, authMW)
		self.Register(http.MethodGet, "/exports/:exportId/files/*fileName", selfPolicy, ch.SelfExportFile, authMW)
	}

	if r.usageReportsHandler != nil {
		reportPolicy := orgPolicy
		reportPolicy.AuthzKind = contract.AuthzPermission
		reportPolicy.Permission = rbac.PermOrgAdmin
		uh := r.usageReportsHandler
		coreOrg.Register(http.MethodGet, "/active-org/usage-reports", reportPolicy, uh.List, orgAdminRead)
		coreOrg.Register(http.MethodPost, "/active-org/usage-reports", reportPolicy, uh.Create, orgAdminRead)
		coreOrg.Register(http.MethodGet, "/active-org/usage-reports/:reportId", reportPolicy, uh.Get, orgAdminRead)
		coreOrg.Register(http.MethodGet, "/active-org/usage-reports/:reportId/report.html", reportPolicy, uh.HTML, orgAdminRead)
		coreOrg.Register(http.MethodGet, "/active-org/usage-reports/:reportId/report.zip", reportPolicy, uh.Zip, orgAdminRead)
		coreOrg.Register(http.MethodGet, "/active-org/usage-report-settings", reportPolicy, uh.GetSettings, orgAdminRead)
		coreOrg.Register(http.MethodPut, "/active-org/usage-report-settings", reportPolicy, uh.UpdateSettings, orgAdminRead)
	}

	if r.orgDomainsHandler != nil {
		domainPolicy := orgPolicy
		domainPolicy.AuthzKind = contract.AuthzPermission
		domainPolicy.Permission = rbac.PermOrgAdmin
		dh := r.orgDomainsHandler
		coreOrg.Register(http.MethodGet, "/active-org/domains", domainPolicy, dh.List, orgAdminRead)
		coreOrg.Register(http.MethodPost, "/active-org/domains", domainPolicy, dh.Add, orgAdminRead)
		coreOrg.Register(http.MethodPost, "/active-org/domains/:domainId/verify", domainPolicy, dh.Verify, orgAdminRead)
		coreOrg.Register(http.MethodPatch, "/active-org/domains/:domainId", domainPolicy, dh.Update, orgAdminRead)
		coreOrg.Register(http.MethodDelete, "/active-org/domains/:domainId", domainPolicy, dh.Remove, orgAdminRead)
		if r.orgSSOHandler != nil {
			sh := r.orgSSOHandler
			coreOrg.Register(http.MethodGet, "/active-org/sso", domainPolicy, sh.Get, orgAdminRead)
			coreOrg.Register(http.MethodPut, "/active-org/sso", domainPolicy, sh.Put, orgAdminRead)
			coreOrg.Register(http.MethodDelete, "/active-org/sso", domainPolicy, sh.Delete, orgAdminRead)
		}
	}

	if r.guardrailHandler != nil {
		grPolicy := orgPolicy
		grPolicy.AuthzKind = contract.AuthzPermission
		grPolicy.Permission = rbac.PermOrgAdmin
		gh := r.guardrailHandler
		coreOrg.Register(http.MethodGet, "/active-org/guardrails", grPolicy, gh.Overview, orgAdminRead)
		coreOrg.Register(http.MethodPost, "/active-org/guardrails", grPolicy, gh.Create, orgAdminRead)
		coreOrg.Register(http.MethodGet, "/active-org/guardrails/meta", grPolicy, gh.Meta, orgAdminRead)
		coreOrg.Register(http.MethodPost, "/active-org/guardrails/test", grPolicy, gh.Test, orgAdminRead)
		coreOrg.Register(http.MethodGet, "/active-org/guardrails/bindings", grPolicy, gh.Bindings, orgAdminRead)
		coreOrg.Register(http.MethodPut, "/active-org/guardrails/bindings/:apiKeyId", grPolicy, gh.Bind, orgAdminRead)
		coreOrg.Register(http.MethodDelete, "/active-org/guardrails/bindings/:apiKeyId", grPolicy, gh.Unbind, orgAdminRead)
		coreOrg.Register(http.MethodGet, "/active-org/guardrails/events", grPolicy, gh.Events, orgAdminRead)
		coreOrg.Register(http.MethodGet, "/active-org/guardrails/events/stats", grPolicy, gh.Stats, orgAdminRead)
		coreOrg.Register(http.MethodGet, "/active-org/guardrails/events/export", grPolicy, gh.Export, orgAdminRead)
		coreOrg.Register(http.MethodPost, "/active-org/guardrails/events/:eventId/false-positive", grPolicy, gh.MarkFalsePositive, orgAdminRead)
		coreOrg.Register(http.MethodDelete, "/active-org/guardrails/events/:eventId/false-positive", grPolicy, gh.UnmarkFalsePositive, orgAdminRead)
		coreOrg.Register(http.MethodGet, "/active-org/guardrails/:policyId", grPolicy, gh.Get, orgAdminRead)
		coreOrg.Register(http.MethodPut, "/active-org/guardrails/:policyId", grPolicy, gh.Update, orgAdminRead)
		coreOrg.Register(http.MethodDelete, "/active-org/guardrails/:policyId", grPolicy, gh.Delete, orgAdminRead)
		coreOrg.Register(http.MethodPost, "/active-org/guardrails/:policyId/default", grPolicy, gh.SetDefault, orgAdminRead)
		coreOrg.Register(http.MethodGet, "/active-org/guardrails/:policyId/history", grPolicy, gh.History, orgAdminRead)
		coreOrg.Register(http.MethodPost, "/active-org/guardrails/:policyId/revert", grPolicy, gh.Revert, orgAdminRead)
		coreOrg.Register(http.MethodGet, "/active-org/guardrail-settings", grPolicy, gh.GetSettings, orgAdminRead)
		coreOrg.Register(http.MethodPut, "/active-org/guardrail-settings", grPolicy, gh.UpdateSettings, orgAdminRead)
		coreOrg.Register(http.MethodPost, "/active-org/guardrail-settings/rotate-cloak-key", grPolicy, gh.RotateCloakKey, orgAdminRead)
	}

	if r.promptHandler != nil {
		promptPolicy := orgPolicy
		promptPolicy.AuthzKind = contract.AuthzPermission
		promptPolicy.Permission = rbac.PermOrgAdmin
		r.promptHandler.RegisterAdminRouter(coreOrg, promptPolicy, orgAdminRead)
	}

	if r.projectHandler != nil {
		projectPolicy := orgPolicy
		projectPolicy.AuthzKind = contract.AuthzPermission
		projectPolicy.Permission = rbac.PermOrgAdmin
		r.projectHandler.RegisterAdminRouter(coreOrg, projectPolicy, orgAdminRead)
	}

	if r.orgInviteHandler != nil {
		invitePolicy := orgPolicy
		invitePolicy.AuthzKind = contract.AuthzPermission
		invitePolicy.Permission = rbac.PermOrgAdmin
		inviteAdmin := r.rbacMW.RequireOrgPermission(rbac.PermOrgAdmin, func(c *gin.Context) uint {
			ar, ok := contract.AuthorizedRequestFromContext(c)
			if !ok || ar.Principal.OrgID <= 0 {
				return 0
			}
			return uint(ar.Principal.OrgID)
		})
		coreOrg.Register(http.MethodGet, "/active-org/invites", invitePolicy, r.orgInviteHandler.ListOrgInvites, inviteAdmin)
		coreOrg.Register(http.MethodPost, "/active-org/invites", invitePolicy, r.orgInviteHandler.CreateOrgInvite, inviteAdmin)
		coreOrg.Register(http.MethodDelete, "/active-org/invites/:invite_id", invitePolicy, r.orgInviteHandler.RevokeOrgInvite, inviteAdmin)
		coreOrg.Register(http.MethodPatch, "/active-org/invites/:invite_id/teams", invitePolicy, r.orgInviteHandler.UpdateOrgInviteTeams, inviteAdmin)
		coreOrg.Register(http.MethodPost, "/active-org/invites/:invite_id/deliver", invitePolicy, r.orgInviteHandler.DeliverOrgInvite, inviteAdmin)
	}

	gw.Register(http.MethodGet, "/users", authPolicy, r.personHandler.ListUsers)
	gw.Register(http.MethodGet, "/users/:id", authPolicy, r.personHandler.GetUser)
	gw.Register(http.MethodPost, "/users/:id/activate", authPolicy, r.userHandler.ActivateUser)
	gw.Register(http.MethodPost, "/users/:id/deactivate", authPolicy, r.userHandler.DeactivateUser)
	gw.Register(http.MethodPost, "/users/:id/roles/:role", authPolicy, r.userHandler.AssignRole)
	gw.Register(http.MethodDelete, "/users/:id/roles/:role", authPolicy, r.userHandler.RemoveRole)
	gw.Register(http.MethodPost, "/users/impersonate", authPolicy, r.impersonateHandler.Impersonate)

	gw.Register(http.MethodGet, "/users/:id/api-keys", authPolicy, r.personHandler.ListUserAPIKeys)
	gw.Register(http.MethodGet, "/users/:id/sessions", authPolicy, r.personHandler.ListUserSessions)
	gw.Register(http.MethodPost, "/users/:id/sessions/revoke", authPolicy, r.personHandler.RevokeUserSessions)
	gw.Register(http.MethodDelete, "/users/:id/second-factor", authPolicy, r.personHandler.ResetSecondFactor)
	core.Register(http.MethodGet, "/users/:id/usage", authPolicy, r.personHandler.GetUserUsage)
	core.Register(http.MethodGet, "/users/:id/activity", authPolicy, r.personHandler.GetUserActivity)

	core.Register(http.MethodGet, "/directory/stats", authPolicy, r.personHandler.DirectoryStats)

	core.Register(http.MethodGet, "/directory/platform-roles", authPolicy, r.personHandler.ListPlatformRoles)
	core.Register(http.MethodGet, "/organizations/:id/teams", authPolicy, r.personHandler.ListOrganizationTeams)

	core.Register(http.MethodGet, "/audit", authPolicy, r.personHandler.ListAudit)

	gw.Register(http.MethodGet, "/organizations", authPolicy, r.organizationHandler.ListOrganizations)
	gw.Register(http.MethodPost, "/organizations", authPolicy, r.organizationHandler.CreateOrganization)
	gw.Register(http.MethodPatch, "/organizations/:id", authPolicy, r.organizationHandler.UpdateOrganization)
	gw.Register(http.MethodPost, "/organizations/:id/archive", authPolicy, r.organizationHandler.ArchiveOrganization)
	gw.Register(http.MethodPost, "/organizations/:id/unarchive", authPolicy, r.organizationHandler.UnarchiveOrganization)
	gw.Register(http.MethodPost, "/organizations/:id/admins", authPolicy, r.organizationHandler.AddOrganizationAdmin)
	gw.Register(http.MethodPost, "/organizations/:id/owner", authPolicy, r.organizationHandler.SetOrganizationOwner)
	gw.Register(http.MethodPost, "/organizations/:id/impersonate-owner", authPolicy, r.impersonateHandler.ImpersonateOrganizationOwner)
	gw.Register(http.MethodGet, "/organizations/:id/features", authPolicy, r.organizationHandler.GetOrganizationFeatures)
	gw.Register(http.MethodPatch, "/organizations/:id/features", authPolicy, r.organizationHandler.UpdateOrganizationFeatures)
	gw.Register(http.MethodGet, "/organizations/:id/internal-model", authPolicy, r.organizationHandler.GetOrganizationInternalModel)
	gw.Register(http.MethodPatch, "/organizations/:id/internal-model", authPolicy, r.organizationHandler.UpdateOrganizationInternalModel)
	poolPolicy := contract.RoutePolicy{
		AuthzKind:       contract.AuthzPermission,
		TargetAuthzKind: contract.AuthzPermission,
		ScopeKind:       contract.ScopePlatform,
		ScopeSource:     contract.ScopeStatic,
		Permission:      rbac.PermAdminWorkspaceManage,
	}
	poolMW := []gin.HandlerFunc{authMW, r.rbacMW.LoadAccessIntoContext(), r.rbacMW.RequirePermission(rbac.PermAdminWorkspaceManage)}
	if r.autoSetupHandler != nil {
		core.Register(http.MethodPost, "/organizations/:id/insights-setup", poolPolicy, r.autoSetupHandler.Insights, poolMW...)
	}
	core.Register(http.MethodGet, "/organizations/:id/claude-pool", poolPolicy, r.claudePoolHandler.GetSettings, poolMW...)
	core.Register(http.MethodPut, "/organizations/:id/claude-pool", poolPolicy, r.claudePoolHandler.UpdateSettings, poolMW...)
	core.Register(http.MethodGet, "/organizations/:id/claude-pool/summary", poolPolicy, r.claudePoolHandler.Summary, poolMW...)
	core.Register(http.MethodGet, "/organizations/:id/claude-pool/credentials", poolPolicy, r.claudePoolHandler.ListCredentials, poolMW...)
	core.Register(http.MethodPost, "/organizations/:id/claude-pool/credentials", poolPolicy, r.claudePoolHandler.AddCredential, poolMW...)
	core.Register(http.MethodPost, "/organizations/:id/claude-pool/credentials/:credentialId/pause", poolPolicy, r.claudePoolHandler.SetCredentialStatus("pause"), poolMW...)
	core.Register(http.MethodPost, "/organizations/:id/claude-pool/credentials/:credentialId/resume", poolPolicy, r.claudePoolHandler.SetCredentialStatus("resume"), poolMW...)
	core.Register(http.MethodPost, "/organizations/:id/claude-pool/credentials/:credentialId/revoke", poolPolicy, r.claudePoolHandler.SetCredentialStatus("revoke"), poolMW...)
	if r.byokHandler != nil {
		core.Register(http.MethodGet, "/organizations/:id/byok", poolPolicy, r.byokHandler.PlatformGet, poolMW...)
		core.Register(http.MethodPut, "/organizations/:id/byok", poolPolicy, r.byokHandler.PlatformUpdate, poolMW...)
		core.Register(http.MethodDelete, "/organizations/:id/byok/credentials/:credId", poolPolicy, r.byokHandler.PlatformDelete, poolMW...)
		core.Register(http.MethodGet, "/byok/organizations", poolPolicy, r.byokHandler.PlatformOrganizations, poolMW...)
	}
	if r.captureHandler != nil {
		core.Register(http.MethodGet, "/organizations/:id/capture", poolPolicy, r.captureHandler.PlatformGet, poolMW...)
		core.Register(http.MethodPut, "/organizations/:id/capture-settings", poolPolicy, r.captureHandler.PlatformUpdateSettings, poolMW...)
	}

	if r.guardrailHandler != nil {
		core.Register(http.MethodGet, "/organizations/:id/guardrails", poolPolicy, r.guardrailHandler.PlatformOrgSummary, poolMW...)
		core.Register(http.MethodGet, "/guardrails/organizations", poolPolicy, r.guardrailHandler.PlatformOverview, poolMW...)
		core.Register(http.MethodGet, "/guardrails/platform", poolPolicy, r.guardrailHandler.GetPlatform, poolMW...)
		core.Register(http.MethodPut, "/guardrails/platform", poolPolicy, r.guardrailHandler.UpdatePlatform, poolMW...)
	}

	gw.Register(http.MethodGet, "/invites", authPolicy, r.inviteHandler.ListInvites)
	gw.Register(http.MethodGet, "/invites/pending-count", authPolicy, r.inviteHandler.CountPending)
	gw.Register(http.MethodGet, "/invites/:id", authPolicy, r.inviteHandler.GetInvite)
	gw.Register(http.MethodPost, "/invites/:id/approve", authPolicy, r.inviteHandler.ApproveInvite)
	gw.Register(http.MethodPost, "/invites/:id/reject", authPolicy, r.inviteHandler.RejectInvite)
	gw.Register(http.MethodDelete, "/invites/:id", authPolicy, r.inviteHandler.DeleteInvite)

	settingsPolicy := contract.RoutePolicy{
		AuthzKind:       contract.AuthzPermission,
		TargetAuthzKind: contract.AuthzPermission,
		ScopeKind:       contract.ScopePlatform,
		ScopeSource:     contract.ScopeStatic,
		Permission:      rbac.PermAdminSettingsManage,
	}
	settingsMW := []gin.HandlerFunc{authMW, r.rbacMW.LoadAccessIntoContext(), r.rbacMW.RequirePermission(rbac.PermAdminSettingsManage)}
	core.Register(http.MethodGet, "/config", settingsPolicy, r.adminConfigHandler.ListConfigs, settingsMW...)
	core.Register(http.MethodGet, "/config/environment", settingsPolicy, r.adminConfigHandler.Environment, settingsMW...)
	if r.statusHandler != nil {
		core.Register(http.MethodGet, "/status", settingsPolicy, r.statusHandler.Admin, settingsMW...)
	}
	core.Register(http.MethodPost, "/config/reload-env", settingsPolicy, r.adminConfigHandler.ReloadFromEnv, settingsMW...)
	core.Register(http.MethodPatch, "/config/:settingKey", settingsPolicy, r.adminConfigHandler.UpdateConfig, settingsMW...)
	core.Register(http.MethodDelete, "/config/:settingKey/override", settingsPolicy, r.adminConfigHandler.ResetConfig, settingsMW...)
	core.Register(http.MethodGet, "/traffic-policy", settingsPolicy, r.adminConfigHandler.GetTrafficPolicy, settingsMW...)
	core.Register(http.MethodPut, "/traffic-policy", settingsPolicy, r.adminConfigHandler.UpdateTrafficPolicy, settingsMW...)
	core.Register(http.MethodDelete, "/traffic-policy/override", settingsPolicy, r.adminConfigHandler.ResetTrafficPolicy, settingsMW...)
	core.Register(http.MethodGet, "/sign-in-methods", settingsPolicy, r.adminConfigHandler.GetSignInMethods, settingsMW...)
	core.Register(http.MethodPut, "/sign-in-methods", settingsPolicy, r.adminConfigHandler.UpdateSignInMethods, settingsMW...)
	core.Register(http.MethodDelete, "/sign-in-methods/override", settingsPolicy, r.adminConfigHandler.ResetSignInMethods, settingsMW...)
	core.Register(http.MethodGet, "/audio-settings", settingsPolicy, r.adminConfigHandler.GetAudioSettings, settingsMW...)
	core.Register(http.MethodPut, "/audio-settings", settingsPolicy, r.adminConfigHandler.UpdateAudioSettings, settingsMW...)
	core.Register(http.MethodDelete, "/audio-settings/override", settingsPolicy, r.adminConfigHandler.ResetAudioSettings, settingsMW...)
	gw.Register(http.MethodGet, "/domain-mappings", authPolicy, r.domainMappingHandler.ListMappings)
	gw.Register(http.MethodPost, "/domain-mappings", authPolicy, r.domainMappingHandler.CreateMapping)
	gw.Register(http.MethodDelete, "/domain-mappings/:id", authPolicy, r.domainMappingHandler.DeleteMapping)

	usage.RegisterAnalyticsSurface(core, "/analytics", authPolicy, r.usageHandler, r.usageHandler.PlatformAnalyticsSurface())

	core.Register(http.MethodGet, "/usage-limits/policies", authPolicy, r.usageHandler.ListUsageLimitPolicies)
	core.Register(http.MethodPost, "/usage-limits/policies", authPolicy, r.usageHandler.CreateUsageLimitPolicy)
	core.Register(http.MethodPatch, "/usage-limits/policies/:id", authPolicy, r.usageHandler.UpdateUsageLimitPolicy)
	core.Register(http.MethodDelete, "/usage-limits/policies/:id", authPolicy, r.usageHandler.DeleteUsageLimitPolicy)
	core.Register(http.MethodPost, "/usage-limits/windows/:id/reset", authPolicy, r.usageHandler.ResetUsageLimitWindow)
	core.Register(http.MethodGet, "/usage-limits/effective", authPolicy, r.usageHandler.GetEffectiveUsageLimits)

	settlements := core.Group("/billing/settlements")
	settlements.Register(http.MethodGet, "/:execution_id", authPolicy, r.billingOpsHandler.Get)
	settlements.Register(http.MethodPost, "/:execution_id/repair", authPolicy, r.billingOpsHandler.Repair)
	core.Register(http.MethodGet, "/billing/pricing-breakers", poolPolicy, r.pricingBreakers.List, poolMW...)
	core.Register(http.MethodPost, "/billing/pricing-breakers/clear", poolPolicy, r.pricingBreakers.Clear, poolMW...)

	billingOps := core.Group("/billing/ops")
	billingOps.Register(http.MethodGet, "/report", authPolicy, r.billingAdminHandler.Report)
	billingOps.Register(http.MethodGet, "/wallets", authPolicy, r.billingAdminHandler.Wallets)
	billingOps.Register(http.MethodGet, "/wallets/:subject", authPolicy, r.billingAdminHandler.Wallet)
	billingOps.Register(http.MethodGet, "/wallets/:subject/freeze-holds", authPolicy, r.billingAdminHandler.FreezeHolds)
	billingOps.Register(http.MethodPost, "/wallets/:subject/activation", authPolicy, r.billingAdminHandler.WalletActivation)
	billingOps.Register(http.MethodPost, "/wallets/:subject/freeze-override", authPolicy, r.billingAdminHandler.FreezeOverride)
	billingOps.Register(http.MethodGet, "/fee-schedules", authPolicy, r.billingAdminHandler.FeeSchedules)
	billingOps.Register(http.MethodGet, "/deposits", authPolicy, r.billingAdminHandler.Deposits)
	billingOps.Register(http.MethodPost, "/deposits/:id/close", authPolicy, r.billingAdminHandler.DepositClose)
	billingOps.Register(http.MethodPost, "/deposits/:id/reconcile", authPolicy, r.billingAdminHandler.DepositReconcile)
	billingOps.Register(http.MethodPost, "/deposits/:id/refund", authPolicy, r.billingAdminHandler.DepositRefund)
	billingOps.Register(http.MethodGet, "/inbox", authPolicy, r.billingAdminHandler.Inbox)
	billingOps.Register(http.MethodPost, "/inbox/:id/replay", authPolicy, r.billingAdminHandler.InboxReplay)
	billingOps.Register(http.MethodGet, "/refund-orders", authPolicy, r.billingAdminHandler.RefundOrders)
	billingOps.Register(http.MethodGet, "/disputes", authPolicy, r.billingAdminHandler.Disputes)
	billingOps.Register(http.MethodPost, "/disputes/:id/close", authPolicy, r.billingAdminHandler.DisputeClose)
	billingOps.Register(http.MethodPost, "/disputes/:id/write-off", authPolicy, r.billingAdminHandler.DisputeWriteOff)

	usageGroup := router.Group("/usage")
	usageGroup.Use(middleware.RequireInternalEmail(), middleware.RateLimitMiddleware(100))
	usageReg := contract.NewRegistrar(usageGroup, nil, contract.ServiceCore, nil)
	usagePolicy := contract.RoutePolicy{
		AuthzKind:       contract.AuthzInternalEmail,
		TargetAuthzKind: contract.AuthzInternalEmail,
		ScopeKind:       contract.ScopePlatform,
		ScopeSource:     contract.ScopeStatic,
	}
	usageReg.Register(http.MethodGet, "", usagePolicy, r.usageHandler.GetPlatformUsage)
	usageReg.Register(http.MethodGet, "/by-organization", usagePolicy, r.usageHandler.GetPlatformUsageByOrganization)
	usageReg.Register(http.MethodGet, "/organizations/:orgId", usagePolicy, r.usageHandler.GetOrganizationUsageByID)
	usageReg.Register(http.MethodGet, "/organizations/:orgId/trends/daily", usagePolicy, r.usageHandler.GetOrganizationUsageTrendsByID)
	usageReg.Register(http.MethodGet, "/organizations/:orgId/members", usagePolicy, r.usageHandler.GetOrganizationUsageMembersByID)
	usageReg.Register(http.MethodGet, "/stats", usagePolicy, r.usageHandler.GetPlatformStats)
	usageReg.Register(http.MethodGet, "/statistics", usagePolicy, r.usageHandler.GetPlatformStatistics)
	usageReg.Register(http.MethodGet, "/trends/daily", usagePolicy, r.usageHandler.GetPlatformDailyTrends)
	usageReg.Register(http.MethodGet, "/leaderboard", usagePolicy, r.usageHandler.GetLeaderboard)
	usageReg.Register(http.MethodGet, "/users", usagePolicy, r.usageHandler.GetAllUsersUsage)
	usageReg.Register(http.MethodGet, "/users/:userId", usagePolicy, r.usageHandler.GetAdminUserUsage)
	usageReg.Register(http.MethodGet, "/users/:userId/enhanced", usagePolicy, r.usageHandler.GetAdminUserUsageEnhanced)

}

func (r *AdminRoute) RegisterPublicRouter(router gin.IRouter) {
	reg := contract.NewRegistrar(router, nil, contract.ServiceCore, nil)
	publicPolicy := contract.RoutePolicy{
		AuthzKind:       contract.AuthzNone,
		TargetAuthzKind: contract.AuthzNone,
		ScopeKind:       contract.ScopeNone,
		ScopeSource:     contract.ScopeNotApplicable,
	}

	if r.statusHandler != nil {
		reg.Register(http.MethodGet, "/status", publicPolicy, r.statusHandler.Public, middleware.RateLimitMiddleware(300))
	}
}
