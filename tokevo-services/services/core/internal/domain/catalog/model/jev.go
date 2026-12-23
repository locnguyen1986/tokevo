package model

import (
	"strings"

	"tokevo/core/internal/utils/httpclients/chat"
)

const (
	JevDefaultBaseURL = "https://api.typesafe.ai/v1"
	JevSystemOnePath  = "/systemone"

	jevInputMicroUSDPer1K MicroUSD = 42
	jevContextLength      int      = 65536
)

func JevDefaultPricing() Pricing {
	return Pricing{Lines: []PriceLine{
		{Unit: Per1KPromptTokens, Amount: jevInputMicroUSDPer1K, Currency: "USD"},
		{Unit: Per1KCompletionTokens, Amount: 0, Currency: "USD"},
	}}
}

func ApplyProviderKindDefaults(provider *Provider, models []chat.Model) []chat.Model {
	if provider == nil || provider.Kind != ProviderJev {
		return models
	}
	out := make([]chat.Model, 0, len(models))
	for _, m := range models {
		out = append(out, applyJevModelDefaults(m))
	}
	return out
}

func applyJevModelDefaults(m chat.Model) chat.Model {
	raw := copyMap(m.Raw)
	if raw == nil {
		raw = map[string]any{}
	}
	if _, ok := raw["pricing"]; !ok {
		raw["pricing"] = JevDefaultPricing()
	}
	if _, ok := raw["context_length"]; !ok {
		raw["context_length"] = jevContextLength
	}
	if _, ok := raw["description"]; !ok {
		raw["description"] = "TypeSafe Jev System One model: typed choice, score and noul answers"
	}
	if _, ok := raw["architecture"]; !ok {
		raw["architecture"] = map[string]any{
			"input_modalities":  []any{"text"},
			"output_modalities": []any{"text"},
		}
	}
	if _, ok := raw["supported_parameters"]; !ok {
		raw["supported_parameters"] = []any{}
	}
	m.Raw = raw
	if strings.TrimSpace(m.DisplayName) == "" {
		m.DisplayName = m.ID
	}
	return m
}
