# tokevo-admin/src/lib: tests

## people-filters.test.ts

### `roundTrip`

Through the router's real serializer, the way a shared link or a reload would carry it.

### `People filters in the URL`

- `expect(validatePeopleSearch({ org: 12, team: 34 })).toEqual({ org: "12", team: "34" });`: TanStack parses a bare ?org=12 as a number.
- `team: "team_eng",`: no org: a team means nothing on its own
- `expect(validatePeopleSearch({ show_disabled: "true" })).toEqual({});`: Without an organization it means nothing and is dropped.

## people-status.test.ts

### `personStatus`

- `expect(personStatus(p, NOW).status).toBe("disabled");`: A suspended account that is still making requests is a fault worth seeing, and it is not "online".
