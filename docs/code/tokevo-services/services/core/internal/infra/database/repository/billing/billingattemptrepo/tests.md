# tokevo-services/services/core/internal/infra/database/repository/billing/billingattemptrepo: tests

## unfinished_states_test.go

### `TestUnfinishedStateGroupsCoverEveryNonTerminalState`

TestUnfinishedStateGroupsCoverEveryNonTerminalState is the guard on CountUnfinished's optimisation.

The three groups exist to match the partial indexes the schema installs, so the boot probe can be answered from an index instead of a sequential scan. That optimisation is only sound if the groups are EXACTLY the non-terminal states — and it fails silently in the dangerous direction: a state missing from the groups is a state the probe cannot see, so an attempt sitting in it would be reported as "no durable work outstanding" and its credit hold would be abandoned when the operator disabled the loops.

A new AttemptState added to the contract therefore has to fail here rather than quietly narrow the probe.

- `default:`: Exactly once, as required.
- `known := map[string]bool{}`: And nothing invented: every grouped value must be a real contract state.
