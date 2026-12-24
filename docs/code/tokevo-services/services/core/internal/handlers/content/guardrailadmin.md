# tokevo-services/services/core/internal/handlers/content/guardrailadmin

## handler.go

Package guardrailadmin is the HTTP surface of guardrails: an organization's admins manage their own policies, key bindings, settings and matches (/v1/admin/active-org/guardrail\*), and platform admins see a content-free summary per organization and hold the platform-wide enforcement switch (/v1/admin/organizations/:id/guardrails, /v1/admin/guardrails/\*). Rule definitions and matched content never reach the platform side. Every write is audit-logged.

platform routes (content-free)

### `Handler`

Handler serves the guardrail routes.

### `NewHandler`

NewHandler wires the handler; audit may be nil.

### `Handler.orgFor`

orgFor resolves the active organization and requires the feature for writes. Reads answer with feature_enabled so the page can explain.

### `policyInput.AllowUnscreenedVoice`

AllowUnscreenedVoice defaults to false when omitted: a PUT that leaves it out turns unscreened voice off, the safe direction.

### `queryInt`

queryInt reads a whole-number query parameter; an absent one is 0. It writes the 400 and returns false for anything else.

### `exportPageRows`

An export holds the newest exportPageRows x exportMaxPages matches.

### `Handler.Export`

- `var file bytes.Buffer`: The file is built before anything is written, so a page that fails is an error and never a shorter file.

### `csvSafe`

csvSafe keeps a spreadsheet from evaluating a cell as a formula.
