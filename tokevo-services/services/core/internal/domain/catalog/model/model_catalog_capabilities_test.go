package model

import (
	"testing"

	"tokevo/core/internal/utils/httpclients/chat"
)

func upstreamModel(raw map[string]any) chat.Model {
	id, _ := raw["id"].(string)
	return chat.Model{ID: id, Raw: raw}
}

func providerWithMetadata(md map[string]string) *Provider {
	return &Provider{Metadata: md}
}

func TestCapabilityFlags_FromUpstreamCapabilitiesObject(t *testing.T) {
	raw := map[string]any{
		"id":       "tokevo-1-preview",
		"object":   "model",
		"owned_by": "tokevo",
		"capabilities": map[string]any{
			"vision":           true,
			"function_calling": true,
		},
	}

	got := capabilityFlags(raw)
	if !got["vision"] {
		t.Error("vision: want true, got false")
	}
	if !got["function_calling"] {
		t.Error("function_calling: want true, got false")
	}
}

func TestCapabilityFlags_MissingOrMalformed(t *testing.T) {
	tests := map[string]map[string]any{
		"absent":        {"id": "m"},
		"wrong type":    {"id": "m", "capabilities": "vision"},
		"null":          {"id": "m", "capabilities": nil},
		"non-bool vals": {"id": "m", "capabilities": map[string]any{"vision": "yes"}},
	}
	for name, raw := range tests {
		t.Run(name, func(t *testing.T) {
			got := capabilityFlags(raw)
			if len(got) != 0 {
				t.Errorf("want empty flags, got %v", got)
			}
			if got["vision"] {
				t.Error("vision: want false")
			}
		})
	}
}

func TestCapabilityFlags_KeysAreNormalised(t *testing.T) {
	raw := map[string]any{"capabilities": map[string]any{"  Function_Calling  ": true}}
	if !capabilityFlags(raw)["function_calling"] {
		t.Error("want key trimmed and lowercased to function_calling")
	}
}

func TestResolveToolSupport(t *testing.T) {
	tests := []struct {
		name     string
		provider *Provider
		caps     map[string]bool
		want     bool
	}{
		{
			name:     "explicit metadata true wins",
			provider: providerWithMetadata(map[string]string{MetadataKeyToolSupport: "true"}),
			caps:     map[string]bool{},
			want:     true,
		},
		{
			name:     "explicit metadata false wins over upstream hint",
			provider: providerWithMetadata(map[string]string{MetadataKeyToolSupport: "false"}),
			caps:     map[string]bool{"function_calling": true},
			want:     false,
		},
		{
			name:     "absent metadata falls back to upstream function_calling",
			provider: providerWithMetadata(map[string]string{"environment": "remote"}),
			caps:     map[string]bool{"function_calling": true},
			want:     true,
		},
		{
			name:     "absent metadata falls back to upstream tools",
			provider: providerWithMetadata(nil),
			caps:     map[string]bool{"tools": true},
			want:     true,
		},
		{
			name:     "no signal anywhere stays false",
			provider: providerWithMetadata(nil),
			caps:     map[string]bool{},
			want:     false,
		},
		{
			name:     "nil provider falls back to upstream",
			provider: nil,
			caps:     map[string]bool{"function_calling": true},
			want:     true,
		},
		{
			name:     "nil provider with no hint stays false",
			provider: nil,
			caps:     map[string]bool{},
			want:     false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := resolveToolSupport(tc.provider, tc.caps); got != tc.want {
				t.Errorf("resolveToolSupport = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestBuildCatalog_ToolsNoLongerDefaultFalse(t *testing.T) {
	provider := providerWithMetadata(map[string]string{MetadataKeyToolSupport: "true"})
	m := upstreamModel(map[string]any{
		"id":       "tokevo-1-preview",
		"object":   "model",
		"owned_by": "tokevo",
		"capabilities": map[string]any{
			"vision":           true,
			"function_calling": true,
		},
	})

	catalog := buildModelCatalogFromModel(provider, m)

	if !catalog.SupportsTools {
		t.Error("SupportsTools: want true (regression — was silently false)")
	}
	if !catalog.SupportsImages {
		t.Error("SupportsImages: want true from capabilities.vision")
	}

	var hasTools, hasToolChoice bool
	for _, n := range catalog.SupportedParameters.Names {
		switch n {
		case "tools":
			hasTools = true
		case "tool_choice":
			hasToolChoice = true
		}
	}
	if !hasTools || !hasToolChoice {
		t.Errorf("SupportedParameters.Names missing tools/tool_choice: %v", catalog.SupportedParameters.Names)
	}
}

func TestBuildCatalog_NoSignalsUnchanged(t *testing.T) {
	catalog := buildModelCatalogFromModel(providerWithMetadata(nil), upstreamModel(map[string]any{
		"id":     "plain-model",
		"object": "model",
	}))

	if catalog.SupportsTools {
		t.Error("SupportsTools: want false when nothing advertises tools")
	}
	if catalog.SupportsImages {
		t.Error("SupportsImages: want false when nothing advertises vision")
	}
	if catalog.SupportsReasoning {
		t.Error("SupportsReasoning: want false when nothing advertises reasoning")
	}
}
