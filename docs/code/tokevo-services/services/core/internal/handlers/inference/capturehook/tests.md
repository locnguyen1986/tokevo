# tokevo-services/services/core/internal/handlers/inference/capturehook: tests

## hook_test.go

### `begin`

begin runs Begin for one request of a principal, with the given headers, in an organization that records everything.

### `TestBeginAppliesAgentCaptureCap`

An agent's capture ceiling is enforced on the request path, after the organization's policy and the member header, so nothing the client sends can raise it.

- `stray := person`: A cap without the agent beside it is not an agent's cap.
