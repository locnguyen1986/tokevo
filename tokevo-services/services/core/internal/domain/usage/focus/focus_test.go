package focus

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/require"

	"tokevo/core/internal/domain/usage/tokenusage"
)

func dec(s string) decimal.Decimal { return decimal.RequireFromString(s) }

func sample() Input {
	oneHour := dec("0.000006")
	return Input{
		Day:                  time.Date(2026, 9, 4, 13, 45, 0, 0, time.UTC),
		OrganizationPublicID: "org_00000000000000c1",
		OrganizationName:     "Acme",
		TeamID:               13,
		TeamName:             "Platform",
		APIKeyID:             "f95c13b4-835c-4990-b913-3e3ed0bc5f09",
		Model:                "acme/sonnet",
		Provider:             "Acme AI",
		Labels:               []string{"checkout", "team/web"},
		Tokens:               tokenusage.Tokens{Prompt: 1_000_000, Completion: 200_000, CacheRead: 4_000_000, CacheCreation: 300_000, CacheCreation1h: 100_000},
		RequestCount:         481,
		Cost:                 dec("8.550001"),
		Price: &tokenusage.ModelPrice{PromptPrice: dec("0.000003"), CompletionPrice: dec("0.000015"),
			CacheReadPrice: dec("0.0000003"), CacheCreationPrice: dec("0.00000375"), CacheCreation1hPrice: &oneHour},
	}
}

func records(t *testing.T, rows []Row) []map[string]string {
	t.Helper()
	var buf bytes.Buffer
	require.NoError(t, WriteCSV(&buf, rows))
	all, err := csv.NewReader(&buf).ReadAll()
	require.NoError(t, err)
	out := []map[string]string{}
	for _, line := range all[1:] {
		record := map[string]string{}
		for i, name := range all[0] {
			record[name] = line[i]
		}
		out = append(out, record)
	}
	return out
}

func TestBuildWritesOneRowForEachKindOfToken(t *testing.T) {
	rows := records(t, Build([]Input{sample()}))
	want := [][]string{
		{"acme/sonnet:input", "Input Tokens", "1000000", "1", "3", "3", `{"ModelId":"acme/sonnet","TokenCacheAction":"Uncached","TokenDirection":"Input"}`},
		{"acme/sonnet:cache-read", "Cache Read Input Tokens", "4000000", "4", "0.3", "1.2", `{"ModelId":"acme/sonnet","TokenCacheAction":"Read","TokenDirection":"Input"}`},
		{"acme/sonnet:cache-write", "Cache Write Input Tokens", "200000", "0.2", "3.75", "0.75", `{"ModelId":"acme/sonnet","TokenCacheAction":"Write","TokenDirection":"Input"}`},
		{"acme/sonnet:cache-write-1h", "Cache Write Input Tokens", "100000", "0.1", "6", "0.6", `{"ModelId":"acme/sonnet","TokenCacheAction":"Write","TokenDirection":"Input","x_CacheLifetime":"1 Hour"}`},
		{"acme/sonnet:output", "Output Tokens", "200000", "0.2", "15", "3", `{"ModelId":"acme/sonnet","TokenDirection":"Output"}`},
	}
	require.Len(t, rows, len(want))
	billed := decimal.Zero
	for i, row := range rows {
		got := []string{}
		for _, name := range []string{"SkuId", "SkuMeter", "ConsumedQuantity", "PricingQuantity", "ListUnitPrice", "ListCost", "SkuPriceDetails"} {
			got = append(got, row[name])
		}
		require.Equal(t, want[i], got)
		require.Equal(t, row["SkuId"]+"@"+row["ListUnitPrice"], row["SkuPriceId"])
		require.Equal(t, row["ListCost"], row["ContractedCost"])
		require.Equal(t, row["ListUnitPrice"], row["ContractedUnitPrice"])
		require.Equal(t, row["BilledCost"], row["EffectiveCost"])
		require.Equal(t, []string{"Tokens", "1000000 Tokens"}, []string{row["ConsumedUnit"], row["PricingUnit"]})
		billed = billed.Add(dec(row["BilledCost"]))
	}
	require.Equal(t, "8.550001", billed.String(), "the billed costs add up to the recorded cost")
	require.Equal(t, []string{"481", ""}, []string{rows[0]["x_RequestCount"], rows[1]["x_RequestCount"]}, "a request is counted once")
	for name, value := range map[string]string{
		"BillingAccountId": "org_00000000000000c1", "BillingAccountName": "Acme", "BillingAccountType": "Organization", "BillingCurrency": "USD",
		"BillingPeriodStart": "2026-09-01T00:00:00Z", "BillingPeriodEnd": "2026-10-01T00:00:00Z",
		"ChargePeriodStart": "2026-09-04T00:00:00Z", "ChargePeriodEnd": "2026-09-05T00:00:00Z",
		"ChargeCategory": "Usage", "ChargeClass": "", "ChargeFrequency": "Usage-Based", "PricingCategory": "Standard",
		"ServiceProviderName": "Tokevo", "HostProviderName": "Acme AI", "InvoiceIssuerName": "Tokevo",
		"ServiceCategory": "AI and Machine Learning", "ServiceSubcategory": "Generative AI", "ServiceName": "Tokevo Inference",
		"ResourceId": "acme/sonnet", "ResourceType": "Model", "SubAccountId": "team_13", "SubAccountName": "Platform", "SubAccountType": "Team",
		"CredentialId": "f95c13b4-835c-4990-b913-3e3ed0bc5f09", "PrincipalId": "", "RequesterDetails": `[{"key":"Credential","value":{"Type":"API Key"}}]`,
		"Tags": `{"checkout":true,"team/web":true}`,
	} {
		require.Equal(t, value, rows[0][name], name)
	}
}

func TestBuildWithoutAKnownPriceKeepsTheRecordedCost(t *testing.T) {
	in := sample()
	in.Price, in.OwnProviderKey, in.OrganizationPublicID, in.TeamID, in.APIKeyID, in.Labels = nil, true, "", 0, "", nil
	failed := in
	failed.Tokens, failed.Cost = tokenusage.Tokens{}, decimal.Zero
	rows := records(t, Build([]Input{in, failed}))
	require.Len(t, rows, 2)
	for name, value := range map[string]string{
		"SkuId": "acme/sonnet:usage", "SkuPriceId": "acme/sonnet:usage", "SkuPriceDetails": `{"ModelId":"acme/sonnet"}`,
		"ConsumedQuantity": "5500000", "ConsumedUnit": "Tokens", "PricingQuantity": "8.550001", "PricingUnit": "US Dollars", "ListUnitPrice": "1",
		"BilledCost": "8.550001", "ListCost": "8.550001", "InvoiceIssuerName": "Acme AI", "BillingAccountId": "unattributed",
		"SubAccountId": "", "SubAccountType": "", "CredentialId": "", "RequesterDetails": "", "Tags": "",
	} {
		require.Equal(t, value, rows[0][name], name)
	}
	require.Equal(t, []string{"481", "Requests", "0"}, []string{rows[1]["ConsumedQuantity"], rows[1]["ConsumedUnit"], rows[1]["BilledCost"]})
}

func TestRowsAreOrderedByDayAndAccount(t *testing.T) {
	late, early := sample(), sample()
	early.Day = late.Day.AddDate(0, 0, -2)
	early.Model = "zeta"
	rows := Build([]Input{late, early})
	require.True(t, rows[0].ChargePeriodStart.Before(rows[len(rows)-1].ChargePeriodStart))
}

func TestJSONUsesNullAndRealObjects(t *testing.T) {
	in := sample()
	in.TeamID = 0
	out, err := json.Marshal(Build([]Input{in})[0])
	require.NoError(t, err)
	var row map[string]any
	require.NoError(t, json.Unmarshal(out, &row))
	require.Len(t, row, len(Columns()))
	require.Contains(t, row, "SubAccountId")
	require.Nil(t, row["SubAccountId"])
	require.Equal(t, "Input", row["SkuPriceDetails"].(map[string]any)["TokenDirection"])
	require.Equal(t, true, row["Tags"].(map[string]any)["checkout"])
	require.Equal(t, "3", row["ListUnitPrice"])
}

func TestWriteCSVNeutralisesFormulasInText(t *testing.T) {
	in := sample()
	in.OrganizationName, in.TeamName, in.Model, in.Provider = "=HYPERLINK(1)", "@cmd", "+model", "-prov"
	in.Price, in.Cost = nil, dec("-0.5")
	rows := Build([]Input{in})
	require.Equal(t, "=HYPERLINK(1)", rows[0].BillingAccountName)
	record := records(t, rows)[0]
	for name, value := range map[string]string{
		"BillingAccountName": "'=HYPERLINK(1)", "SubAccountName": "'@cmd", "ResourceId": "'+model", "ResourceName": "'+model",
		"SkuId": "'+model:usage", "SkuPriceId": "'+model:usage", "HostProviderName": "'-prov", "BilledCost": "-0.5",
	} {
		require.Equal(t, value, record[name], name)
	}
}

func TestFilename(t *testing.T) {
	start := time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)
	require.Equal(t, "tokevo-focus-2026-09-01_2026-09-30.csv", Filename(start, start.AddDate(0, 1, 0), ".csv"))
}
