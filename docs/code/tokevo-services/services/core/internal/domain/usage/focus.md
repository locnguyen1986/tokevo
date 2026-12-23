# tokevo-services/services/core/internal/domain/usage/focus

## focus.go

Package focus renders Tokevo usage in the FinOps Open Cost and Usage Specification (FOCUS) shape, so a FinOps team pulls Tokevo spend into the tooling they already run against their cloud bills with no adapter.

FOCUS is the FinOps Foundation's open billing-data specification (https://focus.finops.org). The Tokenomics Foundation names it as the substrate its AI cost telemetry will build on, so this is also the shape our telemetry should already have. The dataset here follows the 1.2 column vocabulary: every column a consumer's FOCUS tooling expects to find is present with the spec's name and type; Tokevo-specific detail rides in the spec's `x_` extension columns and in Tags.

One row per (charge day, billing account, sub-account, api key, model, provider), read from the daily rollups. Amounts are decimal strings, never floats. Times are RFC 3339 in UTC.

Until billing is enforced for an organization, BilledCost, EffectiveCost, ContractedCost and ListCost are all the platform's price charged (estimated_cost_usd): there are no discounts, credits or commitments to make them differ, and reporting one figure four times is the spec's way of saying so.

### `ChargeCategoryUsage`

Constants the spec fixes or Tokevo fixes for itself.

### `Input`

Input is one aggregated usage line from the daily rollups plus the names the caller resolved for it. Zero ids mean "unattributed".

### `Input.ProviderCost`

ProviderCost is the cost to serve when known (nil when the deployment does not carry the column yet, or the model is unpriced).

### `Row`

Row is one FOCUS 1.2 record. Field order is column order in the CSV; JSON names are the spec's column names.

### `Row.XPromptTokens`

Tokevo extensions, prefixed as the spec requires.

### `Columns`

Columns is the CSV header, in Row field order.

### `Row.Record`

Record renders the row as a CSV record in Columns order.

### `textCell`

textCell quotes free text a spreadsheet would run as a formula: people choose organization, team and model names. Numbers and the JSON rows stay as they are.

### `Build`

Build maps aggregated inputs to FOCUS rows, sorted by charge period, billing account, resource, so a diff between two exports of the same window is meaningful.

### `WriteCSV`

WriteCSV writes the header and rows as RFC 4180 CSV.

### `Filename`

Filename names a download for a window: tokevo-focus-2026-09-01_2026-09-30.csv.
