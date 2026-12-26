package model

import (
	"context"
	"strings"
	"time"

	"tokevo/core/internal/domain/platform/query"
)

type MicroUSD int64

type PriceUnit string

const (
	Per1KPromptTokens        PriceUnit = "per_1k_prompt_tokens"         //nolint:gosec // G101: price unit identifier, not a credential
	Per1KCompletionTokens    PriceUnit = "per_1k_completion_tokens"     //nolint:gosec // G101: price unit identifier, not a credential
	Per1KCacheCreationTokens PriceUnit = "per_1k_cache_creation_tokens" //nolint:gosec // G101: price unit identifier, not a credential
	// Per1KCacheCreation1hTokens prices cache writes made with a one-hour TTL
	// (Anthropic's `cache_control.ttl: "1h"`), which upstreams list at a higher
	// rate than the default five-minute write. Per1KCacheCreationTokens keeps
	// pricing every other cache write. A catalog without this line prices 1h
	// writes at the Per1KCacheCreationTokens rate, never at zero (see
	// billingceiling.RateFromSnapshot).
	Per1KCacheCreation1hTokens PriceUnit = "per_1k_cache_creation_1h_tokens" //nolint:gosec // G101: price unit identifier, not a credential
	Per1KCacheReadTokens       PriceUnit = "per_1k_cache_read_tokens"        //nolint:gosec // G101: price unit identifier, not a credential
	PerRequest                 PriceUnit = "per_request"
	PerImage                   PriceUnit = "per_image"
	PerWebSearch               PriceUnit = "per_web_search"
	PerInternalReasoning       PriceUnit = "per_internal_reasoning"

	// The voice units (OpenAI Realtime and transcription). Realtime reports
	// each input and output class separately, so each has its own rate; text
	// tokens keep the Per1KPromptTokens / Per1KCompletionTokens /
	// Per1KCacheReadTokens lines above. A catalog without one of the cached
	// or image lines rates those tokens at the matching uncached input rate,
	// never at zero (billingceiling.RateFromSnapshot).
	Per1KAudioInputTokens     PriceUnit = "per_1k_audio_input_tokens"      //nolint:gosec // G101: price unit identifier, not a credential
	Per1KAudioOutputTokens    PriceUnit = "per_1k_audio_output_tokens"     //nolint:gosec // G101: price unit identifier, not a credential
	Per1KAudioCacheReadTokens PriceUnit = "per_1k_audio_cache_read_tokens" //nolint:gosec // G101: price unit identifier, not a credential
	Per1KImageInputTokens     PriceUnit = "per_1k_image_input_tokens"      //nolint:gosec // G101: price unit identifier, not a credential
	Per1KImageCacheReadTokens PriceUnit = "per_1k_image_cache_read_tokens" //nolint:gosec // G101: price unit identifier, not a credential
	// Per1KAudioInputSeconds prices duration-billed transcription
	// (gpt-transcribe, gpt-live-transcribe) per thousand seconds of input
	// audio, which keeps sub-micro-dollar per-second rates integral:
	// $0.000283/s is 283333 micro-USD per 1K seconds.
	Per1KAudioInputSeconds PriceUnit = "per_1k_audio_input_seconds"
)

var knownPriceUnits = map[PriceUnit]bool{
	Per1KPromptTokens: true, Per1KCompletionTokens: true, Per1KCacheCreationTokens: true,
	Per1KCacheCreation1hTokens: true, Per1KCacheReadTokens: true, PerRequest: true, PerImage: true,
	PerWebSearch: true, PerInternalReasoning: true, Per1KAudioInputTokens: true, Per1KAudioOutputTokens: true,
	Per1KAudioCacheReadTokens: true, Per1KImageInputTokens: true, Per1KImageCacheReadTokens: true,
	Per1KAudioInputSeconds: true,
}

func KnownPriceUnit(u PriceUnit) bool {
	return knownPriceUnits[u]
}

func VoiceTokenUnits() []PriceUnit {
	return []PriceUnit{Per1KAudioInputTokens, Per1KAudioOutputTokens, Per1KAudioCacheReadTokens,
		Per1KImageInputTokens, Per1KImageCacheReadTokens}
}

// PriceLine is a single line item (e.g., prompt token price).
type PriceLine struct {
	Unit     PriceUnit `json:"unit"`
	Amount   MicroUSD  `json:"amount_micro_usd" swaggertype:"integer"` // e.g., 15000 -> $0.0150
	Currency string    `json:"currency"`                               // "USD" (fixed if you only bill in USD)
}

// Pricing groups price lines for a model.
type Pricing struct {
	Lines []PriceLine `json:"lines"` // flexible: add/remove units without schema churn
}

// TokenLimits for context and completion.
type TokenLimits struct {
	ContextLength       int `json:"context_length"`        // e.g., 400000
	MaxCompletionTokens int `json:"max_completion_tokens"` // e.g., 128000
}

type ReasoningModeOption struct {
	Name                string   `json:"name"`
	DisplayName         string   `json:"display_name"`
	Description         string   `json:"description,omitempty"`
	LatencyHintMs       *int     `json:"latency_hint_ms,omitempty"`
	PriceHintMultiplier *float64 `json:"price_hint_multiplier,omitempty"`
}

type ReasoningConfig struct {
	EffortLevels    []string              `json:"effort_levels,omitempty"`
	DefaultEffort   string                `json:"default_effort,omitempty"`
	MaxTokens       *int                  `json:"max_tokens,omitempty"`
	PriceMultiplier *float64              `json:"price_multiplier,omitempty"`
	LatencyHintMs   *int                  `json:"latency_hint_ms,omitempty"`
	ModeDisplay     []ReasoningModeOption `json:"mode_display,omitempty"`
}

type PricingSource string

const (
	PricingSourceSynced PricingSource = "synced"
	PricingSourceManual PricingSource = "manual"
)

func NormalizePricingSource(s PricingSource) PricingSource {
	if s == PricingSourceManual {
		return PricingSourceManual
	}
	return PricingSourceSynced
}

type ProviderModel struct {
	ID                      uint             `json:"id"`
	OrganizationID          uint             `json:"organization_id"`
	PublicID                string           `json:"public_id"`
	ProviderID              uint             `json:"provider_id"`
	Kind                    ProviderKind     `json:"kind"`
	ModelCatalogID          *uint            `json:"model_catalog_id"`
	ModelPublicID           string           `json:"model_public_id"`
	ModelDisplayName        string           `json:"model_display_name"`
	ProviderOriginalModelID string           `json:"provider_original_model_id"`
	Category                string           `json:"category"`
	CategoryOrderNumber     int              `json:"category_order_number"`
	ModelOrderNumber        int              `json:"model_order_number"`
	Pricing                 Pricing          `json:"pricing"`
	PricingSource           PricingSource    `json:"pricing_source"`
	TokenLimits             *TokenLimits     `json:"token_limits,omitempty"`
	SupportsAutoMode        bool             `json:"supports_auto_mode"`
	SupportsThinkingMode    bool             `json:"supports_thinking_mode"`
	DefaultConversationMode string           `json:"default_conversation_mode,omitempty"`
	ReasoningConfig         *ReasoningConfig `json:"reasoning_config,omitempty"`
	ProviderFlags           map[string]any   `json:"provider_flags,omitempty"`
	Active                  bool             `json:"active"`
	RoutePosition           *int             `json:"route_position,omitempty"`
	PausedAt                *time.Time       `json:"paused_at,omitempty"`
	PausedReason            string           `json:"paused_reason,omitempty"`
	MissedSyncs             int              `json:"missed_syncs"`
	LastMissListedAt        *time.Time       `json:"-"`
	Offering                *OfferingPricing `json:"-"`
	CreatedAt               time.Time        `json:"created_at"`
	UpdatedAt               time.Time        `json:"updated_at"`
}

const (
	PausedReasonMissedSyncs = "missed_syncs"
	PausedReasonAdmin       = "admin"
)

func ValidPausedReason(reason string) bool {
	return reason == PausedReasonMissedSyncs || reason == PausedReasonAdmin
}

func (pm *ProviderModel) Eligible() bool {
	return pm != nil && pm.Active && pm.PausedAt == nil
}

func ServableRows(rows []*ProviderModel, providers map[uint]*Provider) []*ProviderModel {
	servable := make([]*ProviderModel, 0, len(rows))
	for _, pm := range rows {
		if pm == nil {
			continue
		}
		provider, ok := providers[pm.ProviderID]
		if !ok || provider == nil || !provider.Active {
			continue
		}
		servable = append(servable, pm)
	}
	return servable
}

func (pm *ProviderModel) LegacyBillable() bool {
	return pm != nil && len(pm.Pricing.Lines) > 0
}

func (pm *ProviderModel) Billable() bool {
	return pm != nil && PricesRequiredUnits(pm.ServedDialect(), pm.Pricing)
}

type ServedDialect string

const (
	ServedText          ServedDialect = "text"
	ServedImages        ServedDialect = "images"
	ServedTranscription ServedDialect = "transcription"
	ServedRealtime      ServedDialect = "realtime"
	ServedWebTools      ServedDialect = "web_tools"
)

func (d ServedDialect) RequiredUnits() string {
	switch d {
	case ServedImages:
		return "a per_image or per_request rate"
	case ServedTranscription:
		return "a per_1k_audio_input_seconds rate"
	case ServedRealtime:
		return "a prompt, a completion, an audio input and an audio output token rate"
	case ServedWebTools:
		return "a per_web_search or per_request rate"
	default:
	}
	return "an input-token and a completion-token rate"
}

func (pm *ProviderModel) ServedDialect() ServedDialect {
	if pm == nil {
		return ServedText
	}
	return pm.ServedDialectAt(pm.Pricing)
}

func (pm *ProviderModel) ServedDialectAt(price Pricing) ServedDialect {
	if pm == nil {
		return ServedText
	}
	for _, id := range []string{pm.ProviderOriginalModelID, pm.ModelPublicID} {
		if IsVoiceModelID(id) {
			if isTranscriptionModelID(id) {
				return ServedTranscription
			}
			return ServedRealtime
		}
	}
	if strings.Contains(strings.ToLower(pm.Category), "image") ||
		isImageModelID(pm.ProviderOriginalModelID) || isImageModelID(pm.ModelPublicID) {
		return ServedImages
	}
	if PricesAudioSeconds(price) {
		return ServedTranscription
	}
	return ServedText
}

func PricesAudioSeconds(price Pricing) bool {
	for _, l := range price.Lines {
		if l.Unit == Per1KAudioInputSeconds {
			return true
		}
	}
	return false
}

var imageModelPrefixes = []string{"dall-e", "gpt-image"}

func isImageModelID(id string) bool {
	id = bareModelID(id)
	for _, p := range imageModelPrefixes {
		if strings.HasPrefix(id, p) {
			return true
		}
	}
	return false
}

func bareModelID(id string) string {
	id = strings.ToLower(strings.TrimSpace(id))
	if i := strings.LastIndex(id, "/"); i >= 0 {
		id = id[i+1:]
	}
	return id
}

func isTranscriptionModelID(id string) bool {
	id = bareModelID(id)
	return strings.Contains(id, "whisper") || strings.Contains(id, "transcribe")
}

func PricesRequiredUnits(d ServedDialect, p Pricing) bool {
	has := map[PriceUnit]bool{}
	for _, l := range p.Lines {
		if PriceLineRefusal(l) != "" {
			return false
		}
		has[l.Unit] = true
	}
	switch d {
	case ServedImages:
		return has[PerImage] || has[PerRequest]
	case ServedTranscription:
		return has[Per1KAudioInputSeconds]
	case ServedRealtime:
		return has[Per1KPromptTokens] && has[Per1KCompletionTokens] && has[Per1KAudioInputTokens] && has[Per1KAudioOutputTokens]
	case ServedWebTools:
		return has[PerWebSearch] || has[PerRequest]
	default:
	}
	input := has[Per1KPromptTokens] || has[Per1KCacheCreationTokens] || has[Per1KCacheCreation1hTokens] || has[Per1KCacheReadTokens]
	return input && has[Per1KCompletionTokens]
}

type ProviderModelPreview struct {
	ModelPublicID           string       `json:"model_public_id"`
	ProviderOriginalModelID string       `json:"provider_original_model_id"`
	ModelDisplayName        string       `json:"model_display_name"`
	Category                string       `json:"category"`
	CategoryOrderNumber     int          `json:"category_order_number"`
	ModelOrderNumber        int          `json:"model_order_number"`
	Pricing                 Pricing      `json:"pricing"`
	ReferencePricing        *Pricing     `json:"reference_pricing,omitempty"`
	ReferencePricingSource  string       `json:"reference_pricing_source,omitempty"`
	Suggested               bool         `json:"suggested"`
	Recommended             bool         `json:"recommended"`
	LeftOut                 string       `json:"left_out,omitempty"`
	NoTextAnswer            bool         `json:"-"`
	TokenLimits             *TokenLimits `json:"token_limits,omitempty"`
	Family                  *string      `json:"family,omitempty"`
	SupportsImages          bool         `json:"supports_images"`
	SupportsEmbeddings      bool         `json:"supports_embeddings"`
	SupportsReasoning       bool         `json:"supports_reasoning"`
	SupportsInstruct        bool         `json:"supports_instruct"`
	SupportsAudio           bool         `json:"supports_audio"`
	SupportsVideo           bool         `json:"supports_video"`
	SupportsTools           bool         `json:"supports_tools"`
	SupportsBrowser         bool         `json:"supports_browser"`
	AlreadySynced           bool         `json:"already_synced"`
	Active                  bool         `json:"active"`
	ProviderModelPublicID   *string      `json:"provider_model_public_id,omitempty"`
}

func (pm *ProviderModel) Validate() error {
	if pm.ProviderID == 0 {
		return &ValidationError{Field: "provider_id", Message: "provider_id is required"}
	}
	if pm.ModelPublicID == "" {
		return &ValidationError{Field: "model_public_id", Message: "model_public_id is required"}
	}
	if pm.ModelDisplayName == "" {
		return &ValidationError{Field: "model_display_name", Message: "model_display_name is required"}
	}
	if pm.ProviderOriginalModelID == "" {
		return &ValidationError{Field: "provider_original_model_id", Message: "provider_original_model_id is required"}
	}
	return nil
}

type ValidationError struct {
	Field   string
	Message string
}

func (e *ValidationError) Error() string {
	return e.Message
}

type ProviderModelFilter struct {
	IDs                     *[]uint
	PublicID                *string
	ProviderIDs             *[]uint
	ProviderID              *uint
	ModelCatalogID          *uint
	ModelPublicID           *string
	ModelPublicIDs          *[]string
	ProviderOriginalModelID *string
	Active                  *bool
	SupportsImages          *bool
	SearchText              *string
}

const (
	ProviderModelColumnDisplayName         = "model_display_name"
	ProviderModelColumnCategory            = "category"
	ProviderModelColumnCategoryOrderNumber = "category_order_number"
	ProviderModelColumnModelOrderNumber    = "model_order_number"
	ProviderModelColumnTokenLimits         = "token_limits"
)

var ProviderModelEditableColumns = []string{
	ProviderModelColumnDisplayName,
	ProviderModelColumnCategory,
	ProviderModelColumnCategoryOrderNumber,
	ProviderModelColumnModelOrderNumber,
	ProviderModelColumnTokenLimits,
}

type ProviderModelRepository interface {
	Create(ctx context.Context, model *ProviderModel) error
	Update(ctx context.Context, model *ProviderModel) error
	DeleteByID(ctx context.Context, id uint) error
	FindByID(ctx context.Context, id uint) (*ProviderModel, error)
	FindByPublicID(ctx context.Context, publicID string) (*ProviderModel, error)
	FindByFilter(ctx context.Context, filter ProviderModelFilter, p *query.Pagination) ([]*ProviderModel, error)
	Count(ctx context.Context, filter ProviderModelFilter) (int64, error)
	ListActiveModelPublicIDs(ctx context.Context) ([]string, error)
	BatchUpdateActive(ctx context.Context, filter ProviderModelFilter, active bool) (int64, error)
	BatchUpdateModelDisplayName(ctx context.Context, filter ProviderModelFilter, modelDisplayName string) (int64, error)
	UpdateEditableColumns(ctx context.Context, model *ProviderModel, columns []string) error

	SetRoutePositions(ctx context.Context, positions map[uint]*int) error
	Pause(ctx context.Context, id uint, reason string, at time.Time) error
	Resume(ctx context.Context, id uint) error
	SetActive(ctx context.Context, id uint, active bool) error
	SetMissedSyncs(ctx context.Context, counts map[uint]int) error
	SetMissListedAt(ctx context.Context, ids []uint, at time.Time) error
	SetUpstreamModelID(ctx context.Context, id uint, upstream string) error
	SetModelKey(ctx context.Context, ids []uint, modelPublicID string) error
	SetPricingMirror(ctx context.Context, id uint, p Pricing) error
	LockByModelKey(ctx context.Context, modelPublicID string) error
	HasDeletedOffering(ctx context.Context, providerID uint, modelPublicID string) (bool, error)
}
