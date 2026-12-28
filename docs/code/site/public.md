# site/public

## app.js

Tabs: arrow keys move between them.

### `receipts`

The page holds all six sample receipts, so the first one shows without JavaScript. The arrows only change which one is visible.

### `taken`

The names and the pattern are the same as in `ParseCLICommand` in `tokevo-services/services/core/internal/config/cli_command.go`. Change them together: the page must not accept a name that Tokevo refuses.

## styles.css

- `.w34` to `.w100`: the security policy in `_headers` allows no inline styles, so each bar width in the page has a class.
