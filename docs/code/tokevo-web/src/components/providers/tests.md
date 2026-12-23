# tokevo-web/src/components/providers: tests

## byok-model.test.ts

### `internal price arithmetic`

- `expect(applyDiscount("1.25", 1250)).toBe("1.094");`: stored to $0.001 per 1M, half-up
- `expect(applyDiscount("0.075", 1500)).toBe("0.064");`: what the server saves, not 0.06375

### `add-key model selection`

- `expect(kindAllowed("openai", [])).toBe(false);`: the server allows nothing for an empty list

### `modelFallsBack`

- `expect(modelFallsBack({ falls_back: false }, "org_first")).toBe(false);`: pinned, or fallback off
