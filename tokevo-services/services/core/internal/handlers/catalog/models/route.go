package models

import (
	"context"
	"net/http"
	"strings"

	"tokevo/contract"
	"tokevo/contract/utils/platformerrors"
	domainmodel "tokevo/core/internal/domain/catalog/model"
	"tokevo/core/internal/domain/routing/modelrouter"
	"tokevo/core/internal/domain/routing/orgcredential"
	"tokevo/core/internal/handlers/inference/modelroute"
	"tokevo/core/internal/responses"
	modelresponses "tokevo/core/internal/responses/model"

	"github.com/gin-gonic/gin"
	"github.com/rs/zerolog/log"
)

const HeaderIncludeProviderData = "X-PROVIDER-DATA"
const HeaderNativeClaudeRouting = "X-Tokevo-Native-Claude-Routing"

type accessibleModelSource interface {
	BuildAccessibleProviderModels(ctx context.Context) (*domainmodel.AccessibleModels, error)
	MergeModels(providerModels []*domainmodel.ProviderModel, providerByID map[uint]*domainmodel.Provider) []*domainmodel.ProviderModel
}

type ModelRoute struct {
	modelHandler        accessibleModelSource
	modelCatalogHandler *ModelCatalogHandler
	modelProvider       *ModelProviderRoute
	authHandler         contract.AuthGate
	autoModels          autoModelSource
	modelAliases        modelAliasSource
	byokModels          byokModelSource
	virtualModels       virtualModelSource
}

func NewModelRoute(
	modelHandler *ModelHandler,
	modelCatalogHandler *ModelCatalogHandler,
	modelProvider *ModelProviderRoute,
	authHandler contract.AuthGate,
	modelRouter *modelrouter.Router,
	modelAliasService *domainmodel.ModelAliasService,
	byok *orgcredential.Service,
	virtualModels *domainmodel.VirtualModelService,
) *ModelRoute {
	route := &ModelRoute{
		modelHandler:        modelHandler,
		modelCatalogHandler: modelCatalogHandler,
		modelProvider:       modelProvider,
		authHandler:         authHandler,
	}
	if modelRouter != nil {
		route.autoModels = modelRouter
	}
	if modelAliasService != nil {
		route.modelAliases = modelAliasService
	}
	if byok != nil {
		route.byokModels = byok
	}
	if virtualModels != nil {
		route.virtualModels = virtualModels
	}
	return route
}

func (ModelRoute *ModelRoute) catalogAliasTarget(ctx context.Context, requested string) (string, bool) {
	if ModelRoute.modelAliases == nil {
		return "", false
	}
	target, ok, err := ModelRoute.modelAliases.Resolve(ctx, requested)
	if err != nil {
		log.Warn().Err(err).Str("requested", requested).Msg("[models] alias lookup failed; catalog lookup stays exact-only")
		return "", false
	}
	if !ok || target == "" {
		return "", false
	}
	return target, true
}

func (ModelRoute *ModelRoute) aliasesByModel(ctx context.Context) map[string]string {
	if ModelRoute.modelAliases == nil {
		return nil
	}
	aliases, err := ModelRoute.modelAliases.AliasesByModel(ctx)
	if err != nil {
		log.Warn().Err(err).Msg("[models] alias lookup failed; listing without aliases")
		return nil
	}
	return aliases
}

func (ModelRoute *ModelRoute) RegisterRouter(router *gin.RouterGroup) {
	reg := contract.NewRegistrar(router.Group("models"), nil, contract.ServiceCore, nil)
	authPolicy := contract.RoutePolicy{
		AuthzKind:       contract.AuthzAuthOnly,
		TargetAuthzKind: contract.AuthzAuthOnly,
		ScopeKind:       contract.ScopeOrg,
		ScopeSource:     contract.ScopeStatic,
	}
	reg.Register(http.MethodGet, "", authPolicy, ModelRoute.GetModels, ModelRoute.authHandler.RequireAuth())
	reg.Register(http.MethodGet, "/catalogs/*modelPublicId", authPolicy, ModelRoute.GetModelCatalog)

	ModelRoute.modelProvider.RegisterRouter(reg)
}

// ListModels
// @Summary List available models
// @Description Retrieves a list of available models that can be used for chat completions or other tasks. Returns either simple model list or detailed list with provider metadata based on X-PROVIDER-DATA header.
// @Tags Chat Completions API
// @Security BearerAuth
// @Accept json
// @Produce json
// @Param X-PROVIDER-DATA header string false "Set to 'true' to include provider metadata in response" Enums(true, false)
// @Success 200 {object} modelresponses.ModelResponseList "List of models (when X-PROVIDER-DATA header is not true)"
// @Success 200 {object} modelresponses.ModelWithProviderResponseList "List of models with provider metadata (when X-PROVIDER-DATA=true)"
// @Failure 500 {object} responses.ErrorResponse "Failed to retrieve models"
// @Router /v1/models [get]
//
// Sourced from the provider_models aggregation across active providers
// (ModelHandler.BuildAccessibleProviderModels). The full active catalog is
// returned; the X-PROVIDER-DATA variant emits one row per provider_model
// rather than one per merged model.
//
// An empty catalog is 200 with an empty list, not 404: a deployment with no
// providers configured yet is a normal state, and OpenAI-compatible clients
// treat a 404 here as a hard failure.
func (ModelRoute *ModelRoute) GetModels(reqCtx *gin.Context) {
	ctx := reqCtx.Request.Context()
	includeProviderData := strings.EqualFold(reqCtx.GetHeader(HeaderIncludeProviderData), "true")

	accessibleModels, err := ModelRoute.modelHandler.BuildAccessibleProviderModels(ctx)
	if err != nil || accessibleModels == nil {
		responses.HandleError(reqCtx, err, "Failed to retrieve accessible models")
		return
	}

	providerByID := make(map[uint]*domainmodel.Provider, len(accessibleModels.Providers))
	reqCtx.Header(HeaderNativeClaudeRouting, "unconfigured")
	for _, provider := range accessibleModels.Providers {
		if provider == nil {
			continue
		}
		providerByID[provider.ID] = provider
		if provider.Active {
			if _, err := domainmodel.ParseNativeModelsConfig(provider); err == nil {
				reqCtx.Header(HeaderNativeClaudeRouting, "configured")
			}
		}
	}

	autoPolicy := ModelRoute.autoModelPolicy(reqCtx)

	aliases := ModelRoute.aliasesByModel(ctx)
	virtual := listedVirtualModels(ctx, ModelRoute.virtualModels, accessibleModels.ProviderModels)
	if includeProviderData {
		rows, err := offeringProviderRows(ctx, accessibleModels.ProviderModels)
		if err != nil {
			responses.HandleError(reqCtx, err, "Failed to read the model prices")
			return
		}
		items := modelresponses.BuildModelResponseListWithProvider(rows, providerByID, accessibleModels.Catalogs)
		for i := range items {
			items[i].Alias = aliases[items[i].ID]
		}
		for _, vm := range virtual {
			items = append(items, virtualModelProviderRow(vm, accessibleModels.ProviderModels))
		}
		if autoPolicy != nil {
			items = append(items, autoModelProviderRow(autoPolicy, accessibleModels.ProviderModels))
		}
		reqCtx.JSON(http.StatusOK, modelresponses.ModelWithProviderResponseList{
			Object: "list",
			Data:   items,
		})
		return
	}

	listed, err := offeringDisplayRows(ctx, textModels(accessibleModels.ProviderModels))
	if err != nil {
		responses.HandleError(reqCtx, err, "Failed to read the model prices")
		return
	}
	mergedProviderModels := ModelRoute.modelHandler.MergeModels(listed, providerByID)
	items := modelresponses.BuildModelResponseList(applyModelAliases(mergedProviderModels, aliases), providerByID, accessibleModels.Catalogs)
	items = ModelRoute.appendBYOKModels(reqCtx, items, aliases)
	for _, vm := range virtual {
		items = append(items, virtualModelRow(vm, accessibleModels.ProviderModels))
	}
	if autoPolicy != nil {
		items = append(items, autoModelRow(autoPolicy, accessibleModels.ProviderModels))
	}
	reqCtx.JSON(http.StatusOK, modelresponses.ModelResponseList{
		Object: "list",
		Data:   items,
	})
}

func (ModelRoute *ModelRoute) autoModelPolicy(reqCtx *gin.Context) *modelrouter.Policy {
	if ModelRoute.autoModels == nil {
		return nil
	}
	policy, ok := ModelRoute.autoModels.Enabled(reqCtx.Request.Context(), modelroute.OrganizationOf(reqCtx))
	if !ok {
		return nil
	}
	return policy
}

// GetModelCatalog
// @Summary Get a model catalog entry
// @Description Retrieves detailed information about a model catalog entry by its public ID (supports IDs with slashes like openrouter/nova-lite-v1)
// @Tags Model API
// @Security BearerAuth
// @Produce json
// @Param model_public_id path string true "Model Catalog Public ID (can contain slashes)"
// @Success 200 {object} modelresponses.ModelCatalogResponse "Model catalog details"
// @Failure 400 {object} responses.ErrorResponse "Invalid request"
// @Failure 404 {object} responses.ErrorResponse "Model catalog not found"
// @Failure 500 {object} responses.ErrorResponse "Internal server error"
// @Router /v1/models/catalogs/{model_public_id} [get]
func (route *ModelRoute) GetModelCatalog(reqCtx *gin.Context) {
	ctx := reqCtx.Request.Context()
	publicID := strings.TrimPrefix(reqCtx.Param("modelPublicId"), "/")
	catalog, err := route.modelCatalogHandler.GetCatalogForClient(ctx, publicID)
	if err != nil && platformerrors.IsErrorType(err, platformerrors.ErrorTypeNotFound) {
		if target, ok := route.catalogAliasTarget(ctx, publicID); ok {
			catalog, err = route.modelCatalogHandler.GetCatalogForClient(ctx, target)
		}
	}
	if err != nil {
		responses.HandleError(reqCtx, err, "Failed to retrieve model catalog")
		return
	}

	reqCtx.JSON(http.StatusOK, catalog)
}
