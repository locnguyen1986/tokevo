package model

import "testing"

func TestUpstreamModelID_PrefersTheProviderOriginalID(t *testing.T) {
	pm := &ProviderModel{
		Kind:                    ProviderCustom,
		ModelPublicID:           "google/gemini-4-carbon-medium",
		ProviderOriginalModelID: "gemini-4-carbon-medium",
	}
	if got := UpstreamModelID(pm); got != "gemini-4-carbon-medium" {
		t.Fatalf("got %q", got)
	}
	pm.ProviderOriginalModelID = "antigravity/gemini-4-carbon-medium"
	if got := UpstreamModelID(pm); got != "antigravity/gemini-4-carbon-medium" {
		t.Fatalf("explicit upstream id must win, got %q", got)
	}
}

func TestUpstreamModelID_StripsSyntheticVendorForBareIDProviders(t *testing.T) {
	for _, tc := range []struct {
		name string
		kind ProviderKind
		id   string
		want string
	}{
		{"google gemini custom", ProviderCustom, "google/gemini-4-carbon-medium", "gemini-4-carbon-medium"},
		{"google gemma", ProviderGoogle, "google/gemma-3-27b", "gemma-3-27b"},
		{"anthropic claude custom", ProviderCustom, "anthropic/claude-sonnet-5-5", "claude-sonnet-5-5"},
		{"openai gpt custom", ProviderCustom, "openai/gpt-6.2-astra", "gpt-6.2-astra"},
		{"openai o-series", ProviderOpenAI, "openai/o3-mini", "o3-mini"},
		{"openrouter keeps namespace", ProviderOpenRouter, "anthropic/claude-sonnet-5-5", "anthropic/claude-sonnet-5-5"},
		{"unknown owner on custom", ProviderCustom, "acme/gemini-4", "acme/gemini-4"},
		{"multi-segment id", ProviderCustom, "google/gemini-4/extra", "google/gemini-4/extra"},
		{"bare id", ProviderCustom, "deepseek-flash", "deepseek-flash"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pm := &ProviderModel{Kind: tc.kind, ModelPublicID: tc.id}
			if got := UpstreamModelID(pm); got != tc.want {
				t.Fatalf("kind %s id %q: got %q want %q", tc.kind, tc.id, got, tc.want)
			}
		})
	}
}

func TestUpstreamModelID_NilIsEmpty(t *testing.T) {
	if got := UpstreamModelID(nil); got != "" {
		t.Fatalf("got %q", got)
	}
}
