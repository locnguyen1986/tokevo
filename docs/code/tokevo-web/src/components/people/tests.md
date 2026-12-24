# tokevo-web/src/components/people: tests

## people-access.browser.test.tsx

The access view of People › Members rendered in jsdom with the services and the Radix primitives replaced by plain elements, so the test drives the page's own logic: which rows are locked, and which endpoint each action calls.

### `IDP_SUBJECT`

A real login stores the identity provider's subject as the auth-store user id (a Keycloak UUID), never the numeric user id. Core marks the caller's roster row is_self; the page must find "me" through that.

### `People › Members access rows`

- `expect(personRow(5)!.getAttribute("data-locked")).toBeNull();`: A member row stays editable, and an admin cannot offer the admin role.

## people-team-attribution.test.ts

### `base`

- `breakdownRows: 4,`: The breakdown answered completely: three team rows plus the unattributed bucket, nothing left behind the page limit.

### `noUsageAttributedToAnyTeam`

- `expect(noUsageAttributedToAnyTeam({ ...base, unattributedRequests: 0 })).toBe(false);`: A quiet period is not a misconfiguration.
- `expect(noUsageAttributedToAnyTeam({ ...base, breakdownRows: 200, breakdownTotal: 260 })).toBe(false);`: The page is sorted by cost and capped, so a team ranked outside it reads as zero here. An organization with more teams than the page holds could have one with requests and no cost; the banner must not say otherwise.
- `expect(noUsageAttributedToAnyTeam({ ...base, breakdownRows: 200, breakdownTotal: 200 })).toBe(true);`: Exactly full is still complete: total equals what came back.

## team-membership.test.ts

### `dataTransfer`

A DataTransfer stand-in: the node test environment has no DOM, and only getData is read.

### `isTeamOwner`

- `expect(isTeamOwner(team(), 4001)).toBe(true);`: The owner's roster row is read-only because the backend refuses a role change or removal through the member endpoint.

### `addableMembers`

- `expect(addableMembers(pool, null)).toHaveLength(3);`: null is "not loaded yet", not "nobody is on this team" — filtering the pool to nothing there would silently disable the control.

### `readMemberDrag`

- `expect(readMemberDrag(dataTransfer({ "text/plain": "casey" }))).toBeNull();`: Dragging a file or a text selection onto a team row must not move anyone.

### `performMove`

- `const destination = (userIds: number[]) =>`: A destination roster containing exactly the given user ids.
- `const removeMember = vi.fn(async () => undefined);`: The failure that matters: if the destination refuses, removing anyway would drop the person from both teams.
- `const upsertMember = vi.fn(async () => undefined);`: Membership is many-to-many. Upserting here with the SOURCE role would silently overwrite the role the destination granted — demoting an admin or promoting a member — while reporting only that they had moved.

## teams-sort.test.ts

### `row`

A breakdown row as the analytics API returns it: cost is a string.

### `readSort`

- `expect(readSort({})).toEqual({ key: "usage", direction: "desc" });`: The page answers "where is the spend going" before anything else.

### `effectiveSort`

- `expect(effectiveSort({ key: "usage", direction: "desc" }, { canViewUsage: false, advanced: true })).toEqual...`: Ordering by a column that reads "Restricted" in every row would be an order over nothing.

### `sortTeams`

- `const partial = usage({ 1: row(5, 100, 900) });`: "No figure for this team" is not "this team spent nothing"; ascending order would otherwise open with unknowns pretending to be the cheapest.
- `expect(names(sortTeams(teams, DEFAULT_SORT, new Map()))).toEqual(["Basalt", "Jan", "Sigma"]);`: Every value is null before the breakdown lands; without the tie-break the rows would be in API order and then jump.
