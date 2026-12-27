# tokevo-services/services/core/internal/domain/usage/focus: tests

## focus_test.go

### `TestBuildWritesOneRowForEachKindOfToken`

The columns a FOCUS consumer reads. The recorded cost is a millionth over the sum of the parts, and the billed costs still add up to it.

### `TestBuildWithoutAKnownPriceKeepsTheRecordedCost`

The second line is a request that failed: it has no tokens and no cost, and still counts.

### `TestWriteCSVNeutralisesFormulasInText`

A name a person chose cannot run as a formula in the file's reader; numbers and the JSON fields are left alone.
