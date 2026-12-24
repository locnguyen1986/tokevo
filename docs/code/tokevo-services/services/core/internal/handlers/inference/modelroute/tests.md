# tokevo-services/services/core/internal/handlers/inference/modelroute: tests

## modelroute_test.go

### `TestResolve_SubjectCarriesTheAPIKey`

An api_key-scoped access policy can only apply if the subject names the key. Through the gateway the key id arrives as a delegation claim bridged into the principal's credentials (middlewares.principalFromAuthorizedRequest).

### `TestResolve_PassesTheClientSession`

The router keeps its per-session memory under the client's own session id: a header, or what an agent puts in the body (Claude Code's metadata.user_id, Codex's prompt_cache_key).

### `TestResolve_LabelsTheAdmissionRouteKind`

A request handed to the router is timed as route_kind=auto; any other id stays direct, so the classifier's wait never inflates direct requests' model_resolution.

## virtual_test.go

### `TestFirstVirtualCandidateServesTheFirstServableModel`

- `if got, virtual := FirstVirtualCandidate(context.Background(), c, vms, servable{}, "acme/high"); !virtual |...`: Nothing servable: the virtual id stays, and answers the ordinary 404.

### `TestFirstVirtualCandidateSkipsWithoutSpendingAnAttempt`

max_attempts bounds upstream attempts; a candidate that cannot be served is skipped without using one.
