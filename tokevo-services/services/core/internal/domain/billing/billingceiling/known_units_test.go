package billingceiling_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"tokevo/core/internal/domain/billing/billingceiling"
	domainmodel "tokevo/core/internal/domain/catalog/model"
)

func TestCeiling_AgreesWithTheCatalogChecksOnUnknownUnits(t *testing.T) {
	required := []domainmodel.PriceLine{line(domainmodel.Per1KPromptTokens, 3000), line(domainmodel.Per1KCompletionTokens, 15000)}
	for name, tc := range map[string]struct {
		lines []domainmodel.PriceLine
		want  bool
	}{
		"required units":                    {required, true},
		"required units and an unknown one": {append(append([]domainmodel.PriceLine{}, required...), line("per_1k_future_tokens", 1)), false},
	} {
		q := billingceiling.Compute(billingceiling.Input{
			Dialect: billingceiling.DialectOpenAIChat,
			Catalog: tokenCatalog(tc.lines...),
			Units:   billingceiling.Units{InputTokens: 100, Requests: 1},
			Config:  noSafety(),
		})
		require.Equal(t, tc.want, q.Boundable(), "%s: ceiling boundable (%s)", name, q.Problem)
		require.Equal(t, tc.want, domainmodel.PricesRequiredUnits(domainmodel.ServedText, domainmodel.Pricing{Lines: tc.lines}), "%s: catalog checks", name)
	}
}

func TestCeiling_AgreesWithAdmissionBillableOnNegativeAmounts(t *testing.T) {
	for name, tc := range map[string]struct {
		lines []domainmodel.PriceLine
		want  bool
	}{
		"complete rate":                {[]domainmodel.PriceLine{line(domainmodel.Per1KPromptTokens, 3000), line(domainmodel.Per1KCompletionTokens, 15000)}, true},
		"complete rate, negative line": {[]domainmodel.PriceLine{line(domainmodel.Per1KPromptTokens, 3000), line(domainmodel.Per1KCompletionTokens, -1)}, false},
		"complete rate, negative extra": {[]domainmodel.PriceLine{
			line(domainmodel.Per1KPromptTokens, 3000), line(domainmodel.Per1KCompletionTokens, 15000), line(domainmodel.Per1KCacheReadTokens, -5),
		}, false},
	} {
		q := billingceiling.Compute(billingceiling.Input{
			Dialect: billingceiling.DialectOpenAIChat,
			Catalog: tokenCatalog(tc.lines...),
			Units:   billingceiling.Units{InputTokens: 100, Requests: 1},
			Config:  noSafety(),
		})
		require.Equal(t, tc.want, q.Boundable(), "%s: ceiling boundable (%s)", name, q.Problem)
		pm := &domainmodel.ProviderModel{ID: 1, ModelPublicID: "acme/m", ProviderOriginalModelID: "m", Active: true,
			Pricing: domainmodel.Pricing{Lines: tc.lines}}
		require.Equal(t, tc.want, domainmodel.AdmissionBillable(pm, []*domainmodel.ProviderModel{pm}), "%s: admission billable", name)
	}
}
