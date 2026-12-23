package orgcredential

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"

	"github.com/shopspring/decimal"

	domainmodel "tokevo/core/internal/domain/catalog/model"
	"tokevo/core/internal/domain/catalog/price"
)

type Price struct {
	InputPerM      string `json:"input_per_m"`
	OutputPerM     string `json:"output_per_m"`
	CacheWritePerM string `json:"cache_write_per_m"`
	CacheReadPerM  string `json:"cache_read_per_m"`
}

var priceUnits = []domainmodel.PriceUnit{
	domainmodel.Per1KPromptTokens,
	domainmodel.Per1KCompletionTokens,
	domainmodel.Per1KCacheCreationTokens,
	domainmodel.Per1KCacheReadTokens,
}

var thousand = decimal.NewFromInt(1000)

func perM(micro domainmodel.MicroUSD) string {
	return decimal.NewFromInt(int64(micro)).Div(thousand).String()
}

func PriceOf(p *domainmodel.Pricing) *Price {
	if p == nil {
		return nil
	}
	found := false
	vals := make([]string, len(priceUnits))
	for i, u := range priceUnits {
		a, ok := price.Rate(p.Lines, u)
		found = found || ok
		vals[i] = perM(a)
	}
	if !found {
		return nil
	}
	return &Price{InputPerM: vals[0], OutputPerM: vals[1], CacheWritePerM: vals[2], CacheReadPerM: vals[3]}
}

func parsePerM(field, v string) (domainmodel.MicroUSD, error) {
	if v == "" {
		return 0, nil
	}
	d, err := decimal.NewFromString(v)
	if err != nil || d.IsNegative() {
		return 0, invalid(field + " must be a non-negative decimal")
	}
	micro := d.Mul(thousand).Round(0)
	if micro.GreaterThan(decimal.NewFromInt(1_000_000_000)) {
		return 0, invalid(field + " is out of range")
	}
	return domainmodel.MicroUSD(micro.IntPart()), nil
}

func LinesFromPrice(p Price) (domainmodel.Pricing, error) {
	vals := []string{p.InputPerM, p.OutputPerM, p.CacheWritePerM, p.CacheReadPerM}
	names := []string{"input_per_m", "output_per_m", "cache_write_per_m", "cache_read_per_m"}
	out := domainmodel.Pricing{}
	for i, u := range priceUnits {
		a, err := parsePerM(names[i], vals[i])
		if err != nil {
			return domainmodel.Pricing{}, err
		}
		out.Lines = append(out.Lines, domainmodel.PriceLine{Unit: u, Amount: a, Currency: "USD"})
	}
	return out, nil
}

func validDiscount(bps int) error {
	if bps < 0 || bps > 10000 {
		return invalid("discount_bps must be between 0 and 10000")
	}
	return nil
}

func DiscountLines(list domainmodel.Pricing, bps int) (domainmodel.Pricing, error) {
	if err := validDiscount(bps); err != nil {
		return domainmodel.Pricing{}, err
	}
	keep := decimal.NewFromInt(int64(10000 - bps)).Div(decimal.NewFromInt(10000))
	out := domainmodel.Pricing{}
	for _, l := range list.Lines {
		a := decimal.NewFromInt(int64(l.Amount)).Mul(keep).Round(0)
		out.Lines = append(out.Lines, domainmodel.PriceLine{Unit: l.Unit, Amount: domainmodel.MicroUSD(a.IntPart()), Currency: l.Currency})
	}
	return out, nil
}

func PricingVersion(prefix string, p domainmodel.Pricing) string {
	raw, _ := json.Marshal(p.Lines)
	return fmt.Sprintf("%s-v1-%x", prefix, sha256.Sum256(raw))[:len(prefix)+4+12]
}
