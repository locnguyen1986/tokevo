# FOCUS export

Usage as a [FOCUS](https://focus.finops.org) dataset, the FinOps Foundation's
open billing-data format.

> **Not a verified feature.** The route and the console button exist in the
> source, but nobody has verified the export against FinOps tools. Do not
> describe it as a shipped capability. Its costs are usage costs, not wallet
> debits.

`GET …/analytics/export/focus` on every analytics surface returns that
surface's usage for a window. The code is
`services/core/internal/domain/usage/focus/` and
`handlers/usage/usage/handler_export_focus.go`.

```
GET /v1/usage/active-org/analytics/export/focus?start_date=2026-09-01&end_date=2026-09-30
GET /v1/admin/active-org/usage/analytics/export/focus?...          (organization admin)
GET /v1/admin/analytics/export/focus?...                           (platform)
GET /v1/usage/me/analytics/export/focus?...                        (your own keys)
Accept: text/csv                                                    (default) | ?format=json
```

The same `start_date`/`end_date` and filters as every other analytics route on
that surface. CSV is RFC 4180 with a header row; JSON is `{"rows":[…],
"count":n,"truncated":bool,"generated_at":…}` with the spec's column names as
keys. An export stops at 100,000 rows, oldest day first; a CSV cut there carries
the header `X-Focus-Truncated: true`, so ask for a shorter window. The console
offers the download as **Export FOCUS** on the analytics toolbar of the customer
app and the admin console.

## The mapping

One row per (charge day, organization, team, API key, model, provider), read
from the daily rollups. The platform export is an aggregate per organization:
its rows are summed over teams and API keys, and `SubAccount*`, `x_ApiKeyId` and
the `team_id` and `api_key_id` tags are empty.

| FOCUS column | Value |
|---|---|
| `BillingAccountId` / `BillingAccountName` / `BillingAccountType` | organization public id / name / `Organization` (`unattributed` for rows with no organization) |
| `SubAccountId` / `SubAccountName` / `SubAccountType` | `team_<id>` / team name / `Team`; empty when the row has no team |
| `BillingPeriodStart` / `BillingPeriodEnd` | the calendar month containing the day, UTC |
| `ChargePeriodStart` / `ChargePeriodEnd` | the day, UTC |
| `ChargeCategory` / `ChargeClass` / `ChargeFrequency` | `Usage` / empty / `Usage-Based` |
| `ChargeDescription` | `Inference tokens, <model> via <provider>` |
| `BilledCost`, `EffectiveCost`, `ListCost`, `ContractedCost` | rollup `estimated_cost_usd`, copied into all four columns; its estimate/settlement basis depends on the underlying usage records, and it is not a reconciled supplier invoice or wallet-debit total |
| `BillingCurrency` / `PricingCurrency` | `USD` |
| `ConsumedQuantity` / `ConsumedUnit` | total tokens / `Tokens` |
| `PricingQuantity` / `PricingUnit` / `PricingCategory` | total tokens / `Tokens` / `Standard` |
| `ListUnitPrice` / `ContractedUnitPrice` | cost ÷ tokens, USD per token, 12 decimals |
| `ProviderName` / `InvoiceIssuerName` | `Tokevo` |
| `PublisherName` | the model provider |
| `ServiceCategory` / `ServiceSubcategory` / `ServiceName` | `AI and Machine Learning` / `Generative AI` / `Tokevo Inference` |
| `ResourceId` / `ResourceName` / `ResourceType` | model id / model id / `Model` |
| `SkuId` / `SkuPriceId` | model / `model:provider` |
| `RegionId` / `RegionName` | empty |
| `Tags` | JSON object: `provider`, `team_id`, `api_key_id`, `source` when present |
| `x_PromptTokens`, `x_CompletionTokens`, `x_RequestCount`, `x_ApiKeyId`, `x_Source` | Tokevo detail in the spec's extension-column convention |
| `x_ProviderCost` | empty in the current rollup adapter; exposing provider estimates requires a separate fact-table export |

In the CSV, a name or model id that starts with `=`, `+`, `-`, `@`, a tab or a
carriage return is prefixed with `'`, so a spreadsheet does not run it as a
formula. JSON values are not changed.

Amounts are decimal strings, never floats. Times are RFC 3339 in UTC. Rows are
sorted by charge period, account, sub-account, resource, key, so two exports of
the same window diff cleanly.

## What it deliberately does not do

- **It does not invent a billing invoice.** `InvoiceId` is absent; the charge is
  the platform's price as metered, not a settled invoice line. When an
  organization is `ENFORCED`, reconcile against the settled charge in billing.
- **It does not read the fact table.** It reads the daily rollups, like the rest
  of analytics for long windows.
- **It carries neither `workload_class` nor `provider_cost_usd`.** Both exist
  only on the fact table, so `x_ProviderCost` is empty and no workload tag is
  emitted.

## Checking a file

```bash
curl -sS -H "Authorization: Bearer $TOKEVO_KEY" \
  "https://gateway.example.com/v1/usage/active-org/analytics/export/focus?start_date=2026-09-01&end_date=2026-09-30" \
  -o tokevo-focus-2026-09.csv
duckdb -c "SELECT ChargePeriodStart::date AS day, SUM(BilledCost::decimal) FROM 'tokevo-focus-2026-09.csv' GROUP BY 1 ORDER BY 1"
```
