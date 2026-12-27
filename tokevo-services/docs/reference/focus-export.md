# FOCUS export

Usage as a [FOCUS](https://focus.finops.org) 1.5 Cost and Usage dataset, the FinOps Foundation's open format for billing
data. The decisions behind it are in [ADR-0035](../../../docs/adr/0035-the-focus-export-splits-a-cost-only-at-a-known-price.md).

> **What was checked.** A file from the export passed every rule of FOCUS 1.5 that applies to it, except four that also
> fail on the specification's own examples ([how](#checking-a-file)). It was not loaded into a FinOps product.
> Costs are usage costs, not wallet debits.

`GET …/analytics/export/focus` works on every analytics surface. The code is `services/core/internal/domain/usage/focus/`
and `handlers/usage/usage/handler_export_focus.go`.

```
GET /v1/usage/active-org/analytics/export/focus?start_date=2026-09-01&end_date=2026-09-30
GET /v1/admin/active-org/usage/analytics/export/focus?...          (organization admin)
GET /v1/admin/analytics/export/focus?...                           (platform)
GET /v1/usage/me/analytics/export/focus?...                        (your own keys)
Accept: text/csv                                                    (default) | ?format=json
```

It takes the dates and filters of the other analytics routes, for up to 92 days. CSV is RFC 4180 with a header row; JSON is
`{"rows":[…],"count":n,"truncated":bool,"generated_at":…}` with the FOCUS column names as keys. An empty CSV cell and a JSON
`null` mean the same. `X-Focus-Version` is `1.5`. An export stops at 100,000 lines of usage, oldest day first; one that was
cut carries `X-Focus-Truncated: true`, or `truncated` in JSON, so ask for a shorter window. The customer app and the admin
console offer the CSV as **Export FOCUS** in Analytics.

## Rows

A line of usage is a day of one organization, team, API key, model, provider, set of request tags and price. It becomes:

- **a row for each kind of token it used**, when a known price explains its cost to a millionth of a dollar for each request
- **one row at its recorded cost**, when none does, for example with a price that is not stored any more

| Kind | `SkuId` | `SkuMeter` | `TokenDirection`, `TokenCacheAction` |
|---|---|---|---|
| New input | `<model>:input` | `Input Tokens` | `Input`, `Uncached` |
| Read from the cache | `<model>:cache-read` | `Cache Read Input Tokens` | `Input`, `Read` |
| Written to the cache | `<model>:cache-write`, and `:cache-write-1h` for one hour | `Cache Write Input Tokens` | `Input`, `Write` |
| Output | `<model>:output` | `Output Tokens` | `Output` |
| Recorded cost | `<model>:usage` | `Model Usage` | not given |

The platform export is summed for each organization: it has no team, API key or tags.

## Columns

| FOCUS column | Value |
|---|---|
| `BillingAccountId` / `BillingAccountName` / `BillingAccountType` | organization public id / name / `Organization`; usage without one is `unattributed` |
| `BillingPeriod*` / `ChargePeriod*` | the calendar month / the day, in UTC |
| `BilledCost`, `EffectiveCost` | the cost Analytics shows. They add up to it exactly: a rounding difference goes to the largest row |
| `ListCost`, `ContractedCost` | unit price × `PricingQuantity`. Tokevo knows one price, so list and contracted are the same |
| `ConsumedQuantity` / `ConsumedUnit` | tokens / `Tokens`; requests / `Requests` for usage without tokens |
| `PricingQuantity` / `PricingUnit` | millions of tokens / `1000000 Tokens`; the cost / `US Dollars` for a recorded cost |
| `ListUnitPrice`, `ContractedUnitPrice` | USD per million tokens; `1` for a recorded cost |
| `SkuPriceId` | `SkuId` and the unit price, for example `acme/sonnet:input@3` |
| `SkuPriceDetails` | JSON: `ModelId` and the two properties in the table above. The model's developer and family are not known |
| `ServiceProviderName` / `HostProviderName` | `Tokevo` / the model provider |
| `InvoiceIssuerName` | `Tokevo`; the model provider for a request served with the organization's own provider key |
| `ServiceCategory` / `ServiceSubcategory` / `ServiceName` | `AI and Machine Learning` / `Generative AI` / `Tokevo Inference` |
| `ResourceId`, `ResourceName` / `ResourceType` | model id / `Model` |
| `SubAccountId` / `SubAccountName` / `SubAccountType` | `team_<id>` / name / `Team` |
| `CredentialId` / `RequesterDetails` | the API key's id, never the key / its type |
| `PrincipalId` | always empty: the export names no person |
| `Tags` | JSON: each request tag with the value `true` |
| `ChargeCategory` / `ChargeFrequency` / `PricingCategory` / `BillingCurrency` | `Usage` / `Usage-Based` / `Standard` / `USD` |
| `x_RequestCount` | requests, on the first row of a line only, so that a sum is right |

In the CSV, a name or model id that starts with `=`, `+`, `-`, `@`, a tab or a carriage return gets a `'` in front, so a
spreadsheet does not run it as a formula. JSON values are not changed. Amounts are decimal strings, and rows have a fixed
order, so two exports of the same window can be compared.

`InvoiceId` is absent: a row is usage as metered, not a line of an invoice. What the provider charged Tokevo is not exported.

## Checking a file

```bash
curl -sS -H "Authorization: Bearer $TOKEVO_KEY" \
  "https://gateway.example.com/v1/usage/active-org/analytics/export/focus?start_date=2026-09-01&end_date=2026-09-30" \
  -o tokevo-focus-2026-09.csv
duckdb -c "SELECT ChargePeriodStart::date AS day, SUM(BilledCost::decimal(24,12)) FROM 'tokevo-focus-2026-09.csv' GROUP BY 1 ORDER BY 1"
```

The rules come from the `v1.5` tag of the
[specification](https://github.com/FinOps-Open-Cost-and-Usage-Spec/FOCUS_Spec): `specification/requirements_model/build_json.py
--build-only --version 1.5` writes them as one file. `focus-validator` 2.3.0 reads the layout of 1.4, so for that check
`Conditions` was renamed to `ApplicabilityCriteria` and the rules marked `Removed`, or meant for features Tokevo does not have,
were left out. Three rules ask for columns that are optional (`AllocatedMethodDetails`, `CommitmentProgramEligibilityDetails`,
`ContractApplied`), and `CAU-ConsumedQuantity-C-006-C` fails for every file whose quantities are filled in.
