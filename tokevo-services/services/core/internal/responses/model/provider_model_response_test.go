package modelresponses

import (
	"encoding/json"
	"testing"

	domainmodel "tokevo/core/internal/domain/catalog/model"
)

func TestProviderModelResponseCarriesTheOfferingID(t *testing.T) {
	pm := &domainmodel.ProviderModel{ID: 42, PublicID: "pmdl_x", ModelPublicID: "acme/x"}
	raw, err := json.Marshal(BuildProviderModelResponse(pm, &domainmodel.Provider{PublicID: "prov_x", Kind: domainmodel.ProviderOpenAI}, nil))
	if err != nil {
		t.Fatal(err)
	}
	var body struct {
		ID         string `json:"id"`
		OfferingID uint   `json:"offering_id"`
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		t.Fatal(err)
	}
	if body.OfferingID != 42 || body.ID != "pmdl_x" {
		t.Fatalf("got %+v; want offering_id 42 and id pmdl_x", body)
	}
}

func TestProviderModelResponseCarriesTheUpstreamModelKey(t *testing.T) {
	provider := &domainmodel.Provider{PublicID: "prov_x", Kind: domainmodel.ProviderOpenAI}
	for _, tc := range []struct{ key, upstream string }{
		{"gpt-4o", "gpt-4o"},
		{"gpt-4o", "gpt-4o-mini"},
	} {
		pm := &domainmodel.ProviderModel{ID: 42, PublicID: "pmdl_x", ModelPublicID: tc.key, ProviderOriginalModelID: tc.upstream}
		got := BuildProviderModelResponse(pm, provider, nil).UpstreamModelKey
		if want := domainmodel.NormalizeModelKey(domainmodel.ProviderOpenAI, tc.upstream); got != want || got == "" {
			t.Fatalf("upstream %q: upstream_model_key = %q, want %q", tc.upstream, got, want)
		}
	}
}
