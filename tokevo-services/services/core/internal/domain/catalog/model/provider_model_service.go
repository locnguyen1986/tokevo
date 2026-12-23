package model

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/rs/zerolog/log"
	"github.com/shopspring/decimal"

	"tokevo/contract/utils/idgen"
	"tokevo/contract/utils/platformerrors"
	"tokevo/contract/utils/ptr"
	"tokevo/core/internal/domain/platform/query"
	"tokevo/core/internal/utils/httpclients/chat"
)

type ProviderModelService struct {
	providerModelRepo ProviderModelRepository
	modelCatalogRepo  ModelCatalogRepository
	bareIDs           bareIDIndex
}

func NewProviderModelService(
	providerModelRepo ProviderModelRepository,
	modelCatalogRepo ModelCatalogRepository,
) *ProviderModelService {
	return &ProviderModelService{
		providerModelRepo: providerModelRepo,
		modelCatalogRepo:  modelCatalogRepo,
	}
}

func (s *ProviderModelService) ListActiveProviderByIDs(ctx context.Context, providerIDs []uint) ([]*ProviderModel, error) {
	rows, _, err := s.ListActiveProviderByIDsWithCatalogs(ctx, providerIDs)
	return rows, err
}

func (s *ProviderModelService) ListActiveProviderByIDsWithCatalogs(ctx context.Context, providerIDs []uint) ([]*ProviderModel, map[uint]*ModelCatalog, error) {
	if len(providerIDs) == 0 {
		return nil, nil, nil
	}
	ids := providerIDs
	rows, err := s.providerModelRepo.FindByFilter(ctx, ProviderModelFilter{
		ProviderIDs: &ids,
		Active:      ptr.ToBool(true),
	}, nil)
	if err != nil {
		return nil, nil, err
	}
	return s.filterListedCatalogs(ctx, dropPaused(rows))
}

func dropPaused(rows []*ProviderModel) []*ProviderModel {
	out := make([]*ProviderModel, 0, len(rows))
	for _, pm := range rows {
		if pm != nil && pm.PausedAt == nil {
			out = append(out, pm)
		}
	}
	return out
}

func (s *ProviderModelService) dropUnlistedCatalogs(ctx context.Context, rows []*ProviderModel) ([]*ProviderModel, error) {
	out, _, err := s.filterListedCatalogs(ctx, rows)
	return out, err
}

func (s *ProviderModelService) inferenceEligible(ctx context.Context, rows []*ProviderModel) ([]*ProviderModel, error) {
	return s.dropUnlistedCatalogs(ctx, dropPaused(rows))
}

func (s *ProviderModelService) FindInferenceEligible(ctx context.Context) ([]*ProviderModel, error) {
	rows, err := s.providerModelRepo.FindByFilter(ctx, ProviderModelFilter{Active: ptr.ToBool(true)}, nil)
	if err != nil {
		return nil, platformerrors.AsError(ctx, platformerrors.LayerDomain, err, "failed to find provider models")
	}
	return s.inferenceEligible(ctx, rows)
}

func (s *ProviderModelService) filterListedCatalogs(ctx context.Context, rows []*ProviderModel) ([]*ProviderModel, map[uint]*ModelCatalog, error) {
	if s.modelCatalogRepo == nil {
		return rows, nil, nil
	}
	seen := map[uint]bool{}
	catalogIDs := []uint{}
	for _, pm := range rows {
		if pm != nil && pm.ModelCatalogID != nil && !seen[*pm.ModelCatalogID] {
			seen[*pm.ModelCatalogID] = true
			catalogIDs = append(catalogIDs, *pm.ModelCatalogID)
		}
	}
	if len(catalogIDs) == 0 {
		return rows, nil, nil
	}
	catalogs, err := s.modelCatalogRepo.FindByIDs(ctx, catalogIDs)
	if err != nil {
		return nil, nil, platformerrors.AsError(ctx, platformerrors.LayerDomain, err, "failed to check model catalog status")
	}
	listed := make(map[uint]*ModelCatalog, len(catalogs))
	for _, catalog := range catalogs {
		if catalog.Listed() {
			listed[catalog.ID] = catalog
		}
	}
	out := make([]*ProviderModel, 0, len(rows))
	for _, pm := range rows {
		if pm == nil {
			continue
		}
		if pm.ModelCatalogID != nil && listed[*pm.ModelCatalogID] == nil {
			continue
		}
		out = append(out, pm)
	}
	return out, listed, nil
}

func (s *ProviderModelService) FindActiveByModelKey(ctx context.Context, modelPublicID string) ([]*ProviderModel, error) {
	if strings.TrimSpace(modelPublicID) == "" {
		return nil, nil
	}
	key := strings.TrimSpace(modelPublicID)
	active := ptr.ToBool(true)
	rows, err := s.providerModelRepo.FindByFilter(ctx, ProviderModelFilter{
		ModelPublicID: &key,
		Active:        active,
	}, modelKeyOrder())
	if err != nil {
		return nil, err
	}
	return s.inferenceEligible(ctx, rows)
}

func modelKeyOrder() *query.Pagination {
	return &query.Pagination{Order: "asc"}
}

func (s *ProviderModelService) FindActiveByProviderOriginalModelID(ctx context.Context, originalModelID string) ([]*ProviderModel, error) {
	if strings.TrimSpace(originalModelID) == "" {
		return nil, nil
	}
	key := strings.TrimSpace(originalModelID)
	active := ptr.ToBool(true)
	rows, err := s.providerModelRepo.FindByFilter(ctx, ProviderModelFilter{
		ProviderOriginalModelID: &key,
		Active:                  active,
	}, nil)
	if err != nil {
		return nil, err
	}
	return s.inferenceEligible(ctx, rows)
}

func (s *ProviderModelService) FindByModelKey(ctx context.Context, modelPublicID string) ([]*ProviderModel, error) {
	if strings.TrimSpace(modelPublicID) == "" {
		return nil, nil
	}
	key := strings.TrimSpace(modelPublicID)
	return s.providerModelRepo.FindByFilter(ctx, ProviderModelFilter{
		ModelPublicID: &key,
	}, nil)
}

func (s *ProviderModelService) FindByBareModelKey(ctx context.Context, bare string) ([]*ProviderModel, error) {
	ids, err := s.bareIDs.lookup(ctx, bare, time.Now(), s.providerModelRepo.ListActiveModelPublicIDs)
	if err != nil || len(ids) == 0 {
		return nil, err
	}
	rows, err := s.providerModelRepo.FindByFilter(ctx, ProviderModelFilter{
		ModelPublicIDs: &ids,
		Active:         ptr.ToBool(true),
	}, modelKeyOrder())
	if err != nil {
		return nil, err
	}
	matched := make([]*ProviderModel, 0, len(rows))
	for _, pm := range rows {
		if pm != nil && slices.Contains(ids, pm.ModelPublicID) {
			matched = append(matched, pm)
		}
	}
	return s.inferenceEligible(ctx, matched)
}

func (s *ProviderModelService) FindByProviderOriginalModelID(ctx context.Context, originalModelID string) ([]*ProviderModel, error) {
	if strings.TrimSpace(originalModelID) == "" {
		return nil, nil
	}
	key := strings.TrimSpace(originalModelID)
	return s.providerModelRepo.FindByFilter(ctx, ProviderModelFilter{
		ProviderOriginalModelID: &key,
	}, nil)
}

func (s *ProviderModelService) FindActiveByProviderIDsAndKey(ctx context.Context, providerIDs []uint, modelPublicID string) ([]*ProviderModel, error) {
	if strings.TrimSpace(modelPublicID) == "" {
		return nil, nil
	}
	ids := providerIDs
	key := strings.TrimSpace(modelPublicID)
	active := ptr.ToBool(true)
	rows, err := s.providerModelRepo.FindByFilter(ctx, ProviderModelFilter{
		ProviderIDs:   &ids,
		ModelPublicID: &key,
		Active:        active,
	}, nil)
	if err != nil {
		return nil, err
	}
	return dropPaused(rows), nil
}

func (s *ProviderModelService) UpsertProviderModel(ctx context.Context, provider *Provider, catalog *ModelCatalog, model chat.Model) (*ProviderModel, error) {
	return s.UpsertProviderModelWithOptions(ctx, provider, catalog, model, false)
}

func (s *ProviderModelService) UpsertProviderModelWithOptions(ctx context.Context, provider *Provider, catalog *ModelCatalog, model chat.Model, autoEnableNewModels bool) (*ProviderModel, error) {
	originalModelID := strings.TrimSpace(model.ID)
	if originalModelID == "" {
		return nil, platformerrors.NewError(ctx, platformerrors.LayerDomain, platformerrors.ErrorTypeValidation, "model identifier missing", nil, "aa85b5ad-cc4a-4b24-ae35-f260163768ff")
	}

	kind := ProviderKind(provider.Kind)
	modelPublicID := NormalizeModelKey(kind, originalModelID)

	filter := ProviderModelFilter{
		ProviderID:    ptr.ToUint(provider.ID),
		ModelPublicID: &modelPublicID,
	}
	existing, err := s.providerModelRepo.FindByFilter(ctx, filter, &query.Pagination{Limit: ptr.ToInt(1)})
	if err != nil {
		return nil, platformerrors.AsError(ctx, platformerrors.LayerDomain, err, "failed to find existing provider model")
	}

	var catalogID *uint
	if catalog != nil {
		catalogID = &catalog.ID
	}

	if len(existing) > 0 {
		pm := existing[0]
		if NativeModelsEnabled(provider) && pm.ProviderOriginalModelID != originalModelID {
			return nil, platformerrors.NewError(ctx, platformerrors.LayerDomain, platformerrors.ErrorTypeValidation,
				"native sync cannot change or reuse a model alias pointing at a different upstream model", nil, "015f8fb5-9bbc-4056-bc16-463fa43dbcb6")
		}
		updateProviderModelFromRaw(pm, provider, catalog, model)
		if err := pm.Validate(); err != nil {
			return nil, platformerrors.NewError(ctx, platformerrors.LayerDomain, platformerrors.ErrorTypeValidation, err.Error(), nil, "700c67e1-f3fe-46f0-ab6f-7e86a488b647")
		}
		if NativeModelsEnabled(provider) {
			updater, ok := s.providerModelRepo.(interface {
				UpdateDiscovered(context.Context, *ProviderModel) error
			})
			if !ok {
				return nil, fmt.Errorf("native model repository does not support discovery updates")
			}
			if err := updater.UpdateDiscovered(ctx, pm); err != nil {
				return nil, err
			}
			return pm, nil
		}
		updater, ok := s.providerModelRepo.(interface {
			UpdateListed(context.Context, *ProviderModel, bool) error
		})
		if !ok {
			return nil, fmt.Errorf("provider model repository does not support listed updates")
		}
		priced := len(extractPricing(model.Raw["pricing"]).Lines) > 0
		if err := updater.UpdateListed(ctx, pm, priced); err != nil {
			return nil, platformerrors.AsError(ctx, platformerrors.LayerDomain, err, "failed to update provider model")
		}
		return pm, nil
	}

	publicID, err := idgen.GenerateSecureID("pmdl", 16)
	if err != nil {
		return nil, platformerrors.AsError(ctx, platformerrors.LayerDomain, err, "failed to generate provider model ID")
	}

	pm := buildProviderModelFromRaw(provider, catalogID, model)
	pm.PublicID = publicID

	pm.Active = autoEnableNewModels
	if NativeModelsEnabled(provider) && catalog != nil && catalog.Active != nil && !*catalog.Active {
		pm.Active = false
	}

	if err := pm.Validate(); err != nil {
		return nil, platformerrors.NewError(ctx, platformerrors.LayerDomain, platformerrors.ErrorTypeValidation, err.Error(), nil, "ec331c09-4623-4f04-9a6a-2aa07d40804e")
	}

	if err := s.providerModelRepo.Create(ctx, pm); err != nil {
		return nil, platformerrors.AsError(ctx, platformerrors.LayerDomain, err, "failed to create provider model")
	}
	return pm, nil
}

func (s *ProviderModelService) FindByPublicID(ctx context.Context, publicID string) (*ProviderModel, error) {
	if publicID == "" {
		return nil, platformerrors.NewError(ctx, platformerrors.LayerDomain, platformerrors.ErrorTypeValidation, "provider model public ID is required", nil, "f7cdce27-bfed-48c2-a966-14549a666f6a")
	}

	return s.providerModelRepo.FindByPublicID(ctx, publicID)
}

func (s *ProviderModelService) FindByID(ctx context.Context, id uint) (*ProviderModel, error) {
	if id == 0 {
		return nil, platformerrors.NewError(ctx, platformerrors.LayerDomain, platformerrors.ErrorTypeValidation, "provider model ID is required", nil, "8a1b2c3d-4e5f-6a7b-8c9d-0e1f2a3b4c5d")
	}

	return s.providerModelRepo.FindByID(ctx, id)
}

func (s *ProviderModelService) FindByIDs(ctx context.Context, ids []uint) ([]*ProviderModel, error) {
	if len(ids) == 0 {
		return nil, nil
	}

	return s.providerModelRepo.FindByFilter(ctx, ProviderModelFilter{
		IDs: &ids,
	}, nil)
}

func (s *ProviderModelService) Update(ctx context.Context, providerModel *ProviderModel) (*ProviderModel, error) {
	if providerModel == nil {
		return nil, platformerrors.NewError(ctx, platformerrors.LayerDomain, platformerrors.ErrorTypeValidation, "provider model cannot be nil", nil, "45c19f50-e0d1-4745-b6c4-be6de6ce0ec0")
	}

	if err := providerModel.Validate(); err != nil {
		return nil, platformerrors.NewError(ctx, platformerrors.LayerDomain, platformerrors.ErrorTypeValidation, err.Error(), nil, "9fa58275-b395-40cd-9f3c-670293f732fd")
	}

	if providerModel.Active && providerModel.ModelCatalogID != nil {
		catalog, err := s.modelCatalogRepo.FindByID(ctx, *providerModel.ModelCatalogID)
		if err != nil {
			return nil, platformerrors.AsError(ctx, platformerrors.LayerDomain, err, "failed to check catalog status")
		}

		if catalog != nil && catalog.Active != nil && !*catalog.Active {
			providerModel.Active = false
		}
	}

	if err := s.providerModelRepo.Update(ctx, providerModel); err != nil {
		return nil, platformerrors.AsError(ctx, platformerrors.LayerDomain, err, "failed to update provider model")
	}

	return providerModel, nil
}

func (s *ProviderModelService) UpdateEditableColumns(ctx context.Context, providerModel *ProviderModel, columns []string) error {
	if providerModel == nil {
		return platformerrors.NewError(ctx, platformerrors.LayerDomain, platformerrors.ErrorTypeValidation, "provider model cannot be nil", nil, "eb43f8cd-bab4-4cb6-adb0-71572ecae636")
	}
	if err := providerModel.Validate(); err != nil {
		return platformerrors.NewError(ctx, platformerrors.LayerDomain, platformerrors.ErrorTypeValidation, err.Error(), nil, "0bbf6473-5206-47e4-92e2-07c6b6c14661")
	}
	if err := s.providerModelRepo.UpdateEditableColumns(ctx, providerModel, columns); err != nil {
		return platformerrors.AsError(ctx, platformerrors.LayerDomain, err, "failed to update provider model")
	}
	return nil
}

func (s *ProviderModelService) FindByFilter(ctx context.Context, filter ProviderModelFilter) ([]*ProviderModel, error) {
	models, err := s.providerModelRepo.FindByFilter(ctx, filter, nil)
	if err != nil {
		return nil, platformerrors.AsError(ctx, platformerrors.LayerDomain, err, "failed to find provider models")
	}
	return models, nil
}

func (s *ProviderModelService) FindByFilterWithPagination(ctx context.Context, filter ProviderModelFilter, pagination *query.Pagination) ([]*ProviderModel, error) {
	models, err := s.providerModelRepo.FindByFilter(ctx, filter, pagination)
	if err != nil {
		return nil, platformerrors.AsError(ctx, platformerrors.LayerDomain, err, "failed to find provider models")
	}
	return models, nil
}

func (s *ProviderModelService) Count(ctx context.Context, filter ProviderModelFilter) (int64, error) {
	count, err := s.providerModelRepo.Count(ctx, filter)
	if err != nil {
		return 0, platformerrors.AsError(ctx, platformerrors.LayerDomain, err, "failed to count provider models")
	}
	return count, nil
}

func (s *ProviderModelService) BatchUpdateActive(ctx context.Context, filter ProviderModelFilter, active bool) (int64, error) {
	rowsAffected, err := s.providerModelRepo.BatchUpdateActive(ctx, filter, active)
	if err != nil {
		return 0, platformerrors.AsError(ctx, platformerrors.LayerDomain, err, "failed to batch update active status")
	}

	return rowsAffected, nil
}

func (s *ProviderModelService) FindCatalogByID(ctx context.Context, id uint) (*ModelCatalog, error) {
	if id == 0 {
		return nil, platformerrors.NewError(ctx, platformerrors.LayerDomain, platformerrors.ErrorTypeValidation, "model catalog ID is required", nil, "c9bde6a4-6bd1-4f8e-97df-e7b03c3f6f73")
	}

	catalog, err := s.modelCatalogRepo.FindByID(ctx, id)
	if err != nil {
		return nil, platformerrors.AsError(ctx, platformerrors.LayerDomain, err, "failed to find model catalog by ID")
	}
	return catalog, nil
}

func (s *ProviderModelService) BatchUpdateModelDisplayName(ctx context.Context, filter ProviderModelFilter, modelDisplayName string) (int64, error) {
	rowsAffected, err := s.providerModelRepo.BatchUpdateModelDisplayName(ctx, filter, modelDisplayName)
	if err != nil {
		return 0, platformerrors.AsError(ctx, platformerrors.LayerDomain, err, "failed to batch update model display name")
	}
	return rowsAffected, nil
}

func (s *ProviderModelService) DeleteByProviderID(ctx context.Context, providerID uint) error {
	if providerID == 0 {
		return platformerrors.NewError(ctx, platformerrors.LayerDomain, platformerrors.ErrorTypeValidation, "provider_id is required", nil, "1d0c2ebe-1585-45e6-bfb4-0e6ec98e7e2b")
	}

	filter := ProviderModelFilter{
		ProviderID: &providerID,
	}
	models, err := s.providerModelRepo.FindByFilter(ctx, filter, nil)
	if err != nil {
		return platformerrors.AsError(ctx, platformerrors.LayerDomain, err, "failed to find provider models for deletion")
	}

	for _, model := range models {
		if err := s.providerModelRepo.DeleteByID(ctx, model.ID); err != nil {
			return platformerrors.AsError(ctx, platformerrors.LayerDomain, err, fmt.Sprintf("failed to delete provider model %d", model.ID))
		}
	}

	return nil
}

func buildProviderModelFromRaw(provider *Provider, catalogID *uint, model chat.Model) *ProviderModel {
	pricing := extractPricing(model.Raw["pricing"])
	tokenLimits := extractTokenLimits(model.Raw)
	reasoningMeta := extractReasoningMetadata(model)
	providerFlags := extractProviderFlags(model)

	supportsAuto := false
	if reasoningMeta.SupportsAutoMode != nil {
		supportsAuto = *reasoningMeta.SupportsAutoMode
	}
	supportsThinking := false
	if reasoningMeta.SupportsThinkingMode != nil {
		supportsThinking = *reasoningMeta.SupportsThinkingMode
	}

	modelDisplayName := getModelDisplayName(model)

	category := extractCategoryFromModel(model)
	categoryOrder := extractCategoryOrder(model)
	modelOrder := extractModelOrder(model)

	if model.DisplayName == "" && model.ID != "" {
		log.Warn().
			Str("model_id", model.ID).
			Str("provider", string(provider.Kind)).
			Msg("Model missing display_name")
	}
	if len(pricing.Lines) == 0 {
		log.Debug().
			Str("model_id", model.ID).
			Msg("Model missing pricing data")
	}

	kind := ProviderKind(provider.Kind)
	modelPublicID := NormalizeModelKey(kind, model.ID)

	pm := &ProviderModel{
		OrganizationID:          provider.OrganizationID,
		ProviderID:              provider.ID,
		Kind:                    kind,
		ModelCatalogID:          catalogID,
		ModelPublicID:           modelPublicID,
		ProviderOriginalModelID: model.ID,
		ModelDisplayName:        modelDisplayName,
		Category:                category,
		CategoryOrderNumber:     categoryOrder,
		ModelOrderNumber:        modelOrder,
		Pricing:                 pricing,
		TokenLimits:             tokenLimits,
		SupportsAutoMode:        supportsAuto,
		SupportsThinkingMode:    supportsThinking,
		Active:                  false,
	}
	applyReasoningMetadata(pm, reasoningMeta, false)
	pm.ProviderFlags = providerFlags
	return pm
}

func updateProviderModelFromRaw(pm *ProviderModel, provider *Provider, catalog *ModelCatalog, model chat.Model) {
	pm.Kind = ProviderKind(provider.Kind)

	if catalog != nil {
		pm.ModelCatalogID = &catalog.ID
	} else {
		pm.ModelCatalogID = nil
	}

	if catalog == nil || catalog.Status != ModelCatalogStatusUpdated {
		pm.ModelDisplayName = getModelDisplayName(model)
	}

	newPricing := extractPricing(model.Raw["pricing"])
	if len(newPricing.Lines) > 0 {
		pm.Pricing = newPricing
	}

	pm.TokenLimits = extractTokenLimits(model.Raw)
	reasoningMeta := extractReasoningMetadata(model)
	applyReasoningMetadata(pm, reasoningMeta, true)

	if !NativeModelsEnabled(provider) {
		pm.Category = extractCategoryFromModel(model)
		pm.CategoryOrderNumber = extractCategoryOrder(model)
		pm.ModelOrderNumber = extractModelOrder(model)
	}

	flags := extractProviderFlags(model)
	if len(flags) > 0 {
		pm.ProviderFlags = flags
	}

	pm.UpdatedAt = time.Now().UTC()
}

func extractPricing(value any) Pricing {
	if verified, ok := value.(Pricing); ok {
		return verified
	}
	pricing := Pricing{}
	pricingMap, ok := value.(map[string]any)
	if !ok {
		return pricing
	}

	if lines, ok := pricingMap["lines"].([]any); ok {
		for _, line := range lines {
			lineMap, ok := line.(map[string]any)
			if !ok {
				continue
			}
			unitStr, _ := getString(lineMap, "unit")
			amount, ok := floatFromAny(lineMap["amount"])
			if !ok {
				continue
			}
			pricing.Lines = append(pricing.Lines, PriceLine{
				Unit:     PriceUnit(strings.ToLower(strings.TrimSpace(unitStr))),
				Amount:   microUSDFromUSD(amount),
				Currency: "USD",
			})
		}
	}

	return pricing
}

func microUSDFromUSD(usd float64) MicroUSD {
	micros := decimal.NewFromFloat(usd).Shift(6).Round(0).IntPart()
	if usd > 0 {
		micros = max(micros, 1)
	}
	return MicroUSD(micros)
}

func extractTokenLimits(raw map[string]any) *TokenLimits {
	if raw == nil {
		return nil
	}

	limitsMap := raw
	if nested, ok := raw["token_limits"].(map[string]any); ok {
		limitsMap = nested
	}

	hasContextLength := false
	hasMaxCompletion := false
	limits := TokenLimits{}

	if contextLen, ok := floatFromAny(limitsMap["context_length"]); ok {
		limits.ContextLength = int(contextLen)
		hasContextLength = true
	} else if contextLen, ok := floatFromAny(raw["context_length"]); ok {
		limits.ContextLength = int(contextLen)
		hasContextLength = true
	}
	if maxCompletion, ok := floatFromAny(limitsMap["max_completion_tokens"]); ok {
		limits.MaxCompletionTokens = int(maxCompletion)
		hasMaxCompletion = true
	} else if maxCompletion, ok := floatFromAny(raw["max_completion_tokens"]); ok {
		limits.MaxCompletionTokens = int(maxCompletion)
		hasMaxCompletion = true
	}

	if !hasContextLength && !hasMaxCompletion {
		return nil
	}
	return &limits
}

func (s *ProviderModelService) FindModelCountsByProviderIDs(ctx context.Context, providerIDs []uint) (map[uint]int64, error) {
	counts := make(map[uint]int64)

	for _, providerID := range providerIDs {
		filter := ProviderModelFilter{
			ProviderID: &providerID,
		}
		count, err := s.providerModelRepo.Count(ctx, filter)
		if err != nil {
			return nil, platformerrors.AsError(ctx, platformerrors.LayerDomain, err, fmt.Sprintf("failed to count models for provider %d", providerID))
		}
		counts[providerID] = count
	}

	return counts, nil
}

func (s *ProviderModelService) FindActiveModelCountsByProviderIDs(ctx context.Context, providerIDs []uint) (map[uint]int64, error) {
	counts := make(map[uint]int64)

	for _, providerID := range providerIDs {
		active := true
		filter := ProviderModelFilter{
			ProviderID: &providerID,
			Active:     &active,
		}
		count, err := s.providerModelRepo.Count(ctx, filter)
		if err != nil {
			return nil, platformerrors.AsError(ctx, platformerrors.LayerDomain, err, fmt.Sprintf("failed to count active models for provider %d", providerID))
		}
		counts[providerID] = count
	}

	return counts, nil
}

func getModelDisplayName(model chat.Model) string {
	if model.DisplayName != "" {
		return model.DisplayName
	}
	if model.Name != "" {
		return model.Name
	}
	if model.ID != "" {
		return model.ID
	}
	if model.CanonicalSlug != "" {
		return model.CanonicalSlug
	}
	return "Unnamed Model"
}

func extractCategoryFromModel(model chat.Model) string {
	if cat, ok := getString(model.Raw, "category"); ok && cat != "" {
		return cat
	}

	if topProvider, ok := model.Raw["top_provider"].(map[string]any); ok {
		if cat, ok := getString(topProvider, "category"); ok && cat != "" {
			return cat
		}
	}

	return inferLegacyCategory(model)
}

func inferLegacyCategory(model chat.Model) string {

	if containsString(extractStringSlice(model.Raw["supported_parameters"]), "include_reasoning") {
		return "Reasoning"
	}

	if detectEmbeddingSupport(model.ID, model.Raw) {
		return "Embedding"
	}

	inputModalities := extractStringSliceFromMap(model.Raw, "architecture", "input_modalities")
	outputModalities := extractStringSliceFromMap(model.Raw, "architecture", "output_modalities")

	if containsString(outputModalities, "image") {
		return "Image Generation"
	}

	if containsString(inputModalities, "image") && !containsString(outputModalities, "image") {
		return "Vision"
	}

	if containsString(inputModalities, "audio") || containsString(outputModalities, "audio") {
		return "Audio"
	}

	if containsString(inputModalities, "video") || containsString(outputModalities, "video") {
		return "Video"
	}

	return "legacy"
}

func extractCategoryOrder(model chat.Model) int {
	if order, ok := floatFromAny(model.Raw["category_order"]); ok {
		return int(order)
	}
	if order, ok := floatFromAny(model.Raw["category_order_number"]); ok {
		return int(order)
	}
	return 0
}

func extractModelOrder(model chat.Model) int {
	if order, ok := floatFromAny(model.Raw["model_order"]); ok {
		return int(order)
	}
	if order, ok := floatFromAny(model.Raw["model_order_number"]); ok {
		return int(order)
	}
	return 0
}

type ReasoningMetadata struct {
	SupportsThinkingMode    *bool
	SupportsAutoMode        *bool
	DefaultConversationMode string
	ReasoningConfig         *ReasoningConfig
}

func extractReasoningMetadata(model chat.Model) ReasoningMetadata {
	meta := ReasoningMetadata{}
	rawReasoning, _ := model.Raw["reasoning"].(map[string]any)
	rawThinking, _ := model.Raw["thinking"].(map[string]any)
	supportedParams := extractStringSlice(model.Raw["supported_parameters"])

	setBool := func(target **bool, value any) {
		if b, ok := boolFromAny(value); ok {
			*target = ptr.ToBool(b)
		}
	}

	config := &ReasoningConfig{}
	hasReasoningConfig := false

	if rawReasoning != nil {
		setBool(&meta.SupportsAutoMode, rawReasoning["auto"])
		setBool(&meta.SupportsAutoMode, rawReasoning["supports_auto"])
		setBool(&meta.SupportsThinkingMode, rawReasoning["thinking"])
		setBool(&meta.SupportsThinkingMode, rawReasoning["supports_thinking"])

		if defaultMode, ok := getString(rawReasoning, "default_mode"); ok {
			meta.DefaultConversationMode = defaultMode
		} else if defaultMode, ok := getString(rawReasoning, "default_conversation_mode"); ok {
			meta.DefaultConversationMode = defaultMode
		}

		if defEffort, ok := getString(rawReasoning, "default_effort"); ok {
			config.DefaultEffort = defEffort
			hasReasoningConfig = true
		}
		if defEffort, ok := getString(rawReasoning, "reasoning_default_effort"); ok && config.DefaultEffort == "" {
			config.DefaultEffort = defEffort
			hasReasoningConfig = true
		}

		if effortLevels := extractStringSlice(rawReasoning["effort_levels"]); len(effortLevels) > 0 {
			config.EffortLevels = effortLevels
			hasReasoningConfig = true
		}
		if len(config.EffortLevels) == 0 {
			if effortLevels := extractStringSlice(rawReasoning["reasoning_effort_levels"]); len(effortLevels) > 0 {
				config.EffortLevels = effortLevels
				hasReasoningConfig = true
			}
		}

		if maxTokens, ok := floatFromAny(rawReasoning["max_tokens"]); ok {
			mt := int(maxTokens)
			config.MaxTokens = &mt
			hasReasoningConfig = true
		}
		if maxTokens, ok := floatFromAny(rawReasoning["reasoning_max_tokens"]); ok && config.MaxTokens == nil {
			mt := int(maxTokens)
			config.MaxTokens = &mt
			hasReasoningConfig = true
		}

		if latency, ok := floatFromAny(rawReasoning["latency_hint_ms"]); ok {
			l := int(latency)
			config.LatencyHintMs = &l
			hasReasoningConfig = true
		}
		if latency, ok := floatFromAny(rawReasoning["latency_ms"]); ok && config.LatencyHintMs == nil {
			l := int(latency)
			config.LatencyHintMs = &l
			hasReasoningConfig = true
		}

		if multiplier, ok := floatFromAny(rawReasoning["price_multiplier"]); ok {
			config.PriceMultiplier = &multiplier
			hasReasoningConfig = true
		} else if multiplier, ok := floatFromAny(rawReasoning["reasoning_price_multiplier"]); ok {
			config.PriceMultiplier = &multiplier
			hasReasoningConfig = true
		}

		if modeDisplay := extractReasoningModeDisplay(rawReasoning["modes"]); len(modeDisplay) > 0 {
			config.ModeDisplay = modeDisplay
			hasReasoningConfig = true
		}
		if len(config.ModeDisplay) == 0 {
			if modeDisplay := extractReasoningModeDisplay(rawReasoning["mode_display"]); len(modeDisplay) > 0 {
				config.ModeDisplay = modeDisplay
				hasReasoningConfig = true
			}
		}
	}

	if rawThinking != nil {
		setBool(&meta.SupportsThinkingMode, rawThinking["enabled"])

		if maxTokens, ok := floatFromAny(rawThinking["max_tokens"]); ok && config.MaxTokens == nil {
			mt := int(maxTokens)
			config.MaxTokens = &mt
			hasReasoningConfig = true
		}
		if latency, ok := floatFromAny(rawThinking["latency_ms"]); ok && config.LatencyHintMs == nil {
			l := int(latency)
			config.LatencyHintMs = &l
			hasReasoningConfig = true
		}
	}

	if meta.SupportsThinkingMode == nil && containsString(supportedParams, "reasoning_effort") {
		meta.SupportsThinkingMode = ptr.ToBool(true)
	}
	if meta.SupportsAutoMode == nil && containsString(supportedParams, "auto") {
		meta.SupportsAutoMode = ptr.ToBool(true)
	}

	if hasReasoningConfig {
		meta.ReasoningConfig = config
	}

	return meta
}

func applyReasoningMetadata(pm *ProviderModel, meta ReasoningMetadata, preserveExisting bool) {
	if preserveExisting {
		if meta.SupportsAutoMode != nil {
			pm.SupportsAutoMode = *meta.SupportsAutoMode
		}
		if meta.SupportsThinkingMode != nil {
			pm.SupportsThinkingMode = *meta.SupportsThinkingMode
		}
	} else {
		pm.SupportsAutoMode = boolOrDefault(meta.SupportsAutoMode, pm.SupportsAutoMode)
		pm.SupportsThinkingMode = boolOrDefault(meta.SupportsThinkingMode, pm.SupportsThinkingMode)
	}

	if meta.DefaultConversationMode != "" {
		pm.DefaultConversationMode = normalizeConversationMode(meta.DefaultConversationMode, pm.DefaultConversationMode)
	} else if !preserveExisting && pm.DefaultConversationMode == "" {
		pm.DefaultConversationMode = "standard"
	}

	if meta.ReasoningConfig != nil {
		pm.ReasoningConfig = meta.ReasoningConfig
	} else if !preserveExisting {
		pm.ReasoningConfig = nil
	}

	if pm.DefaultConversationMode == "" {
		pm.DefaultConversationMode = normalizeConversationMode("", pm.DefaultConversationMode)
	}
}

func normalizeConversationMode(mode string, fallback string) string {
	m := strings.ToLower(strings.TrimSpace(mode))
	switch m {
	case "auto", "automatic":
		return "auto"
	case "thinking", "reasoning", "long_thought":
		return "thinking"
	case "fast", "standard", "default", "":
		if fallback != "" {
			return fallback
		}
		return "standard"
	default:
		return m
	}
}

func extractReasoningModeDisplay(value any) []ReasoningModeOption {
	result := []ReasoningModeOption{}
	items, ok := value.([]any)
	if !ok {
		return result
	}
	for _, item := range items {
		entry, ok := item.(map[string]any)
		if !ok {
			continue
		}
		name, _ := getString(entry, "name")
		displayName, _ := getString(entry, "display_name")
		description, _ := getString(entry, "description")
		var latency *int
		if v, ok := floatFromAny(entry["latency_hint_ms"]); ok {
			val := int(v)
			latency = &val
		}
		var priceMultiplier *float64
		if v, ok := floatFromAny(entry["price_hint_multiplier"]); ok {
			val := v
			priceMultiplier = &val
		}
		if name == "" && displayName == "" {
			continue
		}
		result = append(result, ReasoningModeOption{
			Name:                name,
			DisplayName:         displayName,
			Description:         description,
			LatencyHintMs:       latency,
			PriceHintMultiplier: priceMultiplier,
		})
	}
	return result
}

func extractProviderFlags(model chat.Model) map[string]any {
	if flags, ok := model.Raw["provider_flags"].(map[string]any); ok {
		return flags
	}
	return nil
}

func boolOrDefault(value *bool, fallback bool) bool {
	if value != nil {
		return *value
	}
	return fallback
}

func boolFromAny(value any) (bool, bool) {
	switch v := value.(type) {
	case bool:
		return v, true
	case string:
		l := strings.ToLower(strings.TrimSpace(v))
		if l == "true" || l == "1" || l == "yes" {
			return true, true
		}
		if l == "false" || l == "0" || l == "no" {
			return false, true
		}
	case float64:
		return v != 0, true
	case int:
		return v != 0, true
	case int64:
		return v != 0, true
	}
	return false, false
}
