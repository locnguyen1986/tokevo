package billingceiling

import (
	"testing"

	"github.com/stretchr/testify/require"

	domainmodel "tokevo/core/internal/domain/catalog/model"
	"tokevo/core/internal/domain/catalog/price"
	"tokevo/core/internal/domain/catalog/routingcost"
	"tokevo/core/internal/domain/usage/tokenusage"
)

// The charge, the usage estimate and the routing quote of one request agree,
// whichever cache lines the price leaves out.
func TestChargeEstimateAndQuoteAgree(t *testing.T) {
	base := []domainmodel.PriceLine{
		{Unit: domainmodel.Per1KPromptTokens, Amount: 3001},
		{Unit: domainmodel.Per1KCompletionTokens, Amount: 15007},
	}
	cache := []domainmodel.PriceLine{
		{Unit: domainmodel.Per1KCacheReadTokens, Amount: 0},
		{Unit: domainmodel.Per1KCacheCreationTokens, Amount: 3753},
		{Unit: domainmodel.Per1KCacheCreation1hTokens, Amount: 6011},
	}
	for mask := range 8 {
		p := domainmodel.Pricing{Lines: append([]domainmodel.PriceLine(nil), base...)}
		for i, line := range cache {
			if mask&(1<<i) != 0 {
				p.Lines = append(p.Lines, line)
			}
		}
		charge, err := RateLines(p.Lines, Observed{PromptTokens: 11, CompletionTokens: 7, CacheReadTokens: 1301, CacheWriteTokens: 90, CacheWrite1hTokens: 33})
		require.NoError(t, err)
		estimate, ok := tokenusage.PriceOf(p)
		require.True(t, ok)
		require.True(t, charge.Equal(estimate.Cost(tokenusage.Tokens{Prompt: 11, Completion: 7, CacheRead: 1301, CacheCreation: 90, CacheCreation1h: 33})), "mask %d", mask)
		quote := routingcost.Calculate(price.Charged(p), price.Units{
			domainmodel.Per1KPromptTokens: 11, domainmodel.Per1KCompletionTokens: 7, domainmodel.Per1KCacheReadTokens: 1301,
			domainmodel.Per1KCacheCreationTokens: 57, domainmodel.Per1KCacheCreation1hTokens: 33,
		})
		require.Equal(t, "complete", quote.Completeness)
		require.True(t, charge.Equal(quote.Amount), "mask %d", mask)
	}
}
