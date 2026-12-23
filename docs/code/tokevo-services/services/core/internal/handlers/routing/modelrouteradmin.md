# tokevo-services/services/core/internal/handlers/routing/modelrouteradmin

## handler.go

Package modelrouteradmin is the platform console's surface for the `tokevo/auto` routing policies (domain/routing/modelrouter): the platform default, per-organization overrides, and a dry-run preview that classifies a sample prompt without forwarding anything.

Platform scope, admin.models.manage — the same authority as the rest of /v1/admin/models, because a policy is catalog configuration: it names catalog models and a classifier model. An override is keyed by an explicit organization id in the path, like the other platform-side per-organization settings (internal model, Claude Pool); it reads or writes nothing inside the organization.

### `OrganizationLookup`

OrganizationLookup names organizations and confirms they exist.

### `Handler`

Handler serves /v1/admin/models/router.

### `NewHandler`

NewHandler wires the handler.

### `Handler.RegisterRouter`

RegisterRouter mounts the routes on the admin registrar under the given policy and middlewares.

### `previewBody`

previewBody is a request body of the dialect with one user turn per prompt: a messages array for Chat Completions and Messages, an input array for Responses.

### `Handler.organizationParam`

organizationParam parses :organizationId and confirms the organization exists, so an override is never stored for an id nobody has.
