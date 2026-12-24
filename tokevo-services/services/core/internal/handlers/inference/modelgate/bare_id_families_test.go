package modelgate

import (
	"testing"

	domainmodel "tokevo/core/internal/domain/catalog/model"
	"tokevo/core/internal/handlers/inference/messages"
	"tokevo/core/internal/handlers/inference/systemone"
)

func TestBareIDFamiliesMatchTheDialectNormalizations(t *testing.T) {
	for _, tc := range []struct {
		dialect string
		id      string
		lookups func(string) []string
	}{
		{"messages", "claude-opus-5-5", messages.ModelLookups},
		{"systemone", "jev-latest", systemone.ModelLookups},
	} {
		vendor, pinned := domainmodel.BareIDFamilyVendor(tc.id)
		got := tc.lookups(tc.id)
		if !pinned || len(got) != 2 || got[1] != vendor+"/"+tc.id {
			t.Fatalf("%s: lookups %v, family vendor %q (pinned %v)", tc.dialect, got, vendor, pinned)
		}
	}
	for _, id := range []string{"gpt-6-astra", "tokevo-1-preview"} {
		if _, pinned := domainmodel.BareIDFamilyVendor(id); pinned ||
			len(messages.ModelLookups(id)) != 1 || len(systemone.ModelLookups(id)) != 1 {
			t.Fatalf("%q: no dialect normalizes it, so no family may pin it", id)
		}
	}
}
