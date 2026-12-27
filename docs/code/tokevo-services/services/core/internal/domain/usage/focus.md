# tokevo-services/services/core/internal/domain/usage/focus

## focus.go

Package focus writes usage as a FOCUS 1.5 Cost and Usage dataset. The mapping is in [focus-export.md](../../../../../../../../tokevo-services/docs/reference/focus-export.md).

### `Input`

One line of usage with the names the caller found for it. An empty organization id means "unattributed". Without a `Price`, the cost is not split.

### `Row`

What differs between rows. Everything else, and the order, is in `columns`.

### `columns`

The one table behind the CSV header, the CSV record and the JSON object. An empty value is a FOCUS null. `freeText` marks what a person or a provider can choose.

### `textCell`

textCell quotes free text a spreadsheet would run as a formula: people choose organization, team and model names. Numbers and the JSON rows stay as they are.

### `Input.rows`

- `rows[largest].BilledCost = rows[largest].BilledCost.Add(in.Cost.Sub(total))`: List cost must be the unit price times the quantity, and the billed costs must add up to the recorded cost. A settled charge is rounded, so the difference goes where it matters least.
- `row.SkuPriceID = row.SkuID + "@" + row.ListUnitPrice.String()`: FOCUS wants one unit price for a price ID and a day. A price can change during a day.
- `rows[0].RequestCount = fmt.Sprint(in.RequestCount)`: On every row, a sum would count a request several times.

### `Input.recordedCost`

One row whose pricing unit is the US dollar, so that its unit price is always 1. Dividing the cost by the tokens would state a price nobody charged.

### `Filename`

Filename names a download for a window: tokevo-focus-2026-09-01_2026-09-30.csv.
