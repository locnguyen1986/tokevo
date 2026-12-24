package responses_test

import (
	"encoding/json"
	"testing"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/require"

	"tokevo/core/internal/responses/usagecost"
)

func TestTheThreeBillingStatusesOnTheWire(t *testing.T) {
	cases := []struct {
		name string
		cost usagecost.Cost
		want string
	}{
		{
			name: "a settled billable generation shows the charge",
			cost: usagecost.Final(decimal.RequireFromString("0.5"), "USD"),
			want: `{"cost":0.5,"cost_details":{"billing_status":"final","currency":"USD"}}`,
		},
		{
			name: "an unresolved billable generation shows no figure at all",
			cost: usagecost.Pending(),
			want: `{"cost_details":{"billing_status":"pending"}}`,
		},
		{
			name: "a shadow or unenrolled generation shows zero plus the rated estimate",
			cost: usagecost.NotBilled(decimal.RequireFromString("0.5"), true, "USD"),
			want: `{"cost":0,"cost_details":{"billing_status":"not_billed","currency":"USD","estimated_cost":0.5}}`,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			raw, err := json.Marshal(tc.cost)
			require.NoError(t, err)
			require.JSONEq(t, tc.want, string(raw))
		})
	}
}
