# tokevo-services/services/core/internal/testhelpers/refusalgolden

## golden.go

Package refusalgolden holds the captured wire bodies of core's admission refusals on the three frozen dialect routes, and the helpers the tests that pin them share.

The frozen-API pin test (routes/v1/frozen_api_pin_test.go) pins only the path and method matrix; its own comment says response shapes are not pinned. These golden files are that missing half for refusals: every body a Tokevo refusal can put on POST /v1/chat/completions, /v1/messages and /v1/responses, rendered by the real writers behind the real middleware, one file per (route, case).

A change to a refusal body therefore shows up as a diff under testdata/, which is the review. Regenerate with:

```text
UPDATE_REFUSAL_GOLDEN=1 go test ./internal/bootstrap/httpserver/routes/v1/ ./internal/handlers/...
```

and read the diff before committing it.

### `UpdateEnv`

UpdateEnv names the environment variable that rewrites the golden files instead of comparing against them.

### `RouteChat`

The frozen dialect routes, as the directory names under testdata/.

### `Paths`

Paths maps each route name to the frozen path it is served on.

### `Routes`

Routes lists the route names in a stable order.

### `Dir`

Dir is the directory the golden files live in.

### `Path`

Path is the golden file for one route and case.

### `Render`

Render is the canonical text form of a response: the status line, every response header sorted by name, a blank line, then the body as indented JSON (or verbatim when it is not JSON). Indenting does not reorder anything, so the field order on the wire is the field order in the file.

### `Compare`

Compare checks a recorded response against its golden file, or rewrites the file when UPDATE_REFUSAL_GOLDEN is set.

### `RefusingGate`

RefusingGate is a REAL creditgate.Gate, wired so that a paid request from a principal with an organization but no signed billing subject is refused with the A0 PP-2 principal_provisioning 503 before any billing peer is contacted.

It lets a handler test drive a real refusal through the real producer and the real route writer without standing up the billing service: billing is on (Enabled), the activation ceiling is AUTHORITY, and the principal the test supplies carries no `tokevo.billing.subject_id`.
