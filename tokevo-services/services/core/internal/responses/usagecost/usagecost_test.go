package usagecost_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/require"

	"tokevo/core/internal/responses/usagecost"
)

func TestTheZeroValueRendersNothing(t *testing.T) {
	type usage struct {
		PromptTokens int `json:"prompt_tokens"`
		usagecost.Cost
	}
	out, err := json.Marshal(usage{PromptTokens: 7})
	require.NoError(t, err)
	require.JSONEq(t, `{"prompt_tokens":7}`, string(out))
}

func TestAFinalChargeRendersTheExactDigits(t *testing.T) {
	charge := decimal.RequireFromString("0.000123456789")
	out, err := json.Marshal(usagecost.Final(charge, "USD"))
	require.NoError(t, err)
	require.JSONEq(t,
		`{"cost":0.000123456789,"cost_details":{"billing_status":"final","currency":"USD"}}`,
		string(out))

	require.Contains(t, string(out), "0.000123456789")
	require.NotContains(t, string(out), `"0.000123456789"`,
		"the amount must be a JSON number token, not a string: every OpenRouter-parity "+
			"client parses usage.cost as a number")
}

func TestALargeChargeStillRendersExactly(t *testing.T) {
	charge := decimal.RequireFromString("1234.567890123456")
	out, err := json.Marshal(usagecost.Final(charge, "usd"))
	require.NoError(t, err)
	require.Contains(t, string(out), "1234.567890123456")
	require.Contains(t, string(out), `"currency":"USD"`, "the unit is normalized upward")
}

func TestPendingPublishesNoAmount(t *testing.T) {
	out, err := json.Marshal(usagecost.Pending())
	require.NoError(t, err)
	require.JSONEq(t, `{"cost_details":{"billing_status":"pending"}}`, string(out))
	require.NotContains(t, string(out), `"cost"`+":",
		"a pending settlement has no figure to publish")
}

func TestNotBilledSeparatesTheChargeFromTheRatedEstimate(t *testing.T) {
	out, err := json.Marshal(usagecost.NotBilled(decimal.RequireFromString("0.25"), true, "USD"))
	require.NoError(t, err)
	require.JSONEq(t,
		`{"cost":0,"cost_details":{"billing_status":"not_billed","currency":"USD","estimated_cost":0.25}}`,
		string(out))
}

func TestAnUnknownRatedFigureIsOmittedRatherThanZeroed(t *testing.T) {
	out, err := json.Marshal(usagecost.NotBilled(decimal.Zero, false, ""))
	require.NoError(t, err)
	require.JSONEq(t,
		`{"cost":0,"cost_details":{"billing_status":"not_billed","currency":"USD"}}`,
		string(out))
	require.NotContains(t, string(out), "estimated_cost")
}

func TestEveryRenderableDecimalMarshalsAsAValidNumber(t *testing.T) {
	cases := []string{
		"0",
		"-1.5",
		"0.000000000001",
		"0.000123456789",
		"9223372036854775807",
		"1234567890123456789012.123456789012",
		decimal.New(1, 12).String(),
		decimal.New(1, -12).String(),
	}
	for _, raw := range cases {
		d := decimal.RequireFromString(raw)
		got := usagecost.Amount(d)
		require.NotEqual(t, json.Number(""), got,
			"decimal %q must be renderable; the guard rejecting it would silently drop a charge", raw)
		require.NotContains(t, strings.ToLower(string(got)), "e",
			"decimal.String() must not produce exponent notation, which the guard refuses")

		out, err := json.Marshal(struct {
			N json.Number `json:"n"`
		}{N: got})
		require.NoError(t, err, "decimal %q produced a literal encoding/json refuses", raw)
		require.Equal(t, `{"n":`+raw+`}`, string(out))
	}
}

func TestMembersReturnsNilWhenThereIsNothingToSay(t *testing.T) {
	require.Nil(t, usagecost.Cost{}.Members())

	usage := map[string]json.RawMessage{"output_tokens": json.RawMessage("12")}
	require.False(t, usagecost.Cost{}.MergeInto(usage))
	require.Len(t, usage, 1, "nothing to say means nothing changed")
}

func TestMergeIntoAddsWithoutRemoving(t *testing.T) {
	usage := map[string]json.RawMessage{
		"output_tokens":       json.RawMessage("12"),
		"some_future_member":  json.RawMessage(`{"kept":true}`),
		"server_tool_use":     json.RawMessage(`{"web_search_requests":2}`),
		"cache_creation":      json.RawMessage(`{"ephemeral_5m_input_tokens":3}`),
		"cache_read_input_tk": json.RawMessage("0"),
	}
	require.True(t, usagecost.Final(decimal.RequireFromString("1.5"), "USD").MergeInto(usage))

	require.Equal(t, json.RawMessage("12"), usage["output_tokens"])
	require.Equal(t, json.RawMessage(`{"kept":true}`), usage["some_future_member"])
	require.Equal(t, json.RawMessage(`{"web_search_requests":2}`), usage["server_tool_use"])
	require.Equal(t, json.Number("1.5"), numberOf(t, usage["cost"]))
	require.Contains(t, string(usage["cost_details"]), `"billing_status":"final"`)
}

func numberOf(t *testing.T, raw json.RawMessage) json.Number {
	t.Helper()
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	dec.UseNumber()
	var v any
	require.NoError(t, dec.Decode(&v))
	n, ok := v.(json.Number)
	require.True(t, ok, "usage.cost must decode as a number, got %T", v)
	return n
}
