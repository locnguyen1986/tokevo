# tokevo-services/scripts/ops: tests

## test_sync_model_pricing.py

Tests for sync-model-pricing.py's write loop.

```text
python3 tokevo-services/scripts/ops/test_sync_model_pricing.py
```

Only the stale-version 409 (expected_open_version_id no longer the open sell version, matched on its error code) is skipped as a concurrent edit; any other 409, such as the routed-billability refusal, is reported with the API's message and makes the run exit 1.

### `entry`

A plan entry from a listing row that forwards to the upstream id its key names, as every row the current listing returns says.

### `LocateOfferingsTest`

The owning model comes from the provider model's link, never a text search on the routing key, and anything unresolved stops the run.

### `test_offering_of_a_model_whose_id_does_not_contain_the_key_is_resolved`

- `located, code, _ = self.run_locate(models, details, [`: Two routing keys, neither contained in the model's public id or name.

### `HistorySnapshotTest`

Override existence, price, provenance and the expected version id all come from the one price-history read.

### `test_an_override_opened_after_the_detail_read_is_kept`

- `model = {"id": 7, "public_id": "acme/m"}`: The detail read showed an inherited price; an administrator opened an override before the history read.

### `LegacyBillingLinesTest`

A computed rate that the offering's resolved sell price matches but its legacy billing lines (provider_models.pricing, what is charged) do not is written, an administrator override aside.

### `OverridesOnlyTest`

Automated runs write one override per offering they price, never a model default: a default write is conditional on the default's version only, so an offering mapped onto the model (or whose override is closed) after the run read it would inherit the new price unreported.

### `test_an_open_override_is_never_replaced_whatever_its_reason`

- `model = {"id": 7, "public_id": "acme/m"}`: D-B2: no provenance is inferred from a version's free-text reason. An open override is skipped and reported whoever wrote it, this script's own reason included; an offering of the same run with no open override (inheriting the default) is still written, conditional on no override being open.

### `UnlinkedOfferingTest`

An offering with no model is priced through the guarded PUT /offerings/{offering_id}/price, conditional on the legacy price the listing showed, instead of stopping the run.

### `UpstreamIdentityTest`

An offering is priced as the upstream model it forwards to, and every write is conditional on that upstream id, so a remap never receives a price or limits computed for another model.
