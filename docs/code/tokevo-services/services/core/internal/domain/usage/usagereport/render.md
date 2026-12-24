# tokevo-services/services/core/internal/domain/usage/usagereport/render

## csv.go

### `CSVFileNames`

CSVFileNames are the files of the CSV bundle, in order.

### `Zip`

Zip writes the CSV bundle. Money is written as exact decimals and fractions as plain numbers, so a spreadsheet can sum them.

### `cell`

cell neutralises spreadsheet formula injection in free text (a member or team name is chosen by a person): a leading =, +, -, @, tab or CR gets a quote.

### `FileBase`

FileBase is the download name stem: tokevo-usage-\<slug>-\<YYYY-MM>.

## render.go

Package render turns a usage report snapshot into its downloadable forms: a self-contained HTML document (inline CSS, an inline SVG chart, no script; it prints to PDF from any browser) and a zip of CSV files.

### `newThreshold`

newThreshold: a previous month under one dollar reads as "new" rather than a four-digit percentage.

### `memberName`

- `if m.Name == "" {`: An organization's agent, never to be read as a person.

### `bar`

bar is a share with its meter. It is built from a number only, so it is safe to mark as HTML.

### `HTML`

HTML writes the report document.

### `dailyChart`

dailyChart draws the month's daily cost as bars with the previous month's daily average as a dashed line. Every value written is a number or a date the snapshot carries, so the markup is safe to mark as HTML.

### `niceCeil`

niceCeil rounds a maximum up to 1, 2, 2.5 or 5 times a power of ten, so the four grid steps land on round values.
