# tokevo-admin/src/lib

## fetch-all-pages.ts

### `OffsetPage`

fetchAllPages reads every page of an offset-paginated list. The first page says how many rows there are; the remaining pages are then requested concurrently, at most `concurrency` at a time, instead of one after another, and assembled in offset order. `maxPages` caps the read exactly as the sequential loops it replaces did.

## people-filters.ts

people-filters.ts — the People directory's filter state, as it lives in the /people route's search params, so a filtered view is a link an operator can share and a reload keeps.

The URL is the single source of truth: the directory reads it, writes patches back to it, and derives the API query from it. validatePeopleSearch is the route's validateSearch, and it drops anything it does not recognise, so a hand-edited or stale link degrades to "fewer filters", never to a request the backend would refuse.

### `ORG_ROLES`

Organization roles the backend's org_role filter accepts.

### `PLATFORM_ROLE_NONE`

The Platform role filter's "holds no direct platform role" value.

### `PLATFORM_STAFF_ROLES`

The "Platform staff" quick chip: the platform roles that administer.

### `PeopleSearch.page`

Zero-based page; absent means the first.

### `PeopleSearch.org`

Organization public id (or numeric id from an older link).

### `PeopleSearch.team`

Team public id (or numeric id); only meaningful with `org`.

### `PeopleSearch.subteams`

With `team`: include its sub-teams.

### `PeopleSearch.org_role`

Comma list of ORG_ROLES.

### `PeopleSearch.platform_role`

Comma list of platform role names and/or "none".

### `PeopleSearch.show_disabled`

Only meaningful with `org`: also list members disabled in that organization (hidden by default, owner decision 2026-11-24).

### `splitList`

Splits a comma list (or an array, from an older link), de-duplicated.

### `PEOPLE_QUERY_MAX`

Longest search the URL keeps (the backend's own cap).

### `normalizePeopleQuery`

The search text exactly as the URL will hold it: trimmed, capped at PEOPLE_QUERY_MAX, trimmed again (a cut can end on a space). The search box compares its debounced value with the URL through this, so a longer input cannot differ from its own round trip forever.

### `validatePeopleSearch`

The /people route's validateSearch.

- `const team = str(raw.team);`: A team only means something inside the organization it belongs to.

### `toListParams`

The API query the search describes.

### `patchSearch`

Applies a filter change. Any change other than paging returns to the first page, and changing the organization drops the team (it belonged to the old one). Undefined / empty values are removed rather than written as blanks.

### `sameSearch`

True when two (validated) searches describe the same URL. A filter change that yields the same search triggers no new load, so the directory must not raise its spinner for it (nothing would lower it).

### `hasAdvancedFilters`

True when any of the Advanced filters is set.

### `clearAdvancedFilters`

Clears the Advanced filters, keeping search, quick filters and sort.

### `isFiltered`

True when the search narrows the platform (anything but sort/window/page).

### `isPlatformStaff`

True when the platform-role filter is exactly the staff set.

### `platformRoleLabel`

Human label for a platform role name from auth's catalog.

## people-status.ts

people-status.ts — how a person's row reads at a glance.

The whole point of the directory is that an operator can scan it and see who is working, who has gone quiet and who is broken. That means the derivations below are the feature, not formatting helpers: each one turns several facts into the one word the row shows.

Every threshold here is stated once and tested, because "idle" meaning one thing in the chip and another in the tile is exactly how a directory stops being trustworthy.

### `ONLINE_WINDOW_MS`

Within this of now, someone counts as here right now.

### `IDLE_DAYS`

No sign of life for this long and the row says so.

### `ERROR_RATE_THRESHOLD`

A quarter of someone's traffic failing is worth surfacing. Below that a handful of 429s is ordinary backpressure, not a fault. Matches the threshold the backend's errors filter and header tile use.

### `lastSeenAt`

The most recent moment we have any evidence of this person, whichever source it came from.

### `personStatus`

Derives the badge.

Order matters and encodes precedence: a suspended account is suspended whatever its traffic says, and "never signed in" beats "idle" because it is a different problem — an invitation that was never taken up rather than someone who drifted away.

### `hasErrorFault`

True when the person's recent failures are worth flagging.

### `orgLabel`

The organization pill.

"Individual" is the ABSENCE of a company, not a kind of organization: a person whose only membership is their auto-provisioned personal org, and a person with no membership at all, are the same thing to an operator.

### `relativeTime`

"3 min ago", "Yesterday", "16 d ago" — short enough for a table cell.

### `activityLabel`

What the person was last doing, as a sub-line under the timestamp.

### `compactNumber`

Compact counts for table cells: 1.2K, 3.4M.

### `formatCost`

Money, with enough precision that a fraction of a cent is not shown as $0.

### `formatErrorRate`

A failure rate, or a dash when nothing was tried in the window.

## usage-utils.ts

Shared utilities for analytics/usage tabs. Centralizes types, formatting, and date range logic used across Overview, Cost, Models, and Users tabs.

### `parseCost`

Parse a cost value that may arrive as a number, decimal-as-string ("0.000234"), null, or undefined. Used by every analytics surface that reads `estimated_cost_usd` off a token-usage payload. Centralised here so the `parseFloat(value ?? "0")` pattern doesn't drift across call sites.

## utils.ts

### `cn`

The customer app's utils module also carries chat helpers — conversation item flattening, tool-call parsing, streaming plumbing. None of it belongs in an administrative console, and pulling it in would drag the AI SDK into this bundle. `cn` is the only export the admin surfaces use.

### `getInitialsAvatar`

Initials for an avatar fallback, used by the directory and usage tables.

- `const local = name.includes("@") ? name.split("@")[0] : name;`: For email addresses, use the local part.
