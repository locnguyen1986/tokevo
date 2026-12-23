# tokevo-services/services/core/internal/handlers/inference/media

## handler.go

### `MediaHandler.ingestFailure`

- `}`: everything else is reported as an internal failure
- `safe := platformerrors.NewError(context.Request.Context(), platformerrors.LayerHandler, kind, "failed to in...`: Neither the shared response helper nor structured logging may receive raw dependency messages/causes: they can contain URLs, credentials or bodies.

### `MediaHandler.readFailure`

readFailure answers a failed read: 404 only for an object that is not there, so a database or storage outage is not reported as deleted media.

## route.go

### `MediaRoute`

MediaRoute handles media routes.

### `NewMediaRoute`

NewMediaRoute creates a new MediaRoute instance.

### `MediaRoute.RegisterRouter`

RegisterRouter registers authenticated media routes under /v1/media.

/v1/files/\* is the OpenAI-compatible alias. AuthzAuthOnly + ScopeNone: owner and organization scope come only from the verified AuthorizedRequest, never from a submitted user_id.

- `ScopeSource: contract.ScopeStatic,`: Identity-only ownership: the gateway strips all caller scope fields.
- `mediaReg.Register(http.MethodGet, "/public/:mediaId", policy, r.mediaHandler.PublicServe, mw)`: Historical URL name only: this alias needs the same principal-populating middleware as every other media read, not the public/root router.
- `filesReg := contract.NewRegistrar(router.Group("/files"), nil, contract.ServiceCore, nil)`: OpenAI-compatible /v1/files aliases.
