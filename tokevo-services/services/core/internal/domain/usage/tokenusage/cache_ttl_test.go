package tokenusage

import (
	"encoding/json"
	"testing"

	"github.com/shopspring/decimal"
)

func TestCacheCreationSplit(t *testing.T) {
	for _, tc := range []struct{ total, oneHour, want5m, want1h int }{
		{0, 0, 0, 0},
		{100, 0, 100, 0},
		{100, 40, 60, 40},
		{100, 100, 0, 100},
		{100, 150, 0, 100},
		{100, -5, 100, 0},
		{-3, 2, 0, 0},
	} {
		got5m, got1h := CacheCreationSplit(tc.total, tc.oneHour)
		if got5m != tc.want5m || got1h != tc.want1h {
			t.Errorf("CacheCreationSplit(%d, %d) = (%d, %d), want (%d, %d)",
				tc.total, tc.oneHour, got5m, got1h, tc.want5m, tc.want1h)
		}
	}
}

func TestCostSplitsOneHourWrites(t *testing.T) {
	price := cachedPrice()
	flatCost := price.Cost(Tokens{Prompt: 10, Completion: 5, CacheCreation: 1_000_000})
	if got := price.Cost(Tokens{Prompt: 10, Completion: 5, CacheCreation: 1_000_000, CacheCreation1h: 400_000}); !got.Equal(flatCost) {
		t.Fatalf("without a 1h rate: %s, want %s", got, flatCost)
	}

	oneHour := decimal.RequireFromString("0.000006")
	price.CacheCreation1hPrice = &oneHour
	got := price.Cost(Tokens{CacheCreation: 1_000_000, CacheCreation1h: 400_000})
	want := decimal.RequireFromString("4.65")
	if !got.Round(9).Equal(want) {
		t.Fatalf("with a 1h rate: %s, want %s", got, want)
	}
}

func TestModelPriceMarshalsAsBeforeWithoutAOneHourRate(t *testing.T) {
	raw, err := json.Marshal(cachedPrice())
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		t.Fatal(err)
	}
	if len(fields) != 4 {
		t.Fatalf("a price with no 1h rate must marshal its four original fields only, got %s", raw)
	}
}

func cachedPrice() ModelPrice {
	return ModelPrice{
		PromptPrice:        perM(3),
		CompletionPrice:    perM(15),
		CacheCreationPrice: perM(3.75),
		CacheReadPrice:     perM(0.3),
	}
}

type ttlBaselinePrices struct{}

func (ttlBaselinePrices) Lookup(string) (ModelPrice, bool) { return ModelPrice{}, false }
func (ttlBaselinePrices) LookupWithBasis(model string) (ModelPrice, bool, string) {
	if model != "mock/large" {
		return ModelPrice{}, false, "fallback_estimate"
	}
	oneHour := decimal.RequireFromString("0.02")
	return ModelPrice{CacheCreationPrice: decimal.RequireFromString("0.0125"), CacheCreation1hPrice: &oneHour}, true, "catalog_estimate"
}

func TestWithRouteBaseline_PricesOneHourWritesAtTheBaselineRate(t *testing.T) {
	old := DefaultPriceLookup()
	t.Cleanup(func() { SetDefaultPriceLookup(old) })
	SetDefaultPriceLookup(ttlBaselinePrices{})

	doc := `{"model_route":{"model":"mock/small","baseline_model":"mock/large"}}`
	out := WithRouteBaseline(&doc, "mock/small", decimal.Zero, 0, 0, 100, 40, 0)
	var got struct {
		ModelRoute struct {
			BaselineCostUSD string `json:"baseline_cost_usd"`
		} `json:"model_route"`
	}
	if err := json.Unmarshal([]byte(*out), &got); err != nil {
		t.Fatal(err)
	}
	if want := decimal.RequireFromString("1.55"); !decimal.RequireFromString(got.ModelRoute.BaselineCostUSD).Equal(want) {
		t.Fatalf("baseline = %s, want %s", got.ModelRoute.BaselineCostUSD, want)
	}
}
