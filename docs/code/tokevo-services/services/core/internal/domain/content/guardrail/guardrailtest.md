# tokevo-services/services/core/internal/domain/content/guardrail/guardrailtest

## memrepo.go

Package guardrailtest provides an in-memory guardrail.Repository for tests.

### `Repo`

Repo is an in-memory repository; it is safe for concurrent use.

### `New`

New returns an empty repository.

### `Features`

Features is a feature source answering from a fixed set.

### `Features.FeatureEnabled`

FeatureEnabled implements guardrail.FeatureSource.
