package model

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
)

func priced(id string, input, output MicroUSD) ProviderModelPreview {
	return ProviderModelPreview{ProviderOriginalModelID: id, Pricing: Pricing{Lines: []PriceLine{{Unit: Per1KPromptTokens, Amount: input}, {Unit: Per1KCompletionTokens, Amount: output}}}}
}

func recommended(previews []ProviderModelPreview) (ids []string, left map[string]string) {
	SuggestModels(previews)
	RecommendModels(previews)
	left = map[string]string{}
	for _, preview := range previews {
		if preview.Recommended {
			ids = append(ids, preview.ProviderOriginalModelID)
		} else {
			left[preview.ProviderOriginalModelID] = preview.LeftOut
		}
	}
	return ids, left
}

func TestRecommendModelsChecksEveryModel(t *testing.T) {
	unpriced := ProviderModelPreview{ProviderOriginalModelID: "gpt-secret"}
	ids, left := recommended([]ProviderModelPreview{
		priced("gpt-5", 1, 2), priced("gpt-5-2025-08-07", 1, 2), priced("gpt-4.1", 1, 2), priced("gpt-5-preview", 1, 2),
		priced("claude-haiku-4-5-20251001", 1, 2), priced("text-embedding-3-large", 1, 2), unpriced,
	})
	require.Equal(t, []string{"gpt-5", "gpt-4.1", "claude-haiku-4-5-20251001"}, ids, "a dated id stays when it is the only one")
	require.Equal(t, map[string]string{"gpt-5-2025-08-07": LeftOutVariant, "gpt-5-preview": LeftOutVariant,
		"text-embedding-3-large": LeftOutNotChat, "gpt-secret": LeftOutNoPrice}, left)
}

func TestRecommendModelsOnAServerWithoutPrices(t *testing.T) {
	ids, left := recommended([]ProviderModelPreview{{ProviderOriginalModelID: "qwen3:latest"}, {ProviderOriginalModelID: "nomic-embed-text"}})
	require.Equal(t, []string{"qwen3:latest"}, ids)
	require.Equal(t, map[string]string{"nomic-embed-text": LeftOutNotChat}, left)
}

func TestRecommendModelsKeepsALongListShort(t *testing.T) {
	previews := []ProviderModelPreview{priced("anthropic/claude-sonnet-4", 1, 2), priced("anthropic/claude-sonnet-4.5", 1, 2), priced("openai/gpt-5", 1, 2)}
	for i := range 40 {
		previews = append(previews, priced(fmt.Sprintf("lab%c/model%c", 'a'+i%26, 'a'+i/26), 1, 2))
	}
	ids, left := recommended(previews)
	require.Equal(t, []string{"anthropic/claude-sonnet-4.5", "openai/gpt-5"}, ids)
	require.Equal(t, LeftOutOlder, left["anthropic/claude-sonnet-4"])
	require.Equal(t, LeftOutMore, left["laba/modela"])

	ids, _ = recommended(previews[3:])
	require.Len(t, ids, maxRecommendedModels, "no known family")
}

func TestRecommendModelsTakesTurnsBetweenMakers(t *testing.T) {
	var previews []ProviderModelPreview
	for i := range 30 {
		previews = append(previews, priced(fmt.Sprintf("qwen%d-size%c", i, 'a'+i%26), 1, 2))
	}
	for _, id := range []string{"claude-opus-5", "gpt-6-luna", "gpt-6.1-sol", "glm-5.4", "glm-5.4-highspeed", "kimi-k3", "minimax-m4", "unlimited-svg", "qwen3-vl-plus"} {
		previews = append(previews, priced(id, 1, 2))
	}
	video := priced("minimax-h3", 1, 2)
	video.NoTextAnswer = true
	ids, left := recommended(append(previews, video))
	require.Len(t, ids, maxRecommendedModels)
	require.Subset(t, ids, []string{"claude-opus-5", "gpt-6-luna", "gpt-6.1-sol", "glm-5.4", "kimi-k3", "minimax-m4", "qwen29-sized"})
	require.Equal(t, LeftOutMore, left["glm-5.4-highspeed"], "another edition of a listed model")
	require.Equal(t, LeftOutMore, left["qwen3-vl-plus"])
	require.Equal(t, LeftOutMore, left["unlimited-svg"])
	require.Equal(t, LeftOutNotChat, left["minimax-h3"])
}

func live(id string, input, output MicroUSD) *ProviderModel {
	return &ProviderModel{ModelPublicID: id, Pricing: priced(id, input, output).Pricing}
}

func TestRankedModels(t *testing.T) {
	models := []*ProviderModel{
		live("openai/gpt-5-mini", 250, 2000), live("anthropic/claude-sonnet-4", 3000, 15000), live("anthropic/claude-sonnet-4.5", 3000, 15000),
		live("openai/gpt-5", 1250, 10000), live("openai/gpt-5-codex", 1, 1), live("usagestub-1", 0, 0), live("openai/tts-1", 1, 1),
		live("lab/unknown", 100, 100), nil, {ModelPublicID: "no-price"},
	}
	require.Equal(t, []string{"lab/unknown", "openai/gpt-5-mini", "openai/gpt-5", "anthropic/claude-sonnet-4", "anthropic/claude-sonnet-4.5"}, CheapestModels(models))
	require.Equal(t, []string{"anthropic/claude-sonnet-4.5", "openai/gpt-5", "lab/unknown", "openai/gpt-5-mini"}, StrongestModels(models),
		"one model of each strong family, then the rest, small ones last")

	free := []*ProviderModel{live("qwen3-8b", 0, 0), live("qwen3-32b", 0, 0)}
	require.Equal(t, []string{"qwen3-32b", "qwen3-8b"}, StrongestModels(free))
}
