# tokevo-admin/src/components/admin/virtual-models: tests

## virtual-model-form.test.ts

### `virtual model form`

- `expect(draftError({ ...ok, id: "" }, false)).toBeNull();`: The id is not checked on edit: it cannot change.
