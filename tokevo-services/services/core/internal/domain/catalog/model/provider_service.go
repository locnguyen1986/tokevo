package model

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/rs/zerolog/log"

	"tokevo/contract/utils/crypto"
	"tokevo/contract/utils/idgen"
	"tokevo/contract/utils/platformerrors"
	"tokevo/contract/utils/ptr"
	"tokevo/core/internal/config"
	"tokevo/core/internal/domain/platform/query"
	"tokevo/core/internal/domain/routing/credentialsource"
	"tokevo/core/internal/utils/httpclients/chat"
)

const AuthServiceKeyMarker = "___auth_service_stored___"

const SystemOrgID uint = 1

type ProviderAPIKeyManager interface {
	StoreProviderAPIKey(ctx context.Context, orgID uint, providerID, apiKey string) error
	DeleteProviderAPIKey(ctx context.Context, orgID uint, providerID string) error
	ResolveAPIKey(ctx context.Context, storedKey, providerID string) (string, error)
}

type ProviderService struct {
	providerRepo         ProviderRepository
	providerModelService *ProviderModelService
	modelCatalogService  *ModelCatalogService
	providerAPIKeyClient ProviderAPIKeyManager
	inbox                InboxSync
}

func NewProviderService(
	providerRepo ProviderRepository,
	providerModelService *ProviderModelService,
	modelCatalogService *ModelCatalogService,
	providerAPIKeyClient ProviderAPIKeyManager,
) *ProviderService {
	return &ProviderService{
		providerRepo:         providerRepo,
		providerModelService: providerModelService,
		modelCatalogService:  modelCatalogService,
		providerAPIKeyClient: providerAPIKeyClient,
	}
}

func NewProviderServiceWithSync(
	providerRepo ProviderRepository,
	providerModelService *ProviderModelService,
	modelCatalogService *ModelCatalogService,
	providerAPIKeyClient ProviderAPIKeyManager,
	inbox InboxSync,
) *ProviderService {
	s := NewProviderService(providerRepo, providerModelService, modelCatalogService, providerAPIKeyClient)
	s.inbox = inbox
	return s
}

type RegisterProviderInput struct {
	Name            string
	Vendor          string
	Category        ProviderCategory
	BaseURL         string
	Endpoints       EndpointList
	APIKey          string
	Metadata        map[string]string
	Active          bool
	UpstreamHeaders map[string]string
}

type UpdateProviderInput struct {
	Name            *string
	BaseURL         *string
	Endpoints       *EndpointList
	APIKey          *string
	Metadata        *map[string]string
	Active          *bool
	Category        *ProviderCategory
	UpstreamHeaders *map[string]string
}

func (s *ProviderService) BuildTransientProvider(ctx context.Context, input RegisterProviderInput) (*Provider, error) {
	name := strings.TrimSpace(input.Name)
	if name == "" {
		return nil, platformerrors.NewError(ctx, platformerrors.LayerDomain, platformerrors.ErrorTypeValidation, "provider name is required", nil, "5f78ace8-c694-49e1-8125-6191804c2697")
	}

	endpoints, err := normalizeAndValidateEndpoints(input.Endpoints)
	if err != nil {
		return nil, platformerrors.AsError(ctx, platformerrors.LayerDomain, err, "invalid endpoints")
	}
	baseURL := strings.TrimSpace(input.BaseURL)
	if len(endpoints) == 0 {
		if baseURL == "" {
			return nil, platformerrors.NewError(ctx, platformerrors.LayerDomain, platformerrors.ErrorTypeValidation, "base_url is required", nil, "184449fe-ff7f-4c89-a081-8db77bd78494")
		}
		if _, err := url.ParseRequestURI(baseURL); err != nil {
			return nil, platformerrors.NewError(ctx, platformerrors.LayerDomain, platformerrors.ErrorTypeValidation, fmt.Sprintf("invalid base_url format: %v", err), nil, "82e42520-bf3e-49fb-a1d0-2df6d3364a55")
		}
		baseURL = normalizeURL(baseURL)
		endpoints = EndpointList{{URL: baseURL, Weight: 1, Healthy: true}}
	}

	kind := ProviderKindFromVendor(input.Vendor)
	metadata := sanitizeMetadata(input.Metadata)
	if !IsWebSearchKind(kind) {
		metadata = setDefaultCapabilities(kind, metadata)
	}

	category := defaultProviderCategory(input.Category, kind)

	upstreamHeaders, err := normalizeProviderUpstreamHeaders(ctx, input.UpstreamHeaders)
	if err != nil {
		return nil, err
	}

	provider := &Provider{
		PublicID:        "provider-preview",
		UpstreamHeaders: upstreamHeaders,
		DisplayName:     name,
		Kind:            kind,
		Category:        category,
		EncryptedAPIKey: "",
		APIKeyHint:      apiKeyHint(input.APIKey),
		IsModerated:     false,
		Active:          input.Active,
		Metadata:        metadata,
	}
	provider.SetEndpoints(endpoints)
	return provider, nil
}

func (s *ProviderService) RegisterProvider(ctx context.Context, input RegisterProviderInput) (*Provider, error) {
	name := strings.TrimSpace(input.Name)
	if name == "" {
		return nil, platformerrors.NewError(ctx, platformerrors.LayerDomain, platformerrors.ErrorTypeValidation, "provider name is required", nil, "c86f2bc3-5ea3-41d3-b450-e86adb33352c")
	}

	endpoints, err := normalizeAndValidateEndpoints(input.Endpoints)
	if err != nil {
		return nil, platformerrors.AsError(ctx, platformerrors.LayerDomain, err, "invalid endpoints")
	}
	baseURL := strings.TrimSpace(input.BaseURL)
	if len(endpoints) == 0 {
		if baseURL == "" {
			return nil, platformerrors.NewError(ctx, platformerrors.LayerDomain, platformerrors.ErrorTypeValidation, "base_url is required", nil, "c80a4867-6c8b-4adb-878d-41fe1b5e96ae")
		}
		if _, err := url.ParseRequestURI(baseURL); err != nil {
			return nil, platformerrors.NewError(ctx, platformerrors.LayerDomain, platformerrors.ErrorTypeValidation, fmt.Sprintf("invalid base_url format: %v", err), nil, "9e944ba1-c849-4959-957f-cb3de40e2eb1")
		}
		baseURL = normalizeURL(baseURL)
		endpoints = EndpointList{{URL: baseURL, Weight: 1, Healthy: true}}
	}

	kind := ProviderKindFromVendor(input.Vendor)

	upstreamHeaders, err := normalizeProviderUpstreamHeaders(ctx, input.UpstreamHeaders)
	if err != nil {
		return nil, err
	}

	publicID, err := idgen.GenerateSecureID("prov", 16)
	if err != nil {
		return nil, err
	}

	metadata := sanitizeMetadata(input.Metadata)
	if err := validateSyncExcludePattern(ctx, metadata); err != nil {
		return nil, err
	}
	if !IsWebSearchKind(kind) {
		metadata = setDefaultCapabilities(kind, metadata)
	}

	category := defaultProviderCategory(input.Category, kind)

	provider := &Provider{
		PublicID:        publicID,
		UpstreamHeaders: upstreamHeaders,
		DisplayName:     name,
		Kind:            kind,
		Category:        category,
		IsModerated:     false,
		Active:          input.Active,
		Metadata:        metadata,
	}
	provider.SetEndpoints(endpoints)
	if err := validateNativeProviderMetadata(ctx, provider); err != nil {
		return nil, err
	}
	if err := validateWebSearchProvider(ctx, provider); err != nil {
		return nil, err
	}

	if key := strings.TrimSpace(input.APIKey); key != "" {
		if err := s.storeAPIKey(ctx, provider, key); err != nil {
			return nil, err
		}
	}
	if err := s.providerRepo.Create(ctx, provider); err != nil {
		return nil, err
	}
	if err := s.clearOtherWebSearchDefaults(ctx, provider); err != nil {
		return nil, err
	}

	return provider, nil
}

func (s *ProviderService) FindProviderByVendor(ctx context.Context, vendor string) (*Provider, error) {
	kind := ProviderKindFromVendor(vendor)
	filter := ProviderFilter{Kind: &kind}
	result, err := s.providerRepo.FindByFilter(ctx, filter, &query.Pagination{Limit: ptr.ToInt(1)})
	if err != nil {
		return nil, err
	}
	if len(result) == 0 {
		return nil, nil
	}
	return result[0], nil
}

func defaultProviderCategory(category ProviderCategory, kind ProviderKind) ProviderCategory {
	if category != "" {
		return category
	}
	switch {
	case kind == ProviderOCR:
		return ProviderCategoryOCR
	case IsWebSearchKind(kind):
		return ProviderCategoryWebSearch
	default:
		return ProviderCategoryLLM
	}
}

func ProviderKindFromVendor(vendor string) ProviderKind {
	switch strings.ToLower(strings.TrimSpace(vendor)) {
	case "jan":
		return ProviderJan
	case "openrouter":
		return ProviderOpenRouter
	case "openai":
		return ProviderOpenAI
	case "anthropic":
		return ProviderAnthropic
	case "gemini", "google", "googleai":
		return ProviderGoogle
	case "mistral":
		return ProviderMistral
	case "groq":
		return ProviderGroq
	case "cohere":
		return ProviderCohere
	case "ollama":
		return ProviderOllama
	case "replicate":
		return ProviderReplicate
	case "azure_openai", "azure-openai":
		return ProviderAzureOpenAI
	case "aws_bedrock", "bedrock":
		return ProviderAWSBedrock
	case "perplexity":
		return ProviderPerplexity
	case "togetherai", "together":
		return ProviderTogetherAI
	case "huggingface":
		return ProviderHuggingFace
	case "vercel_ai", "vercel-ai", "vercel":
		return ProviderVercelAI
	case "deepinfra":
		return ProviderDeepInfra
	case "ocr", "docling":
		return ProviderOCR
	case "jev", "typesafe", "typesafe.ai", "typesafe_ai", "typesafe-ai":
		return ProviderJev
	case "serper":
		return ProviderSerper
	case "exa":
		return ProviderExa
	case "deepseek_search", "deepseek-search":
		return ProviderDeepSeekSearch
	default:
		return ProviderCustom
	}
}

func apiKeyHint(apiKey string) *string {
	key := strings.TrimSpace(apiKey)
	if len(key) < 4 {
		return nil
	}
	hint := key[len(key)-4:]
	return ptr.ToString(hint)
}

func (s *ProviderService) GetByID(ctx context.Context, providerId uint) (*Provider, error) {
	provider, err := s.providerRepo.FindByID(ctx, providerId)
	if err != nil {
		return nil, err
	}
	return provider, nil
}

func (s *ProviderService) FindByPublicID(ctx context.Context, publicID string) (*Provider, error) {
	return s.providerRepo.FindByPublicID(ctx, publicID)
}

func (s *ProviderService) ActiveForShare(ctx context.Context, ids []uint) (map[uint]bool, error) {
	return s.providerRepo.ActiveForShare(ctx, ids)
}

func (s *ProviderService) GetByIDs(ctx context.Context, ids []uint) (map[uint]*Provider, error) {
	if len(ids) == 0 {
		return make(map[uint]*Provider), nil
	}

	providers, err := s.providerRepo.FindByIDs(ctx, ids)
	if err != nil {
		return nil, err
	}

	result := make(map[uint]*Provider, len(providers))
	for _, provider := range providers {
		result[provider.ID] = provider
	}

	return result, nil
}

func (s *ProviderService) FindProviders(ctx context.Context, filter ProviderFilter) ([]*Provider, error) {
	return s.providerRepo.FindByFilter(ctx, filter, nil)
}

func (s *ProviderService) FindAllActiveProviders(ctx context.Context) ([]*Provider, error) {
	filter := ProviderFilter{Active: ptr.ToBool(true)}
	return s.providerRepo.FindByFilter(ctx, filter, nil)
}

func (s *ProviderService) DeleteProviderByPublicID(ctx context.Context, publicID string) error {
	if strings.TrimSpace(publicID) == "" {
		return platformerrors.NewError(ctx, platformerrors.LayerDomain, platformerrors.ErrorTypeValidation, "provider public ID is required", nil, "35b02081-5c0d-4d65-9841-c1d7a5300829")
	}

	provider, err := s.providerRepo.FindByPublicID(ctx, publicID)
	if err != nil {
		return platformerrors.AsError(ctx, platformerrors.LayerDomain, err, "failed to find provider")
	}
	if provider == nil {
		return platformerrors.NewError(ctx, platformerrors.LayerDomain, platformerrors.ErrorTypeNotFound, "provider not found", nil, "9f6ec5ff-5ce1-4df6-9871-7dd89da8c548")
	}

	if err := s.providerModelService.DeleteByProviderID(ctx, provider.ID); err != nil {
		return platformerrors.AsError(ctx, platformerrors.LayerDomain, err, "failed to delete provider models")
	}

	if err := s.providerRepo.DeleteByID(ctx, provider.ID); err != nil {
		return platformerrors.AsError(ctx, platformerrors.LayerDomain, err, "failed to delete provider")
	}

	if s.providerAPIKeyClient != nil && provider.EncryptedAPIKey != "" {
		if err := s.providerAPIKeyClient.DeleteProviderAPIKey(ctx, SystemOrgID, provider.PublicID); err != nil {
			log.Error().Err(err).Str("provider_id", provider.PublicID).
				Msg("provider deleted, but its API key is still in the auth service")
		}
	}

	return nil
}

func (s *ProviderService) EnsureProvider(ctx context.Context, input RegisterProviderInput) (*Provider, error) {
	providers, err := s.providerRepo.FindByFilter(ctx, ProviderFilter{}, nil)
	if err != nil {
		return nil, err
	}
	for _, p := range providers {
		if p.DisplayName == input.Name {
			return p, nil
		}
	}
	return s.RegisterProvider(ctx, input)
}

func (s *ProviderService) UpdateProvider(ctx context.Context, provider *Provider, input UpdateProviderInput) (*Provider, error) {
	var upstreamHeaders map[string]string
	if input.UpstreamHeaders != nil {
		normalized, err := normalizeProviderUpstreamHeaders(ctx, *input.UpstreamHeaders)
		if err != nil {
			return nil, err
		}
		upstreamHeaders = normalized
	}
	if input.Name != nil {
		name := strings.TrimSpace(*input.Name)
		if name == "" {
			return nil, platformerrors.NewError(ctx, platformerrors.LayerDomain, platformerrors.ErrorTypeValidation, "provider name is required", nil, "a5df830c-8084-4238-9e17-f44950764ca5")
		}
		provider.DisplayName = name
	}
	if input.Endpoints != nil {
		endpoints, err := normalizeAndValidateEndpoints(*input.Endpoints)
		if err != nil {
			return nil, platformerrors.AsError(ctx, platformerrors.LayerDomain, err, "invalid endpoints")
		}
		provider.SetEndpoints(endpoints)
	}
	if input.BaseURL != nil && (input.Endpoints == nil || len(*input.Endpoints) == 0) {
		baseURL := strings.TrimSpace(*input.BaseURL)
		if baseURL == "" {
			return nil, platformerrors.NewError(ctx, platformerrors.LayerDomain, platformerrors.ErrorTypeValidation, "base_url is required", nil, "302ffb5e-243f-4112-99ec-e4f9bfbc331a")
		}
		if _, err := url.ParseRequestURI(baseURL); err != nil {
			return nil, platformerrors.NewError(ctx, platformerrors.LayerDomain, platformerrors.ErrorTypeValidation, fmt.Sprintf("invalid base_url format: %v", err), nil, "0037a0ec-1342-49e9-8479-cda7db9d1ce8")
		}
		normalized := normalizeURL(baseURL)
		provider.SetEndpoints(EndpointList{{URL: normalized, Weight: 1, Healthy: true}})
	}
	if input.Metadata != nil {
		sanitized := sanitizeMetadata(*input.Metadata)
		if err := validateSyncExcludePattern(ctx, sanitized); err != nil {
			return nil, err
		}
		if IsWebSearchKind(provider.Kind) {
			provider.Metadata = sanitized
		} else {
			provider.Metadata = setDefaultCapabilities(provider.Kind, sanitized)
		}
	}
	if input.Category != nil {
		provider.Category = *input.Category
	}
	if input.UpstreamHeaders != nil {
		provider.UpstreamHeaders = upstreamHeaders
	}
	shouldDisableProviderModels := false
	if input.Active != nil {
		shouldDisableProviderModels = provider.Active && !*input.Active
	}
	if input.Active != nil {
		provider.Active = *input.Active
	}
	if err := validateNativeProviderMetadata(ctx, provider); err != nil {
		return nil, err
	}
	if err := validateWebSearchProvider(ctx, provider); err != nil {
		return nil, err
	}
	if input.APIKey != nil {
		if key := strings.TrimSpace(*input.APIKey); key != "" {
			if err := s.storeAPIKey(ctx, provider, key); err != nil {
				return nil, err
			}
		} else {
			if s.providerAPIKeyClient != nil {
				if err := s.providerAPIKeyClient.DeleteProviderAPIKey(ctx, SystemOrgID, provider.PublicID); err != nil {
					return nil, platformerrors.AsError(ctx, platformerrors.LayerDomain, err, "failed to delete provider API key from auth service")
				}
			}
			provider.EncryptedAPIKey = ""
			provider.APIKeyHint = nil
		}
	}
	if err := s.providerRepo.Update(ctx, provider); err != nil {
		return nil, err
	}
	if err := s.clearOtherWebSearchDefaults(ctx, provider); err != nil {
		return nil, err
	}

	if shouldDisableProviderModels {
		filter := ProviderModelFilter{
			ProviderID: ptr.ToUint(provider.ID),
		}
		if _, err := s.providerModelService.BatchUpdateActive(ctx, filter, false); err != nil {
			return nil, platformerrors.AsError(ctx, platformerrors.LayerDomain, err, "failed to disable provider models")
		}
	}

	return provider, nil
}

func (s *ProviderService) storeAPIKey(ctx context.Context, provider *Provider, key string) error {
	if s.providerAPIKeyClient == nil {
		return platformerrors.NewError(ctx, platformerrors.LayerDomain, platformerrors.ErrorTypeInternal,
			"auth service client not configured for provider API key storage", nil, "9459a923-5282-4cc0-88f7-4f68d61af8a6")
	}
	if err := s.providerAPIKeyClient.StoreProviderAPIKey(ctx, SystemOrgID, provider.PublicID, key); err != nil {
		return platformerrors.AsError(ctx, platformerrors.LayerDomain, err, "failed to store provider API key in auth service")
	}
	provider.EncryptedAPIKey = AuthServiceKeyMarker
	provider.APIKeyHint = apiKeyHint(key)
	return nil
}

func normalizeAndValidateEndpoints(endpoints EndpointList) (EndpointList, error) {
	if len(endpoints) == 0 {
		return endpoints, nil
	}

	normalized := make(EndpointList, 0, len(endpoints))
	for _, ep := range endpoints {
		urlStr := strings.TrimSpace(ep.URL)
		if urlStr == "" {
			continue
		}
		if _, err := url.ParseRequestURI(urlStr); err != nil {
			return nil, fmt.Errorf("invalid endpoint url %q: %w", urlStr, err)
		}
		if ep.Weight <= 0 {
			ep.Weight = 1
		}
		ep.URL = normalizeURL(urlStr)
		ep.Healthy = true
		normalized = append(normalized, ep)
	}
	return normalized, nil
}

func (s *ProviderService) ListingStart() time.Time { return s.inbox.now() }

func (s *ProviderService) SyncProviderModelsWithOptions(ctx context.Context, provider *Provider, listedAt time.Time, models []chat.Model, autoEnableNewModels bool) ([]*ProviderModel, error) {
	return s.SyncProviderModelsWithSelection(ctx, provider, listedAt, models, autoEnableNewModels, nil)
}

func (s *ProviderService) SyncProviderModelsWithSelection(ctx context.Context, provider *Provider, listedAt time.Time, models []chat.Model, autoEnableNewModels bool, selectedModelIDs *[]string) ([]*ProviderModel, error) {
	models = ExcludeSyncedModels(provider, models)
	if NativeModelsEnabled(provider) {
		return s.syncNativeModels(ctx, provider, listedAt, models, autoEnableNewModels, selectedModelIDs)
	}
	models = ApplyProviderKindDefaults(provider, models)
	if s.CatalogSyncMode() == CatalogSyncInbox {
		return s.syncToInbox(ctx, provider, listedAt, models, selectedModelIDs, true)
	}
	kind := ProviderKind(provider.Kind)
	remotePublicIDs := make(map[string]bool, len(models))
	remoteUpstreamIDs := make(map[string]bool, len(models))
	for _, m := range models {
		originalID := strings.TrimSpace(m.ID)
		if originalID == "" {
			continue
		}
		remotePublicIDs[NormalizeModelKey(kind, originalID)] = true
		remoteUpstreamIDs[originalID] = true
	}

	models = filterModelsForSelection(provider.Kind, models, selectedModelIDs)

	catalogs, createdFlags, err := s.modelCatalogService.BatchUpsertCatalogs(ctx, provider, models)
	if err != nil {
		log.Error().
			Str("provider", provider.DisplayName).
			Err(err).
			Msg("failed to batch upsert catalogs")
		return nil, err
	}

	existingModels, err := s.providerModelService.FindByFilter(ctx, ProviderModelFilter{
		ProviderID: ptr.ToUint(provider.ID),
	})
	if err != nil {
		log.Error().
			Str("provider", provider.DisplayName).
			Err(err).
			Msg("failed to fetch existing provider models")
		return nil, err
	}

	existingModelPublicIDs := make(map[string]bool)
	for _, existingModel := range existingModels {
		existingModelPublicIDs[existingModel.ModelPublicID] = true
	}

	results := make([]*ProviderModel, 0, len(models))
	skippedCount := 0

	for _, model := range models {
		publicID := catalogPublicID(provider.Kind, model.ID, model.CanonicalSlug)
		catalog, exists := catalogs[publicID]
		if !exists || catalog == nil {
			log.Warn().
				Str("model_id", model.ID).
				Str("public_id", publicID).
				Str("provider", provider.DisplayName).
				Msg("catalog not found in batch results")
			continue
		}

		modelPublicID := NormalizeModelKey(kind, model.ID)

		if existingModelPublicIDs[modelPublicID] {
			skippedCount++
			continue
		}

		shouldAutoEnable := shouldAutoEnableProviderModel(autoEnableNewModels, createdFlags, publicID)
		providerModel, err := s.providerModelService.UpsertProviderModelWithOptions(ctx, provider, catalog, model, shouldAutoEnable)
		if err != nil {
			log.Error().
				Str("model_id", model.ID).
				Str("provider", provider.DisplayName).
				Err(err).
				Msgf("failed to upsert provider model for '%s' from provider '%s'", model.ID, provider.DisplayName)
			continue
		}
		results = append(results, providerModel)
		existingModelPublicIDs[modelPublicID] = true
	}

	if skippedCount > 0 {
		log.Info().
			Str("provider", provider.DisplayName).
			Int("skipped", skippedCount).
			Int("created", len(results)).
			Msg("skipped existing models during sync")
	}

	if err := s.deactivateRemovedProviderModels(ctx, provider, remotePublicIDs, remoteUpstreamIDs); err != nil {
		log.Error().
			Str("provider", provider.DisplayName).
			Err(err).
			Msg("failed to deactivate provider models removed upstream")
	}

	if s.inbox.Stamps != nil {
		if err := s.inbox.Stamps.Stamp(ctx, provider.ID); err != nil {
			return nil, err
		}
	}
	now := time.Now().UTC()
	provider.LastSyncedAt = &now

	return results, nil
}

func (s *ProviderService) deactivateRemovedProviderModels(ctx context.Context, provider *Provider, remotePublicIDs, remoteUpstreamIDs map[string]bool) error {
	activeModels, err := s.providerModelService.FindByFilter(ctx, ProviderModelFilter{
		ProviderID: ptr.ToUint(provider.ID),
		Active:     ptr.ToBool(true),
	})
	if err != nil {
		return err
	}

	missing := withoutKept(modelsRemovedUpstream(activeModels, remotePublicIDs, remoteUpstreamIDs), keepUnlisted(provider))
	if len(missing) == 0 {
		return nil
	}

	deactivated := int64(0)
	for _, pm := range missing {
		n, err := s.providerModelService.BatchUpdateActive(ctx, ProviderModelFilter{
			IDs:                     &[]uint{pm.ID},
			ProviderID:              ptr.ToUint(provider.ID),
			ModelPublicID:           ptr.ToString(pm.ModelPublicID),
			ProviderOriginalModelID: ptr.ToString(pm.ProviderOriginalModelID),
			Active:                  ptr.ToBool(true),
		}, false)
		if err != nil {
			return err
		}
		deactivated += n
	}

	log.Info().
		Str("provider", provider.DisplayName).
		Int64("deactivated", deactivated).
		Int("changed_since_read", len(missing)-int(deactivated)).
		Msg("deactivated provider models no longer present upstream")
	return nil
}

func shouldAutoEnableProviderModel(autoEnableNewModels bool, createdFlags map[string]bool, catalogPublicID string) bool {
	return autoEnableNewModels && createdFlags[catalogPublicID]
}

func modelsRemovedUpstream(activeModels []*ProviderModel, remotePublicIDs, remoteUpstreamIDs map[string]bool) []*ProviderModel {
	missing := make([]*ProviderModel, 0)
	for _, pm := range activeModels {
		if pm == nil {
			continue
		}
		if !offeringListed(pm,
			func(upstream string) bool { return remoteUpstreamIDs[upstream] },
			func(key string) bool { return remotePublicIDs[key] }) {
			missing = append(missing, pm)
		}
	}
	return missing
}

func offeringListed(pm *ProviderModel, upstreamListed, keyListed func(string) bool) bool {
	if upstream := strings.TrimSpace(pm.ProviderOriginalModelID); upstream != "" {
		return upstreamListed(upstream)
	}
	return keyListed(pm.ModelPublicID)
}

func filterModelsForSelection(kind ProviderKind, models []chat.Model, selectedModelIDs *[]string) []chat.Model {
	if selectedModelIDs == nil {
		return models
	}

	selected := make(map[string]struct{}, len(*selectedModelIDs)*2)
	for _, id := range *selectedModelIDs {
		trimmed := strings.TrimSpace(id)
		if trimmed == "" {
			continue
		}
		selected[strings.ToLower(trimmed)] = struct{}{}
	}
	if len(selected) == 0 {
		return []chat.Model{}
	}

	filtered := make([]chat.Model, 0, len(models))
	seenPublicIDs := make(map[string]struct{}, len(models))
	for _, model := range models {
		originalID := strings.TrimSpace(model.ID)
		if originalID == "" {
			continue
		}
		modelPublicID := NormalizeModelKey(kind, originalID)
		catalogID := catalogPublicID(kind, originalID, model.CanonicalSlug)

		matches := false
		for _, candidate := range []string{originalID, modelPublicID, catalogID} {
			if candidate == "" {
				continue
			}
			if _, ok := selected[strings.ToLower(candidate)]; ok {
				matches = true
				break
			}
		}
		if !matches {
			continue
		}
		if _, exists := seenPublicIDs[modelPublicID]; exists {
			continue
		}
		seenPublicIDs[modelPublicID] = struct{}{}
		filtered = append(filtered, model)
	}
	return filtered
}

func (s *ProviderService) PreviewProviderModels(ctx context.Context, provider *Provider, models []chat.Model) ([]ProviderModelPreview, error) {
	if provider == nil {
		return nil, platformerrors.NewError(ctx, platformerrors.LayerDomain, platformerrors.ErrorTypeValidation, "provider is required", nil, "d8f4fe2d-0d2c-4454-8fae-c7eaa447a1bc")
	}

	models = ApplyProviderKindDefaults(provider, models)
	existingByModelPublicID := make(map[string]*ProviderModel)
	if provider.ID != 0 {
		existingModels, err := s.providerModelService.FindByFilter(ctx, ProviderModelFilter{
			ProviderID: ptr.ToUint(provider.ID),
		})
		if err != nil {
			return nil, platformerrors.AsError(ctx, platformerrors.LayerDomain, err, "failed to find existing provider models")
		}
		for _, existing := range existingModels {
			if existing == nil {
				continue
			}
			existingByModelPublicID[existing.ModelPublicID] = existing
		}
	}

	previews := make([]ProviderModelPreview, 0, len(models))
	seenPublicIDs := make(map[string]struct{}, len(models))
	for _, rawModel := range models {
		originalID := strings.TrimSpace(rawModel.ID)
		if originalID == "" {
			continue
		}
		modelPublicID := NormalizeModelKey(provider.Kind, originalID)
		if modelPublicID == "" {
			continue
		}
		if _, exists := seenPublicIDs[modelPublicID]; exists {
			continue
		}
		seenPublicIDs[modelPublicID] = struct{}{}

		providerModel := buildProviderModelFromRaw(provider, nil, rawModel)
		catalog := buildModelCatalogFromModel(provider, rawModel)

		var family *string
		if catalog.Family != "" {
			family = ptr.ToString(catalog.Family)
		}

		preview := ProviderModelPreview{
			ModelPublicID:           providerModel.ModelPublicID,
			ProviderOriginalModelID: providerModel.ProviderOriginalModelID,
			ModelDisplayName:        providerModel.ModelDisplayName,
			Category:                providerModel.Category,
			CategoryOrderNumber:     providerModel.CategoryOrderNumber,
			ModelOrderNumber:        providerModel.ModelOrderNumber,
			Pricing:                 providerModel.Pricing,
			TokenLimits:             providerModel.TokenLimits,
			Family:                  family,
			NoTextAnswer:            !answersInText(rawModel.Raw),
			SupportsImages:          catalog.SupportsImages,
			SupportsEmbeddings:      catalog.SupportsEmbeddings,
			SupportsReasoning:       catalog.SupportsReasoning,
			SupportsInstruct:        catalog.SupportsInstruct,
			SupportsAudio:           catalog.SupportsAudio,
			SupportsVideo:           catalog.SupportsVideo,
			SupportsTools:           catalog.SupportsTools,
			SupportsBrowser:         catalog.SupportsBrowser,
		}

		if len(preview.Pricing.Lines) == 0 {
			if listed := listedUSDPerToken(rawModel.Raw); listed != nil {
				preview.ReferencePricing, preview.ReferencePricingSource = listed, ReferencePricingFromProvider
			}
		}

		if existing := existingByModelPublicID[providerModel.ModelPublicID]; existing != nil {
			preview.AlreadySynced = true
			preview.Active = existing.Active
			preview.ProviderModelPublicID = ptr.ToString(existing.PublicID)
		}

		previews = append(previews, preview)
	}

	return previews, nil
}

func normalizeProviderUpstreamHeaders(ctx context.Context, headers map[string]string) (map[string]string, error) {
	normalized, err := credentialsource.NormalizeUpstreamHeaders(headers)
	if err != nil {
		return nil, platformerrors.NewError(ctx, platformerrors.LayerDomain, platformerrors.ErrorTypeValidation, err.Error(), err, "0b6f4d2e-7a51-4c3e-9e1d-5f2a8c9b3d71")
	}
	return normalized, nil
}

func validateSyncExcludePattern(ctx context.Context, metadata map[string]string) error {
	for _, key := range []string{MetadataKeySyncExcludePattern, MetadataKeySyncKeepUnlistedPattern} {
		pattern := strings.TrimSpace(metadata[key])
		if pattern == "" {
			continue
		}
		if _, err := regexp.Compile("(?i)" + pattern); err != nil {
			return platformerrors.NewError(ctx, platformerrors.LayerDomain, platformerrors.ErrorTypeValidation,
				key+" is not a valid regular expression: "+err.Error(), err, "8e2b6c41-5d0a-4f37-b9e1-2c7a4d6f8b02")
		}
	}
	return nil
}

func sanitizeMetadata(metadata map[string]string) map[string]string {
	if len(metadata) == 0 {
		return nil
	}
	result := make(map[string]string, len(metadata))
	for key, value := range metadata {
		k := strings.TrimSpace(key)
		v := strings.TrimSpace(value)
		if k == "" || v == "" {
			continue
		}
		result[k] = v
	}
	if len(result) == 0 {
		return nil
	}
	return result
}

func setDefaultCapabilities(kind ProviderKind, metadata map[string]string) map[string]string {
	if metadata == nil {
		metadata = make(map[string]string)
	}

	defaults := GetDefaultCapabilities(kind)

	if _, exists := metadata[MetadataKeyImageInput]; !exists {
		if imageInputJSON, err := json.Marshal(defaults.ImageInput); err == nil {
			metadata[MetadataKeyImageInput] = string(imageInputJSON)
		}
	}

	if _, exists := metadata[MetadataKeyFileAttachment]; !exists {
		if fileAttachmentJSON, err := json.Marshal(defaults.FileAttachment); err == nil {
			metadata[MetadataKeyFileAttachment] = string(fileAttachmentJSON)
		}
	}

	return metadata
}

func (s *ProviderService) DecryptProviderAPIKey(ctx context.Context, p *Provider) (string, error) {
	if p == nil || strings.TrimSpace(p.EncryptedAPIKey) == "" {
		return "", nil
	}
	if s.providerAPIKeyClient != nil {
		return s.providerAPIKeyClient.ResolveAPIKey(ctx, p.EncryptedAPIKey, p.PublicID)
	}
	secret := strings.TrimSpace(config.GetGlobal().ModelProviderSecret)
	if secret == "" {
		return "", fmt.Errorf("model provider secret is not configured")
	}
	return crypto.DecryptWithPrevious(secret, config.GetGlobal().ModelProviderSecretPrevious, p.EncryptedAPIKey)
}

func (s *ProviderService) FindAllActiveProvidersByCategory(ctx context.Context, category ProviderCategory) ([]*Provider, error) {
	filter := ProviderFilter{
		Active:   ptr.ToBool(true),
		Category: &category,
	}
	return s.providerRepo.FindByFilter(ctx, filter, nil)
}
