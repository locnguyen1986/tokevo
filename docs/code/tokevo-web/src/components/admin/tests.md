# tokevo-web/src/components/admin: tests

## application-scope.test.ts

### `connected application mutation scope`

- `useOrganizationStore.setState({ organizations: [org], isSwitching: false });`: Even returning to the same organization/account must not revive a request.

## people-model.test.ts

### `filterPeople`

- `const paths = new Map<number, number[]>([[10, [10]], [11, [10, 11]], [12, [10, 11, 12]], [20, [20]]]);`: Engineering(10) ⊃ Research(11) ⊃ ML(12); Support(20) separate.
