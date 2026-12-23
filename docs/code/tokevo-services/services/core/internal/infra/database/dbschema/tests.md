# tokevo-services/services/core/internal/infra/database/dbschema: tests

## model_catalog_test.go

### `fullCatalog`

fullCatalog builds a domain ModelCatalog with every field populated so the round-trip test exercises all mapping branches.

### `TestModelCatalog_RoundTrip_PreservesOrgAndFields`

TestModelCatalog_RoundTrip_PreservesOrgAndFields confirms a domain catalog survives NewSchemaModelCatalog -> EtoD unchanged for the fields that matter to per-org isolation and admin display.

### `TestNewSchemaModelCatalog_DefaultsStatusWhenEmpty`

TestNewSchemaModelCatalog_DefaultsStatusWhenEmpty: an empty status maps to the "init" default rather than an empty string.

### `TestModelCatalog_EtoD_NilCapabilityPointersDefault`

TestModelCatalog_EtoD_NilCapabilityPointersDefault verifies the EtoD defaults: nil capability pointers become their documented defaults (SupportsTools defaults true, the rest false) and an empty status becomes "init".

- `}`: All \*bool capability + Experimental left nil.

### `TestModelCatalog_EtoD_InvalidJSONErrors`

TestModelCatalog_EtoD_InvalidJSONErrors ensures malformed JSON in the jsonb columns surfaces as an error (not a silent zero value).

### `TestModelCatalog_RoundTrip_MinimalNoTagsNoExtras`

TestModelCatalog_RoundTrip_MinimalNoTagsNoExtras covers the branches where Tags and Extras are empty (so no JSON is emitted) and nilable scalars are nil — the common shape for a freshly-synced catalog.

- `}`: Tags, Extras, Description, Notes, ContextLength, IsModerated, Active nil/empty.

### `TestModelCatalog_OrgPublicIDPairPreserved`

TestModelCatalog_TableName is implicit via GORM, but pin the org-unique tag intent by asserting the round trip keeps org + public id together (the per-org uniqueness key). This is a schema-shape regression guard.

## provider_model_test.go

### `TestProviderModel_RoundTrip_PreservesOrgAndFields`

TestProviderModel_RoundTrip_PreservesOrgAndFields round-trips a provider model through NewSchemaProviderModel -> EtoD. Pricing is left zero-valued; the mapper still marshals/unmarshals it, exercising the jsonb path.

### `TestProviderModel_RoundTrip_WithOptionalJSONFields`

TestProviderModel_RoundTrip_WithOptionalJSONFields populates the optional jsonb fields (TokenLimits, ReasoningConfig, ProviderFlags) so both the marshal (NewSchema) and unmarshal (EtoD) branches for each are exercised.

### `TestProviderModel_EtoD_InvalidOptionalJSONErrors`

TestProviderModel_EtoD_InvalidOptionalJSONErrors exercises the error returns for each optional jsonb field independently.

### `TestProviderModel_NewSchema_InvalidOptionalJSON`

TestProviderModel_NewSchema_InvalidOptionalJSON: a value that cannot be marshalled (a channel inside ProviderFlags) makes NewSchema return an error.

### `TestProviderModel_EtoD_NilBoolsDefaultFalse`

TestProviderModel_EtoD_NilBoolsDefaultFalse: nil capability pointers map to false on the domain side.

### `TestProviderModel_EtoD_InvalidPricingErrors`

TestProviderModel_EtoD_InvalidPricingErrors ensures malformed pricing jsonb surfaces as an error.

## provider_test.go

### `TestProvider_RoundTrip_PreservesOrgAndFields`

TestProvider_RoundTrip_PreservesOrgAndFields round-trips a fully populated provider through NewSchemaProvider -> EtoD, with emphasis on the org id and the jsonb endpoints/metadata.

### `TestProvider_NewSchema_DefaultsCategoryWhenEmpty`

TestProvider_NewSchema_DefaultsCategoryWhenEmpty: an empty category maps to the LLM default on the schema row.

### `TestProvider_EtoD_EmptyEndpointsFallBackToBaseURL`

TestProvider_EtoD_EmptyEndpointsFallBackToBaseURL: when no endpoints are stored but a base URL exists, EtoD synthesises a single healthy endpoint, and an empty category resolves to LLM.
