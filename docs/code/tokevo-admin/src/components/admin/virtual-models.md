# tokevo-admin/src/components/admin/virtual-models

## virtual-model-form.ts

### `MAX_CANDIDATES`

Mirrors the backend rules in tokevo-services/services/core/internal/domain/catalog/model/virtual_model.go.

### `draftOf`

- `max_attempts: vm.max_attempts === vm.candidates.length ? 0 : vm.max_attempts,`: Show 0 ("all") when the stored limit is the chain length.

### `moveCandidate`

moveCandidate swaps a candidate with its neighbour; out-of-range is a no-op.

### `draftError`

draftError is the first problem with a draft, or null.

## virtual-models.tsx

### `loadModelIds`

The candidate picker lists catalog ids; its failure degrades to typing ids.

### `VirtualModelEditor`

- `const [fuses, setFuses] = useState(initial.judge !== "");`: The switch is its own state, because a draft that has no judge yet must still show the fusion fields.
