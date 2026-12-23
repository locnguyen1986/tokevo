# tokevo-admin/src/components/admin/people: tests

## people-directory.disabled.test.tsx

Owner decision (2026-11-24): with an organization filter, members disabled in that organization are hidden unless "Show disabled" is on. The toggle lives in the URL and reaches the API as include_disabled; a shown disabled member is marked "Disabled in \<org>".

### `list`

The fake backend: disabled members only with includeDisabled.

### `Show disabled on an organization-filtered People list`

- `const markers = screen.getAllByText("Disabled in Acme Labs");`: Exactly one marker, on Dmitri's row, naming the organization.

## people-directory.menu.test.tsx

With one search result the row ⋮ menu was cut off by the table's scroller. The menu must now render in a portal under \<body>, outside the overflow container, so no ancestor can clip it.

Radix positions with ResizeObserver and pointer capture, which jsdom lacks.

### `People row menu`

- `expect(menu.closest(".overflow-x-auto, .overflow-hidden")).toBeNull();`: Nothing between the menu and \<body> clips it.
- `await user.keyboard("{Escape}");`: Esc closes it (Radix keyboard handling, no hand-rolled backdrop).

## people-directory.search.test.tsx

The URL caps the search at 200 characters. A longer input compared untruncated with search.q never matched its own round trip, so the debounce rewrote the URL (and raised the spinner) forever.

### `Harness`

- `const [search, setSearch] = useState<PeopleSearch>({ q: "a".repeat(200) });`: Mirrors the router: every write goes through validateSearch. The URL already holds the capped search (a first long paste got here).

### `People search box`

- `fireEvent.change(box, { target: { value: "a".repeat(250) } });`: A paste longer than the cap (maxLength does not bind a programmatic change).
- `expect(writes.length).toBeLessThanOrEqual(1);`: The capped value IS the URL's value: nothing to write, no spinner loop.

## people-directory.spinner.test.tsx

Re-applying the selection a filter already holds (the same organization, the same status) yields the same search, so no load runs. The spinner used to go up anyway and nothing lowered it.
