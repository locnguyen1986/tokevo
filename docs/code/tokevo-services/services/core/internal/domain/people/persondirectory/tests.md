# tokevo-services/services/core/internal/domain/people/persondirectory: tests

## filters_test.go

### `holders`

holders is auth's complete map. 4 holds nothing and is absent, as auth leaves people with no platform role out of the answer.

### `TestResolvePlatformRoleFilterNoneOnly`

- `f := ResolvePlatformRoleFilter([]string{"none"}, holders)`: "none" is everybody who is NOT a holder: exclude every holder.

### `TestResolvePlatformRoleFilterRolesAndNone`

- `f := ResolvePlatformRoleFilter([]string{"owner", "none"}, holders)`: owner OR none: exclude only holders of other roles (2 and 3).

### `TestListAddsOrgTeamsOnlyWithOrgFilter`

OrgTeams are fetched only when the list is narrowed to one organization, and only for that organization.

## service_test.go

### `fakeRepo`

fakeRepo records what the service asked for and returns canned data.

### `TestHashIPIsStableAndNotReversible`

- `if got := HashIP("   "); got != "" {`: "Not recorded" must stay distinguishable from "recorded as empty".

### `TestRecordLoginNeverFoldsAnImpersonation`

- `if repo.recordWindow != 0 {`: An operator entering somebody's account twice is two events; folding the second into the first would hide it.

### `TestTimelineIgnoresAnUnknownKindRatherThanReturningNothing`

- `if len(events) != 1 {`: A typo in the query string should not silently empty the page.

### `TestListClampsTheWindowAndPageSize`

- `if span := got.Window.End.Sub(got.Window.Start); span > 92*24*time.Hour {`: Two years of daily rollup is not the cheap read this page assumes.
