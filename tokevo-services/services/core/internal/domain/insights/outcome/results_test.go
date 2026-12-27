package outcome

import (
	"testing"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/require"
)

func TestResultsCountFailedWorkAsCostAndNotAsResults(t *testing.T) {
	usd := decimal.RequireFromString
	r := ResultsOf([]StatusCost{
		{Status: "accepted", Count: 2, CostUSD: usd("6")},
		{Status: "reported", Count: 3, CostUSD: usd("9")},
		{Status: "rejected", Count: 1, CostUSD: usd("1")},
		{Status: "reverted", Count: 1, CostUSD: usd("2")},
		{Status: "pending", Count: 4, CostUSD: usd("100")},
	}, usd("2"))
	require.Equal(t, "20", r.CostUSD.String())
	require.Equal(t, "5", r.FailedCostUSD.String())
	require.Equal(t, "4", r.CostPerResult.String())
	require.Equal(t, "5.5", r.CostPerAccepted.String())
	require.EqualValues(t, 4, r.Pending)

	none := ResultsOf([]StatusCost{{Status: "rejected", Count: 1, CostUSD: usd("3")}}, decimal.Zero)
	require.Nil(t, none.CostPerResult, "work without a result has a cost and no cost per result")
	require.Nil(t, none.CostPerAccepted)
	require.Equal(t, "3", none.FailedCostUSD.String())
}
