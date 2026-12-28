# site/public

## app.js

Tabs: arrow keys move between them.

### `receipts`

The page holds all six sample receipts, so the first one shows without JavaScript. The arrows only change which one is visible.

### `taken`

The names and the pattern are the same as in `ParseCLICommand` in `tokevo-services/services/core/internal/config/cli_command.go`. Change them together: the page must not accept a name that Tokevo refuses.

## flow.js

### `jobs`

The diagram next to the headline plays these six requests in turn. Each one drops from a tool, is scanned, and then updates the four panels at the same moment. All figures are invented.

- The page says that Insights does not keep prompts, so **Insights** shows only a summary. **Prompt history** stands for data capture, which is off until somebody turns it on. Keep the two apart.
- A masked key never reaches the history, and a blocked request changes no panel.

### `step`

Time moves only while the diagram plays: it stops when paused, when it is off screen and when the page is in the background. It starts paused for people who ask for reduced motion. The first state of each panel is in the page, so the diagram is complete without JavaScript.

## styles.css

- `.w34` to `.w100`: the security policy in `_headers` allows no inline styles, so each bar width in the page has a class.
