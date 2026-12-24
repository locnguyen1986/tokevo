# tokevo-services/services/core/internal/infra/router: tests

## session_hash_test.go

### `TestPickKeepsASessionOnOneReplica`

Every turn of a session reaches the same replica while load is even.

### `TestPlacementAgreesAcrossProcesses`

Two replicas of core rank a session's endpoints identically.

### `TestPlacementSpreadsSessions`

Sessions spread over the replicas instead of piling onto one.

### `TestRemovingAReplicaMovesOnlyItsSessions`

Removing a replica moves only the sessions it owned (rendezvous property).

### `TestBoundedLoadSpillsAHotSession`

Bounded load: one hot session with many concurrent requests does not pile them all onto its replica; each replica stays within the bound.

- `preferred, release, err := NewRoundRobinRouter().Pick("prov", eps, hot)`: an idle router spills nothing
- `u, release, _ := r.Pick("prov", eps, hot)`: Idle again, the hot session goes back to its preferred replica.

### `TestRoundRobinCountsInFlight`

Round-robin forwards count toward the load the bound sees.

### `TestLoadIsPerProvider`

Placement is per provider: one provider's load does not bound another's.
