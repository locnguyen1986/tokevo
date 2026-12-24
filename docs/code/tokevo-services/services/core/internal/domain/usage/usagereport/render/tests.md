# tokevo-services/services/core/internal/domain/usage/usagereport/render: tests

## render_test.go

### `TestHTMLReport`

- `"Not recorded in August 2026",`: August carried no keys / latency
- `"peak 17 Sep", "<svg", "<title>Thu 17 Sep",`: chart with native tooltips
- `"gpt-6-astra", "Alex Moor", "0.0%", "new",`: Kit's August was under $1

### `TestAgentMembersAreMarked`

An organization's agent is listed with its usage but never reads as a person: the HTML marks it, the member count says how many agents ran, and members.csv carries a kind column.
