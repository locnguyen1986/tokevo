package inference

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync/atomic"
	"testing"

	"tokevo/core/internal/config"
	domainmodel "tokevo/core/internal/domain/catalog/model"
)

func previewsOf(ids ...string) []domainmodel.ProviderModelPreview {
	out := make([]domainmodel.ProviderModelPreview, 0, len(ids))
	for _, id := range ids {
		out = append(out, domainmodel.ProviderModelPreview{ProviderOriginalModelID: id})
	}
	return out
}

func TestSuggestReferencePrices(t *testing.T) {
	var hits atomic.Int32
	list := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.Header.Get("Authorization") != "" || r.URL.RawQuery != "" {
			t.Error("the price list request must carry no key and no data")
		}
		_, _ = io.WriteString(w, `{"data":[
			{"id":"openai/gpt-x","pricing":{"prompt":"0.000002","completion":"0.000008","input_cache_read":0.0000005}},
			{"id":"openai/free","pricing":{"prompt":"0","completion":"0"}}]}`)
	}))
	defer list.Close()
	ip := NewInferenceProvider(&config.Config{ReferencePricesURL: list.URL})
	openai := &domainmodel.Provider{Kind: domainmodel.ProviderOpenAI}

	previews := previewsOf("gpt-x", "gpt-unknown", "free", "gpt-x")
	previews[3].Pricing = domainmodel.Pricing{Lines: []domainmodel.PriceLine{{Unit: domainmodel.Per1KPromptTokens, Amount: 9}}}
	ip.SuggestReferencePrices(t.Context(), openai, previews)
	if got := previews[0].ReferencePricing; got == nil || len(got.Lines) != 3 || got.Lines[0].Amount != 2000 || got.Lines[1].Amount != 8000 || got.Lines[2].Amount != 500 {
		t.Errorf("gpt-x: got %v", got)
	}
	if len(previews[0].Pricing.Lines) != 0 {
		t.Error("a suggestion must never fill the provider's own price")
	}
	for _, i := range []int{1, 2, 3} {
		if previews[i].ReferencePricing != nil {
			t.Errorf("%s (%d) must have no suggestion", previews[i].ProviderOriginalModelID, i)
		}
	}
	ip.SuggestReferencePrices(t.Context(), openai, previewsOf("gpt-x"))
	if hits.Load() != 1 {
		t.Errorf("the list must be cached, got %d requests", hits.Load())
	}
	groq := previewsOf("gpt-x")
	ip.SuggestReferencePrices(t.Context(), &domainmodel.Provider{Kind: domainmodel.ProviderGroq}, groq)
	if groq[0].ReferencePricing != nil {
		t.Error("a host of other companies' models must get no suggestion")
	}
}

func TestSuggestReferencePricesFailsQuietly(t *testing.T) {
	var hits atomic.Int32
	broken := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusBadGateway)
	}))
	defer broken.Close()
	for _, endpoint := range []string{broken.URL, "off", "", "http://prices.example.com/models"} {
		ip := NewInferenceProvider(&config.Config{ReferencePricesURL: endpoint})
		for range 2 {
			previews := previewsOf("gpt-x")
			ip.SuggestReferencePrices(t.Context(), &domainmodel.Provider{Kind: domainmodel.ProviderOpenAI}, previews)
			if previews[0].ReferencePricing != nil {
				t.Errorf("%q: got a price", endpoint)
			}
		}
	}
	if hits.Load() != 1 {
		t.Errorf("a failure must not be retried at once, got %d requests", hits.Load())
	}
}

func TestManualModelIDsStandInForAMissingModelList(t *testing.T) {
	for _, tc := range []struct {
		status int
		want   []string
	}{
		{http.StatusOK, []string{"listed", "typed-1", "typed-2"}},
		{http.StatusNotFound, []string{"typed-1", "typed-2"}},
		{http.StatusMethodNotAllowed, []string{"typed-1", "typed-2"}},
		{http.StatusNotImplemented, []string{"typed-1", "typed-2"}},
		{http.StatusUnauthorized, nil},
		{http.StatusForbidden, nil},
		{http.StatusInternalServerError, nil},
	} {
		t.Run(strconv.Itoa(tc.status), func(t *testing.T) {
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, `{"data":[{"id":"listed"}]}`)
			}))
			defer upstream.Close()
			provider := &domainmodel.Provider{
				PublicID: "manual", Kind: domainmodel.ProviderCustom, BaseURL: upstream.URL,
				Metadata: map[string]string{domainmodel.MetadataKeyManualModelIDs: "typed-1,typed-2"},
			}
			models, err := NewInferenceProvider(nil).ListModelsWithAPIKey(t.Context(), provider, "fixture-key")
			if (err != nil) != (tc.want == nil) || len(models) != len(tc.want) {
				t.Fatalf("got %v, %v", models, err)
			}
			for i, id := range tc.want {
				if models[i].ID != id {
					t.Errorf("model %d: got %q, want %q", i, models[i].ID, id)
				}
			}
			provider.Metadata = nil
			if _, err := NewInferenceProvider(nil).ListModelsWithAPIKey(t.Context(), provider, "fixture-key"); (err != nil) != (tc.status != http.StatusOK) {
				t.Errorf("without typed ids a missing list stays an error: %v", err)
			}
		})
	}
}
