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

## plan.js

### `steps`

One startup's week tells the whole page: the plan, the three leaders, the receipts, the chat and the diagram use the same people, projects and numbers. Change them together.

- The plan's 14 steps add up to the $674 and 41 pull requests of **Agent checkout** in the leaders' view, and to the three model tier totals below the plan. No step starts before the steps in its `needs` have ended.
- The four projects add up to $1,404 and 86 pull requests.
- A cost per pull request counts only the cost linked to pull requests, as the product does: $1,030 for 86, which is $540, $240, $150 and $100 in the four projects. Do not divide a project's whole cost by its pull requests.
- The night in the CTO view starts at midnight, because a daily limit resets there. A night across midnight could use the limit twice.
- Tokevo records prompts, senders, costs and model tiers. It does not draw this plan or know what a step waited for, so the page calls it an illustration.

### `draw`

The lines join the chosen step to the steps before and after it. They are measured from the page, so they are drawn again when its size changes. Small screens show a list without lines.

## styles.css

- `.w0` to `.w100`: the security policy in `_headers` allows no inline styles, so each bar width in the page has a class.

## index.html

### `factories`

The terminal shows the words `tokevo run` prints, shortened. Change it with `lines` in `tokevo-cli/src/commands/run.rs`. The agents named here are the ones in `AGENTS` in that file.

## styles.css

### `.eye`

The eyes of Tok in the diagram follow the guardrail: wide when a secret is masked, narrow when a request is blocked. `flow.js` sets the class on `.state`.
