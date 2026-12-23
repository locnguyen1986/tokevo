# tokevo-services/services/core/internal/handlers/routing/modelrouteradmin: tests

## handler_test.go

### `catalog`

catalog knows jev/jev-latest (a classifier) and three generative models.

### `TestPreview_TriesAFollowUpAfterAPreviousModel`

- `rec := call(t, h, http.MethodPost, "/v1/admin/models/router/preview", PreviewRequest{Prompt: "that didn't w...`: "That didn't work" after acme/small's answer starts a tier higher.
- `h.router = modelrouter.NewRouter(h.policies, classifier{choice: "fast", correction: 0.04}, catalog{}, nil)`: A cheap follow-up of a long conversation on acme/large stays there.
