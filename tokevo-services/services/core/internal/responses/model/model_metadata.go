package modelresponses

import (
	"fmt"
	"slices"
	"strings"

	domainmodel "tokevo/core/internal/domain/catalog/model"
)

// ModelPricingResponse is a model's price list. Per-token fields are USD per
// token; per-request fields are USD per unit.
type ModelPricingResponse struct {
	Currency          string `json:"currency"`
	Prompt            string `json:"prompt,omitempty"`
	Completion        string `json:"completion,omitempty"`
	InputCacheRead    string `json:"input_cache_read,omitempty"`
	InputCacheWrite   string `json:"input_cache_write,omitempty"`
	Request           string `json:"request,omitempty"`
	Image             string `json:"image,omitempty"`
	WebSearch         string `json:"web_search,omitempty"`
	InternalReasoning string `json:"internal_reasoning,omitempty"`

	// The voice rates, in USD per token (per second for AudioInputSecond).
	AudioInput          string `json:"audio_input,omitempty"`
	AudioOutput         string `json:"audio_output,omitempty"`
	AudioInputCacheRead string `json:"audio_input_cache_read,omitempty"`
	ImageInput          string `json:"image_input,omitempty"`
	ImageInputCacheRead string `json:"image_input_cache_read,omitempty"`
	AudioInputSecond    string `json:"audio_input_second,omitempty"`

	PerMillionTokens *PerMillionTokensResponse `json:"per_million_tokens,omitempty"`
}

// PerMillionTokensResponse is the same token prices in USD per million.
type PerMillionTokensResponse struct {
	Prompt          string `json:"prompt,omitempty"`
	Completion      string `json:"completion,omitempty"`
	InputCacheRead  string `json:"input_cache_read,omitempty"`
	InputCacheWrite string `json:"input_cache_write,omitempty"`

	AudioInput          string `json:"audio_input,omitempty"`
	AudioOutput         string `json:"audio_output,omitempty"`
	AudioInputCacheRead string `json:"audio_input_cache_read,omitempty"`
	ImageInput          string `json:"image_input,omitempty"`
	ImageInputCacheRead string `json:"image_input_cache_read,omitempty"`
}

// ModelCapabilitiesResponse names what a model can do that changes how a
// caller should drive it.
//
// Vision, Tools and Reasoning are the catalog's Capabilities checkboxes
// (supports_images, supports_tools, supports_reasoning). Coding clients that
// configure a provider from this list (OpenCode's per-model `modalities`,
// `tool_call`, `reasoning`) treat a model as text-only and tool-less unless
// told otherwise, so an unticked box reads the same as "no". Like the rest of
// the block they are omitted when false.
type ModelCapabilitiesResponse struct {
	ThinkingMode     bool     `json:"thinking_mode,omitempty"`
	AutoMode         bool     `json:"auto_mode,omitempty"`
	ReasoningEfforts []string `json:"reasoning_efforts,omitempty"`
	Vision           bool     `json:"vision,omitempty"`
	Tools            bool     `json:"tools,omitempty"`
	Reasoning        bool     `json:"reasoning,omitempty"`
}

// ModelArchitectureResponse is the modality pair in the shape OpenRouter's
// model list publishes (`architecture.input_modalities`), which model
// gateways and client discovery code already read.
type ModelArchitectureResponse struct {
	InputModalities  []string `json:"input_modalities,omitempty"`
	OutputModalities []string `json:"output_modalities,omitempty"`
}

type ModelMetadata struct {
	Pricing             *ModelPricingResponse      `json:"pricing,omitempty"`
	ContextLength       int                        `json:"context_length,omitempty"`
	MaxInputTokens      int                        `json:"max_input_tokens,omitempty"`
	MaxCompletionTokens int                        `json:"max_completion_tokens,omitempty"`
	Capabilities        *ModelCapabilitiesResponse `json:"capabilities,omitempty"`
	Architecture        *ModelArchitectureResponse `json:"architecture,omitempty"`
}

func (md ModelMetadata) WithInputWindow() ModelMetadata {
	md.MaxInputTokens = md.ContextLength
	return md
}

func buildModelMetadata(pm *domainmodel.ProviderModel, catalog *domainmodel.ModelCatalog) ModelMetadata {
	var md ModelMetadata
	if pm == nil {
		return md
	}
	md.Pricing = buildPricing(pm.Pricing)
	if pm.TokenLimits != nil {
		if pm.TokenLimits.ContextLength > 0 {
			md.ContextLength = pm.TokenLimits.ContextLength
			md.MaxInputTokens = md.ContextLength
		}
		if pm.TokenLimits.MaxCompletionTokens > 0 {
			md.MaxCompletionTokens = pm.TokenLimits.MaxCompletionTokens
		}
	}
	caps := &ModelCapabilitiesResponse{
		ThinkingMode: pm.SupportsThinkingMode,
		AutoMode:     pm.SupportsAutoMode,
	}
	if pm.ReasoningConfig != nil && len(pm.ReasoningConfig.EffortLevels) > 0 {
		caps.ReasoningEfforts = append([]string(nil), pm.ReasoningConfig.EffortLevels...)
	}
	if catalog != nil {
		caps.Vision = catalog.SupportsImages
		caps.Tools = catalog.SupportsTools
		caps.Reasoning = catalog.SupportsReasoning
		md.Architecture = buildArchitecture(catalog)
	}
	if caps.ThinkingMode || caps.AutoMode || len(caps.ReasoningEfforts) > 0 || caps.Vision || caps.Tools || caps.Reasoning {
		md.Capabilities = caps
	}
	return md
}

func buildArchitecture(catalog *domainmodel.ModelCatalog) *ModelArchitectureResponse {
	input := append([]string(nil), catalog.Architecture.InputModalities...)
	implied := []struct {
		on       bool
		modality string
	}{
		{catalog.SupportsImages, "image"},
		{catalog.SupportsAudio, "audio"},
		{catalog.SupportsVideo, "video"},
	}
	declared := len(input) > 0
	for _, flag := range implied {
		if flag.on && !slices.Contains(input, flag.modality) {
			input = append(input, flag.modality)
		}
	}
	if !declared && len(input) > 0 {
		input = append([]string{"text"}, input...)
	}
	output := append([]string(nil), catalog.Architecture.OutputModalities...)
	if len(input) == 0 && len(output) == 0 {
		return nil
	}
	return &ModelArchitectureResponse{InputModalities: input, OutputModalities: output}
}

func buildPricing(p domainmodel.Pricing) *ModelPricingResponse {
	if len(p.Lines) == 0 {
		return nil
	}
	out := &ModelPricingResponse{}
	perM := &PerMillionTokensResponse{}
	anyToken := false
	for _, line := range p.Lines {
		if line.Amount < 0 {
			continue
		}
		if out.Currency == "" && line.Currency != "" {
			out.Currency = strings.ToUpper(line.Currency)
		}
		switch line.Unit {
		case domainmodel.Per1KPromptTokens:
			out.Prompt = perTokenUSD(line.Amount)
			perM.Prompt = perMillionUSD(line.Amount)
			anyToken = true
		case domainmodel.Per1KCompletionTokens:
			out.Completion = perTokenUSD(line.Amount)
			perM.Completion = perMillionUSD(line.Amount)
			anyToken = true
		case domainmodel.Per1KCacheReadTokens:
			out.InputCacheRead = perTokenUSD(line.Amount)
			perM.InputCacheRead = perMillionUSD(line.Amount)
			anyToken = true
		case domainmodel.Per1KCacheCreationTokens:
			out.InputCacheWrite = perTokenUSD(line.Amount)
			perM.InputCacheWrite = perMillionUSD(line.Amount)
			anyToken = true
		case domainmodel.Per1KAudioInputTokens:
			out.AudioInput, perM.AudioInput, anyToken = perTokenUSD(line.Amount), perMillionUSD(line.Amount), true
		case domainmodel.Per1KAudioOutputTokens:
			out.AudioOutput, perM.AudioOutput, anyToken = perTokenUSD(line.Amount), perMillionUSD(line.Amount), true
		case domainmodel.Per1KAudioCacheReadTokens:
			out.AudioInputCacheRead, perM.AudioInputCacheRead, anyToken = perTokenUSD(line.Amount), perMillionUSD(line.Amount), true
		case domainmodel.Per1KImageInputTokens:
			out.ImageInput, perM.ImageInput, anyToken = perTokenUSD(line.Amount), perMillionUSD(line.Amount), true
		case domainmodel.Per1KImageCacheReadTokens:
			out.ImageInputCacheRead, perM.ImageInputCacheRead, anyToken = perTokenUSD(line.Amount), perMillionUSD(line.Amount), true
		case domainmodel.Per1KAudioInputSeconds:
			out.AudioInputSecond = perTokenUSD(line.Amount)
		case domainmodel.PerRequest:
			out.Request = perUnitUSD(line.Amount)
		case domainmodel.PerImage:
			out.Image = perUnitUSD(line.Amount)
		case domainmodel.PerWebSearch:
			out.WebSearch = perUnitUSD(line.Amount)
		case domainmodel.PerInternalReasoning:
			out.InternalReasoning = perUnitUSD(line.Amount)
		default:
		}
	}
	if out.Currency == "" {
		out.Currency = "USD"
	}
	if anyToken {
		out.PerMillionTokens = perM
	}
	if !anyToken && out.Request == "" && out.Image == "" && out.WebSearch == "" && out.InternalReasoning == "" && out.AudioInputSecond == "" {
		return nil
	}
	return out
}

func perTokenUSD(perThousand domainmodel.MicroUSD) string {
	return decimalString(int64(perThousand), 9)
}

func perMillionUSD(perThousand domainmodel.MicroUSD) string {
	return decimalString(int64(perThousand), 3)
}

func perUnitUSD(micro domainmodel.MicroUSD) string {
	return decimalString(int64(micro), 6)
}

func decimalString(value int64, scale int) string {
	pow := int64(1)
	for i := 0; i < scale; i++ {
		pow *= 10
	}
	whole := value / pow
	frac := value % pow
	if frac == 0 {
		return fmt.Sprintf("%d", whole)
	}
	s := fmt.Sprintf("%d.%0*d", whole, scale, frac)
	s = strings.TrimRight(s, "0")
	return strings.TrimSuffix(s, ".")
}
