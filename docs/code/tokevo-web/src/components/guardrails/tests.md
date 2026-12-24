# tokevo-web/src/components/guardrails: tests

## guardrail-model.test.ts

### `validateRule`

- `expect(validateRule({ ...pii, threshold: 0 }, [])).toMatch(/threshold/);`: The service reads 0 as "not set" and applies 0.5 instead.

## guardrail-render.test.tsx

Static-markup smoke tests (the web app's Vitest runs in node, no DOM): each tab renders its wording without a router or a fetch. Zustand serves its initial state to a server render, so store-fed bodies are rendered directly.
