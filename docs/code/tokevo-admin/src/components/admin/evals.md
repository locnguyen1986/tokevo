# tokevo-admin/src/components/admin/evals

## eval-summary.ts

### `previousRun`

The last earlier run with the same `set_digest`. A run of a changed test set with the same name is not comparable.

### `bestCandidates`

The highest score, then the lowest cost among those. When one of the leaders has an unpriced answer its cost is not known, so all leaders are named.
