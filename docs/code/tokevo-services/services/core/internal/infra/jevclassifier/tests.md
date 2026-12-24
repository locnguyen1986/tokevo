# tokevo-services/services/core/internal/infra/jevclassifier: tests

## classifier_test.go

### `TestClassify_Failures`

- `require.ErrorIs(t, err, modelrouter.ErrClassifierTimeout)`: The router counts it as a timeout, not an ordinary failure.

### `TestClassify_AsksTheExtraQuestionsInTheSameCall`

- `fwd.answer = answer`: An answer without the extra question still routes on the tier.
