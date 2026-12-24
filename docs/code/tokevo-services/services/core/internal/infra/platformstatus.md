# tokevo-services/services/core/internal/infra/platformstatus

## collector.go

Package platformstatus collects the evidence domain/platform/platformstatus evaluates: stored environment reports, live probes of the peer services and the identity provider, and a few catalog counts.

### `Collector`

Collector builds status snapshots and keeps the last one briefly, so the public endpoint cannot turn anonymous traffic into probe traffic.

### `NewCollector`

NewCollector wires the collector to core's existing clients.

### `Collector.Snapshot`

Snapshot returns a snapshot no older than maxAge. Concurrent callers wait for one collection rather than each starting their own.

### `Collector.inputs`

- `run(func() {`: The variable runtime.Run reads the gateway's keys from.

### `Collector.get`

get probes one URL: any 2xx is healthy. An empty target is a skip.

### `Collector.counts`

counts reads the routable catalog and the open AZ-29 breakers; either is nil when its read fails.
