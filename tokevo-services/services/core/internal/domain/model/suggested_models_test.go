package model

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func suggestedOf(previews []ProviderModelPreview) []string {
	SuggestModels(previews)
	var out []string
	for _, preview := range previews {
		if preview.Suggested {
			out = append(out, preview.ProviderOriginalModelID)
		}
	}
	return out
}

func TestSuggestModels(t *testing.T) {
	price := func(input, output MicroUSD) Pricing {
		return Pricing{Lines: []PriceLine{{Unit: Per1KPromptTokens, Amount: input}, {Unit: Per1KCompletionTokens, Amount: output}}}
	}
	previews := func(pricing Pricing, ids ...string) []ProviderModelPreview {
		var out []ProviderModelPreview
		for _, id := range ids {
			out = append(out, ProviderModelPreview{ProviderOriginalModelID: id, Pricing: pricing})
		}
		return out
	}
	many := []string{
		"anthropic/claude-sonnet-4", "anthropic/claude-sonnet-4.5", "anthropic/claude-opus-4.9", "anthropic/claude-opus-4.10",
		"openai/gpt-5", "openai/gpt-5-mini", "openai/text-embedding-3-large", "google/gemini-2.5-pro-preview",
	}
	require.Equal(t, []string{"anthropic/claude-sonnet-4.5", "anthropic/claude-opus-4.10", "openai/gpt-5", "openai/gpt-5-mini"},
		suggestedOf(previews(price(1, 2), many...)), "the newest of a few families, compared by version")
	require.Empty(t, suggestedOf(previews(price(0, 0), many...)), "a zero price in a long list means unknown")

	public := price(1, 2)
	listed := previews(Pricing{}, many...)
	listed[4].ReferencePricing = &public
	require.Equal(t, []string{"openai/gpt-5"}, suggestedOf(listed), "a public list price counts")

	require.Equal(t, []string{"qwen"}, suggestedOf(previews(Pricing{}, "qwen", "nomic-embed-text")), "a short list is a server of one's own")
	require.Equal(t, []string{"a", "b", "c"}, suggestedOf(previews(price(1, 2), "a", "b", "c", "d", "e")), "no known family")
}
