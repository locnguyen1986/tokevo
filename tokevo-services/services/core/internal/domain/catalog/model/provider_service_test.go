package model

import (
	"testing"

	"tokevo/core/internal/utils/httpclients/chat"
)

func TestFilterModelsForSelection(t *testing.T) {
	models := []chat.Model{
		{ID: "gpt-4o"},
		{ID: "anthropic/claude-3-5-sonnet"},
		{ID: "meta-llama/Llama-3-8B-Instruct"},
	}

	t.Run("nil selection keeps all models", func(t *testing.T) {
		got := filterModelsForSelection(ProviderOpenAI, models, nil)
		if len(got) != len(models) {
			t.Fatalf("expected all models, got %d", len(got))
		}
	})

	t.Run("empty selection keeps no models", func(t *testing.T) {
		selection := []string{}
		got := filterModelsForSelection(ProviderOpenAI, models, &selection)
		if len(got) != 0 {
			t.Fatalf("expected no models, got %d", len(got))
		}
	})

	t.Run("matches original and normalized ids", func(t *testing.T) {
		selection := []string{
			"gpt-4o",
			"meta/llama-3-8b-instruct",
		}
		got := filterModelsForSelection(ProviderOpenAI, models, &selection)
		if len(got) != 2 {
			t.Fatalf("expected 2 models, got %d", len(got))
		}
		if got[0].ID != "gpt-4o" {
			t.Fatalf("expected first selected model gpt-4o, got %q", got[0].ID)
		}
		if got[1].ID != "meta-llama/Llama-3-8B-Instruct" {
			t.Fatalf("expected normalized meta model to match, got %q", got[1].ID)
		}
	})
}

func TestShouldAutoEnableProviderModel(t *testing.T) {
	const catalogID = "openai/gpt-4o"

	for _, tc := range []struct {
		name       string
		autoEnable bool
		created    map[string]bool
		want       bool
	}{
		{"new catalog row and auto-enable on", true, map[string]bool{catalogID: true}, true},
		{"catalog row already existed", true, map[string]bool{catalogID: false}, false},
		{"catalog row absent from the map", true, map[string]bool{}, false},
		{"auto-enable off, new row", false, map[string]bool{catalogID: true}, false},
		{"auto-enable off, existing row", false, map[string]bool{catalogID: false}, false},
		{"nil flags", true, nil, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := shouldAutoEnableProviderModel(tc.autoEnable, tc.created, catalogID); got != tc.want {
				t.Fatalf("shouldAutoEnableProviderModel(%v, %v) = %v, want %v",
					tc.autoEnable, tc.created, got, tc.want)
			}
		})
	}
}

func TestModelsRemovedUpstream(t *testing.T) {
	active := []*ProviderModel{
		{ModelPublicID: "openai/gpt-4o"},
		{ModelPublicID: "openai/gpt-4o-mini"},
		nil,
		{ModelPublicID: "openai/retired-model"},
	}

	t.Run("only the ids missing from the snapshot are returned", func(t *testing.T) {
		remote := map[string]bool{"openai/gpt-4o": true, "openai/gpt-4o-mini": true}
		got := modelsRemovedUpstream(active, remote, nil)
		if len(got) != 1 || got[0].ModelPublicID != "openai/retired-model" {
			t.Fatalf("got %v, want [openai/retired-model]", got)
		}
	})

	t.Run("everything still upstream deactivates nothing", func(t *testing.T) {
		remote := map[string]bool{
			"openai/gpt-4o": true, "openai/gpt-4o-mini": true, "openai/retired-model": true,
		}
		if got := modelsRemovedUpstream(active, remote, nil); len(got) != 0 {
			t.Fatalf("expected nothing to deactivate, got %v", got)
		}
	})

	t.Run("an empty snapshot marks every active model as removed", func(t *testing.T) {
		got := modelsRemovedUpstream(active, map[string]bool{}, nil)
		if len(got) != 3 {
			t.Fatalf("expected all 3 non-nil models, got %v", got)
		}
	})

	t.Run("a listed upstream id keeps an explicitly mapped offering", func(t *testing.T) {
		mapped := []*ProviderModel{
			{ModelPublicID: "acme/house-name", ProviderOriginalModelID: "vendor-model-7"},
			{ModelPublicID: "acme/gone", ProviderOriginalModelID: "vendor-model-0"},
		}
		remote := map[string]bool{NormalizeModelKey(ProviderCustom, "vendor-model-7"): true}
		got := modelsRemovedUpstream(mapped, remote, map[string]bool{"vendor-model-7": true})
		if len(got) != 1 || got[0].ModelPublicID != "acme/gone" {
			t.Fatalf("got %v, want [acme/gone]", got)
		}
	})

	t.Run("a missing stored upstream id is removed although its key is listed", func(t *testing.T) {
		remapped := []*ProviderModel{
			{ModelPublicID: "gpt-4o", ProviderOriginalModelID: "gpt-4o-2024-05-13"},
			{ModelPublicID: "gpt-4o-mini", ProviderOriginalModelID: "gpt-4o-mini"},
		}
		remote := map[string]bool{"gpt-4o": true, "gpt-4o-mini": true}
		got := modelsRemovedUpstream(remapped, remote, map[string]bool{"gpt-4o": true, "gpt-4o-mini": true})
		if len(got) != 1 || got[0].ProviderOriginalModelID != "gpt-4o-2024-05-13" {
			t.Fatalf("got %v, want only the offering forwarding the unlisted gpt-4o-2024-05-13", got)
		}
	})

	t.Run("no active models", func(t *testing.T) {
		if got := modelsRemovedUpstream(nil, map[string]bool{"x": true}, nil); len(got) != 0 {
			t.Fatalf("expected empty, got %v", got)
		}
	})
}
