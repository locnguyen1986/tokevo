# tokevo-services/services/core/internal/handlers/usage/usagereports: tests

## handler_test.go

### `memStore`

memStore is the smallest Store + DataReader the handler paths exercise.

### `TestCreateValidatesAndConflicts`

- `` `{"month":"2024-01"}`: http.StatusBadRequest, ``: before the organization existed
- `require.Equal(t, http.StatusOK, do(r, http.MethodGet, "/r/"+created.ID, "").Code)`: Not ready yet: the detail answers, the downloads refuse.
- `require.Equal(t, http.StatusNotFound, do(r, http.MethodGet, "/r/"+created.ID, "", "X-Test-Org", "8").Code)`: Another organization cannot see it.
- `rep := store.reports[created.ID]`: Finished: both downloads stream with a file name.
