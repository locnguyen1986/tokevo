package model

import "testing"

func TestNormalizeModelKey_BareSelfHostedIDStaysAddressable(t *testing.T) {
	for _, tc := range []struct {
		name string
		kind ProviderKind
		raw  string
		want string
	}{
		{"self-hosted tokevo model", ProviderCustom, "tokevo-1-preview", "tokevo-1-preview"},
		{"bare unknown family", ProviderCustom, "some-inhouse-model", "some-inhouse-model"},
		{"unknown family, default kind", ProviderKind("weird"), "tokevo-1-preview", "tokevo-1-preview"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := NormalizeModelKey(tc.kind, tc.raw); got != tc.want {
				t.Fatalf("NormalizeModelKey(%q, %q) = %q, want %q", tc.kind, tc.raw, got, tc.want)
			}
		})
	}
}

func TestNormalizeModelKey_RecognizedVendorsUnchanged(t *testing.T) {
	for _, tc := range []struct {
		name string
		kind ProviderKind
		raw  string
		want string
	}{
		{"owner-prefixed passthrough", ProviderCustom, "minimaxai/minimax-m3", "minimaxai/minimax-m3"},
		{"owner-prefixed qwen", ProviderCustom, "Qwen/Qwen3.6-35B-A3B", "qwen/qwen3.6-35b-a3b"},
		{"known family gets brand", ProviderCustom, "qwen3-coder-next", "qwen/qwen3-coder-next"},
		{"claude special case", ProviderCustom, "claude-opus-4-6", "anthropic/claude-opus-4-6"},
		{"gpt special case", ProviderCustom, "gpt-5.5", "openai/gpt-5.5"},
		{"gemini special case", ProviderCustom, "gemini-3-pro", "google/gemini-3-pro"},
		{"openai kind is namespaced", ProviderOpenAI, "gpt-4o", "openai/gpt-4o"},
		{"anthropic kind is namespaced", ProviderAnthropic, "claude-3-5-sonnet", "anthropic/claude-3-5-sonnet"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := NormalizeModelKey(tc.kind, tc.raw); got != tc.want {
				t.Fatalf("NormalizeModelKey(%q, %q) = %q, want %q", tc.kind, tc.raw, got, tc.want)
			}
		})
	}
}

func TestNormalizeModelKey_EmptyInput(t *testing.T) {
	if got := NormalizeModelKey(ProviderCustom, "   "); got != "" {
		t.Fatalf("expected empty string for blank input, got %q", got)
	}
}
