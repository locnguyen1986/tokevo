# tokevo-services/services/tools/swaggermerge: tests

## main_test.go

### `TestMergePathsSharedInfraSilent`

- `dst := document{"paths": map[string]any{`: Every service declares /healthz; the merger must not error on the dup — first declaration wins.

### `TestDescribeDrift`

- `extra := document{"paths": map[string]any{"/a": map[string]any{"get": map[string]any{}}}, "info": map[strin...`: A section only the committed file has is named too, not lost in the generic message.
