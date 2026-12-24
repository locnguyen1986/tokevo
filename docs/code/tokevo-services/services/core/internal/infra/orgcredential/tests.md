# tokevo-services/services/core/internal/infra/orgcredential: tests

## prober_test.go

### `TestAStoredAuthHeaderNeverReplacesTheKey`

- `NewProber().ListModels(context.Background(), ep, "sk-real", map[string]string{"Authorization": "Bearer sk-o...`: Validation refuses these names; a row that somehow holds one still cannot reach the wire.
