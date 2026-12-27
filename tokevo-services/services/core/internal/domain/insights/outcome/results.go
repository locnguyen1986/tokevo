package outcome

import "github.com/shopspring/decimal"

// Results reads the cost of linked work against the results that stand. Only
// outcomes linked by executions or runs are in it, so a cost and its count
// always cover the same work.
type Results struct {
	// Accepted outcomes were verified as accepted.
	Accepted int64 `json:"accepted"`
	// Reported outcomes were reported and nobody has verified them.
	Reported int64 `json:"reported"`
	// Pending outcomes are not decided yet. Neither they nor their cost are in a cost per result.
	Pending int64 `json:"pending"`
	// Rejected outcomes were verified as rejected.
	Rejected int64 `json:"rejected"`
	// Reverted outcomes were accepted or merged and then undone.
	Reverted int64 `json:"reverted"`
	// CostUSD is the cost of all linked work that is not pending, failed work included.
	CostUSD decimal.Decimal `json:"cost_usd" swaggertype:"string" example:"41"`
	// FailedCostUSD is the part of cost_usd that produced no result: rejected and reverted outcomes, and failed runs without an outcome.
	FailedCostUSD decimal.Decimal `json:"failed_cost_usd" swaggertype:"string" example:"6.5"`
	// CostPerResult is cost_usd ÷ (accepted + reported). Null without a result.
	CostPerResult *decimal.Decimal `json:"cost_per_result" swaggertype:"string" example:"4.1"`
	// CostPerAccepted is the cost of accepted and failed work ÷ accepted. Null when nothing is accepted.
	CostPerAccepted *decimal.Decimal `json:"cost_per_accepted" swaggertype:"string" example:"4.55"`
}

type StatusCost struct {
	Status  string
	Count   int64
	CostUSD decimal.Decimal
}

func ResultsOf(rows []StatusCost, failedRuns decimal.Decimal) Results {
	r := Results{CostUSD: failedRuns, FailedCostUSD: failedRuns}
	unverified := decimal.Zero
	for _, row := range rows {
		switch row.Status {
		case "accepted":
			r.Accepted += row.Count
		case "rejected":
			r.Rejected += row.Count
			r.FailedCostUSD = r.FailedCostUSD.Add(row.CostUSD)
		case "reverted":
			r.Reverted += row.Count
			r.FailedCostUSD = r.FailedCostUSD.Add(row.CostUSD)
		case "reported":
			r.Reported += row.Count
			unverified = unverified.Add(row.CostUSD)
		default:
			r.Pending += row.Count
			continue
		}
		r.CostUSD = r.CostUSD.Add(row.CostUSD)
	}
	r.CostPerResult = ratio(r.CostUSD, decimal.NewFromInt(r.Accepted+r.Reported))
	r.CostPerAccepted = ratio(r.CostUSD.Sub(unverified), decimal.NewFromInt(r.Accepted))
	return r
}
