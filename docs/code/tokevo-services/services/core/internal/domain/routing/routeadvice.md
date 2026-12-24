# tokevo-services/services/core/internal/domain/routing/routeadvice

## routeadvice.go

Package routeadvice turns recorded evidence into proposed changes to a routing policy. It only reads. A proposal is a copy of the policy with one change, and a person saves it through the ordinary endpoint.

### `Service.Advise`

- `policy.UpdatedAt.After(since)`: The report names rules, not their content. Starting at the last change keeps the numbers of an earlier rule with the same name out.
- `s.policies.Check(…)`: A model may have left the catalog since the policy was saved. A proposal the server would refuse is no help.

### `Service.recentRuns`

One run for each test set, the newest. Older runs of the same set hold the same cases and would count them twice.

### `compare`

Pairs two models on the cases both of them answered. An error on either side leaves the case out, because an outage says nothing about answers. A case is known by its set's name and its id, so an edited set does not count its old cases again.

### `comparison.better`

The sign test looks only at the cases where the two models differ. That makes it independent of how easy the rest of the set is.

### `comparison.asGoodForLess`

Needs a price for every case. A total with gaps could look cheap.

### `strength`

The kind of work is taken from the models listed before the new one, because within a tier the list order decides between two models that are strong at it.

### `tryCheaper`

Evaluations are classified by the platform policy, so its tier names mean nothing for an organization's own policy.

### `fromCorrections`

Only the first model of a tier can lose its place: the others serve when it cannot, or for the kinds of work they are strong at.

### `clone`

Copies what the proposals change. The stored policy is cached and shared, so it must not be written to.

## statistics.go

### `signTest`

The chance of at least this many wins if both models were equally good, computed with logarithms so that hundreds of cases do not overflow.

### `interval`

The Wilson interval. Unlike the plain one it stays sensible for rates near zero, which is where error and correction rates are.
