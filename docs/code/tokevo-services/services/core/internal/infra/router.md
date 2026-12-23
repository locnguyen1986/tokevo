# tokevo-services/services/core/internal/infra/router

## round_robin.go

### `RoundRobinRouter`

RoundRobinRouter implements simple round-robin endpoint selection. Thread-safe with per-provider atomic counters.

### `RoundRobinRouter.load`

load is this process's in-flight forwards per endpoint, for the bounded-load session placement (Pick).

### `RoundRobinRouter.NextEndpoint`

NextEndpoint returns the next endpoint using round-robin selection.

## session_hash.go

Session-aware endpoint choice.

Self-hosted upstreams (vLLM, SGLang) cache prompt prefixes per replica, and round-robin sent every turn of a session to a different one. A request that carries a session key is now placed by rendezvous (highest-random-weight) hashing of that key over the provider's healthy endpoints, so every turn of the session prefers the same replica, and adding or removing an endpoint moves only the sessions that endpoint owned.

BOUNDED LOAD is a correctness guard, not a tuning knob: one very busy session must not overload its replica. Each endpoint may hold at most ceil(LoadFactor × (in-flight + 1) / healthy) of this process's in-flight forwards to the provider; a session whose preferred endpoint is at that bound spills to its next-ranked endpoint (Mirrokni, Thorup and Zadimoghaddam, "Consistent Hashing with Bounded Loads"). In-flight is counted per core process, so there is no shared state and no Redis on this path; round-robin forwards count toward it too, so the bound sees all of this process's load.

### `LoadFactor`

LoadFactor is the bounded-load constant c: an endpoint may carry up to c times the mean in-flight load. 1.25 is the paper's usual choice.

### `inflight`

inflight counts this process's forwards per (provider, endpoint URL).

### `score`

score is the rendezvous weight of endpoint url for key. FNV-1a over key ‖ url, finalized with the splitmix64 mixer: deterministic across processes (every replica ranks a session's endpoints identically), unlike hash/maphash, whose seed is per process.

- `_, _ = h.Write(key[:])`: hash.Hash writes never fail

### `loadBound`

loadBound is the most in-flight forwards one of n endpoints may hold when total are in flight across them, counting the one being placed.

### `RoundRobinRouter.Pick`

Pick chooses the endpoint for one forward and counts it in flight until release is called (exactly once; it is idempotent). A zero key keeps round-robin. The fallbacks match NextEndpoint: no endpoints is ErrNoEndpoints, one endpoint is that endpoint, and no healthy endpoint returns the first with ErrNoHealthyEndpoints.

### `RoundRobinRouter.rendezvous`

rendezvous returns the highest-ranked endpoint for key that is under the load bound, and its rank (0 = the session's preferred endpoint). One always exists: n endpoints each at the bound would hold more than the total.

- `for i := 1; i < len(cands); i++ {`: Insertion sort by score, descending, URL as the tie-break so equal scores still rank identically everywhere. n is a handful of replicas.

### `RoundRobinRouter.InFlight`

InFlight reports this process's in-flight forwards to one endpoint (tests, debugging).
