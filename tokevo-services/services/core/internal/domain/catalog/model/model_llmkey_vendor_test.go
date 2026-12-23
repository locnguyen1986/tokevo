package model

import "testing"

func TestNormalizeModelKeyCustomGatewayIDs(t *testing.T) {
	cases := map[string]string{
		"minimax.minimax-m2.5":         "minimax/minimax-m2.5",
		"anthropic.claude-sonnet-5":    "anthropic/claude-sonnet-5",
		"us.anthropic.claude-opus-5-5": "anthropic/claude-opus-5-5",
		"anthropic.claude-opus-5-5:0":  "anthropic/claude-opus-5-5",
		"openai.gpt-6.2-sol":           "openai/gpt-6.2-sol",
		"deepseek.deepseek-v4-pro":     "deepseek/deepseek-v4-pro",
		"deepseek-flash":               "deepseek/deepseek-flash",
		"deepseek-v4-pro":              "deepseek/deepseek-v4-pro",
		"minimax-m2.5":                 "minimax/minimax-m2.5",
		"kimi-k3":                      "moonshot/kimi-k3",
		"grok-5":                       "xai/grok-5",
		"claude-sonnet-5-5":            "anthropic/claude-sonnet-5-5",
		"gpt-6.2-sol":                  "openai/gpt-6.2-sol",
		"gemini-4-carbon-medium":       "google/gemini-4-carbon-medium",
		"qwen2.5-7b":                   "qwen/qwen2.5-7b",
		"o1-mini":                      "openai/o1-mini",
		"tokevo-1-preview":             "tokevo-1-preview",
		"codex-auto-review":            "codex-auto-review",
	}
	for raw, want := range cases {
		if got := NormalizeModelKey(ProviderCustom, raw); got != want {
			t.Errorf("NormalizeModelKey(custom, %q) = %q, want %q", raw, got, want)
		}
	}
}

func TestNormalizeModelKeyO1IsAFamilyNotASubstring(t *testing.T) {
	if got := NormalizeModelKey(ProviderCustom, "acmeo1-chat"); got != "acmeo1-chat" {
		t.Fatalf("got %q", got)
	}
}
