package model

import (
	"context"
	"testing"

	"tokevo/core/internal/utils/httpclients/chat"
)

func TestExcludeSyncedModelsDropsEffortVariants(t *testing.T) {
	p := &Provider{PublicID: "prov_x", Metadata: map[string]string{
		MetadataKeySyncExcludePattern: `-(minimal|low|medium|high|xhigh)$`,
	}}
	in := []chat.Model{{ID: "claude-opus-5-5"}, {ID: "claude-opus-5-5-high"}, {ID: "Claude-Sonnet-5-5-MEDIUM"}, {ID: "gpt-6.2-sol"}}
	got := ExcludeSyncedModels(p, in)
	if len(got) != 2 || got[0].ID != "claude-opus-5-5" || got[1].ID != "gpt-6.2-sol" {
		t.Fatalf("kept %+v", got)
	}
	// No pattern, or one that no longer compiles: nothing is excluded.
	if len(ExcludeSyncedModels(&Provider{}, in)) != 4 {
		t.Fatal("no pattern must keep everything")
	}
	bad := &Provider{Metadata: map[string]string{MetadataKeySyncExcludePattern: "("}}
	if len(ExcludeSyncedModels(bad, in)) != 4 {
		t.Fatal("a broken pattern must keep everything")
	}
}

func TestSyncExcludePatternIsValidatedOnSave(t *testing.T) {
	err := validateSyncExcludePattern(context.Background(), map[string]string{MetadataKeySyncExcludePattern: "(unclosed"})
	if !isValidationError(err) {
		t.Fatalf("want a validation error, got %v", err)
	}
	if err := validateSyncExcludePattern(context.Background(), map[string]string{MetadataKeySyncExcludePattern: `-(low|high)$`}); err != nil {
		t.Fatal(err)
	}
}

func TestKeepUnlistedMatchesTheUpstreamID(t *testing.T) {
	p := &Provider{Metadata: map[string]string{MetadataKeySyncKeepUnlistedPattern: `^gpt-6\.2-sol$`}}
	keep := keepUnlisted(p)
	sol := &ProviderModel{ModelPublicID: "openai/gpt-6.2-sol", ProviderOriginalModelID: "gpt-6.2-sol"}
	astra := &ProviderModel{ModelPublicID: "openai/gpt-6.2-astra", ProviderOriginalModelID: "gpt-6.2-astra"}
	if !keep(sol) || keep(astra) {
		t.Fatal("only the matching upstream id is kept")
	}
	got := withoutKept([]*ProviderModel{sol, astra}, keep)
	if len(got) != 1 || got[0] != astra {
		t.Fatalf("withoutKept: %+v", got)
	}
	if keepUnlisted(&Provider{}) != nil {
		t.Fatal("no pattern keeps nothing")
	}
	if err := validateSyncExcludePattern(context.Background(), map[string]string{MetadataKeySyncKeepUnlistedPattern: "("}); !isValidationError(err) {
		t.Fatalf("a broken keep pattern must be refused: %v", err)
	}
}

// Legacy sync never deactivates a kept offering the listing omits.
func TestModelsRemovedUpstreamSparesKeptOfferings(t *testing.T) {
	p := &Provider{Metadata: map[string]string{MetadataKeySyncKeepUnlistedPattern: `^gpt-6\.2-sol$`}}
	sol := &ProviderModel{ID: 1, ModelPublicID: "openai/gpt-6.2-sol", ProviderOriginalModelID: "gpt-6.2-sol", Active: true}
	gone := &ProviderModel{ID: 2, ModelPublicID: "openai/gpt-6-old", ProviderOriginalModelID: "gpt-6-old", Active: true}
	missing := withoutKept(modelsRemovedUpstream([]*ProviderModel{sol, gone}, map[string]bool{}, map[string]bool{}), keepUnlisted(p))
	if len(missing) != 1 || missing[0] != gone {
		t.Fatalf("missing = %+v", missing)
	}
}
