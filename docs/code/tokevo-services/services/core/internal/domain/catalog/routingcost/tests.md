# tokevo-services/services/core/internal/domain/catalog/routingcost: tests

## decision_test.go

### `TestRequestQuoteObservesUntilWorkloadApproval`

- `a := &model.ProviderModel{ID: 1, ModelPublicID: "m", Pricing: model.Pricing{Lines: []model.PriceLine{{Unit:...`: The legacy minimum rate prefers a; the request mix makes b cheaper overall.
