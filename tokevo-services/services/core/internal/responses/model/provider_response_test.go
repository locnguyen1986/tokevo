package modelresponses

import (
	"testing"

	domainmodel "tokevo/core/internal/domain/catalog/model"
)

func TestProviderWithModelsNamesEachModel(t *testing.T) {
	got := BuildProviderWithModelsResponse(&domainmodel.Provider{}, []*domainmodel.ProviderModel{
		{ModelPublicID: "vendor/m", ModelDisplayName: "Model M"},
	})
	if len(got.Models) != 1 || got.Models[0].DisplayName != "Model M" || got.Models[0].ModelDisplayName != "Model M" {
		t.Fatalf("models: %+v", got.Models)
	}
}
