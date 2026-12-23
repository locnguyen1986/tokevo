# packages/analytics/src/insights: tests

## insights-redesign.test.tsx

### `PeopleTable`

- `const headers = screen.getAllByRole("columnheader").map((h) => h.textContent);`: Advanced keeps the columns a manager scans; the rest waits behind Details.
- `expect(screen.getByText(/\$155\.91/)).toBeTruthy();`: Metered cost, marked as an upper bound, is in the row.
- `expect(screen.queryByTestId("insights-people-details")).toBeNull();`: No Details button without a side panel to open.
- `const onSelect = vi.fn();`: Details hands the person to the side panel, without opening their page.
- `expect(screen.queryByTestId("insights-people-silent")).toBeNull();`: The table is the default tab; the silent list is not inlined under it.
- `rerender(<PeopleTable members={[member({ working_on: "", themes: [] })]} depth="simple" sort="active" worki...`: A member with sessions but no summary yet says so; the column never invents text.

### `DigestPanel`

- `const days = screen.getAllByTestId("insights-digest-day");`: One row per day; the two newest start open.
- `fireEvent.click(within(days[2]).getByTestId("insights-digest-day-toggle"));`: A click opens a day; another closes it.
- `rerender(<DigestPanel title="t" digest={{ ...digest, highlights, by_day: days }} compact />);`: The compact digest has no day list, so its days are not links.
- `rerender(<DigestPanel title="t" digest={digest} fetching onRegenerate={() => undefined} />);`: A refresh with an earlier digest on screen: the text stays, a status line appears.

### `side panels`

- `expect(within(sheet).getByText("Ash")).toBeTruthy();`: The row names the panel before the timeline arrives.
- `expect(calls[0]).toEqual({ window: { start: "2026-09-18", end: "2026-09-24" }, filters: { teamId: "5", user...`: Read with the page's filters plus the person's id.

## insights-workspace.test.tsx

### `recharts`

Draws charts at a fixed size: jsdom measures every container as zero.

## insights.test.ts

### `insights source`

- `expect(localTZOffset(utcPlus7)).toBe(-utcPlus7.getTimezoneOffset());`: getTimezoneOffset is -420 in UTC+7; the server wants +420.
