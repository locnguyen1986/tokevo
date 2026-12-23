# tokevo-services/services/core/internal/handlers/inference/media: tests

## ingest_errors_test.go

### `TestIngestErrorsAreClassifiedAndRedacted`

- `repo.lookupErr = platformerrors.NewError(context.Background(), platformerrors.LayerRepository, platformerro...`: A typed repository error's message/cause must not reach the client or log.

### `TestAFailedMediaReadIsNotReportedAsMissing`

Only an object that is not there is a 404; an outage must not look like deleted media.
