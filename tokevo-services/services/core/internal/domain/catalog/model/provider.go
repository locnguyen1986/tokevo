package model

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"tokevo/core/internal/domain/platform/query"
)

type ProviderKind string

const (
	ProviderJan         ProviderKind = "jan"
	ProviderOpenAI      ProviderKind = "openai"
	ProviderOpenRouter  ProviderKind = "openrouter"
	ProviderAnthropic   ProviderKind = "anthropic"
	ProviderGoogle      ProviderKind = "google"
	ProviderMistral     ProviderKind = "mistral"
	ProviderGroq        ProviderKind = "groq"
	ProviderCohere      ProviderKind = "cohere"
	ProviderOllama      ProviderKind = "ollama"
	ProviderReplicate   ProviderKind = "replicate"
	ProviderAzureOpenAI ProviderKind = "azure_openai"
	ProviderAWSBedrock  ProviderKind = "aws_bedrock"
	ProviderPerplexity  ProviderKind = "perplexity"
	ProviderTogetherAI  ProviderKind = "togetherai"
	ProviderHuggingFace ProviderKind = "huggingface"
	ProviderVercelAI    ProviderKind = "vercel_ai"
	ProviderDeepInfra   ProviderKind = "deepinfra"
	ProviderCustom      ProviderKind = "custom"
	ProviderOCR         ProviderKind = "ocr"
	ProviderJev         ProviderKind = "jev"
)

type ProviderCategory string

const (
	ProviderCategoryLLM       ProviderCategory = "llm"
	ProviderCategoryOCR       ProviderCategory = "ocr"
	ProviderCategoryDocling   ProviderCategory = "docling"
	ProviderCategoryEmbedding ProviderCategory = "embedding"
)

type Provider struct {
	ID              uint              `json:"id"`
	OrganizationID  uint              `json:"organization_id"`
	PublicID        string            `json:"public_id"`
	DisplayName     string            `json:"display_name"`
	Kind            ProviderKind      `json:"kind"`
	Category        ProviderCategory  `json:"category"`
	BaseURL         string            `json:"base_url"`
	Endpoints       EndpointList      `json:"endpoints,omitempty"`
	EncryptedAPIKey string            `json:"-"`
	APIKeyHint      *string           `json:"api_key_hint,omitempty"`
	IsModerated     bool              `json:"is_moderated"`
	Active          bool              `json:"active"`
	Metadata        map[string]string `json:"metadata,omitempty"`
	UpstreamHeaders map[string]string `json:"upstream_headers,omitempty"`
	LastSyncedAt    *time.Time        `json:"last_synced_at,omitempty"`
	CreatedAt       time.Time         `json:"created_at"`
	UpdatedAt       time.Time         `json:"updated_at"`
}

const (
	MetadataKeyImageInput              = "image_input"
	MetadataKeyFileAttachment          = "file_attachment"
	MetadataKeyDescription             = "description"
	MetadataKeyEnvironment             = "environment"
	MetadataKeyAutoEnableModels        = "auto_enable_new_models"
	MetadataKeyToolSupport             = "tool_support"
	MetadataKeyEmbeddingModel          = "model"
	MetadataKeyEmbeddingDim            = "dimension"
	MetadataKeyProviderTier            = "provider_tier"
	MetadataKeySyncExcludePattern      = "sync_exclude_pattern"
	MetadataKeySyncKeepUnlistedPattern = "sync_keep_unlisted_pattern"
	MetadataKeyManualModelIDs          = "manual_model_ids"
)

type ProviderTier string

const (
	ProviderTierBudget   ProviderTier = "budget"
	ProviderTierStandard ProviderTier = "standard"
	ProviderTierPremium  ProviderTier = "premium"
)

func NormalizeProviderTier(raw string) ProviderTier {
	switch ProviderTier(strings.ToLower(strings.TrimSpace(raw))) {
	case ProviderTierBudget:
		return ProviderTierBudget
	case ProviderTierPremium:
		return ProviderTierPremium
	default:
		return ProviderTierStandard
	}
}

type ImageInputCapability struct {
	Supported bool   `json:"supported"`
	URL       bool   `json:"url"`
	Base64    bool   `json:"base64"`
	Schema    string `json:"schema"`
}

type FileAttachmentCapability struct {
	Supported  bool   `json:"supported"`
	URL        bool   `json:"url"`
	Base64     bool   `json:"base64"`
	FileUpload bool   `json:"file_upload"`
	Schema     string `json:"schema"`
}

func (p *Provider) GetImageInputCapability() (*ImageInputCapability, error) {
	if p.Metadata == nil {
		return &ImageInputCapability{Supported: false}, nil
	}

	val, ok := p.Metadata[MetadataKeyImageInput]
	if !ok || val == "" {
		return &ImageInputCapability{Supported: false}, nil
	}

	if val == "true" || val == "1" {
		return &ImageInputCapability{Supported: true, URL: true, Base64: true}, nil
	}
	if val == "false" || val == "0" {
		return &ImageInputCapability{Supported: false}, nil
	}

	var cap ImageInputCapability
	if err := json.Unmarshal([]byte(val), &cap); err != nil {
		return &ImageInputCapability{Supported: false}, nil
	}

	return &cap, nil
}

func (p *Provider) GetFileAttachmentCapability() (*FileAttachmentCapability, error) {
	if p.Metadata == nil {
		return &FileAttachmentCapability{Supported: false}, nil
	}

	val, ok := p.Metadata[MetadataKeyFileAttachment]
	if !ok || val == "" {
		return &FileAttachmentCapability{Supported: false}, nil
	}

	if val == "true" || val == "1" {
		return &FileAttachmentCapability{Supported: true, URL: true, Base64: true, FileUpload: true}, nil
	}
	if val == "false" || val == "0" {
		return &FileAttachmentCapability{Supported: false}, nil
	}

	var cap FileAttachmentCapability
	if err := json.Unmarshal([]byte(val), &cap); err != nil {
		return &FileAttachmentCapability{Supported: false}, nil
	}

	return &cap, nil
}

func (p *Provider) GetProviderTier() ProviderTier {
	if p == nil || p.Metadata == nil {
		return ProviderTierStandard
	}
	return NormalizeProviderTier(p.Metadata[MetadataKeyProviderTier])
}

func (p *Provider) SupportsTools() bool {
	if p == nil || p.Metadata == nil {
		return false
	}
	val := strings.TrimSpace(strings.ToLower(p.Metadata[MetadataKeyToolSupport]))
	switch val {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}

func (p *Provider) GetEndpoints() EndpointList {
	if len(p.Endpoints) > 0 {
		return p.Endpoints
	}
	if p.BaseURL != "" {
		return EndpointList{{URL: p.BaseURL, Weight: 1, Healthy: true}}
	}
	return nil
}

func (p *Provider) SetEndpoints(endpoints EndpointList) {
	p.Endpoints = endpoints
	if len(endpoints) > 0 {
		p.BaseURL = endpoints[0].URL
	}
}

func (p *Provider) HasMultipleEndpoints() bool {
	return len(p.Endpoints) > 1
}

type ProviderFilter struct {
	IDs              *[]uint
	PublicID         *string
	Kind             *ProviderKind
	Category         *ProviderCategory
	Active           *bool
	IsModerated      *bool
	LastSyncedAfter  *time.Time
	LastSyncedBefore *time.Time
	SearchText       *string
}

type AccessibleModels struct {
	Providers      []*Provider            `json:"providers"`
	ProviderModels []*ProviderModel       `json:"provider_models"`
	Catalogs       map[uint]*ModelCatalog `json:"-"`
}

type ProviderRepository interface {
	Create(ctx context.Context, provider *Provider) error
	Update(ctx context.Context, provider *Provider) error
	DeleteByID(ctx context.Context, id uint) error
	FindByID(ctx context.Context, id uint) (*Provider, error)
	FindByPublicID(ctx context.Context, publicID string) (*Provider, error)
	FindByFilter(ctx context.Context, filter ProviderFilter, p *query.Pagination) ([]*Provider, error)
	Count(ctx context.Context, filter ProviderFilter) (int64, error)
	FindByIDs(ctx context.Context, ids []uint) ([]*Provider, error)
	ActiveForShare(ctx context.Context, ids []uint) (map[uint]bool, error)
}
